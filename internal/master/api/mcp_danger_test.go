package api

import (
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/pkg/model"
)

// dangerView 从接口响应里取出危险模式清单视图。
func dangerView(t *testing.T, data map[string]any) map[string]any {
	t.Helper()
	if data == nil {
		t.Fatalf("响应缺少 data")
	}
	return data
}

// dangerPatternsFrom 取出响应里的追加清单正文。
func dangerPatternsFrom(t *testing.T, data map[string]any) []string {
	t.Helper()
	raw, ok := data["patterns"].([]any)
	if !ok {
		t.Fatalf("响应缺少 patterns：%+v", data)
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		entry, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("清单条目格式不正确：%+v", item)
		}
		out = append(out, entry["pattern"].(string))
	}
	return out
}

// TestMcpDangerEndpointsRoundTrip 断言按条追加、按条删除的往返，并确认响应
// 只带清单本身，不带任何凭据。
func TestMcpDangerEndpointsRoundTrip(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupMCPHandler(t)

	pattern := `mysqldump\s+--all-databases`
	code, msg, data := callMCPHandler(t, h, "admin", h.McpDangerPatternAdd,
		map[string]any{"pattern": pattern})
	if code != 200 {
		t.Fatalf("追加模式失败：%d（%s）", code, msg)
	}
	got := dangerPatternsFrom(t, dangerView(t, data))
	if len(got) != 1 || got[0] != pattern {
		t.Fatalf("追加后清单不正确：%v", got)
	}
	if int(data["extra_count"].(float64)) != 1 {
		t.Fatalf("追加条数不正确：%+v", data["extra_count"])
	}

	// 清单接口能读回同一条。
	code, msg, data = callMCPHandler(t, h, "admin", h.McpDangerPatternList, map[string]any{})
	if code != 200 {
		t.Fatalf("读取清单失败：%d（%s）", code, msg)
	}
	got = dangerPatternsFrom(t, dangerView(t, data))
	if len(got) != 1 || got[0] != pattern {
		t.Fatalf("清单接口读回的内容不正确：%v", got)
	}
	if int(data["builtin_count"].(float64)) != builtinDangerPatternCount() {
		t.Fatalf("内置条数与代码常量不一致：%v", data["builtin_count"])
	}

	// 删除。
	code, msg, data = callMCPHandler(t, h, "admin", h.McpDangerPatternDel,
		map[string]any{"pattern": pattern})
	if code != 200 {
		t.Fatalf("删除模式失败：%d（%s）", code, msg)
	}
	got = dangerPatternsFrom(t, dangerView(t, data))
	if len(got) != 0 {
		t.Fatalf("删除后清单仍有内容：%v", got)
	}
}

// TestMcpDangerAddRejectsInvalidAndDuplicate 断言非法正则、重复模式、空串
// 都被拒绝，且既有清单不变。
func TestMcpDangerAddRejectsInvalidAndDuplicate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupMCPHandler(t)

	pattern := `shutdown`
	code, _, data := callMCPHandler(t, h, "admin", h.McpDangerPatternAdd,
		map[string]any{"pattern": pattern})
	if code != 200 {
		t.Fatalf("追加模式失败：%d", code)
	}

	// 重复。
	code, msg, _ := callMCPHandler(t, h, "admin", h.McpDangerPatternAdd,
		map[string]any{"pattern": pattern})
	if code != 400 || !strings.Contains(msg, "已存在") {
		t.Fatalf("重复追加应被拒绝：%d（%s）", code, msg)
	}
	// 非法正则。
	code, msg, _ = callMCPHandler(t, h, "admin", h.McpDangerPatternAdd,
		map[string]any{"pattern": "([unclosed"})
	if code != 400 {
		t.Fatalf("非法正则应被拒绝：%d（%s）", code, msg)
	}
	// 空串。
	code, _, _ = callMCPHandler(t, h, "admin", h.McpDangerPatternAdd,
		map[string]any{"pattern": "   "})
	if code != 400 {
		t.Fatalf("空模式应被拒绝：%d", code)
	}

	_, _, data = callMCPHandler(t, h, "admin", h.McpDangerPatternList, map[string]any{})
	got := dangerPatternsFrom(t, dangerView(t, data))
	if len(got) != 1 || got[0] != pattern {
		t.Fatalf("被拒的追加改动了清单：%v", got)
	}
}

