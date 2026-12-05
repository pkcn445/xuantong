package rpcserver

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"xuantong/internal/httpworker/hostmgr"
	"xuantong/internal/testutil"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

// TestSendCommandDoesNotQueueWhenLogWriteFails 断言任务日志写失败时任务不入队。
//
// 此前是「先入队后落库」：落库失败时任务已在队列里，后门下次心跳照样取走执行，
// 操作员却看到「下达失败」——命令实际已经跑过，且结果无处回写。
func TestSendCommandDoesNotQueueWhenLogWriteFails(t *testing.T) {
	s := newTaskTestServer(t, "h1")

	// 把任务日志表改名，制造写入失败。
	if err := model.DB.Exec("ALTER TABLE c2_task_log RENAME TO c2_task_log_bak").Error; err != nil {
		t.Fatalf("制造落库失败失败：%v", err)
	}

	ack, err := s.SendCommand(context.Background(), &pb.SendCommandReq{
		HostId: "h1", Type: "0xA1", Content: "whoami", Operator: "admin",
	})
	if err != nil {
		t.Fatalf("SendCommand 返回 gRPC 错误：%v", err)
	}
	if ack.Ok {
		t.Fatal("落库失败时不应回报下发成功")
	}
	if n := s.Hosts.QueueLen("h1"); n != 0 {
		t.Fatalf("落库失败时任务不应入队，队列长度 = %d", n)
	}
}

// TestSendCommandRejectsWhenQueueFull 断言节点任务队列满时给出可读失败，
// 并把拒绝原因留在任务日志行里（主机执行日志窗口可见）。
//
// 旧行为只回一个瞬时 toast 并删掉任务日志行：操作员事后既看不到这次下发被拒，
// 也无法在节点侧追溯。现在保留该行、把原因写进 result。
func TestSendCommandRejectsWhenQueueFull(t *testing.T) {
	s := newTaskTestServer(t, "h1")
	for i := 0; i < hostmgr.MaxPendingTasks; i++ {
		ack, err := s.SendCommand(context.Background(), &pb.SendCommandReq{
			HostId: "h1", Type: "0xA1", Content: "x", Operator: "admin",
		})
		if err != nil {
			t.Fatalf("SendCommand 返回 gRPC 错误：%v", err)
		}
		if !ack.Ok {
			t.Fatalf("第 %d 条任务不应被拒：%s", i, ack.Message)
		}
	}
	ack, err := s.SendCommand(context.Background(), &pb.SendCommandReq{
		HostId: "h1", Type: "0xA1", Content: "x", Operator: "admin",
	})
	if err != nil {
		t.Fatalf("SendCommand 返回 gRPC 错误：%v", err)
	}
	if ack.Ok {
		t.Fatal("队列满时应拒绝下发")
	}
	for _, want := range []string{"任务队列已满", fmt.Sprintf("%d", hostmgr.MaxPendingTasks)} {
		if !strings.Contains(ack.Message, want) {
			t.Fatalf("失败原因应包含 %q：%q", want, ack.Message)
		}
	}
	if n := s.Hosts.TaskCount(); n != hostmgr.MaxPendingTasks {
		t.Fatalf("节点待执行任务数 = %d，期望 %d", n, hostmgr.MaxPendingTasks)
	}

	// 拒绝留痕：51 行任务日志，恰好一行带「任务队列已满」的 result。
	var logs []model.TaskLog
	if err := model.DB.Where("host_id=?", "h1").Find(&logs).Error; err != nil {
		t.Fatalf("查询任务日志失败：%v", err)
	}
	if len(logs) != hostmgr.MaxPendingTasks+1 {
		t.Fatalf("任务日志行数 = %d，期望 %d（拒绝也要留痕）", len(logs), hostmgr.MaxPendingTasks+1)
	}
	rejected := 0
	for _, l := range logs {
		if strings.Contains(l.Result, "任务队列已满") {
			rejected++
		}
	}
	if rejected != 1 {
		t.Fatalf("带「任务队列已满」的任务日志行 = %d，期望 1", rejected)
	}

	// 被拒绝的任务不在队列里：取走 50 条后队列必须为空。
	for i := 0; i < hostmgr.MaxPendingTasks; i++ {
		if _, ok := s.Hosts.Take("h1"); !ok {
			t.Fatalf("第 %d 次取任务失败：队列应仍有任务", i)
		}
	}
	if _, ok := s.Hosts.Take("h1"); ok {
		t.Fatal("取走 50 条后队列应为空：被拒绝的任务不应入队")
	}
}

