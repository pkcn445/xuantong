package model

import (
	"path/filepath"
	"testing"
)

// setupNcDB 开一个 nc 测试库（Connect 会设置包级 DB）。
func setupNcDB(t *testing.T) {
	t.Helper()
	db, err := Connect(filepath.Join(t.TempDir(), "nc.db"), false)
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	if err := AutoMigrate(db, NcModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
}

// TestTrimOfflineHistory 断言离线历史封顶：淘汰最早上线且已离线的记录。
//
// 反弹端口对外暴露：每接入一条裸 TCP 就写一行 nc_host，此前没有任何速率或
// 条数限制，扫描器持续建连/断开就能让节点库无限增长。
func TestTrimOfflineHistory(t *testing.T) {
	setupNcDB(t)

	// 三条离线记录（上线时间递增）+ 一条在线记录。
	for i, id := range []string{"off-1", "off-2", "off-3"} {
		if err := CreateNcHost(&NcHost{
			Id: id, RemoteIP: "1.1.1.1", ConnectedAt: int64(100 + i), Alive: false,
		}); err != nil {
			t.Fatalf("写入 %s 失败：%v", id, err)
		}
	}
	if err := CreateNcHost(&NcHost{
		Id: "live-1", RemoteIP: "2.2.2.2", ConnectedAt: 500, Alive: true,
	}); err != nil {
		t.Fatalf("写入在线记录失败：%v", err)
	}

	// 上限 2：应淘汰最早上线的那条离线记录。
	n, err := TrimOfflineHistory(2)
	if err != nil {
		t.Fatalf("清理离线历史失败：%v", err)
	}
	if n != 1 {
		t.Fatalf("淘汰数 = %d，期望 1", n)
	}
	if _, err := GetNcHost("off-1"); err == nil {
		t.Fatal("最早上线的离线记录应被淘汰")
	}
	for _, id := range []string{"off-2", "off-3", "live-1"} {
		if _, err := GetNcHost(id); err != nil {
			t.Fatalf("%s 不应被淘汰：%v", id, err)
		}
	}

	// 在上限内不应有任何淘汰。
	n, err = TrimOfflineHistory(2)
	if err != nil {
		t.Fatalf("清理离线历史失败：%v", err)
	}
	if n != 0 {
		t.Fatalf("淘汰数 = %d，期望 0", n)
	}
}

// TestTrimOfflineHistoryZeroLimit 断言 limit<=0 表示不限制。
func TestTrimOfflineHistoryZeroLimit(t *testing.T) {
	setupNcDB(t)
	for i, id := range []string{"off-1", "off-2"} {
		if err := CreateNcHost(&NcHost{
			Id: id, RemoteIP: "1.1.1.1", ConnectedAt: int64(100 + i), Alive: false,
		}); err != nil {
			t.Fatalf("写入 %s 失败：%v", id, err)
		}
	}
	n, err := TrimOfflineHistory(0)
	if err != nil {
		t.Fatalf("清理离线历史失败：%v", err)
	}
	if n != 0 {
		t.Fatalf("不限制时不应淘汰任何记录，实际 %d", n)
	}
}