// TestMcpDangerDelMissing 断言删除不存在的模式被拒绝。
func TestMcpDangerDelMissing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupMCPHandler(t)

	code, msg, _ := callMCPHandler(t, h, "admin", h.McpDangerPatternDel,
		map[string]any{"pattern": "not-there"})
	if code != 400 || !strings.Contains(msg, "不存在") {
		t.Fatalf("删除不存在的模式应被拒绝：%d（%s）", code, msg)
	}
}

// TestMcpDangerSaveReplacesAndDedupes 断言整表替换：覆盖、去重、逐条报位置。
func TestMcpDangerSaveReplacesAndDedupes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupMCPHandler(t)

	code, msg, _ := callMCPHandler(t, h, "admin", h.McpDangerPatternSave,
		map[string]any{"patterns": []string{"shutdown", "shutdown", "  ", "rm -rf"}})
	if code != 200 {
		t.Fatalf("整表保存失败：%d（%s）", code, msg)
	}
	_, _, data := callMCPHandler(t, h, "admin", h.McpDangerPatternList, map[string]any{})
	got := dangerPatternsFrom(t, dangerView(t, data))
	if len(got) != 2 || got[0] != "shutdown" || got[1] != "rm -rf" {
		t.Fatalf("整表保存后清单不正确：%v", got)
	}

	// 非法正则：拒绝并指出条目位置，既有清单不变。
	code, msg, _ = callMCPHandler(t, h, "admin", h.McpDangerPatternSave,
		map[string]any{"patterns": []string{"shutdown", "([unclosed"}})
	if code != 400 {
		t.Fatalf("非法清单应被拒绝：%d（%s）", code, msg)
	}
	_, _, data = callMCPHandler(t, h, "admin", h.McpDangerPatternList, map[string]any{})
	got = dangerPatternsFrom(t, dangerView(t, data))
	if len(got) != 2 {
		t.Fatalf("被拒的整表保存改动了清单：%v", got)
	}
}

// TestMcpDangerSaveClearNeedsConfirm 断言清空清单需要显式确认。
func TestMcpDangerSaveClearNeedsConfirm(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupMCPHandler(t)

	code, msg, _ := callMCPHandler(t, h, "admin", h.McpDangerPatternSave,
		map[string]any{"patterns": []string{"shutdown"}})
	if code != 200 {
		t.Fatalf("整表保存失败：%d（%s）", code, msg)
	}
	code, msg, _ = callMCPHandler(t, h, "admin", h.McpDangerPatternSave,
		map[string]any{"patterns": []string{}})
	if code != 400 || !strings.Contains(msg, "确认") {
		t.Fatalf("未确认的清空应被拒绝：%d（%s）", code, msg)
	}
	_, _, data := callMCPHandler(t, h, "admin", h.McpDangerPatternList, map[string]any{})
	if got := dangerPatternsFrom(t, dangerView(t, data)); len(got) != 1 {
		t.Fatalf("被拒的清空改动了清单：%v", got)
	}
	code, msg, _ = callMCPHandler(t, h, "admin", h.McpDangerPatternSave,
		map[string]any{"patterns": []string{}, "confirm_clear": true})
	if code != 200 {
		t.Fatalf("确认后的清空失败：%d（%s）", code, msg)
	}
	_, _, data = callMCPHandler(t, h, "admin", h.McpDangerPatternList, map[string]any{})
	if got := dangerPatternsFrom(t, dangerView(t, data)); len(got) != 0 {
		t.Fatalf("确认后清单未清空：%v", got)
	}
}

