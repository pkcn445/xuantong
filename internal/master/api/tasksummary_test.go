package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	pb "xuantong/sdk/proto"
)

// TestTaskSummaryRedactsSecrets 覆盖全任务类型的动作名与敏感字段脱敏。
func TestTaskSummaryRedactsSecrets(t *testing.T) {
	const (
		fileToken  = "FILE_TOKEN_123"
		pushToken  = "PUSH_TOKEN_456"
		ptyKey     = "0123456789abcdef"
		beaconAddr = "1.2.3.4:27003"
		ptyWsAddr  = "ws://1.2.3.4:27004/abc"
		proxyKey   = "fedcba9876543210"
		proxyWs    = "ws://1.2.3.4:27006/proxy/abc"
	)

	cases := []struct {
		name        string
		taskType    string
		content     string
		wantAction  string
		wantSummary string
		contains    []string
		excludes    []string
	}{
		{
			name: "命令保留原文", taskType: "0xA1", content: "whoami",
			wantAction: "执行命令", wantSummary: "whoami",
		},
		{
			name: "投递文件丢弃地址与token", taskType: "0xA5",
			content:    beaconAddr + "|" + fileToken + `|tool.exe|C:\Temp\`,
			wantAction: "投递文件", wantSummary: `tool.exe → C:\Temp\`,
			excludes: []string{fileToken, beaconAddr},
		},
		{
			name: "回传文件丢弃地址与token", taskType: "0xA6",
			content:    beaconAddr + "|" + pushToken + `|C:\secret.txt`,
			wantAction: "回传文件", wantSummary: `C:\secret.txt`,
			excludes: []string{pushToken, beaconAddr},
		},
		{
			name: "加载插件丢弃地址", taskType: "0xA8",
			content:    beaconAddr + "|pluginkey|dll|rundll32|arg1",
			wantAction: "加载插件",
			contains:   []string{"dll", "rundll32", "arg1"},
			excludes:   []string{"pluginkey", beaconAddr},
		},
		{
			name: "终端会话丢弃ws地址与会话密钥", taskType: "0xB3",
			content:    ptyWsAddr + "|" + ptyKey + "|/bin/sh",
			wantAction: "终端会话", wantSummary: "/bin/sh",
			excludes: []string{ptyWsAddr, ptyKey, "ws://"},
		},
		{
			name: "端口转发只显示目标", taskType: "0xB5",
			content:    proxyWs + "|" + proxyKey + "|127.0.0.1:3389|fwd-1",
			wantAction: "端口转发", wantSummary: "→ 127.0.0.1:3389",
			excludes: []string{proxyWs, proxyKey, "ws://", "fwd-1"},
		},
		{
			name: "分段注入只显示PID", taskType: "0xB4",
			content:    beaconAddr + "|/c2/route|INJECT_TOKEN_789|4321|deadbeef",
			wantAction: "注入 Shellcode", wantSummary: "PID 4321",
			excludes: []string{beaconAddr, "/c2/route", "INJECT_TOKEN_789", "deadbeef"},
		},
		{
			name: "进程克隆只显示PID", taskType: "0xA3",
			content:    beaconAddr + "|/c2/route|CLONE_TOKEN_321|1234|deadbeef",
			wantAction: "进程克隆", wantSummary: "PID 1234",
			excludes: []string{beaconAddr, "/c2/route", "CLONE_TOKEN_321", "deadbeef"},
		},
		{
			name: "投递格式异常不回显原文", taskType: "0xA5", content: "bad-" + fileToken,
			wantAction: "投递文件", wantSummary: "投递文件（内容格式异常）",
			excludes: []string{"bad-", fileToken},
		},
		{
			name: "压缩", taskType: "0xA9", content: "a.txt,b.txt",
			wantAction: "压缩文件", wantSummary: "a.txt → b.txt",
		},
		{
			name: "重命名", taskType: "0xB0", content: "a.txt,b.txt",
			wantAction: "重命名", wantSummary: "a.txt → b.txt",
		},
		{
			name: "执行程序", taskType: "0xB2", content: "a.exe|--flag",
			wantAction: "执行程序", wantSummary: "a.exe --flag",
		},
		{
			name: "修改心跳", taskType: "0x002", content: "30",
			wantAction: "修改心跳", wantSummary: "心跳间隔 30 秒",
		},
		{
			name: "未知类型不回显内容", taskType: "0xFF", content: "secret-payload",
			wantAction: "其他任务", wantSummary: "",
			excludes: []string{"secret-payload"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			action, summary := taskSummary(tc.taskType, tc.content)
			if action != tc.wantAction {
				t.Fatalf("action = %q，期望 %q", action, tc.wantAction)
			}
			if tc.wantSummary != "" && summary != tc.wantSummary {
				t.Fatalf("summary = %q，期望 %q", summary, tc.wantSummary)
			}
			for _, s := range tc.contains {
				if !strings.Contains(summary, s) {
					t.Fatalf("summary = %q 缺少 %q", summary, s)
				}
			}
			for _, s := range tc.excludes {
				if strings.Contains(summary, s) {
					t.Fatalf("summary = %q 不应包含 %q", summary, s)
				}
			}
		})
	}
}

// TestEchoTaskListAddsSummary 断言接口新增 action/summary 且保留既有字段。
func TestEchoTaskListAddsSummary(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	echoTaskList(c, []*pb.TaskResult{
		{Id: "t1", Username: "admin", Type: "0xA1", Content: "whoami", Result: "ok", Time: 1700000000},
		{Id: "t2", Username: "alice", Type: "0xA5", Content: "1.2.3.4:27003|TOKEN|tool.exe|C:\\Temp\\", Time: 1700000001},
	})

	var resp struct {
		Code int `json:"code"`
		Data []struct {
			Id          string `json:"id"`
			Username    string `json:"username"`
			Type        string `json:"type"`
			Action      string `json:"action"`
			Summary     string `json:"summary"`
			TaskContent string `json:"task_content"`
			Result      string `json:"result"`
			TaskTime    int64  `json:"task_time"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败：%v（%s）", err, w.Body.String())
	}
	if resp.Code != 200 || len(resp.Data) != 2 {
		t.Fatalf("响应异常：code=%d len=%d", resp.Code, len(resp.Data))
	}
	cmd := resp.Data[0]
	if cmd.Action != "执行命令" || cmd.Summary != "whoami" || cmd.TaskContent != "whoami" ||
		cmd.Username != "admin" || cmd.TaskTime != 1700000000 {
		t.Fatalf("命令任务字段不符：%+v", cmd)
	}
	up := resp.Data[1]
	if up.Action != "投递文件" || !strings.Contains(up.Summary, "tool.exe") {
		t.Fatalf("投递任务摘要不符：%+v", up)
	}
	if strings.Contains(up.Summary, "TOKEN") || strings.Contains(up.Summary, "1.2.3.4") {
		t.Fatalf("投递摘要泄露敏感字段：%+v", up)
	}
	if up.Username != "alice" || up.TaskContent == "" {
		t.Fatalf("既有字段丢失：%+v", up)
	}
}

// TestTaskSummaryLateralExec 覆盖 0xB8/0xB9 的摘要：可读且不含凭据/口令。
func TestTaskSummaryLateralExec(t *testing.T) {
	cases := []struct {
		taskType, content, wantAction, wantContains string
		forbid                                      string
	}{
		{"0xB8", "xtle1|psexec|10.0.0.9|pw:dXNlcg==|1.2.3.4:27003|/r|cred11234567890|leaf.exe|sha|svc1|full|e8e8|", "横向投递", "psexec → 10.0.0.9", "dXNlcg"},
		{"0xB8", "xtle1|psexec|10.0.0.9|pw:dXNlcg==|1.2.3.4:27003|/r|cred11234567890|leaf.exe|sha|svc1|full|e8e8|", "横向投递", "e8e8", "cred11234567890"},
		{"0xB8", "xtle1|bad", "横向投递", "内容格式异常", ""},
		{"0xB9", "make|RE9NXG9wcw==|cGFzcw==|", "令牌操纵", "make DOM\\ops", "cGFzcw"},
		{"0xB9", "steal|4321", "令牌操纵", "steal PID 4321", ""},
		{"0xB9", "revert", "令牌操纵", "revert", ""},
	}
	for _, tc := range cases {
		action, summary := taskSummary(tc.taskType, tc.content)
		if action != tc.wantAction {
			t.Fatalf("action = %q, want %q", action, tc.wantAction)
		}
		if !strings.Contains(summary, tc.wantContains) {
			t.Fatalf("summary %q 缺少 %q", summary, tc.wantContains)
		}
		if tc.forbid != "" && strings.Contains(summary, tc.forbid) {
			t.Fatalf("summary %q 泄露 %q", summary, tc.forbid)
		}
	}
}
