package core

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 运行中插件登记（0xAB 插件治理）。
//
// 每个插件任务在开始执行时登记、结束时注销；编号是后门进程内单调递增的
// uint32（从 1 起、重启归零）。kill 指向已结束的编号回报「无此插件或已结束」，
// 幂等且不影响其它插件。Linux 不做单会话位，多个插件可并发登记。
type pluginRun struct {
	id       uint32
	kind     string
	executor string
	started  int64
	pid      int32
	stdout   *cappedBuffer
	stderr   *cappedBuffer
	kill     func() bool
}

var (
	pluginMu   sync.Mutex
	pluginRuns = make(map[uint32]*pluginRun)
	pluginSeq  uint32
)

// registerPlugin 登记一个插件执行实例并返回其条目；调用方负责在结束时注销。
func registerPlugin(kind, executor string, kill func() bool) *pluginRun {
	pluginMu.Lock()
	defer pluginMu.Unlock()
	pluginSeq++
	r := &pluginRun{
		id:       pluginSeq,
		kind:     kind,
		executor: executor,
		started:  time.Now().Unix(),
		kill:     kill,
	}
	pluginRuns[r.id] = r
	return r
}

// attach 绑定子进程 PID 与输出缓冲（runMemfdCtx 在子进程启动后调用）。
func (r *pluginRun) attach(pid int32, stdout, stderr *cappedBuffer) {
	pluginMu.Lock()
	r.pid = pid
	r.stdout = stdout
	r.stderr = stderr
	pluginMu.Unlock()
}

func unregisterPlugin(id uint32) {
	pluginMu.Lock()
	delete(pluginRuns, id)
	pluginMu.Unlock()
}

// pluginIDNote 是任务结果的插件编号尾注：操作员据此把 0xA8 结果与 0xAB
// list 的条目对上号。
func pluginIDNote(id uint32) string {
	return fmt.Sprintf("（插件编号 #%d）", id)
}

// pluginInfo 是 0xAB list 结果里单条运行中插件的形状。
type pluginInfo struct {
	ID          uint32 `json:"id"`
	Kind        string `json:"kind"`
	Entry       string `json:"entry,omitempty"`
	StartedAt   int64  `json:"started_at"`
	Phase       string `json:"phase"`
	OutputBytes int    `json:"output_bytes"`
	PID         int32  `json:"pid,omitempty"`
}

// PluginControl 处理 0xAB 任务：list 回报运行中插件 JSON，kill|<编号>
// 终止指定插件。内容无凭据，结果可原样回显。
func PluginControl(newkey string, task_time int64, content string) {
	parts := strings.Split(content, "|")
	if len(parts) == 0 || parts[0] == "" {
		TaskRetInfo(newkey, "0xAB 插件治理任务参数错误", task_time)
		return
	}
	switch parts[0] {
	case "list":
		if len(parts) != 1 {
			TaskRetInfo(newkey, "0xAB list 不接受子参数", task_time)
			return
		}
		TaskRetInfo(newkey, pluginListJSON(), task_time)
	case "kill":
		if len(parts) != 2 {
			TaskRetInfo(newkey, "0xAB kill 需要插件编号", task_time)
			return
		}
		id, err := strconv.ParseUint(strings.TrimSpace(parts[1]), 10, 32)
		if err != nil || id == 0 {
			TaskRetInfo(newkey, "0xAB 插件编号非法", task_time)
			return
		}
		TaskRetInfo(newkey, killPlugin(uint32(id)), task_time)
	default:
		TaskRetInfo(newkey, "0xAB 未知子动作", task_time)
	}
}

// killPlugin 终止指定编号的插件；返回人读结果文案。
func killPlugin(id uint32) string {
	pluginMu.Lock()
	r := pluginRuns[id]
	pluginMu.Unlock()
	note := pluginIDNote(id)
	if r == nil || r.kill == nil {
		return "无此插件或已结束" + note
	}
	if !r.kill() {
		return "无此插件或已结束" + note
	}
	return "终止信号已发出" + note
}

// pluginListJSON 组装 0xAB list 的 JSON 结果（按编号升序）。
func pluginListJSON() string {
	pluginMu.Lock()
	runs := make([]*pluginRun, 0, len(pluginRuns))
	for _, r := range pluginRuns {
		runs = append(runs, r)
	}
	pluginMu.Unlock()

	infos := make([]pluginInfo, 0, len(runs))
	for _, r := range runs {
		pluginMu.Lock()
		pid, stdout, stderr := r.pid, r.stdout, r.stderr
		pluginMu.Unlock()
		info := pluginInfo{
			ID:        r.id,
			Kind:      r.kind,
			Entry:     r.executor,
			StartedAt: r.started,
			Phase:     "running",
			PID:       pid,
		}
		if stdout != nil {
			info.OutputBytes += stdout.Len()
		}
		if stderr != nil {
			info.OutputBytes += stderr.Len()
		}
		infos = append(infos, info)
	}
	sort.Slice(infos, func(i, j int) bool { return infos[i].ID < infos[j].ID })

	b, err := json.Marshal(map[string]interface{}{"running": infos})
	if err != nil {
		return `{"running":[]}`
	}
	return string(b)
}
