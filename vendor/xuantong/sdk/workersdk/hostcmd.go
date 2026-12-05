package workersdk

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// 主机后门指令的固定名与护栏常量。
//
// 指令行走 master→监听器节点的 gRPC 通道（默认收包 4 MiB），但一张指令表
// 只需要很小的输入；输出则直接回到 master 的 HTTP 响应与前端，必须有界。
const (
	// HostCmdShell 是在目标系统 shell 中执行命令的固定指令名。
	HostCmdShell = "shell"
	// HostCmdExecute 是直接执行程序（不经 shell）的固定指令名。
	HostCmdExecute = "execute"
	// HostCmdHelp 是 SDK 固定保留的帮助指令名，实现者不得注册。
	HostCmdHelp = "help"

	// HostCommandMaxBytes 是单条指令行的字节上限。
	HostCommandMaxBytes = 64 << 10

	// HostCommandMaxOutputBytes 是即时本地输出（如 help）的截断上限。
	HostCommandMaxOutputBytes = 64 << 10

	// HostCommandMaxExecTime 是单条指令执行的绝对上限。
	//
	// 必须小于 master 侧对 HostExec 的调用超时（缺省 30 秒）：执行器以
	// 「节点侧先超时、业务失败回报」为目标，绝不让调用方 deadline 到期——
	// DeadlineExceeded 会被 master 记为节点故障。
	HostCommandMaxExecTime = 10 * time.Second

	// HostCommandMargin 是给调用方剩余 deadline 预留的安全余量。
	HostCommandMargin = 1 * time.Second

	// hostCommandMaxSummaryRunes 约束摘要长度（help 列表的可读性）。
	hostCommandMaxSummaryRunes = 120
)

// HostView 是主机指令解析、可用性判断与 help 渲染所需的主机视图。
//
// 它只是执行器需要的只读快照；节点实现者从自己的主机台账构造，不需要把
// 任何密钥材料放进来。
type HostView struct {
	ID       string
	Hostname string
	OS       string   // windows / linux
	Arch     string   // amd64 / arm64 / ...
	Caps     []string // 后门能力（如 proc_inject_v1）
	Online   bool
}

// HasCap 判断后门能力列表是否含指定项。
func (h HostView) HasCap(capability string) bool {
	for _, item := range h.Caps {
		if item == capability {
			return true
		}
	}
	return false
}

// HostCommand 是一条主机后门指令，由监听器节点实现者注册。
//
// Run 与 Available 的并发安全由实现者负责（执行器允许多条指令并发执行）。
type HostCommand struct {
	// Name 是指令名：小写字母数字与连字符/下划线，1-32 字符；不得为 help。
	// 固定指令 shell / execute 必须注册，且 RawArgs 分别为 true / false。
	Name string

	// Summary 是一行摘要（help 列表展示），非空、单行、不超过 120 个 rune。
	Summary string

	// Usage 是用法行（help <指令名> 展示）；空则回退为指令名本身。
	Usage string

	// RawArgs 为 true 时，指令名之后的余下原文放在 Request.Raw（不剥引号、
	// 不分词），Args 为空；为 false 时按引号感知规则解析到 Args。
	RawArgs bool

	// Available 返回该指令在当前主机是否可用；nil 表示所有主机可用。
	// 可用性只影响 help 标注与分发，不改变指令注册本身。
	Available func(HostView) bool

	// Run 执行指令并返回即时输出或至多一条任务。
	Run func(ctx context.Context, req HostCommandRequest) (HostCommandResult, error)
}

// HostCommandRequest 是一次主机指令的执行入参。
type HostCommandRequest struct {
	Host     HostView
	Args     []string // RawArgs=false 时的引号感知分词结果（含指令名之后的参数）
	Raw      string   // RawArgs=true 时指令名之后的余下原文
	Operator string   // 发起操作员（仅用于实现者日志/审计，不参与鉴权）
}

// HostCommandResult 是一次主机指令的执行结果。
//
// Output 与 Task MUST 至多一个非空：Output 用于 help 等即时本地输出，
// Task 用于翻译成一条后门任务。
type HostCommandResult struct {
	Output string
	Task   *HostTask
}

// HostTask 是指令翻译出的后门任务（类型 + 内容）。
type HostTask struct {
	Type    string
	Content string
}

// HostExecRequest 是主机指令执行器的一次调用。
type HostExecRequest struct {
	Host     HostView
	Line     string
	Operator string
}

// HostExecResult 是一次主机指令执行的业务结果，对应 HostExecRsp 六字段。
type HostExecResult struct {
	OK       bool
	Message  string
	Output   string
	TaskID   string
	Queued   bool
	TaskType string
}

