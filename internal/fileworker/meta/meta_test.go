package meta

import (
	"path/filepath"
	"testing"
	"time"

	"xuantong/internal/testutil"
	"xuantong/pkg/model"
)

// TestListSyncFilesIncludesPath 断言回传文件列举带回对象 key（path），
// 控制台才能用它与记录主键区分并申请下载凭证。
func TestListSyncFilesIncludesPath(t *testing.T) {
	testutil.OpenDB(t, filepath.Join(t.TempDir(), "fileworker.db"))
	if err := model.AutoMigrate(model.DB, model.ResourceModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	rec := model.SyncFile{
		Id: "record-id", Filename: "a.txt", Path: "object-key", Size: "6 B",
		SyncFileTime: time.Now().Unix(),
	}
	if err := model.DB.Create(&rec).Error; err != nil {
		t.Fatalf("写入回传记录失败：%v", err)
	}
	list, err := ListSyncFiles()
	if err != nil {
		t.Fatalf("列举失败：%v", err)
	}
	if len(list) != 1 {
		t.Fatalf("记录数 = %d，期望 1", len(list))
	}
	if list[0].Path != "object-key" {
		t.Fatalf("Path = %q，期望 object-key", list[0].Path)
	}
	if list[0].Id == list[0].Path {
		t.Fatal("记录主键与对象 key 应保持独立")
	}
}

// TestFileStoreLifecycle 断言存储文件元数据的登记、列举、按 key 取与删除。
func TestFileStoreLifecycle(t *testing.T) {
	testutil.OpenDB(t, filepath.Join(t.TempDir(), "fileworker.db"))
	if err := model.AutoMigrate(model.DB, model.ResourceModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}

	if err := AddFile("obj-key-1", "report.pdf", "12 KB", "admin"); err != nil {
		t.Fatalf("登记存储文件失败：%v", err)
	}
	list, err := ListFiles()
	if err != nil {
		t.Fatalf("列举存储文件失败：%v", err)
	}
	if len(list) != 1 {
		t.Fatalf("记录数 = %d，期望 1", len(list))
	}
	// 存储文件的主键即对象 key
	if list[0].Id != "obj-key-1" {
		t.Fatalf("Id = %q，期望 obj-key-1", list[0].Id)
	}
	if list[0].Filename != "report.pdf" || list[0].Username != "admin" {
		t.Fatalf("记录内容不符：%+v", list[0])
	}

	rec, err := GetFile("obj-key-1")
	if err != nil {
		t.Fatalf("按 key 取存储文件失败：%v", err)
	}
	if rec.Size != "12 KB" {
		t.Fatalf("Size = %q，期望 12 KB", rec.Size)
	}

	if err := DeleteFile("obj-key-1"); err != nil {
		t.Fatalf("删除存储文件失败：%v", err)
	}
	if _, err := GetFile("obj-key-1"); err == nil {
		t.Fatal("删除后不应再能取到")
	}
}
