package rpcserver

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"xuantong/internal/httpworker/hostmgr"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

// consoleRun 执行一条控制台命令并返回 ok/message/output。
func consoleRun(t *testing.T, s *Server, line string) (bool, string, string) {
	t.Helper()
	rsp, err := s.ConsoleExec(context.Background(), &pb.ConsoleExecReq{Command: line, Operator: "tester"})
	if err != nil {
		t.Fatalf("ConsoleExec(%q) 返回 gRPC 错误：%v", line, err)
	}
	return rsp.GetOk(), rsp.GetMessage(), rsp.GetOutput()
}

// TestConsoleQueueListsPending 断言 queue 按入队顺序列出节点全部待执行任务，
// 带容量与元数据，且绝不输出任务内容正文。
func TestConsoleQueueListsPending(t *testing.T) {
	s := newTaskTestServer(t, "h1")
	// 第二台主机：队列视图是节点级的，跨主机。
	if err := model.DB.Create(&model.HostInfo{
		Id: "h2", Hostname: "backup-host", AliveTime: time.Now().Unix(), SleepTime: "300",
	}).Error; err != nil {
		t.Fatalf("写入第二台主机失败：%v", err)
	}
	hosts := s.Hosts
	key := []byte("0123456789abcdef0123456789abcdef")
	hosts.PutPending("h2", key)
	hosts.PromoteSession("h2", key, 300, 0)

	ack1, err := s.SendCommand(context.Background(), &pb.SendCommandReq{
		HostId: "h1", Type: "0xA1", Content: "whoami-secret", Operator: "alice",
	})
	if err != nil || !ack1.Ok {
		t.Fatalf("下发 h1 任务失败：%v %s", err, ack1.GetMessage())
	}
	ack2, err := s.SendCommand(context.Background(), &pb.SendCommandReq{
		HostId: "h2", Type: "0xA8", Content: "plugin-secret-params", Operator: "bob",
	})
	if err != nil || !ack2.Ok {
		t.Fatalf("下发 h2 任务失败：%v %s", err, ack2.GetMessage())
	}

	ok, msg, out := consoleRun(t, s, "queue")
	if !ok {
		t.Fatalf("queue 执行失败：%s", msg)
	}
	for _, want := range []string{
		"2/50",               // 容量
		ack1.GetTaskId()[:8], // h1 任务 ID 前缀
		ack2.GetTaskId()[:8], // h2 任务 ID 前缀
		"task-host",          // h1 主机名
		"backup-host",        // h2 主机名
		"0xA1", "0xA8",       // 任务类型
		"alice", "bob", // 操作员
		"队列",           // 标题
		"queue cancel", // 取消用法
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("queue 输出缺 %q：\n%s", want, out)
		}
	}
	for _, secret := range []string{"whoami-secret", "plugin-secret-params"} {
		if strings.Contains(out, secret) {
			t.Fatalf("queue 输出不应包含任务内容正文 %q：\n%s", secret, out)
		}
	}
	// 入队顺序：h1 在前、h2 在后。
	if strings.Index(out, ack1.GetTaskId()[:8]) > strings.Index(out, ack2.GetTaskId()[:8]) {
		t.Fatalf("queue 未按入队顺序排列：\n%s", out)
	}

	// queue list 与 queue 等价。
	ok, msg, listOut := consoleRun(t, s, "queue list")
	if !ok || listOut != out {
		t.Fatalf("queue list 与 queue 输出不一致：ok=%v msg=%q\n%s\n---\n%s", ok, msg, out, listOut)
	}
}

// TestConsoleQueueEmpty 断言空队列给出明确提示与容量。
func TestConsoleQueueEmpty(t *testing.T) {
	s := &Server{Name: "node-a", Hosts: hostmgr.New()}
	ok, msg, out := consoleRun(t, s, "queue")
	if !ok {
		t.Fatalf("空队列时 queue 不应失败：%s", msg)
	}
	for _, want := range []string{"0/50", "为空"} {
		if !strings.Contains(out, want) {
			t.Fatalf("空队列输出缺 %q：\n%s", want, out)
		}
	}
}

// TestConsoleQueueUsageErrors 断言非法用法以业务失败回报可读用法。
func TestConsoleQueueUsageErrors(t *testing.T) {
	s := &Server{Hosts: hostmgr.New()}
	cases := map[string]string{
		"queue cancel":    "用法",
		"queue list 多余参数": "用法",
		"queue add":       "未知子命令",
	}
	for line, want := range cases {
		ok, msg, _ := consoleRun(t, s, line)
		if ok {
			t.Fatalf("%q 应业务失败", line)
		}
		if !strings.Contains(msg, want) {
			t.Fatalf("%q 失败原因缺 %q：%q", line, want, msg)
		}
	}
}