// TestMcpStatusOmitsDangerPatterns 断言状态接口不再返回清单正文，但计数仍在。
func TestMcpStatusOmitsDangerPatterns(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupMCPHandler(t)

	code, _, _ := callMCPHandler(t, h, "admin", h.McpDangerPatternAdd,
		map[string]any{"pattern": "shutdown"})
	if code != 200 {
		t.Fatalf("追加模式失败：%d", code)
	}
	code, msg, data := callMCPHandler(t, h, "admin", h.McpStatus, map[string]any{})
	if code != 200 {
		t.Fatalf("读取状态失败：%d（%s）", code, msg)
	}
	if _, ok := data["danger_patterns"]; ok {
		t.Fatalf("状态接口不应返回清单正文：%+v", data)
	}
	if int(data["danger_pattern_count"].(float64)) != builtinDangerPatternCount()+1 {
		t.Fatalf("生效条数不正确：%v", data["danger_pattern_count"])
	}
	if int(data["builtin_pattern_count"].(float64)) != builtinDangerPatternCount() {
		t.Fatalf("内置条数不正确：%v", data["builtin_pattern_count"])
	}
}

// TestMcpStatusSurvivesCorruptList 断言清单损坏时状态接口照常返回。
func TestMcpStatusSurvivesCorruptList(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupMCPHandler(t)

	if err := model.SaveMcpSetting(true, 600, nil, "admin"); err != nil {
		t.Fatalf("保存配置失败：%v", err)
	}
	if err := model.DB.Model(&model.McpSetting{}).Where("id = ?", 1).
		Update("danger_patterns", "not-json").Error; err != nil {
		t.Fatalf("写入坏清单失败：%v", err)
	}
	code, msg, data := callMCPHandler(t, h, "admin", h.McpStatus, map[string]any{})
	if code != 200 {
		t.Fatalf("清单损坏时状态接口仍应成功：%d（%s）", code, msg)
	}
	if _, ok := data["danger_patterns"]; ok {
		t.Fatalf("状态接口不应返回清单正文：%+v", data)
	}
}

// TestMcpDangerBuiltinListShape 断言内置清单只读且每条带原因与正则。
func TestMcpDangerBuiltinListShape(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupMCPHandler(t)

	code, msg, data := callMCPHandler(t, h, "admin", h.McpDangerBuiltinList, map[string]any{})
	if code != 200 {
		t.Fatalf("读取内置清单失败：%d（%s）", code, msg)
	}
	items, ok := data["builtin"].([]any)
	if !ok {
		t.Fatalf("响应缺少 builtin：%+v", data)
	}
	if len(items) != builtinDangerPatternCount() {
		t.Fatalf("内置条数与代码常量不一致：%d", len(items))
	}
	first := items[0].(map[string]any)
	if first["reason"].(string) == "" || first["pattern"].(string) == "" {
		t.Fatalf("内置条目缺少原因或正则：%+v", first)
	}
}

// TestMcpDangerAuditWritten 断言危险模式的变更写执行日志。
func TestMcpDangerAuditWritten(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupMCPHandler(t)

	pattern := `mysqldump\s+--all-databases`
	if code, _, _ := callMCPHandler(t, h, "admin", h.McpDangerPatternAdd,
		map[string]any{"pattern": pattern}); code != 200 {
		t.Fatalf("追加模式失败：%d", code)
	}
	if code, _, _ := callMCPHandler(t, h, "admin", h.McpDangerPatternDel,
		map[string]any{"pattern": pattern}); code != 200 {
		t.Fatalf("删除模式失败：%d", code)
	}
	page, err := model.QueryAuditLogs(model.AuditQuery{
		Action: model.AuditActionMcpDangerAdd, Page: 1, PageSize: 20,
	})
	if err != nil {
		t.Fatalf("查询执行日志失败：%v", err)
	}
	if len(page.Items) == 0 {
		t.Fatal("追加动作未写执行日志")
	}
	found := false
	for _, l := range page.Items {
		if strings.Contains(l.Content, pattern) {
			found = true
		}
	}
	if !found {
		t.Fatalf("执行日志未记录所涉模式：%+v", page.Items)
	}
}
