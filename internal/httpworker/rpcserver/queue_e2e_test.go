package rpcserver

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
	"xuantong/sdk/workersdk"
)

// TestQueueEndToEndOverGRPC 走真实 gRPC 链路（单令牌鉴权 + 序列化）验证：
// 节点级 50 条上限、第 51 条拒绝并留痕、控制台 queue/queue cancel 可用。
//
// 与直接调 Server 方法的单测互补：这条用例证明装配层（access_key 拦截器、
// proto 编解码）没有把控制台命令或拒绝结果吃掉。
func TestQueueEndToEndOverGRPC(t *testing.T) {
	s := newTaskTestServer(t, "h1")
	const accessKey = "0123456789abcdef"

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听测试端口失败：%v", err)
	}
	srv := workersdk.NewWorkerRPCServer(accessKey)
	pb.RegisterListenerWorkerServiceServer(srv, s)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)

	conn, err := pbrpc.Dial(lis.Addr().String(), accessKey)
	if err != nil {
		t.Fatalf("拨号测试节点失败：%v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	client := pb.NewListenerWorkerServiceClient(conn)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var ids []string
	for i := 0; i < 50; i++ {
		ack, err := client.SendCommand(ctx, &pb.SendCommandReq{
			HostId: "h1", Type: "0xA1", Content: fmt.Sprintf("whoami-%d", i), Operator: "alice",
		})
		if err != nil {
			t.Fatalf("第 %d 条下发 gRPC 失败：%v", i, err)
		}
		if !ack.GetOk() {
			t.Fatalf("第 %d 条不应被拒：%s", i, ack.GetMessage())
		}
		ids = append(ids, ack.GetTaskId())
	}
	ack, err := client.SendCommand(ctx, &pb.SendCommandReq{
		HostId: "h1", Type: "0xA1", Content: "overflow", Operator: "bob",
	})
	if err != nil {
		t.Fatalf("第 51 条下发 gRPC 失败：%v", err)
	}
	if ack.GetOk() || !strings.Contains(ack.GetMessage(), "任务队列已满") {
		t.Fatalf("第 51 条应被拒绝并说明队列已满：ok=%v msg=%q", ack.GetOk(), ack.GetMessage())
	}

	// 控制台 queue：容量 50/50，且能看到全部 50 条任务。
	q, err := client.ConsoleExec(ctx, &pb.ConsoleExecReq{Command: "queue", Operator: "alice"})
	if err != nil {
		t.Fatalf("queue 执行 gRPC 失败：%v", err)
	}
	if !q.GetOk() {
		t.Fatalf("queue 业务失败：%s", q.GetMessage())
	}
	if !strings.Contains(q.GetOutput(), "50/50") {
		t.Fatalf("queue 未显示 50/50 容量：\n%s", q.GetOutput())
	}
	for _, id := range []string{ids[0], ids[49]} {
		if !strings.Contains(q.GetOutput(), id[:8]) {
			t.Fatalf("queue 输出缺任务 %s 的前缀：\n%s", id[:8], q.GetOutput())
		}
	}

	// 控制台 queue cancel：经 gRPC 取消首条，队列回到 49 条。
	c, err := client.ConsoleExec(ctx, &pb.ConsoleExecReq{Command: "queue cancel " + ids[0][:8], Operator: "alice"})
	if err != nil {
		t.Fatalf("queue cancel 执行 gRPC 失败：%v", err)
	}
	if !c.GetOk() || !strings.Contains(c.GetOutput(), "已取消") {
		t.Fatalf("queue cancel 失败：ok=%v msg=%q out=%q", c.GetOk(), c.GetMessage(), c.GetOutput())
	}
	if n := s.Hosts.TaskCount(); n != 49 {
		t.Fatalf("取消一条后节点任务数 = %d，期望 49", n)
	}
	q, err = client.ConsoleExec(ctx, &pb.ConsoleExecReq{Command: "queue", Operator: "alice"})
	if err != nil || !q.GetOk() || !strings.Contains(q.GetOutput(), "49/50") {
		t.Fatalf("取消后 queue 未显示 49/50：err=%v ok=%v\n%s", err, q.GetOk(), q.GetOutput())
	}
}
