package rpcserver

import (
	"context"
	"strings"
	"testing"

	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// TestHostExecHelp 断言 help 由 SDK 渲染、不产生任务。
func TestHostExecHelp(t *testing.T) {
	s := newTaskTestServer(t, "h1")
	rsp, err := s.HostExec(context.Background(), &pb.HostExecReq{HostId: "h1", Command: "help"})
	if err != nil {
		t.Fatalf("HostExec 返回 gRPC 错误：%v", err)
	}
	if !rsp.GetOk() || rsp.GetQueued() || rsp.GetTaskId() != "" {
		t.Fatalf("help 不应产生任务：%+v", rsp)
	}
	for _, want := range []string{"shell", "execute", "sleep", "help"} {
		if !strings.Contains(rsp.GetOutput(), want) {
			t.Errorf("help 输出缺少 %s：\n%s", want, rsp.GetOutput())
		}
	}
	var n int64
	if err := model.DB.Model(&model.TaskLog{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("help 不应写任务日志，实际 %d 行", n)
	}
}

// TestHostExecShell 断言 shell 翻译成 0xA1 并复用 SendCommand 入队/落库。
func TestHostExecShell(t *testing.T) {
	s := newTaskTestServer(t, "h1")
	rsp, err := s.HostExec(context.Background(), &pb.HostExecReq{
		HostId: "h1", Command: `shell echo "a b"`, Operator: "alice",
	})
	if err != nil {
		t.Fatalf("HostExec 返回 gRPC 错误：%v", err)
	}
	if !rsp.GetOk() || !rsp.GetQueued() || rsp.GetTaskType() != "0xA1" || rsp.GetTaskId() == "" {
		t.Fatalf("shell 应答不符：%+v", rsp)
	}
	var rec model.TaskLog
	if err := model.DB.Where("id=?", rsp.GetTaskId()).Take(&rec).Error; err != nil {
		t.Fatalf("任务日志未落库：%v", err)
	}
	if rec.Type != "0xA1" || rec.TaskContent != `echo "a b"` || rec.Username != "alice" {
		t.Fatalf("任务日志不符：%+v", rec)
	}
	task, ok := s.Hosts.Take("h1")
	if !ok || task.Type != "0xA1" || task.Content != `echo "a b"` {
		t.Fatalf("队列内容不符：%+v ok=%v", task, ok)
	}
}

// TestHostExecExecute 断言 execute 翻译成 0xB2，路径与参数按 | 分隔。
func TestHostExecExecute(t *testing.T) {
	s := newTaskTestServer(t, "h1")
	rsp, err := s.HostExec(context.Background(), &pb.HostExecReq{
		HostId: "h1", Command: `execute "C:\Program Files\a.exe" -x -y`,
	})
	if err != nil {
		t.Fatalf("HostExec 返回 gRPC 错误：%v", err)
	}
	if !rsp.GetOk() || rsp.GetTaskType() != "0xB2" {
		t.Fatalf("execute 应答不符：%+v", rsp)
	}
	task, ok := s.Hosts.Take("h1")
	if !ok || task.Type != "0xB2" || task.Content != `C:\Program Files\a.exe|-x -y` {
		t.Fatalf("0xB2 内容不符：%+v", task)
	}
}

// TestHostExecExecuteRejectsPipe 断言路径含 | 时不下发任务。
func TestHostExecExecuteRejectsPipe(t *testing.T) {
	s := newTaskTestServer(t, "h1")
	rsp, err := s.HostExec(context.Background(), &pb.HostExecReq{
		HostId: "h1", Command: `execute "C:\a|b.exe"`,
	})
	if err != nil {
		t.Fatalf("HostExec 返回 gRPC 错误：%v", err)
	}
	if rsp.GetOk() || !strings.Contains(rsp.GetMessage(), "不能包含 |") {
		t.Fatalf("路径含 | 应失败：%+v", rsp)
	}
	if task, ok := s.Hosts.Take("h1"); ok {
		t.Fatalf("不应入队：%+v", task)
	}
}

// TestHostExecSleep 断言扩展指令 sleep 翻译成 0x002，非法值拒绝。
func TestHostExecSleep(t *testing.T) {
	s := newTaskTestServer(t, "h1")
	rsp, err := s.HostExec(context.Background(), &pb.HostExecReq{HostId: "h1", Command: "sleep 30"})
	if err != nil {
		t.Fatalf("HostExec 返回 gRPC 错误：%v", err)
	}
	if !rsp.GetOk() || rsp.GetTaskType() != "0x002" {
		t.Fatalf("sleep 应答不符：%+v", rsp)
	}
	task, ok := s.Hosts.Take("h1")
	if !ok || task.Type != "0x002" || task.Content != "30" {
		t.Fatalf("0x002 内容不符：%+v", task)
	}
	for _, bad := range []string{"sleep 0", "sleep -1", "sleep x", "sleep"} {
		rsp, err := s.HostExec(context.Background(), &pb.HostExecReq{HostId: "h1", Command: bad})
		if err != nil {
			t.Fatalf("HostExec(%q) 返回 gRPC 错误：%v", bad, err)
		}
		if rsp.GetOk() {
			t.Fatalf("%q 应被拒绝：%+v", bad, rsp)
		}
	}
}

// TestHostExecPlugin 断言 plugin 指令映射到 0xAB（list / kill|<编号>）。
func TestHostExecPlugin(t *testing.T) {
	s := newTaskTestServer(t, "h1")
	rsp, err := s.HostExec(context.Background(), &pb.HostExecReq{HostId: "h1", Command: "plugin list"})
	if err != nil {
		t.Fatalf("HostExec 返回 gRPC 错误：%v", err)
	}
	if !rsp.GetOk() || rsp.GetTaskType() != "0xAB" {
		t.Fatalf("plugin list 应答不符：%+v", rsp)
	}
	task, ok := s.Hosts.Take("h1")
	if !ok || task.Type != "0xAB" || task.Content != "list" {
		t.Fatalf("0xAB list 内容不符：%+v", task)
	}

	rsp, err = s.HostExec(context.Background(), &pb.HostExecReq{HostId: "h1", Command: "plugin kill 3"})
	if err != nil {
		t.Fatalf("HostExec 返回 gRPC 错误：%v", err)
	}
	if !rsp.GetOk() || rsp.GetTaskType() != "0xAB" {
		t.Fatalf("plugin kill 应答不符：%+v", rsp)
	}
	task, ok = s.Hosts.Take("h1")
	if !ok || task.Type != "0xAB" || task.Content != "kill|3" {
		t.Fatalf("0xAB kill 内容不符：%+v", task)
	}

	for _, bad := range []string{"plugin", "plugin list extra", "plugin kill", "plugin kill 0", "plugin kill abc", "plugin stop"} {
		rsp, err := s.HostExec(context.Background(), &pb.HostExecReq{HostId: "h1", Command: bad})
		if err != nil {
			t.Fatalf("HostExec(%q) 返回 gRPC 错误：%v", bad, err)
		}
		if rsp.GetOk() {
			t.Fatalf("%q 应被拒绝：%+v", bad, rsp)
		}
	}
}

// TestHostExecUnknownAndEmptyHost 断言未知指令与空主机标识以业务失败回报。
func TestHostExecUnknownAndEmptyHost(t *testing.T) {
	s := newTaskTestServer(t, "h1")
	for _, tc := range []struct {
		name string
		req  *pb.HostExecReq
		want string
	}{
		{name: "未知指令", req: &pb.HostExecReq{HostId: "h1", Command: "nosuch"}, want: "未知指令"},
		{name: "空主机", req: &pb.HostExecReq{HostId: " ", Command: "help"}, want: "主机标识"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rsp, err := s.HostExec(context.Background(), tc.req)
			if err != nil {
				t.Fatalf("HostExec 返回 gRPC 错误：%v", err)
			}
			if rsp.GetOk() || !strings.Contains(rsp.GetMessage(), tc.want) {
				t.Fatalf("期望业务失败含 %q：%+v", tc.want, rsp)
			}
		})
	}
}

// TestHostExecFeature 断言内置监听器自述 host_command_v1。
func TestHostExecFeature(t *testing.T) {
	s := newTaskTestServer(t, "h1")
	if !hasFeature(featuresOf(t, s), workersdk.FeatureHostCommandV1) {
		t.Fatalf("features 缺少 %s", workersdk.FeatureHostCommandV1)
	}
}
