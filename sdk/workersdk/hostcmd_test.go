package workersdk

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// testHost 返回一个可用于可用性判断的主机视图。
func testHost(osName string, caps ...string) HostView {
	return HostView{ID: "host-1", Hostname: "test-host", OS: osName, Arch: "amd64", Caps: caps, Online: true}
}

// hostTestCommands 返回一组合法的固定指令 + 可选扩展指令。
func hostTestCommands(extra ...HostCommand) []HostCommand {
	cmds := []HostCommand{
		{
			Name:    HostCmdShell,
			Summary: "在目标系统 shell 中执行命令",
			Usage:   "shell <命令>",
			RawArgs: true,
			Run: func(_ context.Context, req HostCommandRequest) (HostCommandResult, error) {
				return HostCommandResult{Task: &HostTask{Type: "0xA1", Content: req.Raw}}, nil
			},
		},
		{
			Name:    HostCmdExecute,
			Summary: "直接执行程序",
			Usage:   "execute <路径> [参数...]",
			Run: func(_ context.Context, req HostCommandRequest) (HostCommandResult, error) {
				content := req.Args[0] + "|" + strings.Join(req.Args[1:], " ")
				return HostCommandResult{Task: &HostTask{Type: "0xB2", Content: content}}, nil
			},
		},
	}
	return append(cmds, extra...)
}

// newTestExecutor 构建合法执行器。
func newTestExecutor(t *testing.T, extra ...HostCommand) *HostCommandExecutor {
	t.Helper()
	reg, err := NewHostCommandRegistry(hostTestCommands(extra...)...)
	if err != nil {
		t.Fatalf("构建注册表失败：%v", err)
	}
	return NewHostCommandExecutor(reg, nil)
}

func TestHostCommandRegistryRejectsInvalid(t *testing.T) {
	base := hostTestCommands()
	cases := []struct {
		name string
		cmds []HostCommand
	}{
		{name: "缺少 shell", cmds: base[1:]},
		{name: "缺少 execute", cmds: base[:1]},
		{name: "注册 help", cmds: append(append([]HostCommand{}, base...), HostCommand{Name: HostCmdHelp, Summary: "x", Run: func(context.Context, HostCommandRequest) (HostCommandResult, error) { return HostCommandResult{}, nil }})},
		{name: "大写名称", cmds: append(append([]HostCommand{}, base...), HostCommand{Name: "Shell2", Summary: "x", Run: func(context.Context, HostCommandRequest) (HostCommandResult, error) { return HostCommandResult{}, nil }})},
		{name: "重名", cmds: append(append([]HostCommand{}, base...), base[0])},
		{name: "空摘要", cmds: []HostCommand{base[0], func() HostCommand { c := base[1]; c.Summary = " "; return c }()}},
		{name: "多行摘要", cmds: []HostCommand{base[0], func() HostCommand { c := base[1]; c.Summary = "a\nb"; return c }()}},
		{name: "过长的摘要", cmds: []HostCommand{base[0], func() HostCommand { c := base[1]; c.Summary = strings.Repeat("啊", 121); return c }()}},
		{name: "空 Run", cmds: []HostCommand{base[0], func() HostCommand { c := base[1]; c.Run = nil; return c }()}},
		{name: "shell 非原文", cmds: []HostCommand{func() HostCommand { c := base[0]; c.RawArgs = false; return c }(), base[1]}},
		{name: "execute 原文", cmds: []HostCommand{base[0], func() HostCommand { c := base[1]; c.RawArgs = true; return c }()}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewHostCommandRegistry(tc.cmds...); err == nil {
				t.Fatal("期望注册失败，实际成功")
			}
		})
	}
}

func TestHostCommandRegistryValidSorted(t *testing.T) {
	reg, err := NewHostCommandRegistry(hostTestCommands(HostCommand{
		Name:    "sleep",
		Summary: "调整心跳",
		Run:     func(context.Context, HostCommandRequest) (HostCommandResult, error) { return HostCommandResult{}, nil },
	})...)
	if err != nil {
		t.Fatalf("构建注册表失败：%v", err)
	}
	cmds := reg.Commands()
	if len(cmds) != 3 {
		t.Fatalf("指令数 = %d，期望 3", len(cmds))
	}
	if cmds[0].Name != "execute" || cmds[1].Name != "shell" || cmds[2].Name != "sleep" {
		t.Fatalf("排序不符：%v", []string{cmds[0].Name, cmds[1].Name, cmds[2].Name})
	}
	if _, ok := reg.Lookup("shell"); !ok {
		t.Fatal("应能查到 shell")
	}
	if _, ok := reg.Lookup("nope"); ok {
		t.Fatal("不应查到 nope")
	}
}

