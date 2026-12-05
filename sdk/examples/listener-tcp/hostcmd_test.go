package main

import (
	"context"
	"strings"
	"testing"

	"xuantong/sdk/workersdk"
)

// TestHostCommands 覆盖示例监听器的主机指令注册与翻译。
func TestHostCommands(t *testing.T) {
	svc := newService()
	cmds := svc.HostCommands()
	byName := map[string]workersdk.HostCommand{}
	for _, cmd := range cmds {
		byName[cmd.Name] = cmd
	}
	shell, ok := byName[workersdk.HostCmdShell]
	if !ok {
		t.Fatal("缺少 shell 指令")
	}
	res, err := shell.Run(context.Background(), workersdk.HostCommandRequest{Raw: `echo "a b"`})
	if err != nil || res.Task == nil || res.Task.Type != "0xA1" || res.Task.Content != `echo "a b"` {
		t.Fatalf("shell 翻译不符：%+v %v", res, err)
	}

	execCmd, ok := byName[workersdk.HostCmdExecute]
	if !ok {
		t.Fatal("缺少 execute 指令")
	}
	res, err = execCmd.Run(context.Background(), workersdk.HostCommandRequest{Args: []string{"/bin/echo", "hi"}})
	if err != nil || res.Task == nil || res.Task.Type != "0xB2" || res.Task.Content != "/bin/echo|hi" {
		t.Fatalf("execute 翻译不符：%+v %v", res, err)
	}

	peers, ok := byName["peers"]
	if !ok {
		t.Fatal("缺少 peers 指令")
	}
	res, err = peers.Run(context.Background(), workersdk.HostCommandRequest{})
	if err != nil || !strings.Contains(res.Output, "tcp-host-1") {
		t.Fatalf("peers 输出不符：%+v %v", res, err)
	}
}
