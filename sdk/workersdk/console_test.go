package workersdk

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func echoCmd(name, summary string) ConsoleCommand {
	return ConsoleCommand{
		Name:    name,
		Summary: summary,
		Run: func(_ context.Context, args []string) (string, error) {
			return strings.Join(args, " "), nil
		},
	}
}

func TestConsoleRegistryRejectsBadCommands(t *testing.T) {
	cases := []struct {
		name string
		cmd  ConsoleCommand
		want string
	}{
		{"保留名", echoCmd("help", "占用保留名"), "保留"},
		{"大写", echoCmd("BadName", "大写名"), "不合法"},
		{"非法字符", echoCmd("rm -rf", "含空格"), "不合法"},
		{"超长名", echoCmd(strings.Repeat("a", 33), "超长名"), "不合法"},
		{"空摘要", ConsoleCommand{Name: "x", Run: func(_ context.Context, _ []string) (string, error) { return "", nil }}, "摘要"},
		{"空函数", ConsoleCommand{Name: "x", Summary: "s"}, "执行函数"},
	}
	for _, tc := range cases {
		_, err := NewConsoleRegistry(tc.cmd)
		if err == nil {
			t.Fatalf("%s：应被拒绝，实际通过", tc.name)
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s：错误信息 %q 不含 %q", tc.name, err.Error(), tc.want)
		}
	}

	// 重名注册。
	_, err := NewConsoleRegistry(echoCmd("dup", "a"), echoCmd("dup", "b"))
	if err == nil || !strings.Contains(err.Error(), "重复") {
		t.Fatalf("重名应被拒绝，实际 err=%v", err)
	}

	// 合法注册应通过且字典序。
	reg, err := NewConsoleRegistry(echoCmd("zeta", "z"), echoCmd("alpha", "a"))
	if err != nil {
		t.Fatalf("合法注册失败：%v", err)
	}
	if got := reg.Commands(); len(got) != 2 || got[0].Name != "alpha" || got[1].Name != "zeta" {
		t.Fatalf("命令未按字典序：%v", got)
	}
}

func TestConsoleExecHelpAlignment(t *testing.T) {
	reg, err := NewConsoleRegistry(
		echoCmd("hosts", "主机台账计数"),
		echoCmd("sessions", "会话摘要"),
		echoCmd("status", "节点运行状态摘要"),
	)
	if err != nil {
		t.Fatalf("注册失败：%v", err)
	}
	ex := NewConsoleExecutor(reg, nil)

	res := ex.Exec(context.Background(), "help", "tester")
	if !res.OK {
		t.Fatalf("help 失败：%s", res.Message)
	}
	for _, want := range []string{"help", "hosts", "sessions", "status", "节点运行状态摘要"} {
		if !strings.Contains(res.Output, want) {
			t.Fatalf("help 输出缺 %q：\n%s", want, res.Output)
		}
	}
	// 名称列对齐：每行摘要起始列一致（名称不含空格，首个空格后是填充、
	// 再后是摘要）。
	lines := strings.Split(strings.TrimSpace(res.Output), "\n")
	var col int
	for i, ln := range lines {
		if i == 0 {
			continue // 标题行
		}
		if len(ln) < 2 || ln[:2] != "  " {
			t.Fatalf("第 %d 行缺少两空格缩进：%q", i+1, ln)
		}
		rest := ln[2:]
		sp := strings.IndexByte(rest, ' ')
		if sp < 0 {
			t.Fatalf("第 %d 行没有填充分隔：%q", i+1, ln)
		}
		p := sp
		for p < len(rest) && rest[p] == ' ' {
			p++
		}
		if i == 1 {
			col = 2 + p
		} else if 2+p != col {
			t.Fatalf("名称列未对齐：第 1 行 %d，第 %d 行 %d", col, i+1, 2+p)
		}
	}

	// help <name>：摘要 + 用法两行。
	res = ex.Exec(context.Background(), "help hosts", "tester")
	if !res.OK || !strings.Contains(res.Output, "主机台账计数") || !strings.Contains(res.Output, "用法：hosts") {
		t.Fatalf("help hosts 结果不符：%+v", res)
	}
	// Usage 非空时展示自定义用法。
	reg2, _ := NewConsoleRegistry(ConsoleCommand{Name: "kw", Summary: "关键字过滤", Usage: "kw <pattern>", Run: func(_ context.Context, _ []string) (string, error) { return "", nil }})
	res = NewConsoleExecutor(reg2, nil).Exec(context.Background(), "help kw", "t")
	if !res.OK || !strings.Contains(res.Output, "用法：kw <pattern>") {
		t.Fatalf("自定义用法未展示：%+v", res)
	}
	// 异常分支。
	if res := ex.Exec(context.Background(), "help a b", "t"); res.OK || res.Message != "用法：help [命令名]" {
		t.Fatalf("help 多参数应回报用法：%+v", res)
	}
	if res := ex.Exec(context.Background(), "help nosuch", "t"); res.OK || !strings.Contains(res.Message, "未知命令") {
		t.Fatalf("help 未知名应报错：%+v", res)
	}
}