// TaskQueuer 是指令执行器把任务交给节点既有入队路径的回调。
//
// 内置监听器把它接到 SendCommand；执行器不自行维护队列，任务日志、队列
// 上限与结果匹配因此与其它任务完全一致。
type TaskQueuer func(ctx context.Context, taskType, content string) (taskID string, err error)

// HostCommandRegistry 是不可变的指令注册表：NewHostCommandRegistry 校验后只读，
// 并发安全。
type HostCommandRegistry struct {
	commands []HostCommand // 名称字典序
}

// NewHostCommandRegistry 校验并构建注册表。
//
// 任一指令不合法（名称形状、保留名、重名、摘要为空/含换行/超长、Run 为 nil）
// 或缺少固定指令 shell / execute、固定指令的 RawArgs 不符合语义时返回可读
// 错误——调用方在启动期失败，绝不带病运行。
func NewHostCommandRegistry(cmds ...HostCommand) (*HostCommandRegistry, error) {
	seen := make(map[string]bool, len(cmds))
	out := make([]HostCommand, 0, len(cmds))
	for i, cmd := range cmds {
		if !hostCommandNameValid(cmd.Name) {
			return nil, fmt.Errorf("主机指令 #%d 名称 %q 不合法：须为 1-32 位小写字母数字、连字符或下划线，且不得为保留名 %s", i+1, cmd.Name, HostCmdHelp)
		}
		if cmd.Name == HostCmdHelp {
			return nil, fmt.Errorf("主机指令名 %q 是 SDK 保留指令，不得注册", HostCmdHelp)
		}
		if seen[cmd.Name] {
			return nil, fmt.Errorf("主机指令 %q 重复注册", cmd.Name)
		}
		summary := strings.TrimSpace(cmd.Summary)
		if summary == "" {
			return nil, fmt.Errorf("主机指令 %q 的摘要不能为空", cmd.Name)
		}
		if strings.ContainsAny(summary, "\r\n") {
			return nil, fmt.Errorf("主机指令 %q 的摘要必须是单行", cmd.Name)
		}
		if utf8.RuneCountInString(summary) > hostCommandMaxSummaryRunes {
			return nil, fmt.Errorf("主机指令 %q 的摘要超过 %d 字", cmd.Name, hostCommandMaxSummaryRunes)
		}
		if cmd.Run == nil {
			return nil, fmt.Errorf("主机指令 %q 的执行函数不能为空", cmd.Name)
		}
		seen[cmd.Name] = true
		out = append(out, cmd)
	}
	if !seen[HostCmdShell] {
		return nil, fmt.Errorf("主机指令集缺少固定指令 %q", HostCmdShell)
	}
	if !seen[HostCmdExecute] {
		return nil, fmt.Errorf("主机指令集缺少固定指令 %q", HostCmdExecute)
	}
	for _, cmd := range out {
		switch cmd.Name {
		case HostCmdShell:
			if !cmd.RawArgs {
				return nil, fmt.Errorf("固定指令 %q 必须以 RawArgs=true 注册（余下原文透传）", HostCmdShell)
			}
		case HostCmdExecute:
			if cmd.RawArgs {
				return nil, fmt.Errorf("固定指令 %q 必须以 RawArgs=false 注册（引号感知分词）", HostCmdExecute)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return &HostCommandRegistry{commands: out}, nil
}

// hostCommandNameValid 校验指令名形状（保留名一并挡掉，调用方报更可读的错误）。
func hostCommandNameValid(name string) bool {
	if name == HostCmdHelp || len(name) < 1 || len(name) > 32 {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9':
		case r == '_' || r == '-':
		default:
			return false
		}
	}
	return true
}

// Lookup 按名查找指令（名称区分大小写；执行器在查找前统一转小写）。
func (r *HostCommandRegistry) Lookup(name string) (HostCommand, bool) {
	if r == nil {
		return HostCommand{}, false
	}
	for _, cmd := range r.commands {
		if cmd.Name == name {
			return cmd, true
		}
	}
	return HostCommand{}, false
}

// Commands 返回全部已注册指令（名称字典序，help 渲染用）。返回内部切片的
// 副本，调用方修改不影响注册表。
func (r *HostCommandRegistry) Commands() []HostCommand {
	if r == nil {
		return nil
	}
	out := make([]HostCommand, len(r.commands))
	copy(out, r.commands)
	return out
}

// HostCommandExecutor 执行一行主机指令：解析、help、分发、超时、panic
// 恢复与输出截断。经 NewHostCommandRegistry + NewHostCommandExecutor 构造后
// 并发安全。
type HostCommandExecutor struct {
	reg  *HostCommandRegistry
	logf func(format string, args ...any)
}

// NewHostCommandExecutor 构造执行器。logf 可为 nil（不记节点侧日志）；非 nil
// 时每次执行前回调一次，参数是「操作员 + 命令行」——绝不含输出正文。
func NewHostCommandExecutor(reg *HostCommandRegistry, logf func(format string, args ...any)) *HostCommandExecutor {
	return &HostCommandExecutor{reg: reg, logf: logf}
}

// Exec 执行一行主机指令：永远返回业务结果，绝不返回 gRPC 错误、绝不 panic 外泄。
//
// operator 仅用于节点侧日志归属，不参与鉴权（进程间准入由 gRPC 单令牌把守）。
func (e *HostCommandExecutor) Exec(ctx context.Context, req HostExecRequest, queue TaskQueuer) (result HostExecResult) {
	defer func() {
		if p := recover(); p != nil {
			result = HostExecResult{Message: fmt.Sprintf("主机指令执行失败（panic）：%v", p)}
		}
	}()

	line := strings.TrimSpace(req.Line)
	if line == "" {
		return HostExecResult{Message: "空指令"}
	}
	if len(line) > HostCommandMaxBytes {
		return HostExecResult{Message: fmt.Sprintf("指令过长：%d 字节（上限 %d）", len(line), HostCommandMaxBytes)}
	}

	name, rest := splitHostCommand(line)
	if name == "" {
		return HostExecResult{Message: "空指令"}
	}
	name = strings.ToLower(name)

	if e.logf != nil {
		e.logf("host command operator=%s command=%s", req.Operator, line)
	}

	// help 是 SDK 固定保留指令：纯本地渲染，不占执行预算——
	// 调用方超时配得很短时 help 仍可用。
	if name == HostCmdHelp {
		args, err := hostHelpArgs(rest)
		if err != "" {
			return HostExecResult{Message: err}
		}
		out, helpErr := e.renderHelp(args, req.Host)
		if helpErr != "" {
			return HostExecResult{Message: helpErr}
		}
		return HostExecResult{OK: true, Output: hostCommandTruncate(out)}
	}

	cmd, ok := e.reg.Lookup(name)
	if !ok {
		return HostExecResult{Message: fmt.Sprintf("未知指令：%s（输入 help 查看当前监听器支持的后门指令）", name)}
	}
	if !hostCommandAvailable(cmd, req.Host) {
		return HostExecResult{Message: fmt.Sprintf("指令 %s 在当前主机不可用", cmd.Name)}
	}

	var args []string
	var raw string
	if cmd.RawArgs {
		raw = rest
	} else {
		parsed, err := ParseCommandLine(rest)
		if err != nil {
			return HostExecResult{Message: err.Error()}
		}
		args = parsed
	}

	// 固定指令的必填参数在 SDK 层兜底，避免实现者的 Run 漏判。
	switch cmd.Name {
	case HostCmdShell:
		if strings.TrimSpace(raw) == "" {
			return HostExecResult{Message: "用法：shell <命令>"}
		}
	case HostCmdExecute:
		if len(args) == 0 || strings.TrimSpace(args[0]) == "" {
			return HostExecResult{Message: "用法：execute <路径> [参数...]"}
		}
	}

	budget := hostCommandBudget(ctx)
	if budget <= 0 {
		return HostExecResult{Message: "指令执行超时（调用方剩余时间不足）"}
	}
	execCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	type runResult struct {
		res HostCommandResult
		err error
	}
	done := make(chan runResult, 1)
	go func() {
		// 单条指令崩溃只回执失败，不得带走节点进程。
		defer func() {
			if p := recover(); p != nil {
				done <- runResult{err: fmt.Errorf("指令 panic: %v", p)}
			}
		}()
		res, runErr := cmd.Run(execCtx, HostCommandRequest{
			Host: req.Host, Args: args, Raw: raw, Operator: req.Operator,
		})
		done <- runResult{res: res, err: runErr}
	}()

	var res HostCommandResult
	select {
	case r := <-done:
		if r.err != nil {
			if execCtx.Err() == context.DeadlineExceeded {
				return HostExecResult{Message: "指令执行超时"}
			}
			return HostExecResult{Message: r.err.Error()}
		}
		res = r.res
	case <-execCtx.Done():
		// 超时分支不读结果变量（避免数据竞争）；泄漏的 goroutine 随
		// execCtx 取消自行退出。
		return HostExecResult{Message: "指令执行超时"}
	}

	if res.Task != nil && res.Output != "" {
		return HostExecResult{Message: "指令实现错误：不能同时返回本地输出与任务"}
	}
	if res.Task != nil {
		if strings.TrimSpace(res.Task.Type) == "" {
			return HostExecResult{Message: "指令实现错误：任务类型为空"}
		}
		if queue == nil {
			return HostExecResult{Message: "入队通道不可用"}
		}
		taskID, err := queue(execCtx, res.Task.Type, res.Task.Content)
		if err != nil {
			return HostExecResult{Message: err.Error()}
		}
		return HostExecResult{
			OK: true, Queued: true, TaskID: taskID, TaskType: res.Task.Type,
			Message: "任务已下发",
		}
	}
	return HostExecResult{OK: true, Output: hostCommandTruncate(res.Output)}
}

// splitHostCommand 把整行拆成「指令名 + 余下原文」。
//
// 只按第一个空白切分；余下原文不做任何引号处理（shell 需要原样透传）。
// 指令名部分若含空白以外的字符，原样返回，由注册表判定是否认识。
func splitHostCommand(line string) (string, string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return "", ""
	}
	idx := strings.IndexFunc(line, unicode.IsSpace)
	if idx < 0 {
		return line, ""
	}
	name := line[:idx]
	rest := strings.TrimLeftFunc(line[idx:], unicode.IsSpace)
	return name, rest
}

// hostHelpArgs 把 help 之后的参数拆开；只接受 0 或 1 个参数。
func hostHelpArgs(rest string) ([]string, string) {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return nil, ""
	}
	args, err := ParseCommandLine(rest)
	if err != nil {
		return nil, err.Error()
	}
	if len(args) > 1 {
		return nil, "用法：help [指令名]"
	}
	return args, ""
}

