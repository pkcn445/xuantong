package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/pkg/config"
	"xuantong/pkg/model"
)

func setupMCPHandler(t *testing.T) *Handler {
	t.Helper()
	h := setupAPITest(t)
	h.Cfg = &config.Config{Keys: config.Keys{SecureKey: apiSecureKey}}
	if _, err := h.NewMcpServer("test"); err != nil {
		t.Fatalf("装配 MCP 服务失败：%v", err)
	}
	return h
}

func callMCPHandler(t *testing.T, h *Handler, username string, handler gin.HandlerFunc, body map[string]any) (int, string, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/mcp/x", bytes.NewReader(raw))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("username", username)
	c.Set("role", "")
	handler(c)

	var resp struct {
		Code    int            `json:"code"`
		Message string         `json:"message"`
		Data    map[string]any `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return resp.Code, resp.Message, resp.Data
}

func TestMcpKeyAddListAndDelete(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupMCPHandler(t)

	code, _, data := callMCPHandler(t, h, "admin", h.McpKeyAdd, map[string]any{"remark": "测试 key"})
	if code != 200 {
		t.Fatalf("创建 key 失败：%d", code)
	}
	plain, _ := data["key"].(string)
	if len(plain) != 16 {
		t.Fatalf("key 长度应为 16，实际 %d（%q）", len(plain), plain)
	}
	id, _ := data["id"].(string)
	if id == "" || data["bound_username"] != "admin" {
		t.Fatalf("创建响应不完整：%+v", data)
	}

	// 落库必须是密文，且不能等于明文。
	k, err := model.GetMcpKey(id)
	if err != nil {
		t.Fatalf("读取 key 失败：%v", err)
	}
	if k.KeyCipher == "" || k.KeyCipher == plain || strings.Contains(k.KeyCipher, plain) {
		t.Fatal("key 未以密文落库")
	}

	// 列表不回显明文。
	code, _, data = callMCPHandler(t, h, "admin", h.McpKeyList, nil)
	if code != 200 {
		t.Fatalf("列表失败：%d", code)
	}
	raw, _ := json.Marshal(data)
	if strings.Contains(string(raw), plain) {
		t.Fatal("列表响应回显了 key 明文")
	}

	// 审计记录不含明文。
	logs, _ := model.QueryAuditLogs(model.AuditQuery{Page: 1, PageSize: 50})
	for _, item := range logs.Items {
		if strings.Contains(item.Content, plain) || strings.Contains(item.Message, plain) {
			t.Fatal("执行日志泄露了 key 明文")
		}
	}

	// 移除后 key 不再可用。
	code, _, _ = callMCPHandler(t, h, "admin", h.McpKeyDel, map[string]any{"id": id})
	if code != 200 {
		t.Fatalf("删除 key 失败：%d", code)
	}
	if _, err := model.GetMcpKey(id); err == nil {
		t.Fatal("key 未被删除")
	}
}

func TestMcpApprovalDecideNeedsBusinessPerm(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupMCPHandler(t)

	a := &model.McpApproval{
		Id: "ap-1", KeyId: "k1", BoundUsername: "operator1", OpId: "host.remove",
		ArgsJSON: `{"host_id":"h1"}`, Status: model.McpApprovalPending,
		RequestedAt: time.Now().Unix(), ExpiresAt: time.Now().Add(10 * time.Minute).Unix(),
	}
	if err := model.CreateMcpApproval(a); err != nil {
		t.Fatalf("创建审批失败：%v", err)
	}

	// operator 有 mcp:op，但没有 host:danger —— 底层业务权限复核应拒绝。
	code, msg, _ := callMCPHandler(t, h, "operator1", h.McpApprovalDecide,
		map[string]any{"id": a.Id, "decision": "approve"})
	if code != 403 {
		t.Fatalf("缺少业务权限应返回 403，实际 %d（%s）", code, msg)
	}
	got, _ := model.GetMcpApproval(a.Id)
	if got.Status != model.McpApprovalPending {
		t.Fatalf("记录状态不应改变：%s", got.Status)
	}

	// admin 拒绝：不执行、状态变为 rejected。
	code, msg, data := callMCPHandler(t, h, "admin", h.McpApprovalDecide,
		map[string]any{"id": a.Id, "decision": "reject", "message": "测试拒绝"})
	if code != 200 {
		t.Fatalf("拒绝失败：%d（%s）", code, msg)
	}
	if data["status"] != model.McpApprovalRejected {
		t.Fatalf("拒绝后状态不正确：%+v", data)
	}

	// 已处理记录再次处理会被拒绝。
	code, _, _ = callMCPHandler(t, h, "admin", h.McpApprovalDecide,
		map[string]any{"id": a.Id, "decision": "reject"})
	if code == 200 {
		t.Fatal("已处理记录不应能再次处理")
	}
}

func TestMcpStatusAndSetting(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupMCPHandler(t)

	code, _, data := callMCPHandler(t, h, "admin", h.McpStatus, nil)
	if code != 200 {
		t.Fatalf("查询状态失败：%d", code)
	}
	if data["enabled"] != false {
		t.Fatalf("缺省应为关闭：%+v", data)
	}

	code, _, _ = callMCPHandler(t, h, "admin", h.McpSettingUpdate,
		map[string]any{"enabled": true, "approval_ttl_seconds": 120})
	if code != 200 {
		t.Fatalf("开启服务失败：%d", code)
	}
	code, _, data = callMCPHandler(t, h, "admin", h.McpStatus, nil)
	if data["enabled"] != true || data["approval_ttl_seconds"].(float64) != 120 {
		t.Fatalf("服务开关未生效：%+v", data)
	}

	// 执行日志出现服务开关记录。
	logs, _ := model.QueryAuditLogs(model.AuditQuery{Page: 1, PageSize: 50, Action: model.AuditActionMcpServiceToggle})
	if len(logs.Items) == 0 {
		t.Fatal("服务开关未写入执行日志")
	}
}

// TestMcpSettingPartialUpdateKeepsPatterns 断言不带 danger_patterns 的保存
// 不清空已配置的追加模式：部分更新不许顺手清掉操作员配的规则。
func TestMcpSettingPartialUpdateKeepsPatterns(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupMCPHandler(t)

	pattern := `mysqldump\s+--all-databases`
	code, msg, _ := callMCPHandler(t, h, "admin", h.McpSettingUpdate,
		map[string]any{"enabled": true, "approval_ttl_seconds": 600, "danger_patterns": []string{pattern}})
	if code != 200 {
		t.Fatalf("保存追加模式失败：%d（%s）", code, msg)
	}

	// 只改 TTL：追加模式必须原样保留。
	code, msg, _ = callMCPHandler(t, h, "admin", h.McpSettingUpdate,
		map[string]any{"enabled": true, "approval_ttl_seconds": 900})
	if code != 200 {
		t.Fatalf("改 TTL 失败：%d（%s）", code, msg)
	}
	list, err := model.DangerPatternList()
	if err != nil {
		t.Fatalf("读取追加模式失败：%v", err)
	}
	if len(list) != 1 || list[0] != pattern {
		t.Fatalf("部分更新清空了追加模式：%v", list)
	}

	// 显式传空数组表示清空——但清空是破坏性动作，需要显式确认。
	// 不带确认标志必须被拒，既有清单保持不变。
	code, msg, _ = callMCPHandler(t, h, "admin", h.McpSettingUpdate,
		map[string]any{"enabled": true, "approval_ttl_seconds": 900, "danger_patterns": []string{}})
	if code != 400 {
		t.Fatalf("未确认的清空应被拒绝，实际 %d（%s）", code, msg)
	}
	list, _ = model.DangerPatternList()
	if len(list) != 1 || list[0] != pattern {
		t.Fatalf("被拒的清空改动了追加模式：%v", list)
	}

	// 带确认标志才执行清空。
	code, msg, _ = callMCPHandler(t, h, "admin", h.McpSettingUpdate,
		map[string]any{"enabled": true, "approval_ttl_seconds": 900, "danger_patterns": []string{}, "confirm_clear": true})
	if code != 200 {
		t.Fatalf("确认后的清空失败：%d（%s）", code, msg)
	}
	list, _ = model.DangerPatternList()
	if len(list) != 0 {
		t.Fatalf("显式清空后仍有追加模式：%v", list)
	}
}

func TestMcpCallStatsEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupMCPHandler(t)

	today := time.Now().Format("2006-01-02")
	_ = model.RecordMcpCallStat(today, "host.cmd", model.McpCallOutcomeSuccess)
	_ = model.RecordMcpCallStat(today, "host.cmd", model.McpCallOutcomeSuccess)
	_ = model.RecordMcpCallStat(today, "host.cmd", model.McpCallOutcomeFailure)
	_ = model.RecordMcpCallStat(today, "host.remove", model.McpCallOutcomeIntercept)

	code, msg, data := callMCPHandler(t, h, "admin", h.McpCallStats, map[string]any{"days": 7})
	if code != 200 {
		t.Fatalf("查询调用统计失败：%d（%s）", code, msg)
	}
	if data["total"].(float64) != 4 {
		t.Fatalf("总调用数应为 4，实际 %v", data["total"])
	}
	if data["success"].(float64) != 2 || data["failure"].(float64) != 1 || data["intercept"].(float64) != 1 {
		t.Fatalf("累计计数不符：%+v", data)
	}
	// 成功率 = 成功 / (成功 + 失败) = 2/3 ≈ 66.7
	if rate := data["success_rate"].(float64); rate < 66.6 || rate > 66.8 {
		t.Fatalf("成功率应为 66.7，实际 %v", rate)
	}

	// 趋势按天对齐：7 天窗口，最后一天是今天。
	trend, _ := data["trend"].(map[string]any)
	days, _ := trend["days"].([]any)
	if len(days) != 7 {
		t.Fatalf("趋势应有 7 天，实际 %d", len(days))
	}
	success, _ := trend["success"].([]any)
	failure, _ := trend["failure"].([]any)
	intercept, _ := trend["intercept"].([]any)
	if len(success) != 7 || len(failure) != 7 || len(intercept) != 7 {
		t.Fatalf("趋势序列长度不符：%+v", trend)
	}
	if success[6].(float64) != 2 || failure[6].(float64) != 1 || intercept[6].(float64) != 1 {
		t.Fatalf("今日趋势值不符：%+v", trend)
	}
	// 缺失日期补 0。
	for i := 0; i < 6; i++ {
		if success[i].(float64) != 0 {
			t.Fatalf("缺失日期应补 0，实际 %v", success[i])
		}
	}

	todayStat, _ := data["today"].(map[string]any)
	if todayStat["total"].(float64) != 4 {
		t.Fatalf("当日计数不符：%+v", todayStat)
	}

	// 操作明细按总调用数降序。
	ops, _ := data["ops"].([]any)
	if len(ops) != 2 {
		t.Fatalf("应有 2 条操作明细，实际 %d：%+v", len(ops), ops)
	}
	first, _ := ops[0].(map[string]any)
	if first["op_id"] != "host.cmd" || first["total"].(float64) != 3 {
		t.Fatalf("操作明细排序不符：%+v", first)
	}

	// 窗口上限 30 天，非法值回落缺省 7 天。
	code, _, data = callMCPHandler(t, h, "admin", h.McpCallStats, map[string]any{"days": 100})
	if code != 200 || data["days"].(float64) != 30 {
		t.Fatalf("窗口应被裁剪到 30 天：%+v", data["days"])
	}
	code, _, data = callMCPHandler(t, h, "admin", h.McpCallStats, map[string]any{"days": -5})
	if code != 200 || data["days"].(float64) != 7 {
		t.Fatalf("非法窗口应回落缺省 7 天：%+v", data["days"])
	}
}