// TestGeneratePayloadRejectsShortDataPlaneRoutes 断言数据面路由不足时给出可读错误。
//
// 此前是裸下标访问：目标元数据缺 routes 时会越界 panic，而 panic 兜底只给出
// 「内部处理错误」，操作员看不到真实原因。
func TestGeneratePayloadRejectsShortDataPlaneRoutes(t *testing.T) {
	s, _, _ := newPayloadTestServer(t)
	req := testPayloadRequest(PayloadTrojan, "windows", "amd64")
	req.FileMetaJson = `{"public_addr_beacon":"127.0.0.1:27003"}`
	rsp, err := s.GeneratePayload(context.Background(), req)
	if err != nil {
		t.Fatalf("GeneratePayload 不应返回 gRPC 错误：%v", err)
	}
	if rsp.GetOk() {
		t.Fatal("数据面路由不足时不应生成成功")
	}
	if !strings.Contains(rsp.GetMessage(), "路由") {
		t.Fatalf("失败原因应指向数据面路由：%q", rsp.GetMessage())
	}
}

// TestGeneratePayloadSurvivesPanickingGenerator 断言编译链路的 panic 不会锁死节点。
//
// 此前编译锁不是 defer 释放的：一次 panic（模板拷贝、donut 转换、外部工具异常）
// 就让该监听器的后门生成功能永久不可用，直到重启节点。
func TestGeneratePayloadSurvivesPanickingGenerator(t *testing.T) {
	s, plane, _ := newPayloadTestServer(t)
	addr := strings.TrimPrefix(planeAddr(t, plane), "http://")

	s.GenerateArtifact = func(context.Context, string, string, string, string, map[string]string) (*generatedArtifact, error) {
		panic("生成链路炸了")
	}

	// 第一次调用会 panic（由 gRPC 的兜底拦截器接住，进程不崩）。
	func() {
		defer func() { _ = recover() }()
		_, _ = s.GeneratePayload(context.Background(), withPushGrants(
			testPayloadRequest(PayloadTrojan, "windows", "amd64"), addr))
	}()

	// 锁必须已经释放：换成正常生成器后应能立刻进得去。
	s.GenerateArtifact = fakeGenerator(t.TempDir() + "/trojan.exe")
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = s.GeneratePayload(context.Background(), withPushGrants(
			testPayloadRequest(PayloadTrojan, "windows", "amd64"), addr))
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("编译锁未释放：一次 panic 让生成能力永久不可用")
	}
}

// TestSendCommandPersistsBeforeQueueing 断言任务日志先于入队落库。
func TestSendCommandPersistsBeforeQueueing(t *testing.T) {
	testutil.OpenDB(t, filepath.Join(t.TempDir(), "worker.db"))
	if err := model.AutoMigrate(model.DB, model.EndpointModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	if err := model.DB.Create(&model.HostInfo{
		Id: "h1", Hostname: "task-host", AliveTime: time.Now().Unix(), SleepTime: "300",
	}).Error; err != nil {
		t.Fatalf("写入主机失败：%v", err)
	}
	hosts := hostmgr.New()
	key := []byte("0123456789abcdef0123456789abcdef")
	hosts.PutPending("h1", key)
	hosts.PromoteSession("h1", key, 300, 0)
	s := &Server{Hosts: hosts, DB: model.DB}

	ack, err := s.SendCommand(context.Background(), &pb.SendCommandReq{
		HostId: "h1", Type: "0xA1", Content: "whoami", Operator: "admin",
	})
	if err != nil {
		t.Fatalf("SendCommand 返回 gRPC 错误：%v", err)
	}
	if !ack.Ok {
		t.Fatalf("下发失败：%s", ack.Message)
	}
	var rec model.TaskLog
	if err := model.DB.Where("id=?", ack.TaskId).Take(&rec).Error; err != nil {
		t.Fatalf("任务日志未落库：%v", err)
	}
	if n := s.Hosts.QueueLen("h1"); n != 1 {
		t.Fatalf("队列长度 = %d，期望 1", n)
	}
}