func TestConsoleExecGuards(t *testing.T) {
	reg, _ := NewConsoleRegistry(echoCmd("echo", "回显参数"))
	ex := NewConsoleExecutor(reg, nil)

	if res := ex.Exec(context.Background(), "   ", "t"); res.OK || res.Message != "空命令" {
		t.Fatalf("空白命令：%+v", res)
	}
	if res := ex.Exec(context.Background(), strings.Repeat("a", ConsoleMaxCommandBytes+1), "t"); res.OK || !strings.Contains(res.Message, "命令过长") {
		t.Fatalf("超长命令：%+v", res)
	}
	if res := ex.Exec(context.Background(), "nosuchcmd x", "t"); res.OK || !strings.Contains(res.Message, "未知命令") {
		t.Fatalf("未知命令：%+v", res)
	}
	if res := ex.Exec(context.Background(), `echo "unclosed`, "t"); res.OK || !strings.Contains(res.Message, "引号未闭合") {
		t.Fatalf("引号未闭合：%+v", res)
	}
}

func TestConsoleExecParsesQuotes(t *testing.T) {
	reg, _ := NewConsoleRegistry(echoCmd("echo", "回显参数"))
	ex := NewConsoleExecutor(reg, nil)

	res := ex.Exec(context.Background(), `echo "hello world" 'a  b'`, "t")
	if !res.OK || res.Output != "hello world a  b" {
		t.Fatalf("引号参数解析不符：%+v", res)
	}
	res = ex.Exec(context.Background(), `echo "say \"hi\" ok" back\\slash`, "t")
	if !res.OK || res.Output != `say "hi" ok back\\slash` {
		t.Fatalf("转义解析不符：%+v", res)
	}
}

func TestConsoleExecPanicAndTimeout(t *testing.T) {
	reg, _ := NewConsoleRegistry(
		ConsoleCommand{Name: "boom", Summary: "panic 测试", Run: func(_ context.Context, _ []string) (string, error) {
			panic("爆炸")
		}},
		ConsoleCommand{Name: "slow", Summary: "超时测试", Run: func(ctx context.Context, _ []string) (string, error) {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(10 * time.Second):
				return "done", nil
			}
		}},
		ConsoleCommand{Name: "fail", Summary: "业务失败", Run: func(_ context.Context, _ []string) (string, error) {
			return "", errors.New("磁盘只读")
		}},
	)
	ex := NewConsoleExecutor(reg, nil)

	if res := ex.Exec(context.Background(), "boom", "t"); res.OK || !strings.Contains(res.Message, "命令 panic: 爆炸") {
		t.Fatalf("panic 未被接住：%+v", res)
	}
	if res := ex.Exec(context.Background(), "fail", "t"); res.OK || res.Message != "磁盘只读" {
		t.Fatalf("业务失败未透传：%+v", res)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	res := ex.Exec(ctx, "slow", "t")
	elapsed := time.Since(start)
	if res.OK || !strings.Contains(res.Message, "命令执行超时") {
		t.Fatalf("超时未以业务失败回报：%+v", res)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("超时路径挂起：%v", elapsed)
	}
	// 调用方剩余时间不足时应直接失败（不启动执行）。
	ctx2, cancel2 := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel2()
	time.Sleep(150 * time.Millisecond) // 让 ctx2 只剩负值
	if res := ex.Exec(ctx2, "slow", "t"); res.OK || !strings.Contains(res.Message, "超时") {
		t.Fatalf("剩余时间不足应直接失败：%+v", res)
	}
}

func TestConsoleExecTruncatesOutput(t *testing.T) {
	big := ConsoleCommand{Name: "big", Summary: "长输出", Run: func(_ context.Context, _ []string) (string, error) {
		return strings.Repeat("x", ConsoleMaxOutputBytes+100), nil
	}}
	reg, _ := NewConsoleRegistry(big)
	res := NewConsoleExecutor(reg, nil).Exec(context.Background(), "big", "t")
	if !res.OK {
		t.Fatalf("长输出命令失败：%s", res.Message)
	}
	if len(res.Output) != ConsoleMaxOutputBytes+len("\n…（输出超长，已截断）") {
		t.Fatalf("输出未按上限截断：%d", len(res.Output))
	}
	if !strings.HasSuffix(res.Output, "（输出超长，已截断）") {
		t.Fatalf("截断尾标缺失")
	}
}

func TestConsoleExecLogsCommandNotOutput(t *testing.T) {
	reg, _ := NewConsoleRegistry(ConsoleCommand{Name: "secret", Summary: "输出敏感材料", Run: func(_ context.Context, _ []string) (string, error) {
		return "ACCESS_KEY=abcdef123456", nil
	}})
	var logged []string
	ex := NewConsoleExecutor(reg, func(format string, args ...any) {
		logged = append(logged, fmt.Sprintf(format, args...))
	})
	ex.Exec(context.Background(), "secret", "alice")
	if len(logged) != 1 {
		t.Fatalf("应记一行日志，实际 %d 行", len(logged))
	}
	if !strings.Contains(logged[0], "operator=alice") || !strings.Contains(logged[0], "command=secret") {
		t.Fatalf("日志缺操作员或命令行：%q", logged[0])
	}
	if strings.Contains(logged[0], "ACCESS_KEY") {
		t.Fatalf("日志不得含输出正文：%q", logged[0])
	}
}
