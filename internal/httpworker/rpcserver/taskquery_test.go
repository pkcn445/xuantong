package rpcserver

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"xuantong/internal/httpworker/hostmgr"
	"xuantong/internal/testutil"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

// newTaskTestServer 装配一个可下发任务的测试节点：临时库 + 在线主机 + 活跃会话。
func newTaskTestServer(t *testing.T, hostID string) *Server {
	t.Helper()
	testutil.OpenDB(t, filepath.Join(t.TempDir(), "worker.db"))
	if err := model.AutoMigrate(model.DB, model.EndpointModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	if err := model.DB.Create(&model.HostInfo{
		Id: hostID, Hostname: "task-host", AliveTime: time.Now().Unix(), SleepTime: "300",
	}).Error; err != nil {
		t.Fatalf("写入主机失败：%v", err)
	}
	hosts := hostmgr.New()
	key := []byte("0123456789abcdef0123456789abcdef")
	hosts.PutPending(hostID, key)
	hosts.PromoteSession(hostID, key, 300, 0)
	return &Server{Hosts: hosts, DB: model.DB}
}

// TestSendCommandReturnsTaskID 断言下发成功时回传任务日志的 UUID，
// 调用方据此精确回查结果（旧 master 忽略该字段，行为不变）。
func TestSendCommandReturnsTaskID(t *testing.T) {
	s := newTaskTestServer(t, "h1")
	ack, err := s.SendCommand(context.Background(), &pb.SendCommandReq{
		HostId: "h1", Type: "0xA1", Content: "whoami", Operator: "admin",
	})
	if err != nil {
		t.Fatalf("SendCommand 返回 gRPC 错误：%v", err)
	}
	if !ack.Ok {
		t.Fatalf("下发失败：%s", ack.Message)
	}
	if ack.TaskId == "" {
		t.Fatal("Ack 未回传 task_id")
	}
	var rec model.TaskLog
	if err := model.DB.Where("id=?", ack.TaskId).Take(&rec).Error; err != nil {
		t.Fatalf("task_id 未对应任务日志行：%v", err)
	}
	if rec.HostId != "h1" || rec.Type != "0xA1" || rec.TaskContent != "whoami" {
		t.Fatalf("任务日志内容不符：%+v", rec)
	}
}

// TestSendCommandTaskIDDiffersPerTask 断言同一下发批次的两条任务拿到不同标识。
func TestSendCommandTaskIDDiffersPerTask(t *testing.T) {
	s := newTaskTestServer(t, "h1")
	seen := map[string]bool{}
	for i := 0; i < 2; i++ {
		ack, err := s.SendCommand(context.Background(), &pb.SendCommandReq{
			HostId: "h1", Type: "0xA1", Content: "cmd", Operator: "admin",
		})
		if err != nil || !ack.Ok {
			t.Fatalf("下发失败：ack=%+v err=%v", ack, err)
		}
		if ack.TaskId == "" {
			t.Fatal("Ack 未回传 task_id")
		}
		if seen[ack.TaskId] {
			t.Fatalf("两次下发拿到同一标识：%s", ack.TaskId)
		}
		seen[ack.TaskId] = true
	}
}

// TestGetTaskResultsFilterByTaskID 断言按 task_id 精确查询只回一条结果。
func TestGetTaskResultsFilterByTaskID(t *testing.T) {
	s := newTaskTestServer(t, "h1")
	var first string
	for i := 0; i < 3; i++ {
		ack, err := s.SendCommand(context.Background(), &pb.SendCommandReq{
			HostId: "h1", Type: "0xA1", Content: "cmd-" + string(rune('a'+i)), Operator: "admin",
		})
		if err != nil || !ack.Ok {
			t.Fatalf("下发失败：ack=%+v err=%v", ack, err)
		}
		if i == 0 {
			first = ack.TaskId
		}
	}
	list, err := s.GetTaskResults(context.Background(), &pb.TaskQueryReq{HostId: "h1", TaskId: first})
	if err != nil {
		t.Fatalf("GetTaskResults 返回错误：%v", err)
	}
	if len(list.Results) != 1 {
		t.Fatalf("按 task_id 查询返回 %d 条，期望 1 条", len(list.Results))
	}
	if list.Results[0].Id != first {
		t.Fatalf("返回的任务标识 = %q，期望 %q", list.Results[0].Id, first)
	}
	if list.Results[0].Content != "cmd-a" {
		t.Fatalf("返回的任务内容 = %q，期望 cmd-a", list.Results[0].Content)
	}
}

// TestGetTaskResultsUnknownTaskID 断言未知标识返回空列表（不是报错）。
func TestGetTaskResultsUnknownTaskID(t *testing.T) {
	s := newTaskTestServer(t, "h1")
	list, err := s.GetTaskResults(context.Background(), &pb.TaskQueryReq{
		HostId: "h1", TaskId: "00000000-0000-4000-8000-000000000000",
	})
	if err != nil {
		t.Fatalf("GetTaskResults 返回错误：%v", err)
	}
	if len(list.Results) != 0 {
		t.Fatalf("未知标识返回 %d 条，期望 0 条", len(list.Results))
	}
}

// TestGetTaskResultsSameSecondPagination 断言同秒下发的多条任务分页不重不漏，
// 且排序稳定（task_time 倒序、同秒按 id 倒序）。
func TestGetTaskResultsSameSecondPagination(t *testing.T) {
	s := newTaskTestServer(t, "h1")
	const total = 7
	ids := map[string]bool{}
	for i := 0; i < total; i++ {
		ack, err := s.SendCommand(context.Background(), &pb.SendCommandReq{
			HostId: "h1", Type: "0xA1", Content: "same-second", Operator: "admin",
		})
		if err != nil || !ack.Ok {
			t.Fatalf("下发失败：ack=%+v err=%v", ack, err)
		}
		ids[ack.TaskId] = true
	}

	got := map[string]bool{}
	var order []string
	for offset := 0; offset < total; offset += 2 {
		list, err := s.GetTaskResults(context.Background(), &pb.TaskQueryReq{
			HostId: "h1", Limit: 2, Offset: int64(offset),
		})
		if err != nil {
			t.Fatalf("GetTaskResults 返回错误：%v", err)
		}
		if len(list.Results) == 0 {
			t.Fatalf("第 %d 页为空", offset/2)
		}
		for _, r := range list.Results {
			if got[r.Id] {
				t.Fatalf("任务 %s 在分页中重复出现", r.Id)
			}
			got[r.Id] = true
			order = append(order, r.Id)
		}
	}
	if len(got) != total {
		t.Fatalf("分页取回 %d 条，期望 %d 条", len(got), total)
	}
	for id := range ids {
		if !got[id] {
			t.Fatalf("任务 %s 在分页中丢失", id)
		}
	}

	// 排序稳定：同一查询再取一次，顺序必须一致
	again, err := s.GetTaskResults(context.Background(), &pb.TaskQueryReq{HostId: "h1"})
	if err != nil {
		t.Fatalf("GetTaskResults 返回错误：%v", err)
	}
	if len(again.Results) != total {
		t.Fatalf("不限分片时返回 %d 条，期望 %d 条", len(again.Results), total)
	}
	for i, r := range again.Results {
		if i >= len(order) || r.Id != order[i] {
			t.Fatalf("排序不稳定：第 %d 条 = %q，期望 %q", i, r.Id, order[i])
		}
	}
}

// TestGetTaskResultsFilterByTypeAndTime 断言类型与时间区间过滤生效。
func TestGetTaskResultsFilterByTypeAndTime(t *testing.T) {
	s := newTaskTestServer(t, "h1")
	if _, err := s.SendCommand(context.Background(), &pb.SendCommandReq{
		HostId: "h1", Type: "0xA1", Content: "cmd", Operator: "admin",
	}); err != nil {
		t.Fatalf("下发失败：%v", err)
	}
	if _, err := s.SendCommand(context.Background(), &pb.SendCommandReq{
		HostId: "h1", Type: "0xA4", Content: "/tmp", Operator: "admin",
	}); err != nil {
		t.Fatalf("下发失败：%v", err)
	}
	list, err := s.GetTaskResults(context.Background(), &pb.TaskQueryReq{HostId: "h1", Type: "0xA4"})
	if err != nil {
		t.Fatalf("GetTaskResults 返回错误：%v", err)
	}
	if len(list.Results) != 1 || list.Results[0].Type != "0xA4" {
		t.Fatalf("类型过滤结果不符：%+v", list.Results)
	}

	// 未来时间区间内不会有记录
	list, err = s.GetTaskResults(context.Background(), &pb.TaskQueryReq{
		HostId: "h1", TimeFrom: time.Now().Unix() + 3600,
	})
	if err != nil {
		t.Fatalf("GetTaskResults 返回错误：%v", err)
	}
	if len(list.Results) != 0 {
		t.Fatalf("未来时间区间返回 %d 条，期望 0 条", len(list.Results))
	}
}

// TestGetTaskResultsIsolatesHosts 断言查询按主机隔离，跨主机看不到别人的任务。
func TestGetTaskResultsIsolatesHosts(t *testing.T) {
	s := newTaskTestServer(t, "h1")
	if err := model.DB.Create(&model.HostInfo{
		Id: "h2", Hostname: "other", AliveTime: time.Now().Unix(), SleepTime: "300",
	}).Error; err != nil {
		t.Fatalf("写入第二台主机失败：%v", err)
	}
	ack, err := s.SendCommand(context.Background(), &pb.SendCommandReq{
		HostId: "h1", Type: "0xA1", Content: "cmd", Operator: "admin",
	})
	if err != nil || !ack.Ok {
		t.Fatalf("下发失败：ack=%+v err=%v", ack, err)
	}
	list, err := s.GetTaskResults(context.Background(), &pb.TaskQueryReq{HostId: "h2", TaskId: ack.TaskId})
	if err != nil {
		t.Fatalf("GetTaskResults 返回错误：%v", err)
	}
	if len(list.Results) != 0 {
		t.Fatalf("跨主机查询返回 %d 条，期望 0 条", len(list.Results))
	}
}
