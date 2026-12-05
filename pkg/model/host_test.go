package model

import (
	"path/filepath"
	"testing"
	"time"
)

func setupHostDB(t *testing.T) {
	t.Helper()
	db, err := Connect(filepath.Join(t.TempDir(), "endpoint.db"), false)
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	if err := AutoMigrate(db, EndpointModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
}

func TestHostInfoOnlineGrace(t *testing.T) {
	cases := []struct {
		sleep  string
		jitter int
		want   int64
	}{
		{"10", 20, 72},
		{"", 0, 120},    // sleep 缺省按 60 计
		{"0", 0, 120},   // sleep 非法按 60 计
		{"60", -5, 120}, // 负 jitter 按 0 计
	}
	for _, c := range cases {
		h := HostInfo{SleepTime: c.sleep, JitterPercent: c.jitter}
		if got := h.OnlineGrace(); got != c.want {
			t.Fatalf("OnlineGrace(%q,%d) = %d，期望 %d", c.sleep, c.jitter, got, c.want)
		}
	}
}

// TestPruneOfflineHostsKeepsOnline 验证清理只动离线主机行，在线行原样保留，
// 且优先清理最久未上线的那些。
func TestPruneOfflineHostsKeepsOnline(t *testing.T) {
	setupHostDB(t)
	now := time.Now().Unix()
	rows := []HostInfo{
		{Id: "live", Hostname: "live", SleepTime: "10", AliveTime: now},
		{Id: "old", Hostname: "old", SleepTime: "10", AliveTime: now - 7200},
		{Id: "mid", Hostname: "mid", SleepTime: "10", AliveTime: now - 3600},
	}
	for i := range rows {
		if err := DB.Create(&rows[i]).Error; err != nil {
			t.Fatalf("写入主机行失败：%v", err)
		}
	}
	removed, err := PruneOfflineHosts(DB, true, 1)
	if err != nil {
		t.Fatalf("清理失败：%v", err)
	}
	if removed != 1 {
		t.Fatalf("清理行数 = %d，期望 1", removed)
	}
	var count int64
	DB.Model(&HostInfo{}).Count(&count)
	if count != 2 {
		t.Fatalf("剩余行数 = %d，期望 2", count)
	}
	var gone, live, mid HostInfo
	if err := DB.Where("id=?", "old").First(&gone).Error; err == nil {
		t.Fatal("最久未上线的离线主机行应被清理")
	}
	if err := DB.Where("id=?", "live").First(&live).Error; err != nil {
		t.Fatal("在线主机行不应被清理")
	}
	if err := DB.Where("id=?", "mid").First(&mid).Error; err != nil {
		t.Fatal("较新的离线主机行不应被清理")
	}
}

// TestPruneOfflineHostsCanIncludeOnline 验证 excludeOnline=false 时在线行也可清理。
func TestPruneOfflineHostsCanIncludeOnline(t *testing.T) {
	setupHostDB(t)
	now := time.Now().Unix()
	row := HostInfo{Id: "live", Hostname: "live", SleepTime: "10", AliveTime: now}
	if err := DB.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	removed, err := PruneOfflineHosts(DB, false, 4)
	if err != nil {
		t.Fatalf("清理失败：%v", err)
	}
	if removed != 1 {
		t.Fatalf("清理行数 = %d，期望 1", removed)
	}
}