// TestConsoleQueueCancel 断言取消未执行任务：原子移除、日志行标记已取消、
// 其余任务顺序不变。
func TestConsoleQueueCancel(t *testing.T) {
	s := newTaskTestServer(t, "h1")
	var ids []string
	for i := 0; i < 3; i++ {
		ack, err := s.SendCommand(context.Background(), &pb.SendCommandReq{
			HostId: "h1", Type: "0xA1", Content: fmt.Sprintf("cmd-%d", i), Operator: "alice",
		})
		if err != nil || !ack.Ok {
			t.Fatalf("下发第 %d 条失败：%v %s", i, err, ack.GetMessage())
		}
		ids = append(ids, ack.GetTaskId())
	}

	ok, msg, out := consoleRun(t, s, "queue cancel "+ids[1][:8])
	if !ok {
		t.Fatalf("queue cancel 失败：%s", msg)
	}
	for _, want := range []string{"已取消", ids[1], "不会被执行"} {
		if !strings.Contains(out, want) {
			t.Fatalf("取消输出缺 %q：\n%s", want, out)
		}
	}
	if n := s.Hosts.TaskCount(); n != 2 {
		t.Fatalf("取消后节点任务数 = %d，期望 2", n)
	}
	// 其余任务顺序不变：先 id[0]，再 id[2]。
	if got, ok := s.Hosts.Take("h1"); !ok || got.ID != ids[0] {
		t.Fatalf("取消后首个任务 = %v/%v，期望 %s", got.ID, ok, ids[0])
	}
	if got, ok := s.Hosts.Take("h1"); !ok || got.ID != ids[2] {
		t.Fatalf("取消后第二个任务 = %v/%v，期望 %s", got.ID, ok, ids[2])
	}

	// 日志行保留并标为已取消（主机执行日志据此显示终态）。
	var rec model.TaskLog
	if err := model.DB.Where("id=?", ids[1]).Take(&rec).Error; err != nil {
		t.Fatalf("被取消任务的任务日志行不应被删除：%v", err)
	}
	if rec.Result != queueCancelResult {
		t.Fatalf("任务日志 result = %q，期望 %q", rec.Result, queueCancelResult)
	}
	var count int64
	model.DB.Model(&model.TaskLog{}).Where("host_id=?", "h1").Count(&count)
	if count != 3 {
		t.Fatalf("任务日志行数 = %d，期望 3（取消不应删行）", count)
	}
}

// TestConsoleQueueCancelAmbiguous 断言前缀匹配到多条时拒绝并要求更长前缀。
func TestConsoleQueueCancelAmbiguous(t *testing.T) {
	s := &Server{Hosts: hostmgr.New()}
	for _, id := range []string{"aaaaaaaa-1111-4bbb-8ccc-000000000001", "aaaaaaaa-2222-4bbb-8ccc-000000000002"} {
		if err := s.Hosts.Queue("h1", hostmgr.Task{ID: id, Content: "x"}); err != nil {
			t.Fatalf("入队失败：%v", err)
		}
	}
	ok, msg, _ := consoleRun(t, s, "queue cancel aaaaaaaa")
	if ok {
		t.Fatal("前缀歧义时应业务失败")
	}
	for _, want := range []string{"2 条", "更长"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("歧义失败原因缺 %q：%q", want, msg)
		}
	}
	if n := s.Hosts.TaskCount(); n != 2 {
		t.Fatalf("歧义时不应改动队列，任务数 = %d", n)
	}
}

// TestConsoleQueueCancelMisses 断言未命中（已被取走/不存在/前缀过短）如实失败。
func TestConsoleQueueCancelMisses(t *testing.T) {
	s := &Server{Hosts: hostmgr.New()}
	if err := s.Hosts.Queue("h1", hostmgr.Task{ID: "bbbbbbbb-1111-4bbb-8ccc-000000000001", Content: "x"}); err != nil {
		t.Fatalf("入队失败：%v", err)
	}
	if _, ok := s.Hosts.Take("h1"); !ok {
		t.Fatal("取任务失败")
	}

	ok, msg, _ := consoleRun(t, s, "queue cancel bbbbbbbb")
	if ok {
		t.Fatal("已被取走的任务不应取消成功")
	}
	if !strings.Contains(msg, "未找到") || !strings.Contains(msg, "取走") {
		t.Fatalf("失败原因应说明任务不在队列：%q", msg)
	}

	ok, msg, _ = consoleRun(t, s, "queue cancel abc")
	if ok || !strings.Contains(msg, "至少 8 位") {
		t.Fatalf("过短前缀应以可读错误拒绝：ok=%v msg=%q", ok, msg)
	}
}

// TestConsoleStatusShowsQueueCapacity 断言 status/sessions 展示节点队列容量。
func TestConsoleStatusShowsQueueCapacity(t *testing.T) {
	s := &Server{Name: "node-a", Version: "2.0.0", Started: time.Now(), Hosts: hostmgr.New()}
	for _, line := range []string{"status", "sessions"} {
		ok, msg, out := consoleRun(t, s, line)
		if !ok {
			t.Fatalf("%s 执行失败：%s", line, msg)
		}
		if !strings.Contains(out, "待取任务：0/50") {
			t.Fatalf("%s 输出缺队列容量：\n%s", line, out)
		}
	}
}

// TestConsoleHelpQueueUsage 断言 help queue 给出取消用法。
func TestConsoleHelpQueueUsage(t *testing.T) {
	s := &Server{Hosts: hostmgr.New()}
	ok, msg, out := consoleRun(t, s, "help queue")
	if !ok {
		t.Fatalf("help queue 失败：%s", msg)
	}
	for _, want := range []string{"queue", "cancel"} {
		if !strings.Contains(out, want) {
			t.Fatalf("help queue 输出缺 %q：\n%s", want, out)
		}
	}
}
