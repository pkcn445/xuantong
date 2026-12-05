package model

import (
	"strings"
	"testing"
	"time"

	"xuantong/sdk/util"
)

// TestUserOptLogSchema 断言 AutoMigrate 为执行日志补齐新列。
func TestUserOptLogSchema(t *testing.T) {
	db := setupStatDB(t)
	var cols []struct {
		Name string
	}
	if err := db.Raw("PRAGMA table_info(user_opt_log)").Scan(&cols).Error; err != nil {
		t.Fatalf("读取表结构失败：%v", err)
	}
	got := map[string]bool{}
	for _, c := range cols {
		got[c.Name] = true
	}
	for _, want := range []string{
		"id", "username", "ip", "action", "target_type", "target_id",
		"target_name", "content", "result", "message", "user_opt_log_time",
	} {
		if !got[want] {
			t.Fatalf("user_opt_log 缺少列 %q，实际列：%v", want, cols)
		}
	}
}

// TestAuditLogWritesFullRecord 断言统一写入口落全字段并使用给定时间。
func TestAuditLogWritesFullRecord(t *testing.T) {
	setupStatDB(t)
	AuditLog(AuditRecord{
		Username: "admin", Ip: "10.0.0.5", Action: AuditActionCmd,
		TargetType: "host", TargetId: "host-1", TargetName: "WIN-01",
		Content: "whoami", Result: "true", Message: "下达任务成功", Time: 1700000000,
	})

	var row UserOptLog
	if err := DB.Where("action = ?", AuditActionCmd).Take(&row).Error; err != nil {
		t.Fatalf("读取执行日志失败：%v", err)
	}
	if row.Username != "admin" || row.Ip != "10.0.0.5" || row.TargetId != "host-1" ||
		row.TargetName != "WIN-01" || row.Content != "whoami" ||
		row.Result != "true" || row.Message != "下达任务成功" || row.UserOptLogTime != 1700000000 {
		t.Fatalf("字段不符：%+v", row)
	}
	if row.Id == "" {
		t.Fatal("执行日志缺少主键")
	}
}

// TestAuditLogDefaultsTimeAndTruncates 断言缺省时间与详情截断。
func TestAuditLogDefaultsTimeAndTruncates(t *testing.T) {
	setupStatDB(t)
	before := time.Now().Unix()
	AuditLog(AuditRecord{Username: "admin", Action: AuditActionCmd, Content: strings.Repeat("a", auditContentMaxRunes+10)})
	var row UserOptLog
	if err := DB.Where("action = ?", AuditActionCmd).Take(&row).Error; err != nil {
		t.Fatalf("读取执行日志失败：%v", err)
	}
	if row.UserOptLogTime < before {
		t.Fatalf("缺省时间未取当前时间：%d < %d", row.UserOptLogTime, before)
	}
	if n := len([]rune(row.Content)); n != auditContentMaxRunes+1 {
		t.Fatalf("详情截断长度 = %d，期望 %d", n, auditContentMaxRunes+1)
	}
}

// TestQueryAuditLogsFiltersAndPaging 覆盖用户/动作/关键字/时间过滤与分页。
func TestQueryAuditLogsFiltersAndPaging(t *testing.T) {
	setupStatDB(t)
	seed := []AuditRecord{
		{Username: "admin", Action: AuditActionCmd, TargetId: "host-1", Content: "whoami", Result: "true", Time: 1000},
		{Username: "admin", Action: AuditActionUploadHost, TargetId: "host-1", Content: "tool.exe → C:\\Temp", Result: "true", Time: 2000},
		{Username: "alice", Action: AuditActionCmd, TargetId: "host-2", Content: "ipconfig", Result: "false", Time: 3000},
		{Username: "alice", Action: AuditActionTrojanCreate, TargetName: "Windows/amd64", Content: "生成后门", Result: "true", Time: 4000},
		{Username: "bob", Action: AuditActionWorkerAdd, TargetId: "10.0.0.9:7910", Content: "添加节点", Result: "true", Time: 5000},
	}
	for _, rec := range seed {
		AuditLog(rec)
	}
	// 历史行：旧版直接写表，没有 action/target。
	legacy := UserOptLog{Id: util.CreateUUID(), Username: "admin", Content: "退出登录", Result: "true", UserOptLogTime: 500}
	if err := DB.Create(&legacy).Error; err != nil {
		t.Fatalf("写入历史行失败：%v", err)
	}

	page, err := QueryAuditLogs(AuditQuery{})
	if err != nil {
		t.Fatalf("查询失败：%v", err)
	}
	if page.Total != 6 || len(page.Items) != 6 {
		t.Fatalf("全量 total=%d len=%d，期望 6", page.Total, len(page.Items))
	}
	if page.Items[0].UserOptLogTime != 5000 {
		t.Fatalf("未按时间倒序：首条时间 %d", page.Items[0].UserOptLogTime)
	}

	page, err = QueryAuditLogs(AuditQuery{Username: "alice"})
	if err != nil || page.Total != 2 {
		t.Fatalf("按用户过滤异常：total=%d err=%v", page.Total, err)
	}
	page, _ = QueryAuditLogs(AuditQuery{Action: AuditActionCmd})
	if page.Total != 2 {
		t.Fatalf("按动作过滤异常：total=%d", page.Total)
	}
	page, _ = QueryAuditLogs(AuditQuery{Keyword: "host-1"})
	if page.Total != 2 {
		t.Fatalf("按关键字过滤异常：total=%d", page.Total)
	}
	page, _ = QueryAuditLogs(AuditQuery{Start: 2000, End: 4000})
	if page.Total != 3 {
		t.Fatalf("按时间过滤异常：total=%d", page.Total)
	}
	page, _ = QueryAuditLogs(AuditQuery{Page: 2, PageSize: 2})
	if page.Total != 6 || len(page.Items) != 2 || page.Items[0].UserOptLogTime != 3000 {
		t.Fatalf("分页异常：total=%d items=%+v", page.Total, page.Items)
	}
	page, _ = QueryAuditLogs(AuditQuery{Keyword: "退出登录"})
	if page.Total != 1 || page.Items[0].Action != "" {
		t.Fatalf("历史行查询异常：%+v", page.Items)
	}
}

// TestClearAuditLogsKeepsTombstone 断言清空只留下管理员墓碑。
func TestClearAuditLogsKeepsTombstone(t *testing.T) {
	setupStatDB(t)
	AuditLog(AuditRecord{Username: "admin", Action: AuditActionCmd, Content: "whoami", Result: "true", Time: 1000})
	AuditLog(AuditRecord{Username: "alice", Action: AuditActionCmd, Content: "id", Result: "true", Time: 2000})

	if err := ClearAuditLogs("admin", "10.0.0.5"); err != nil {
		t.Fatalf("清空执行日志失败：%v", err)
	}
	var rows []UserOptLog
	if err := DB.Find(&rows).Error; err != nil {
		t.Fatalf("读取清空后的日志失败：%v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("清空后应只剩墓碑，实际 %d 条", len(rows))
	}
	row := rows[0]
	if row.Action != AuditActionLogClear || row.Username != "admin" || row.Ip != "10.0.0.5" || row.Result != "true" {
		t.Fatalf("墓碑字段不符：%+v", row)
	}
}
