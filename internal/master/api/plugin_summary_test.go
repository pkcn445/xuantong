package api

import (
	"encoding/base64"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/pkg/taskredact"
	pb "xuantong/sdk/proto"
)

func TestBOFSummaryAndEchoRedaction(t *testing.T) {
	args := []byte("secret-args")
	encoded := base64.StdEncoding.EncodeToString(args)
	content := "1.2.3.4:27003|plugin-key|bof|go|" + encoded

	action, summary := taskSummary("0xA8", content)
	if action != "加载插件" {
		t.Fatalf("action=%q", action)
	}
	if strings.Contains(summary, encoded) {
		t.Fatalf("summary leaks base64: %q", summary)
	}
	// 第 2 段是临时拉取凭据：摘要绝不回显。
	if strings.Contains(summary, "plugin-key") || !strings.Contains(summary, "bof/go") {
		t.Fatalf("summary=%q", summary)
	}
	if !strings.Contains(summary, "参数 11 字节") {
		t.Fatalf("summary missing byte count: %q", summary)
	}

	redacted := taskredact.ForDisplay("0xA8", content)
	if strings.Contains(redacted, encoded) {
		t.Fatalf("redacted leaks base64: %q", redacted)
	}
	if !strings.Contains(redacted, "<已隐藏 11 字节>") {
		t.Fatalf("redacted=%q", redacted)
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	echoTaskList(c, []*pb.TaskResult{{Id: "t1", Type: "0xA8", Content: content}})
	body := w.Body.String()
	if strings.Contains(body, encoded) {
		t.Fatalf("echoTaskList leaks base64: %s", body)
	}
	if !strings.Contains(body, "已隐藏 11 字节") {
		t.Fatalf("echoTaskList=%s", body)
	}
}

// TestRedactTaskContent 覆盖前端可见的 task_content 脱敏：
// 0xB4/0xA3 只留 PID；0xA5/0xA6/0xB3 凭证段打码；普通任务原样保留。
func TestRedactTaskContent(t *testing.T) {
	b4 := "1.2.3.4:27003|/c2/route|TOKEN_0XB4|4321|abcdef"
	got := redactTaskContent("0xB4", b4)
	if got != "PID 4321" {
		t.Fatalf("0xB4 = %q", got)
	}
	for _, secret := range []string{"1.2.3.4", "/c2/route", "TOKEN_0XB4", "abcdef"} {
		if strings.Contains(got, secret) {
			t.Fatalf("0xB4 脱敏泄露 %q: %q", secret, got)
		}
	}

	a3 := "1.2.3.4:27003|/c2/route|TOKEN_0XA3|1234|abcdef"
	got = redactTaskContent("0xA3", a3)
	if got != "PID 1234" {
		t.Fatalf("0xA3 = %q", got)
	}
	for _, secret := range []string{"1.2.3.4", "/c2/route", "TOKEN_0XA3", "abcdef"} {
		if strings.Contains(got, secret) {
			t.Fatalf("0xA3 脱敏泄露 %q: %q", secret, got)
		}
	}
	if got := redactTaskContent("0xA3", "bad"); got != "进程克隆" {
		t.Fatalf("0xA3 格式异常不应回显原文: %q", got)
	}

	for _, tc := range []struct {
		typ, content, token string
	}{
		{"0xA5", "1.2.3.4:27003|TOKEN_A5|tool.exe|C:\\Temp\\", "TOKEN_A5"},
		{"0xA6", "1.2.3.4:27003|TOKEN_A6|C:\\secret.txt", "TOKEN_A6"},
		{"0xB3", "ws://1.2.3.4:27004/abc|0123456789abcdef|/bin/sh", "0123456789abcdef"},
		{"0xB5", "ws://1.2.3.4:27006/proxy/abc|fedcba9876543210|127.0.0.1:3389|fwd-1", "fedcba9876543210"},
	} {
		redacted := redactTaskContent(tc.typ, tc.content)
		if strings.Contains(redacted, tc.token) {
			t.Fatalf("%s 脱敏泄露 token: %q", tc.typ, redacted)
		}
		if !strings.Contains(redacted, "***") {
			t.Fatalf("%s 未打码: %q", tc.typ, redacted)
		}
	}

	b5 := redactTaskContent("0xB5", "ws://1.2.3.4:27006/proxy/abc|fedcba9876543210|127.0.0.1:3389|fwd-1")
	if strings.Contains(b5, "ws://") || strings.Contains(b5, "fedcba9876543210") {
		t.Fatalf("0xB5 脱敏泄露 ws/key: %q", b5)
	}
	if !strings.Contains(b5, "127.0.0.1:3389") || !strings.Contains(b5, "fwd-1") {
		t.Fatalf("0xB5 脱敏丢失 target/id: %q", b5)
	}

	if got := redactTaskContent("0xA1", "whoami"); got != "whoami" {
		t.Fatalf("普通任务不应改写: %q", got)
	}
}