func TestHostCommandShellRaw(t *testing.T) {
	ex := newTestExecutor(t)
	var gotType, gotContent string
	res := ex.Exec(context.Background(), HostExecRequest{
		Host: testHost("linux"), Line: `shell echo "a b" && whoami`, Operator: "alice",
	}, func(_ context.Context, taskType, content string) (string, error) {
		gotType, gotContent = taskType, content
		return "task-1", nil
	})
	if !res.OK || !res.Queued || res.TaskID != "task-1" || res.TaskType != "0xA1" {
		t.Fatalf("结果不符：%+v", res)
	}
	if gotType != "0xA1" || gotContent != `echo "a b" && whoami` {
		t.Fatalf("任务不符：type=%q content=%q", gotType, gotContent)
	}
}

func TestHostCommandExecuteArgs(t *testing.T) {
	ex := newTestExecutor(t)
	var gotContent string
	res := ex.Exec(context.Background(), HostExecRequest{
		Host: testHost("windows"), Line: `execute "C:\Program Files\a.exe" -x -y`,
	}, func(_ context.Context, _, content string) (string, error) {
		gotContent = content
		return "task-2", nil
	})
	if !res.OK || !res.Queued {
		t.Fatalf("结果不符：%+v", res)
	}
	if gotContent != `C:\Program Files\a.exe|-x -y` {
		t.Fatalf("execute 内容不符：%q", gotContent)
	}
}

func TestHostCommandHelp(t *testing.T) {
	ex := newTestExecutor(t, HostCommand{
		Name:      "token",
		Summary:   "令牌操作",
		Usage:     "token status",
		Available: func(h HostView) bool { return h.OS == "windows" },
		Run:       func(context.Context, HostCommandRequest) (HostCommandResult, error) { return HostCommandResult{}, nil },
	})
	res := ex.Exec(context.Background(), HostExecRequest{Host: testHost("linux"), Line: "help"}, nil)
	if !res.OK || res.Queued || !strings.Contains(res.Output, "shell") || !strings.Contains(res.Output, "execute") || !strings.Contains(res.Output, "help") {
		t.Fatalf("help 输出不符：%+v", res)
	}
	if !strings.Contains(res.Output, "token") || !strings.Contains(res.Output, "当前主机不可用") {
		t.Fatalf("不可用标注缺失：\n%s", res.Output)
	}
	res = ex.Exec(context.Background(), HostExecRequest{Host: testHost("linux"), Line: "help execute"}, nil)
	if !res.OK || !strings.Contains(res.Output, "execute") || !strings.Contains(res.Output, "用法") {
		t.Fatalf("help execute 不符：%+v", res)
	}
	res = ex.Exec(context.Background(), HostExecRequest{Host: testHost("linux"), Line: "help nosuch"}, nil)
	if res.OK || !strings.Contains(res.Message, "未知指令") {
		t.Fatalf("help 未知名应失败：%+v", res)
	}
	res = ex.Exec(context.Background(), HostExecRequest{Host: testHost("linux"), Line: "help a b"}, nil)
	if res.OK || !strings.Contains(res.Message, "用法") {
		t.Fatalf("help 多参应失败：%+v", res)
	}
}

func TestHostCommandUnknownAndUnavailable(t *testing.T) {
	ex := newTestExecutor(t, HostCommand{
		Name:      "winonly",
		Summary:   "仅 Windows",
		Available: func(h HostView) bool { return h.OS == "windows" },
		Run: func(context.Context, HostCommandRequest) (HostCommandResult, error) {
			return HostCommandResult{Output: "ok"}, nil
		},
	})
	res := ex.Exec(context.Background(), HostExecRequest{Host: testHost("linux"), Line: "nosuch arg"}, nil)
	if res.OK || !strings.Contains(res.Message, "未知指令") {
		t.Fatalf("未知指令应失败：%+v", res)
	}
	res = ex.Exec(context.Background(), HostExecRequest{Host: testHost("linux"), Line: "winonly"}, nil)
	if res.OK || !strings.Contains(res.Message, "不可用") {
		t.Fatalf("不可用指令应失败：%+v", res)
	}
	res = ex.Exec(context.Background(), HostExecRequest{Host: testHost("windows"), Line: "winonly"}, nil)
	if !res.OK || res.Output != "ok" {
		t.Fatalf("Windows 上应可用：%+v", res)
	}
}

func TestHostCommandUsageErrors(t *testing.T) {
	ex := newTestExecutor(t)
	for _, line := range []string{"shell", "execute"} {
		res := ex.Exec(context.Background(), HostExecRequest{Host: testHost("linux"), Line: line}, nil)
		if res.OK || !strings.Contains(res.Message, "用法") {
			t.Fatalf("%s 应报用法错误：%+v", line, res)
		}
	}
	res := ex.Exec(context.Background(), HostExecRequest{Host: testHost("linux"), Line: `shell`}, nil)
	if res.OK {
		t.Fatalf("空 shell 应失败：%+v", res)
	}
	res = ex.Exec(context.Background(), HostExecRequest{Host: testHost("linux"), Line: `execute ""`}, nil)
	if res.OK {
		t.Fatalf("空 execute 路径应失败：%+v", res)
	}
}

