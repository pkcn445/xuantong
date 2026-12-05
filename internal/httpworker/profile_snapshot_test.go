package httpworker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xuantong/internal/httpworker/localcfg"
	"xuantong/pkg/beaconprofile"
	"xuantong/pkg/model"
)

// profileLogPath 是塑形配置相关系统日志的落点。
const profileLogPath = "/http_bind_worker/profile"

// 塑形配置由部署者在监听器本地配置里维护，改动只在重启后生效。
// 对称字段变更会让存量载荷失联——启动时要把它点明，替代旧的远程下发确认流程。
func TestRecordProfileSnapshotWarnsOnSymmetricChange(t *testing.T) {
	initProfileLogDB(t)
	path := filepath.Join(t.TempDir(), "http_bind_worker.json")

	cfg := &localcfg.Config{}
	cfg.Profile = beaconprofile.Default()
	cfg.Profile.Normalize()

	// 首次启动：没有旧快照可比对，不告警。
	recordProfileSnapshot(cfg, path)
	if cfg.ProfileApplied == nil {
		t.Fatal("首次启动后应记录生效快照")
	}

	// 对称字段（信封字段名）变更：必须告警并点名该字段。
	changed := cfg.Profile
	changed.Envelope.RequestDataField = "payload"
	cfg.Profile = changed
	recordProfileSnapshot(cfg, path)
	assertProfileLog(t, "envelope.request_data_field")
}

// 非对称字段变更（只影响新编译的载荷）：不告警失联。
func TestRecordProfileSnapshotNoWarnOnCompileOnlyChange(t *testing.T) {
	initProfileLogDB(t)
	path := filepath.Join(t.TempDir(), "http_bind_worker.json")

	cfg := &localcfg.Config{}
	cfg.Profile = beaconprofile.Default()
	cfg.Profile.Normalize()
	recordProfileSnapshot(cfg, path)

	changed := cfg.Profile
	changed.Transport.UserAgent = "curl/8.0"
	cfg.Profile = changed
	recordProfileSnapshot(cfg, path)
	assertNoProfileWarning(t)
}

// 快照落盘后重启：同一份配置不再告警（快照已更新为最新生效值）。
func TestRecordProfileSnapshotPersistsAcrossRestart(t *testing.T) {
	initProfileLogDB(t)
	path := filepath.Join(t.TempDir(), "http_bind_worker.json")

	cfg := &localcfg.Config{}
	cfg.Profile = beaconprofile.Default()
	cfg.Profile.Normalize()
	cfg.Profile.Envelope.RequestDataField = "payload"
	recordProfileSnapshot(cfg, path)

	// 重新装载配置（含快照），模拟重启。
	reloaded := &localcfg.Config{}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取配置失败：%v", err)
	}
	if err := json.Unmarshal(raw, reloaded); err != nil {
		t.Fatalf("解析配置失败：%v", err)
	}
	if reloaded.ProfileApplied == nil {
		t.Fatal("重启后应读到上次生效的快照")
	}
	recordProfileSnapshot(reloaded, path)
	assertNoProfileWarning(t)
}

// initProfileLogDB 起一个内存库承载系统日志。
func initProfileLogDB(t *testing.T) {
	t.Helper()
	db, err := model.Connect("file:"+t.Name()+"?mode=memory&cache=shared", false)
	if err != nil {
		t.Fatalf("连接内存库失败：%v", err)
	}
	if err := model.AutoMigrate(db, &model.SystemLogModel{}); err != nil {
		t.Fatalf("迁移系统日志表失败：%v", err)
	}
	model.DB = db
	// 每个用例独立清空系统日志：断言只看本用例产生的告警。
	if err := db.Exec("DELETE FROM system_log").Error; err != nil {
		t.Fatalf("清空系统日志失败：%v", err)
	}
}

// profileLogs 返回塑形配置相关的系统日志文本。
func profileLogs(t *testing.T) string {
	t.Helper()
	var rows []model.SystemLogModel
	if err := model.DB.Where("path = ?", profileLogPath).Find(&rows).Error; err != nil {
		t.Fatalf("读取系统日志失败：%v", err)
	}
	var sb strings.Builder
	for _, r := range rows {
		sb.WriteString(r.Content)
		sb.WriteString("\n")
	}
	return sb.String()
}

// assertProfileLog 断言系统日志里出现指定字段。
func assertProfileLog(t *testing.T, field string) {
	t.Helper()
	logs := profileLogs(t)
	if !strings.Contains(logs, field) {
		t.Fatalf("系统日志应点名 %s，实际日志：%s", field, logs)
	}
	if !strings.Contains(logs, "存量载荷会失联") {
		t.Fatalf("系统日志应点明失联后果，实际日志：%s", logs)
	}
}

// assertNoProfileWarning 断言系统日志里没有失联告警。
func assertNoProfileWarning(t *testing.T) {
	t.Helper()
	if logs := profileLogs(t); strings.Contains(logs, "存量载荷会失联") {
		t.Fatalf("不应出现失联告警，实际日志：%s", logs)
	}
}
