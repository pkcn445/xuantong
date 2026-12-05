package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/pkg/model"
)

type optLogResp struct {
	Code int `json:"code"`
	Data struct {
		Total int64 `json:"total"`
		Items []struct {
			Id             string `json:"id"`
			Username       string `json:"username"`
			Action         string `json:"action"`
			ActionLabel    string `json:"action_label"`
			TargetId       string `json:"target_id"`
			Result         string `json:"result"`
			UserOptLogTime int64  `json:"user_opt_log_time"`
		} `json:"items"`
		Actions []struct {
			Value string `json:"value"`
			Label string `json:"label"`
		} `json:"actions"`
	} `json:"data"`
}

func callOptLogList(t *testing.T, h *Handler, body string) optLogResp {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/user/optlog", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	h.OptLogList(c)
	var resp optLogResp
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败：%v（%s）", err, w.Body.String())
	}
	return resp
}

func callOptLogClear(h *Handler, username, role string) int {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/user/optlog/clear", nil)
	c.Set("username", username)
	c.Set("role", role)
	h.OptLogClear(c)
	var resp struct {
		Code int `json:"code"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return resp.Code
}

// TestOptLogListPagingAndFilters 覆盖分页、筛选与「普通操作员可读」。
func TestOptLogListPagingAndFilters(t *testing.T) {
	h := setupAuditTest(t)
	seed := []model.AuditRecord{
		{Username: "admin", Action: model.AuditActionCmd, TargetType: "host", TargetId: "host-1", Content: "whoami", Result: "true", Time: 1000},
		{Username: "alice", Action: model.AuditActionUploadHost, TargetType: "host", TargetId: "host-1", Content: "tool.exe → C:\\Temp", Result: "true", Time: 2000},
		{Username: "alice", Action: model.AuditActionWorkerAdd, TargetType: "worker", TargetId: "10.0.0.9:7910", Content: "添加节点", Result: "false", Time: 3000},
	}
	for _, rec := range seed {
		model.AuditLog(rec)
	}

	resp := callOptLogList(t, h, `{"page":1,"page_size":2}`)
	if resp.Code != 200 || resp.Data.Total != 3 || len(resp.Data.Items) != 2 {
		t.Fatalf("分页异常：code=%d total=%d len=%d", resp.Code, resp.Data.Total, len(resp.Data.Items))
	}
	if resp.Data.Items[0].Action != model.AuditActionWorkerAdd || resp.Data.Items[0].ActionLabel != "添加节点" {
		t.Fatalf("未按时间倒序或标签缺失：%+v", resp.Data.Items[0])
	}
	if len(resp.Data.Actions) == 0 {
		t.Fatal("响应缺少动作类型列表")
	}

	resp = callOptLogList(t, h, `{"username":"alice"}`)
	if resp.Data.Total != 2 {
		t.Fatalf("按用户筛选异常：total=%d", resp.Data.Total)
	}
	resp = callOptLogList(t, h, `{"action":"cmd"}`)
	if resp.Data.Total != 1 || resp.Data.Items[0].ActionLabel != "后门指令" {
		t.Fatalf("按动作筛选异常：%+v", resp.Data)
	}
	resp = callOptLogList(t, h, `{"keyword":"host-1"}`)
	if resp.Data.Total != 2 {
		t.Fatalf("按关键字筛选异常：total=%d", resp.Data.Total)
	}
	resp = callOptLogList(t, h, `{"start":2000,"end":3000}`)
	if resp.Data.Total != 2 {
		t.Fatalf("按时间筛选异常：total=%d", resp.Data.Total)
	}
}

// TestOptLogClearPermissionAndTombstone 覆盖清空权限与墓碑留痕。
func TestOptLogClearPermissionAndTombstone(t *testing.T) {
	h := setupAuditTest(t)
	model.AuditLog(model.AuditRecord{Username: "admin", Action: model.AuditActionCmd, Content: "whoami", Result: "true", Time: 1000})
	model.AuditLog(model.AuditRecord{Username: "alice", Action: model.AuditActionCmd, Content: "id", Result: "true", Time: 2000})

	if code := callOptLogClear(h, "alice", "user"); code != 403 {
		t.Fatalf("普通操作员清空应返回 400，实际 %d", code)
	}
	resp := callOptLogList(t, h, `{}`)
	if resp.Data.Total != 2 {
		t.Fatalf("普通操作员清空不应删除记录，实际 total=%d", resp.Data.Total)
	}

	if code := callOptLogClear(h, "admin", "admin"); code != 200 {
		t.Fatalf("管理员清空应成功，实际 %d", code)
	}
	resp = callOptLogList(t, h, `{}`)
	if resp.Data.Total != 1 {
		t.Fatalf("清空后应只剩墓碑，实际 total=%d", resp.Data.Total)
	}
	row := resp.Data.Items[0]
	if row.Action != model.AuditActionLogClear || row.Username != "admin" || row.Result != "true" {
		t.Fatalf("墓碑字段不符：%+v", row)
	}
}
