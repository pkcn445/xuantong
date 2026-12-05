package listenerworker

import (
	"fmt"
	"regexp"
	"strings"
)

// 监听器任务类型常量（内容格式见 docs/rpc-spec.md 与 spec/listener-plugin-loading.md）。
//
// 监听器 MUST 把 type 当作不透明字符串入队与转发：这些常量只用于日志、
// 测试与工具，不得用来维护"支持的任务类型白名单"拒收新类型。
const (
	TaskSleep         = "0x001"
	TaskSetSleep      = "0x002"
	TaskCommand       = "0xA1"
	TaskProcessList   = "0xA2"
	TaskProcessClone  = "0xA3"
	TaskDirList       = "0xA4"
	TaskFileUpload    = "0xA5"
	TaskFileDownload  = "0xA6"
	TaskFileDelete    = "0xA7"
	TaskPluginLoad    = "0xA8"
	TaskCompress      = "0xA9"
	TaskProcessKill   = "0xAA"
	TaskRename        = "0xB0"
	TaskMkdir         = "0xB1"
	TaskExec          = "0xB2"
	TaskTerminal      = "0xB3"
	TaskProcessInject = "0xB4"
	TaskPortForward   = "0xB5"
)

// pluginLoadCredentialPattern 约束 0xA8 第 2 段：文件节点铸造的 32 位十六进制凭据。
var pluginLoadCredentialPattern = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)

// PluginLoadTask 是 0xA8 插件加载任务的内容视图（五段）。
//
// # 重要：不要用它改写转发内容
//
// 监听器在 SendCommand 的转发路径上 MUST 把 content 当作不透明字节串原样
// 入队与送达（spec/listener-plugin-loading.md §3）。本类型以及 Parse/Content
// 只服务于测试、诊断、master 侧工具与日志脱敏，MUST NOT 被用来"解析后重新
// 拼接"再转发——那会改变参数段里的分隔符、编码与空值，破坏 master 与后门
// 之间的契约。
type PluginLoadTask struct {
	// FileWorkerAddr 是文件节点数据面地址（host:port）。
	FileWorkerAddr string
	// Credential 是文件节点铸造的 32 位十六进制一次性拉取凭据。
	Credential string
	// FileType 是插件类型（bof / elf / 其它既有类型）。
	FileType string
	// Executor 是 BOF 入口符号，或非 BOF 插件的执行方式（sh/bash/空）。
	Executor string
	// Param 是参数段；BOF 时为 base64(bof_pack 字节)，非 BOF 时为原始参数串。
	// 允许为空，允许包含 '|'。
	Param string
}

// ParsePluginLoadTask 解析 0xA8 的五段内容。
//
// 只按前四个 '|' 切分，第 5 段保留剩余全部内容（允许包含 '|'）。它不做
// 业务校验；需要校验请再调用 ValidatePluginLoadTask。
//
// 再次强调：监听器转发路径 MUST NOT 调用本函数。
func ParsePluginLoadTask(content string) (PluginLoadTask, error) {
	parts := strings.SplitN(content, "|", 5)
	if len(parts) != 5 {
		return PluginLoadTask{}, fmt.Errorf("0xA8 内容必须是五段（地址|凭据|文件类型|执行方式|参数），实际 %d 段", len(parts))
	}
	return PluginLoadTask{
		FileWorkerAddr: parts[0],
		Credential:     parts[1],
		FileType:       parts[2],
		Executor:       parts[3],
		Param:          parts[4],
	}, nil
}

// Content 按五段格式序列化任务内容。
//
// 仅用于测试、诊断与工具。监听器转发 MUST 原样使用收到的 content，
// MUST NOT 调用本方法重新生成。
func (t PluginLoadTask) Content() string {
	return strings.Join([]string{
		t.FileWorkerAddr,
		t.Credential,
		t.FileType,
		t.Executor,
		t.Param,
	}, "|")
}

// ValidatePluginLoadTask 校验 0xA8 五段内容的形状。
//
// 约束：
//   - 地址非空；
//   - 凭据为 32 位十六进制；
//   - 文件类型非空；
//   - BOF 的执行方式（入口符号）非空；
//   - 参数可空，且允许包含 '|'。
//
// 它只校验"能不能被后门解析"，不校验凭据是否有效、插件是否存在——那些是
// 文件节点与 master 的职责，监听器不应越界。
func ValidatePluginLoadTask(t PluginLoadTask) error {
	if strings.TrimSpace(t.FileWorkerAddr) == "" {
		return fmt.Errorf("0xA8 第 1 段（文件节点地址）为空")
	}
	if !pluginLoadCredentialPattern.MatchString(t.Credential) {
		return fmt.Errorf("0xA8 第 2 段（凭据）必须是 32 位十六进制")
	}
	if strings.TrimSpace(t.FileType) == "" {
		return fmt.Errorf("0xA8 第 3 段（文件类型）为空")
	}
	if strings.EqualFold(strings.TrimSpace(t.FileType), "bof") && strings.TrimSpace(t.Executor) == "" {
		return fmt.Errorf("0xA8 的 BOF 任务第 4 段（入口符号）不能为空")
	}
	return nil
}

// IsPluginLoadTask 判断任务类型是否为 0xA8（大小写不敏感，容忍 "0xa8"）。
func IsPluginLoadTask(taskType string) bool {
	return strings.EqualFold(strings.TrimSpace(taskType), TaskPluginLoad)
}
