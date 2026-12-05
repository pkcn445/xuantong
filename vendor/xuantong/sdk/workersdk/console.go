package workersdk

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// 节点控制台的护栏常量。
//
// 这些上限守护的是进程间通道（gRPC 默认收包 4MiB）与调用方语义
// （master 的 deadline 到期会被记为节点故障）：命令短、输出有界、
// 执行限时，任何一条命令都不能把节点或调用方拖垮。
const (
	// ConsoleMaxCommandBytes 是单条命令的字节上限（操作员输入的整行原文）。
	ConsoleMaxCommandBytes = 4096

	// ConsoleMaxOutputBytes 是命令输出的截断上限（64KiB，远低于 gRPC 收包上限）。
	ConsoleMaxOutputBytes = 64 << 10

	// ConsoleMaxExecTime 是单命令执行的绝对上限。
	//
	// 必须小于 master 侧对 ConsoleExec 的调用超时（缺省 30 秒）：
	// 执行器以「节点侧先超时、业务失败回报」为目标，绝不让调用方
	// deadline 到期——DeadlineExceeded 会被 master 的 isNodeFault
	// 判为节点故障写台账离线原因。
	ConsoleMaxExecTime = 25 * time.Second

	// ConsoleExecMargin 是给调用方剩余 deadline 预留的安全余量。
	ConsoleExecMargin = 1 * time.Second

	// ConsoleReservedName 是 SDK 固定保留的命令名，注册与之冲突即启动失败。
	ConsoleReservedName = "help"

	// consoleMaxSummaryRunes 约束摘要长度（help 列表的可读性）。
	consoleMaxSummaryRunes = 120
)

// ConsoleCommand 是节点控制台的一条自定义命令，由监听器节点实现者注册。
//
// Run 的并发安全由实现者负责（与 Service 其它方法同等待遇——执行器允许
// 多条命令并发）；执行时长受执行器统一限时，超时拿不到返回值。
type ConsoleCommand struct {
	// Name 是命令名：小写字母数字与连字符/下划线，1-32 字符，
	// 且不得为保留名 help。
	Name string

	// Summary 是一行摘要（help 列表展示），非空、不超过 120 个 rune。
	Summary string

	// Usage 是用法行（help <命令名> 展示）；空则回退为命令名本身。
	Usage string

	// Run 执行命令并返回全文输出。args 是解析后的参数（引号已剥除）；
	// 返回 error 时以业务失败回报（ok=false + error 文本）。
	Run func(ctx context.Context, args []string) (string, error)
}

// ConsoleRegistry 是不可变的命令注册表：NewConsoleRegistry 校验后只读，
// 并发安全。
type ConsoleRegistry struct {
	commands []ConsoleCommand // 名称字典序
}

