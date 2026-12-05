package rpcserver

import (
	"context"
	"strings"
	"testing"
	"time"

	"xuantong/internal/httpworker/hostmgr"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// TestGetStatusDeclaresConsoleFeature 断言 GetStatus 的 features 含 console_v1
// （内置命令集随二进制编译，恒可用）。
func TestGetStatusDeclaresConsoleFeature(t *testing.T) {
	s := &Server{Name: "node-a", Version: "2.0.0", Started: time.Now(), Hosts: hostmgr.New()}
	st, err := s.GetStatus(context.Background(), &pb.Empty{})
	if err != nil {
		t.Fatalf("GetStatus 返回错误：%v", err)
	}
	meta := workersdk.ParseHttpMeta(st.MetaJson)
	found := false
	for _, f := range meta.Features {
		if f == workersdk.FeatureConsoleV1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("features 应含 %s，实际：%v", workersdk.FeatureConsoleV1, meta.Features)
	}
}

// TestConsoleExecHelpAndCommands 断言固定 help 列出内置命令、各命令可执行。
func TestConsoleExecHelpAndCommands(t *testing.T) {
	s := &Server{Name: "node-a", Version: "2.0.0", Started: time.Now(), Hosts: hostmgr.New()}

	help, err := s.ConsoleExec(context.Background(), &pb.ConsoleExecReq{Command: "help", Operator: "tester"})
	if err != nil {
		t.Fatalf("help 返回错误：%v", err)
	}
	if !help.GetOk() {
		t.Fatalf("help 业务失败：%s", help.GetMessage())
	}
	for _, name := range []string{"help", "status", "hosts", "sessions", "queue", "version"} {
		if !strings.Contains(help.GetOutput(), name) {
			t.Fatalf("help 输出缺 %q：\n%s", name, help.GetOutput())
		}
	}

	ver, err := s.ConsoleExec(context.Background(), &pb.ConsoleExecReq{Command: "version", Operator: "tester"})
	if err != nil || !ver.GetOk() {
		t.Fatalf("version 执行失败：err=%v rsp=%+v", err, ver)
	}
	if !strings.Contains(ver.GetOutput(), "2.0.0") || !strings.Contains(ver.GetOutput(), "Go 运行时") {
		t.Fatalf("version 输出缺版本或运行时：%s", ver.GetOutput())
	}

	st, err := s.ConsoleExec(context.Background(), &pb.ConsoleExecReq{Command: "status", Operator: "tester"})
	if err != nil || !st.GetOk() {
		t.Fatalf("status 执行失败：err=%v rsp=%+v", err, st)
	}
	if !strings.Contains(st.GetOutput(), "node-a") || !strings.Contains(st.GetOutput(), "在线主机") {
		t.Fatalf("status 输出缺节点名或主机计数：%s", st.GetOutput())
	}

	sess, err := s.ConsoleExec(context.Background(), &pb.ConsoleExecReq{Command: "sessions", Operator: "tester"})
	if err != nil || !sess.GetOk() || !strings.Contains(sess.GetOutput(), "会话上限") {
		t.Fatalf("sessions 执行不符：err=%v rsp=%+v", err, sess)
	}

	// 未知命令：业务失败，不用 gRPC 错误码。
	bad, err := s.ConsoleExec(context.Background(), &pb.ConsoleExecReq{Command: "reboot", Operator: "tester"})
	if err != nil {
		t.Fatalf("未知命令不应产生 gRPC 错误：%v", err)
	}
	if bad.GetOk() || !strings.Contains(bad.GetMessage(), "未知命令") {
		t.Fatalf("未知命令应以业务失败回报：%+v", bad)
	}
}
