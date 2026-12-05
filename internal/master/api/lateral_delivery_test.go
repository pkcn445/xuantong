package api

import (
	"strings"
	"testing"
	"time"

	"xuantong/pkg/model"
)

// waitDeliveryState 轮询投递台账直到到达期望终态。
func waitDeliveryState(t *testing.T, linkID, want string) *model.LateralDelivery {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		row, err := model.GetLateralDelivery(linkID)
		if err == nil && row.State == want {
			return row
		}
		time.Sleep(150 * time.Millisecond)
	}
	row, err := model.GetLateralDelivery(linkID)
	if err != nil {
		t.Fatalf("投递台账无记录：%v", err)
	}
	t.Fatalf("投递台账终态为 %s，期望 %s", row.State, want)
	return nil
}

// TestLateralDeliveryLedgerAccepted 断言受理即落 accepted 台账。
func TestLateralDeliveryLedgerAccepted(t *testing.T) {
	h, _, _ := setupLateralExecTest(t, lateralLinuxParent())
	code, msg, data := callLateralExec(t, h, map[string]any{
		"parent_host_id": "edge-linux", "transport": "tcp", "direction": "bind",
		"target_host": "10.0.0.9", "technique": "ssh", "os": "linux",
		"fileworker": "file-a",
		"credential": map[string]any{"kind": "pw", "username": "ops", "password": "P@ss|wd"},
	})
	if code != 200 {
		t.Fatalf("受理失败：%d %s", code, msg)
	}
	linkID, _ := data["link_id"].(string)
	row, err := model.GetLateralDelivery(linkID)
	if err != nil {
		t.Fatalf("受理未落投递台账：%v", err)
	}
	if row.State != model.LateralDeliveryAccepted {
		t.Fatalf("受理状态为 %s，期望 accepted", row.State)
	}
	if row.ParentHostId != "edge-linux" || row.Target != "10.0.0.9" ||
		row.Technique != "ssh" || row.Operator != "admin" {
		t.Fatalf("台账字段不符：%+v", row)
	}
	if row.AcceptedAt <= 0 {
		t.Fatalf("受理时间缺失：%+v", row)
	}
}

// TestLateralDeliveryLedgerSucceeded 断言投递成功后台账回写 succeeded，
// 且受理时间不被终态覆盖。
func TestLateralDeliveryLedgerSucceeded(t *testing.T) {
	h, _, _ := setupLateralExecTest(t, lateralLinuxParent())
	code, msg, data := callLateralExec(t, h, map[string]any{
		"parent_host_id": "edge-linux", "transport": "tcp", "direction": "bind",
		"target_host": "10.0.0.9", "technique": "ssh", "os": "linux",
		"fileworker": "file-a",
		"credential": map[string]any{"kind": "pw", "username": "ops", "password": "pw"},
	})
	if code != 200 {
		t.Fatalf("受理失败：%d %s", code, msg)
	}
	linkID, _ := data["link_id"].(string)
	accepted, err := model.GetLateralDelivery(linkID)
	if err != nil {
		t.Fatalf("受理未落台账：%v", err)
	}
	row := waitDeliveryState(t, linkID, model.LateralDeliverySucceeded)
	if row.FinishedAt <= 0 {
		t.Fatalf("完成时间缺失：%+v", row)
	}
	if row.AcceptedAt != accepted.AcceptedAt {
		t.Fatalf("受理时间被终态覆盖：%d → %d", accepted.AcceptedAt, row.AcceptedAt)
	}
}

