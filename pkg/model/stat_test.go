package model

import (
	"path/filepath"
	"testing"

	"gorm.io/gorm"
)

func setupStatDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := Connect(filepath.Join(t.TempDir(), "master.db"), false)
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	if err := AutoMigrate(db, CenterModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

func TestTaskStatUpsertAndTotals(t *testing.T) {
	setupStatDB(t)
	today := "2026-10-29"
	for i := 0; i < 3; i++ {
		if err := RecordTaskStat(today); err != nil {
			t.Fatalf("记录任务统计失败：%v", err)
		}
	}
	if err := RecordTaskStat("2026-10-28"); err != nil {
		t.Fatalf("记录历史任务统计失败：%v", err)
	}

	total, day, err := TaskStatTotals(today)
	if err != nil {
		t.Fatalf("读取任务统计失败：%v", err)
	}
	if total != 4 || day != 3 {
		t.Fatalf("任务统计不符：total=%d today=%d", total, day)
	}

	m, err := TaskStatByDates([]string{today, "2026-10-27"})
	if err != nil {
		t.Fatalf("批量读取任务统计失败：%v", err)
	}
	if m[today] != 3 {
		t.Fatalf("今日计数 = %d，期望 3", m[today])
	}
	if _, ok := m["2026-10-27"]; ok {
		t.Fatal("不存在的日期不应出现在结果中")
	}
}

func TestDashboardDailyUpsert(t *testing.T) {
	setupStatDB(t)
	today := "2026-10-29"
	if err := UpsertDashboardDaily(today, 10, 6); err != nil {
		t.Fatalf("写入快照失败：%v", err)
	}
	if err := UpsertDashboardDaily(today, 12, 7); err != nil {
		t.Fatalf("更新快照失败：%v", err)
	}
	rows, err := DashboardDailyByDates([]string{today})
	if err != nil {
		t.Fatalf("读取快照失败：%v", err)
	}
	row, ok := rows[today]
	if !ok {
		t.Fatal("快照未写入")
	}
	if row.HostsTotal != 12 || row.HostsOnline != 7 {
		t.Fatalf("快照未更新：%+v", row)
	}
	var count int64
	DB.Model(&DashboardDaily{}).Count(&count)
	if count != 1 {
		t.Fatalf("同一天应只有一条快照，实际 %d", count)
	}
}

func TestAutoMigrateAddsWorkerDetailJSON(t *testing.T) {
	db, err := Connect(filepath.Join(t.TempDir(), "old.db"), false)
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	// 模拟旧版 worker 表：没有 detail_json 列。
	if err := db.Exec(`CREATE TABLE worker (
		id TEXT PRIMARY KEY, kind TEXT, name TEXT, addr TEXT, key_cipher TEXT,
		meta_json TEXT, version TEXT, spec TEXT, last_seen INTEGER, last_error TEXT,
		remark TEXT, worker_time INTEGER)`).Error; err != nil {
		t.Fatalf("创建旧表失败：%v", err)
	}
	if err := db.Exec(`INSERT INTO worker (id, kind, name, addr, worker_time)
		VALUES ('w1', 'http', 'old-node', '127.0.0.1:7910', 1)`).Error; err != nil {
		t.Fatalf("写入旧记录失败：%v", err)
	}
	if err := AutoMigrate(db, &Worker{}); err != nil {
		t.Fatalf("迁移旧表失败：%v", err)
	}
	if !db.Migrator().HasColumn(&Worker{}, "detail_json") {
		t.Fatal("迁移后缺少 detail_json 列")
	}
	var w Worker
	if err := db.Where("name = ?", "old-node").First(&w).Error; err != nil {
		t.Fatalf("旧记录不可读：%v", err)
	}
	if w.DetailJSON != "" {
		t.Fatalf("旧记录 detail_json 应为空，实际 %q", w.DetailJSON)
	}
}
