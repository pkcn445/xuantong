package model

import (
	"path/filepath"
	"testing"
)

// setupWorkerDB 装配一个只含 worker 台账的测试库。
func setupWorkerDB(t *testing.T) {
	t.Helper()
	db, err := Connect(filepath.Join(t.TempDir(), "center.db"), false)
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
}

// TestRenameWorkerKindPreservesSpec 断言类别更名只改类别、保留规范标识与其它字段。
func TestRenameWorkerKindPreservesSpec(t *testing.T) {
	setupWorkerDB(t)

	w := NewWorker("http", "node-a", "1.2.3.4:7910", "cipher", `{"public_addr":"1.2.3.4:27001"}`, "1.0.0", "http/v1", `{"schema":"xt-caps/v1"}`)
	w.Remark = "remark-a"
	if err := DB.Create(w).Error; err != nil {
		t.Fatalf("写入台账失败：%v", err)
	}

	n, err := RenameWorkerKind("http", "listener")
	if err != nil {
		t.Fatalf("类别迁移失败：%v", err)
	}
	if n != 1 {
		t.Fatalf("应迁移 1 条记录，实际 %d 条", n)
	}

	got, err := GetWorker("listener", "node-a")
	if err != nil {
		t.Fatalf("按新类别查询失败：%v", err)
	}
	if got.Spec != "http/v1" {
		t.Errorf("规范标识应保持不变，实际 %q", got.Spec)
	}
	if got.Addr != "1.2.3.4:7910" || got.KeyCipher != "cipher" || got.Remark != "remark-a" {
		t.Errorf("地址、密钥密文与备注应原样保留：%+v", got)
	}
	if got.MetaJSON != `{"public_addr":"1.2.3.4:27001"}` {
		t.Errorf("公开端点信息应原样保留：%q", got.MetaJSON)
	}
}

// TestRenameWorkerKindIdempotent 断言重复迁移不产生重复记录、不报错。
func TestRenameWorkerKindIdempotent(t *testing.T) {
	setupWorkerDB(t)

	w := NewWorker("http", "node-a", "1.2.3.4:7910", "cipher", "{}", "1.0.0", "http/v1", "")
	if err := DB.Create(w).Error; err != nil {
		t.Fatalf("写入台账失败：%v", err)
	}

	for i := 0; i < 2; i++ {
		if _, err := RenameWorkerKind("http", "listener"); err != nil {
			t.Fatalf("第 %d 次迁移失败：%v", i+1, err)
		}
	}
	list, err := ListWorkers("listener")
	if err != nil {
		t.Fatalf("查询台账失败：%v", err)
	}
	if len(list) != 1 {
		t.Fatalf("台账应只有 1 条记录，实际 %d 条", len(list))
	}
}

// TestMigrateWorkerKindRewritesLegacySpec 断言 c2 迁移按旧规范标识改写为新规范标识。
func TestMigrateWorkerKindRewritesLegacySpec(t *testing.T) {
	setupWorkerDB(t)

	w := NewWorker("c2", "node-a", "1.2.3.4:7910", "cipher", "{}", "1.0.0", "c2/v1", "")
	if err := DB.Create(w).Error; err != nil {
		t.Fatalf("写入台账失败：%v", err)
	}

	n, err := MigrateWorkerKind("c2", "listener", "c2/v1", "http/v1")
	if err != nil {
		t.Fatalf("迁移失败：%v", err)
	}
	if n != 1 {
		t.Fatalf("应迁移 1 条记录，实际 %d 条", n)
	}
	got, err := GetWorker("listener", "node-a")
	if err != nil {
		t.Fatalf("按新类别查询失败：%v", err)
	}
	if got.Spec != "http/v1" {
		t.Errorf("规范标识应改写为 http/v1，实际 %q", got.Spec)
	}
}