// hostCommandAvailable 判断指令对当前主机是否可用（nil Available = 可用）。
func hostCommandAvailable(cmd HostCommand, host HostView) bool {
	if cmd.Available == nil {
		return true
	}
	return cmd.Available(host)
}

// hostCommandBudget 计算单条指令执行预算：调用方剩余时间减安全余量，
// 与绝对上限取较小值。
func hostCommandBudget(ctx context.Context) time.Duration {
	budget := HostCommandMaxExecTime
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline) - HostCommandMargin
		if remaining < budget {
			budget = remaining
		}
	}
	return budget
}

// hostCommandTruncate 把即时输出截断到上限并加尾标。
func hostCommandTruncate(out string) string {
	if len(out) <= HostCommandMaxOutputBytes {
		return out
	}
	return out[:HostCommandMaxOutputBytes] + "\n…（输出超长，已截断）"
}

// renderHelp 渲染 help 输出：零参数列出全部指令并标注当前主机不可用；
// 单参数显示该指令的摘要与用法。返回的错误消息非空表示失败。
func (e *HostCommandExecutor) renderHelp(args []string, host HostView) (string, string) {
	cmds := e.reg.Commands()
	if len(args) == 0 {
		var b strings.Builder
		fmt.Fprintf(&b, "可用后门指令（%d 条，help <指令名> 查看单条用法）：\n", len(cmds)+1)
		names := make([]string, 0, len(cmds)+1)
		names = append(names, HostCmdHelp)
		for _, cmd := range cmds {
			names = append(names, cmd.Name)
		}
		width := hostCommandNameWidth(names)
		fmt.Fprintf(&b, "  %-*s  %s\n", width, HostCmdHelp, "显示指令列表或单条指令用法")
		for _, cmd := range cmds {
			line := fmt.Sprintf("  %-*s  %s", width, cmd.Name, cmd.Summary)
			if !hostCommandAvailable(cmd, host) {
				line += "（当前主机不可用）"
			}
			b.WriteString(line)
			b.WriteByte('\n')
		}
		return b.String(), ""
	}
	if len(args) > 1 {
		return "", "用法：help [指令名]"
	}
	if args[0] == HostCmdHelp {
		return "help — 显示指令列表或单条指令用法\n用法：help [指令名]", ""
	}
	cmd, ok := e.reg.Lookup(strings.ToLower(args[0]))
	if !ok {
		return "", fmt.Sprintf("未知指令：%s", args[0])
	}
	usage := cmd.Usage
	if usage == "" {
		usage = cmd.Name
	}
	out := fmt.Sprintf("%s — %s\n用法：%s", cmd.Name, cmd.Summary, usage)
	if !hostCommandAvailable(cmd, host) {
		out += "\n当前主机不可用"
	}
	return out, ""
}

// hostCommandNameWidth 计算名称列宽度：最长名 + 2（至少 12）。
func hostCommandNameWidth(names []string) int {
	width := 12
	for _, n := range names {
		if len(n) > width {
			width = len(n)
		}
	}
	return width + 2
}
