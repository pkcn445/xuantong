package rpcserver

import (
	"context"
	"strings"
	"testing"

	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

// TestSendCommandStoresRedactedContent 断言任务日志落库的是脱敏副本，
// 而后门取任务用的内存队列仍保留原文。
//
// 凭据是对端文件节点铸造的一次性秘密（同时是那次数据面会话的加密密钥），
// 明文躺在监听器节点的库文件里等于把节点的读取权限变成该对象的读取权限。
// BOF 的参数正文（base64 参数包，可达数 MB）同理不落库，只留字节数。
func TestSendCommandStoresRedactedContent(t *testing.T) {
	s := newTaskTestServer(t, "h1")
	const cred = "abcdef0123456789abcdef0123456789"
	content := "1.2.3.4:27003|" + cred + "|bof|go|QUJD"

	ack, err := s.SendCommand(context.Background(), &pb.SendCommandReq{
		HostId: "h1", Type: "0xA8", Content: content, Operator: "admin",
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
	if strings.Contains(rec.TaskContent, cred) {
		t.Fatalf("任务日志明文存了凭据：%q", rec.TaskContent)
	}
	if strings.Contains(rec.TaskContent, "QUJD") {
		t.Fatalf("任务日志明文存了 BOF 参数正文：%q", rec.TaskContent)
	}
	// "QUJD" 解 base64 为 3 字节，落库副本只保留字节数。
	if rec.TaskContent != "1.2.3.4:27003|***|bof|go|<已隐藏 3 字节>" {
		t.Fatalf("任务日志内容不符：%q", rec.TaskContent)
	}

	// 队列里必须仍是原文：后门要凭它完成数据面握手。
	task, ok := s.Hosts.Take("h1")
	if !ok {
		t.Fatal("任务未入队")
	}
	if task.Content != content {
		t.Fatalf("队列内容不是原文：%q", task.Content)
	}
}