func TestHostCommandPanic(t *testing.T) {
	ex := newTestExecutor(t, HostCommand{
		Name:    "boom",
		Summary: "panic",
		Run:     func(context.Context, HostCommandRequest) (HostCommandResult, error) { panic("boom") },
	})
	res := ex.Exec(context.Background(), HostExecRequest{Host: testHost("linux"), Line: "boom"}, nil)
	if res.OK || !strings.Contains(res.Message, "panic") {
		t.Fatalf("panic 应转业务失败：%+v", res)
	}
}

func TestHostCommandTimeout(t *testing.T) {
	ex := newTestExecutor(t, HostCommand{
		Name:    "slow",
		Summary: "slow",
		Run: func(ctx context.Context, _ HostCommandRequest) (HostCommandResult, error) {
			select {
			case <-ctx.Done():
				return HostCommandResult{}, ctx.Err()
			case <-time.After(2 * time.Second):
				return HostCommandResult{Output: "late"}, nil
			}
		},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	res := ex.Exec(ctx, HostExecRequest{Host: testHost("linux"), Line: "slow"}, nil)
	if res.OK || !strings.Contains(res.Message, "超时") {
		t.Fatalf("超时应转业务失败：%+v", res)
	}
}

func TestHostCommandOutputTruncate(t *testing.T) {
	ex := newTestExecutor(t, HostCommand{
		Name:    "big",
		Summary: "big",
		Run: func(context.Context, HostCommandRequest) (HostCommandResult, error) {
			return HostCommandResult{Output: strings.Repeat("a", HostCommandMaxOutputBytes+100)}, nil
		},
	})
	res := ex.Exec(context.Background(), HostExecRequest{Host: testHost("linux"), Line: "big"}, nil)
	if !res.OK || !strings.Contains(res.Output, "已截断") {
		t.Fatalf("超长输出应截断：%+v", res)
	}
	if len(res.Output) > HostCommandMaxOutputBytes+64 {
		t.Fatalf("截断后仍过长：%d", len(res.Output))
	}
}

func TestHostCommandQueueFailure(t *testing.T) {
	ex := newTestExecutor(t)
	res := ex.Exec(context.Background(), HostExecRequest{Host: testHost("linux"), Line: "shell id"}, func(context.Context, string, string) (string, error) {
		return "", errors.New("任务队列已满")
	})
	if res.OK || !strings.Contains(res.Message, "任务队列已满") {
		t.Fatalf("入队失败应转业务失败：%+v", res)
	}
}

func TestHostCommandResultConflict(t *testing.T) {
	ex := newTestExecutor(t, HostCommand{
		Name:    "both",
		Summary: "both",
		Run: func(context.Context, HostCommandRequest) (HostCommandResult, error) {
			return HostCommandResult{Output: "out", Task: &HostTask{Type: "0xA1"}}, nil
		},
	})
	res := ex.Exec(context.Background(), HostExecRequest{Host: testHost("linux"), Line: "both"}, nil)
	if res.OK || !strings.Contains(res.Message, "实现错误") {
		t.Fatalf("Output 与 Task 同时返回应失败：%+v", res)
	}
}

func TestHostCommandEmptyTaskType(t *testing.T) {
	ex := newTestExecutor(t, HostCommand{
		Name:    "bad",
		Summary: "bad",
		Run: func(context.Context, HostCommandRequest) (HostCommandResult, error) {
			return HostCommandResult{Task: &HostTask{Content: "x"}}, nil
		},
	})
	res := ex.Exec(context.Background(), HostExecRequest{Host: testHost("linux"), Line: "bad"}, nil)
	if res.OK || !strings.Contains(res.Message, "任务类型") {
		t.Fatalf("空任务类型应失败：%+v", res)
	}
}

func TestHostCommandLogsNoOutput(t *testing.T) {
	reg, err := NewHostCommandRegistry(hostTestCommands(HostCommand{
		Name:    "echo-secret",
		Summary: "secret",
		Run: func(context.Context, HostCommandRequest) (HostCommandResult, error) {
			return HostCommandResult{Output: "top-secret-output"}, nil
		},
	})...)
	if err != nil {
		t.Fatal(err)
	}
	var logs []string
	ex := NewHostCommandExecutor(reg, func(format string, args ...any) {
		logs = append(logs, fmt.Sprintf(format, args...))
	})
	if res := ex.Exec(context.Background(), HostExecRequest{Host: testHost("linux"), Line: "echo-secret", Operator: "alice"}, nil); !res.OK {
		t.Fatalf("执行失败：%+v", res)
	}
	joined := strings.Join(logs, "\n")
	if !strings.Contains(joined, "alice") || !strings.Contains(joined, "echo-secret") {
		t.Fatalf("日志应含操作员与命令行：%q", joined)
	}
	if strings.Contains(joined, "top-secret-output") {
		t.Fatalf("日志不应含输出正文：%q", joined)
	}
}

func TestHostViewHasCap(t *testing.T) {
	h := testHost("windows", "proc_inject_v1", "token_ops_v1")
	if !h.HasCap("proc_inject_v1") || h.HasCap("nope") {
		t.Fatal("HasCap 判定不符")
	}
}
