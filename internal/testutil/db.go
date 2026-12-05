// Package testutil 提供测试专用的辅助函数。
package testutil

import (
	"testing"

	"gorm.io/gorm"

	"xuantong/pkg/model"
)

// OpenDB 打开一个测试 SQLite 库，并在测试结束时关闭底层连接。
//
// Windows 上 SQLite 打开的文件句柄会阻止 t.TempDir() 的 RemoveAll；
// 每个测试自己关闭连接，避免临时目录清理报 "being used by another process"。
func OpenDB(t *testing.T, dsn string) *gorm.DB {
	t.Helper()
	db, err := model.Connect(dsn, false)
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}