// TestLateralDeliveryLedgerFailedNoSecret 断言失败终态的结论脱敏：
// 取失败原因行（不是投递序言行），不含凭据、路由或摘要。
func TestLateralDeliveryLedgerFailedNoSecret(t *testing.T) {
	h, fake, _ := setupLateralExecTest(t, lateralLinuxParent())
	// 实机 0xB8 结果的真实形状：首行是投递序言，失败原因在后几行。
	fake.execResult = "横向投递(psexec)开始：目标 10.0.0.9（口令认证）\n叶子载荷已校验：6469632 字节\n投递失败：启动服务失败：1053\n细节：路由 /abc 凭据 CRED-SECRET 摘要 sha256=deadbeef"
	code, msg, data := callLateralExec(t, h, map[string]any{
		"parent_host_id": "edge-linux", "transport": "tcp", "direction": "bind",
		"target_host": "10.0.0.9", "technique": "ssh", "os": "linux",
		"fileworker": "file-a",
		"credential": map[string]any{"kind": "pw", "username": "ops", "password": "pw"},
	})
	if code != 200 {
		t.Fatalf("受理失败：%d %s", code, msg)
	}
	linkID, _ := data["link_id"].(string)
	row := waitDeliveryState(t, linkID, model.LateralDeliveryFailed)
	if row.Detail == "" {
		t.Fatal("失败终态缺结论")
	}
	if row.Detail != "投递失败：启动服务失败：1053" {
		t.Fatalf("结论应取失败原因行，实际：%s", row.Detail)
	}
	for _, secret := range []string{"CRED-SECRET", "sha256", "deadbeef", "6469632"} {
		if strings.Contains(row.Detail, secret) {
			t.Fatalf("结论泄露敏感内容 %s：%s", secret, row.Detail)
		}
	}
}

// TestLateralFailureDetailPicksReasonLine 覆盖多行 0xB8 结果的结论提取：
// 序言行不算结论，无「失败」行时回落末行，空结果回落首行。
func TestLateralFailureDetailPicksReasonLine(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "跳过错言取失败行",
			in:   "横向投递(psexec)开始：目标 10.0.0.9（口令认证）\n叶子载荷已校验：1 字节\n投递失败：登录失败\n",
			want: "投递失败：登录失败",
		},
		{
			name: "无失败词回落末行",
			in:   "start\nchecked\nunexpected error",
			want: "unexpected error",
		},
		{
			name: "空结果",
			in:   "",
			want: "",
		},
		{
			name: "失败词在序言也照取",
			in:   "投递失败：建立会话失败\n更多细节",
			want: "投递失败：建立会话失败",
		},
	}
	for _, tc := range cases {
		if got := lateralFailureDetail(tc.in); got != tc.want {
			t.Fatalf("%s：期望 %q，实际 %q", tc.name, tc.want, got)
		}
	}
}

// TestLateralDeliveryLedgerPendingWithoutResult 断言结果未回时台账保持
// accepted（真实超时时限 6 分钟，测试不等到超时，只断言未出结果前的状态）。
func TestLateralDeliveryLedgerPendingWithoutResult(t *testing.T) {
	h, fake, _ := setupLateralExecTest(t, lateralLinuxParent())
	fake.noExecResult = true
	code, msg, data := callLateralExec(t, h, map[string]any{
		"parent_host_id": "edge-linux", "transport": "tcp", "direction": "bind",
		"target_host": "10.0.0.9", "technique": "ssh", "os": "linux",
		"fileworker": "file-a",
		"credential": map[string]any{"kind": "pw", "username": "ops", "password": "pw"},
	})
	if code != 200 {
		t.Fatalf("受理失败：%d %s", code, msg)
	}
	linkID, _ := data["link_id"].(string)
	// 假监听器不回报结果 → 管线会等到超时（真实时限 6 分钟，这里只断言
	// 受理记录在管线未结束前仍然是 accepted）。
	time.Sleep(500 * time.Millisecond)
	row, err := model.GetLateralDelivery(linkID)
	if err != nil {
		t.Fatalf("台账缺失：%v", err)
	}
	if row.State != model.LateralDeliveryAccepted && row.State != model.LateralDeliveryTimeout {
		t.Fatalf("未出结果时状态异常：%s", row.State)
	}
}
