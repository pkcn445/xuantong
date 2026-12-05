package main

import (
	"testing"

	pb "xuantong/sdk/proto"
)

// TestSendCommandTokensStrictlyIncreasing 守护 (host_id, token) 结果回写的
// 前提：同一主机的任务令牌必须严格递增、互不相同。
//
// 修复前这里用 time.Now().UnixNano() 直接生成令牌；Windows 等时钟分辨率较粗的
// 环境上连续两次 SendCommand 会拿到相同纳秒值，后门回写结果时两条任务共用一个
// 令牌，先回的结果被后回的结果覆盖（ingress_test 的 0xA1 用例即由此变红）。
func TestSendCommandTokensStrictlyIncreasing(t *testing.T) {
	svc := newService()
	const n = 16
	for i := 0; i < n; i++ {
		ack, err := svc.SendCommand(nil, &pb.SendCommandReq{
			HostId: "tcp-host-1", Type: "0xA1", Content: "id",
		})
		if err != nil || !ack.GetOk() {
			t.Fatalf("第 %d 条任务入队失败：%v %v", i, ack, err)
		}
	}

	svc.mu.Lock()
	defer svc.mu.Unlock()
	tasks := svc.hosts["tcp-host-1"].tasks
	if len(tasks) != n {
		t.Fatalf("任务条数不符：期望 %d，实际 %d", n, len(tasks))
	}
	seen := make(map[int64]bool, n)
	for i, task := range tasks {
		if task.token == 0 {
			t.Fatalf("第 %d 条任务令牌为 0", i)
		}
		if seen[task.token] {
			t.Fatalf("第 %d 条任务令牌重复：%d", i, task.token)
		}
		seen[task.token] = true
		if i > 0 && task.token <= tasks[i-1].token {
			t.Fatalf("任务令牌未严格递增：第 %d 条 %d <= 第 %d 条 %d",
				i, task.token, i-1, tasks[i-1].token)
		}
	}
}