// NewConsoleRegistry 校验并构建注册表。
//
// 任一命令不合法（名称形状、保留名、重名、摘要为空、Run 为 nil）都返回
// 可读错误——调用方在启动期失败，绝不带病运行。
func NewConsoleRegistry(cmds ...ConsoleCommand) (*ConsoleRegistry, error) {
	seen := make(map[string]bool, len(cmds))
	out := make([]ConsoleCommand, 0, len(cmds))
	for i, cmd := range cmds {
		if !consoleNameValid(cmd.Name) {
			return nil, fmt.Errorf("控制台命令 #%d 名称 %q 不合法：须为 1-32 位小写字母数字、连字符或下划线，且不得为保留名 %s", i+1, cmd.Name, ConsoleReservedName)
		}
		if cmd.Name == ConsoleReservedName {
			return nil, fmt.Errorf("控制台命令名 %q 是 SDK 保留命令，不得注册", ConsoleReservedName)
		}
		if seen[cmd.Name] {
			return nil, fmt.Errorf("控制台命令 %q 重复注册", cmd.Name)
		}
		if strings.TrimSpace(cmd.Summary) == "" {
			return nil, fmt.Errorf("控制台命令 %q 的摘要不能为空", cmd.Name)
		}
		if utf8.RuneCountInString(cmd.Summary) > consoleMaxSummaryRunes {
			return nil, fmt.Errorf("控制台命令 %q 的摘要超过 %d 字", cmd.Name, consoleMaxSummaryRunes)
		}
		if cmd.Run == nil {
			return nil, fmt.Errorf("控制台命令 %q 的执行函数不能为空", cmd.Name)
		}
		seen[cmd.Name] = true
		out = append(out, cmd)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return &ConsoleRegistry{commands: out}, nil
}

// consoleNameValid 校验命令名形状（保留名一并挡掉，调用方报更可读的错误）。
func consoleNameValid(name string) bool {
	if name == ConsoleReservedName || len(name) < 1 || len(name) > 32 {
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

// Lookup 按名查找命令。
func (r *ConsoleRegistry) Lookup(name string) (ConsoleCommand, bool) {
	if r == nil {
		return ConsoleCommand{}, false
	}
	for _, cmd := range r.commands {
		if cmd.Name == name {
			return cmd, true
		}
	}
	return ConsoleCommand{}, false
}

// Commands 返回全部命令（名称字典序，help 渲染用）。返回内部切片的副本，
// 调用方修改不影响注册表。
func (r *ConsoleRegistry) Commands() []ConsoleCommand {
	if r == nil {
		return nil
	}
	out := make([]ConsoleCommand, len(r.commands))
	copy(out, r.commands)
	return out
}

// ConsoleExecResult 是一次控制台执行的业务结果，对应 ConsoleExecRsp 三字段。
type ConsoleExecResult struct {
	OK      bool
	Message string
	Output  string
}

// ConsoleExecutor 执行一行控制台命令：解析、help、分发、超时、panic
// 恢复与输出截断。经 NewConsoleRegistry + NewConsoleExecutor 构造后并发安全。
type ConsoleExecutor struct {
	reg  *ConsoleRegistry
	logf func(format string, args ...any)
}

// NewConsoleExecutor 构造执行器。logf 可为 nil（不记节点侧日志）；非 nil 时
// 每次执行前回调一次，参数是「操作员 + 命令行」——绝不含输出正文（输出由
// 实现者命令决定，无法保证不含敏感材料）。
func NewConsoleExecutor(reg *ConsoleRegistry, logf func(format string, args ...any)) *ConsoleExecutor {
	return &ConsoleExecutor{reg: reg, logf: logf}
}

// Exec 执行一行命令：永远返回业务结果，绝不返回 gRPC 错误、绝不 panic 外泄。
//
// operator 仅用于节点侧日志归属，不参与鉴权（进程间准入由 gRPC 单令牌把守）。
func (e *ConsoleExecutor) Exec(ctx context.Context, line, operator string) ConsoleExecResult {
	line = strings.TrimSpace(line)
	if line == "" {
		return ConsoleExecResult{Message: "空命令"}
	}
	if len(line) > ConsoleMaxCommandBytes {
		return ConsoleExecResult{Message: fmt.Sprintf("命令过长：%d 字节（上限 %d）", len(line), ConsoleMaxCommandBytes)}
	}

	fields, err := ParseCommandLine(line)
	if err != nil {
		return ConsoleExecResult{Message: err.Error()}
	}
	if len(fields) == 0 {
		return ConsoleExecResult{Message: "空命令"}
	}

	if e.logf != nil {
		e.logf("console exec operator=%s command=%s", operator, line)
	}

	name, args := fields[0], fields[1:]

	// help 是 SDK 固定保留命令：纯本地渲染，不占执行预算——
	// 调用方超时配得很短（如 3 秒）时 help 仍可用。
	if name == ConsoleReservedName {
		out, helpErr := e.renderHelp(args)
		if helpErr != "" {
			return ConsoleExecResult{Message: helpErr}
		}
		return ConsoleExecResult{OK: true, Output: out}
	}

	cmd, ok := e.reg.Lookup(name)
	if !ok {
		return ConsoleExecResult{Message: fmt.Sprintf("未知命令：%s（输入 help 查看全部命令）", name)}
	}

	budget := consoleBudget(ctx)
	if budget <= 0 {
		return ConsoleExecResult{Message: "命令执行超时（调用方剩余时间不足）"}
	}
	execCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	type runResult struct {
		output string
		err    error
	}
	done := make(chan runResult, 1)
	go func() {
		// 单命令崩溃只回执失败，不得带走节点进程（taskguard 同理念）。
		defer func() {
			if p := recover(); p != nil {
				done <- runResult{err: fmt.Errorf("命令 panic: %v", p)}
			}
		}()
		out, runErr := cmd.Run(execCtx, args)
		done <- runResult{output: out, err: runErr}
	}()

	select {
	case res := <-done:
		if res.err != nil {
			return ConsoleExecResult{Message: res.err.Error()}
		}
		return ConsoleExecResult{OK: true, Output: consoleTruncate(res.output)}
	case <-execCtx.Done():
		// 超时分支不读结果变量（避免数据竞争）；泄漏的 goroutine 随
		// execCtx 取消自行退出。
		return ConsoleExecResult{Message: "命令执行超时"}
	}
}

// consoleBudget 计算单命令执行预算：调用方剩余时间减安全余量，
// 与绝对上限取较小值。
func consoleBudget(ctx context.Context) time.Duration {
	budget := ConsoleMaxExecTime
	if deadline, ok := ctx.Deadline(); ok {
		remaining := time.Until(deadline) - ConsoleExecMargin
		if remaining < budget {
			budget = remaining
		}
	}
	return budget
}

// consoleTruncate 把输出截断到上限并加尾标。
func consoleTruncate(out string) string {
	if len(out) <= ConsoleMaxOutputBytes {
		return out
	}
	return out[:ConsoleMaxOutputBytes] + "\n…（输出超长，已截断）"
}

// renderHelp 渲染 help 输出。args 为空列出全部命令；单个参数显示该命令
// 用法；多个参数返回用法错误（错误消息非空表示失败）。
func (e *ConsoleExecutor) renderHelp(args []string) (string, string) {
	cmds := e.reg.Commands()
	if len(args) == 0 {
		var b strings.Builder
		fmt.Fprintf(&b, "可用命令（%d 条，help <命令名> 查看单条用法）：\n", len(cmds)+1)
		width := consoleNameWidth(append(commandNames(cmds), ConsoleReservedName))
		fmt.Fprintf(&b, "  %-*s  %s\n", width, ConsoleReservedName, "显示命令列表或单条命令用法")
		for _, cmd := range cmds {
			fmt.Fprintf(&b, "  %-*s  %s\n", width, cmd.Name, cmd.Summary)
		}
		return b.String(), ""
	}
	if len(args) > 1 {
		return "", "用法：help [命令名]"
	}
	if args[0] == ConsoleReservedName {
		return "help — 显示命令列表或单条命令用法\n用法：help [命令名]", ""
	}
	cmd, ok := e.reg.Lookup(args[0])
	if !ok {
		return "", fmt.Sprintf("未知命令：%s", args[0])
	}
	usage := cmd.Usage
	if usage == "" {
		usage = cmd.Name
	}
	return fmt.Sprintf("%s — %s\n用法：%s", cmd.Name, cmd.Summary, usage), ""
}

func commandNames(cmds []ConsoleCommand) []string {
	out := make([]string, len(cmds))
	for i, cmd := range cmds {
		out[i] = cmd.Name
	}
	return out
}

// consoleNameWidth 计算名称列宽度：最长名 + 2（至少 12），纯 ASCII 空格对齐
// （等宽字体下稳定）。
func consoleNameWidth(names []string) int {
	width := 12
	for _, n := range names {
		if len(n) > width {
			width = len(n)
		}
	}
	return width + 2
}

// ParseCommandLine 做引号感知的行拆分：按空白分词，单/双引号包裹含空格参数，
// 双引号内支持 \" 与 \\ 转义（其余反斜杠原样保留）；引号未闭合返回可读错误。
//
// 按字节遍历是安全的：多字节 UTF-8 字符的续字节不会与 ASCII 引号、反斜杠
// 或空白混淆，原样通过。控制台与主机后门指令共用这一份解析规则。
func ParseCommandLine(line string) ([]string, error) {
	var fields []string
	var cur strings.Builder
	inWord := false
	var quote byte
	flush := func() {
		if inWord {
			fields = append(fields, cur.String())
			cur.Reset()
			inWord = false
		}
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote != 0 {
			if quote == '"' && c == '\\' && i+1 < len(line) && (line[i+1] == '"' || line[i+1] == '\\') {
				cur.WriteByte(line[i+1])
				i++
				continue
			}
			if c == quote {
				quote = 0
				continue
			}
			cur.WriteByte(c)
			continue
		}
		switch {
		case c == '\'' || c == '"':
			quote = c
			inWord = true
		case c == ' ' || c == '\t':
			flush()
		default:
			cur.WriteByte(c)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("引号未闭合：%c", quote)
	}
	flush()
	return fields, nil
}
