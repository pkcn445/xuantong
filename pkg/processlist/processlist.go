// Package processlist 定义 0xA2 进程快照 v2 的共享解析与旧格式兼容逻辑。
// 后门模板是独立 module，无法 import 本包；四棵模板树各自持有同构结构，
// 由 internal/httpworker/builder 的 parity 测试守护字段与行为一致。
package processlist

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

const (
	// Version 是当前进程快照的协议版本。
	Version = 2
	// MaxEntries 是单次快照允许的最大条目数。
	MaxEntries = 2048
	// MaxRawBytes 是 worker 接受的快照原文上限（后门侧上限为 512 KiB）。
	MaxRawBytes = 1 << 20
)

// Entry 是单个进程的描述。
type Entry struct {
	Pid     int32  `json:"pid"`
	Ppid    int32  `json:"ppid"`
	Name    string `json:"name"`
	User    string `json:"user"`
	Arch    string `json:"arch"`
	Session int32  `json:"session"`
	Path    string `json:"path"`
}

// Snapshot 是 0xA2 经控制面 API[3] 回报的 v2 快照。
type Snapshot struct {
	Version     int     `json:"version"`
	GeneratedAt int64   `json:"generated_at"`
	Total       int     `json:"total"`
	Truncated   bool    `json:"truncated,omitempty"`
	Error       string  `json:"error,omitempty"`
	Entries     []Entry `json:"entries"`
}

// IsJSON 判断回报是否看起来是 v2 JSON（用于旧 worker 把原文存进 process 的场景）。
func IsJSON(raw string) bool {
	return strings.HasPrefix(strings.TrimSpace(raw), "{")
}

// Parse 解析并校验 v2 快照。
func Parse(raw string) (*Snapshot, error) {
	if len(raw) > MaxRawBytes {
		return nil, fmt.Errorf("进程快照超过 %d 字节", MaxRawBytes)
	}
	var snap Snapshot
	if err := json.Unmarshal([]byte(raw), &snap); err != nil {
		return nil, fmt.Errorf("进程快照 JSON 非法：%w", err)
	}
	if snap.Version != Version {
		return nil, fmt.Errorf("不支持的进程快照版本 %d", snap.Version)
	}
	if len(snap.Entries) > MaxEntries {
		return nil, fmt.Errorf("进程快照条目超过 %d", MaxEntries)
	}
	if snap.Entries == nil {
		snap.Entries = []Entry{}
	}
	return &snap, nil
}

// LegacyString 把 v2 快照派生为旧格式 "pid,name pid,name "。
// 名称取首个空白分隔 token，保证旧版前端按空白拆分时不会错位；空名称回落为「未知」。
func LegacyString(snap *Snapshot) string {
	if snap == nil {
		return ""
	}
	var b strings.Builder
	for _, e := range snap.Entries {
		name := e.Name
		if fields := strings.Fields(name); len(fields) > 0 {
			name = fields[0]
		} else {
			name = "未知"
		}
		b.WriteString(strconv.Itoa(int(e.Pid)))
		b.WriteByte(',')
		b.WriteString(name)
		b.WriteByte(' ')
	}
	return b.String()
}

// PIDs 从 v2 JSON 或旧格式字符串中取 PID 集合，供终止前的快照成员校验。
func PIDs(raw string) map[int32]bool {
	out := make(map[int32]bool)
	if IsJSON(raw) {
		if snap, err := Parse(raw); err == nil {
			for _, e := range snap.Entries {
				out[e.Pid] = true
			}
			return out
		}
	}
	for _, item := range strings.Fields(raw) {
		parts := strings.SplitN(item, ",", 2)
		if len(parts) == 0 {
			continue
		}
		pid, err := strconv.Atoi(parts[0])
		if err == nil && pid > 0 {
			out[int32(pid)] = true
		}
	}
	return out
}
