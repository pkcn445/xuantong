package model

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"
)

// TestSQLiteDSN 断言 DSN 带齐连接级 PRAGMA 参数。
func TestSQLiteDSN(t *testing.T) {
	dsn := sqliteDSN("/tmp/x.db")
	for _, want := range []string{
		"_busy_timeout=5000",
		"_synchronous=NORMAL",
		"_txlock=immediate",
	} {
		if !strings.Contains(dsn, want) {
			t.Fatalf("DSN 缺少 %s：%s", want, dsn)
		}
	}
	if !strings.HasPrefix(dsn, "/tmp/x.db?") {
		t.Fatalf("DSN 前缀异常：%s", dsn)
	}
}

// TestSQLiteDSNKeepsExistingQuery 断言已有查询串时用 & 续接，不覆盖原参数。
func TestSQLiteDSNKeepsExistingQuery(t *testing.T) {
	dsn := sqliteDSN("/tmp/x.db?cache=shared")
	if !strings.Contains(dsn, "?cache=shared&") {
		t.Fatalf("原有查询参数被破坏：%s", dsn)
	}
	if !strings.Contains(dsn, "_txlock=immediate") {
		t.Fatalf("DSN 缺少 txlock：%s", dsn)
	}
}

// TestBusyTimeoutEnv 断言忙等待时长可由环境变量覆盖，非法值回落缺省。
func TestBusyTimeoutEnv(t *testing.T) {
	t.Setenv(BusyTimeoutEnv, "")
	if got := busyTimeout(); got != DefaultBusyTimeoutMS {
		t.Fatalf("缺省忙等待应为 %d，实际 %d", DefaultBusyTimeoutMS, got)
	}
	t.Setenv(BusyTimeoutEnv, "1500")
	if got := busyTimeout(); got != 1500 {
		t.Fatalf("环境变量覆盖失败：%d", got)
	}
	t.Setenv(BusyTimeoutEnv, "abc")
	if got := busyTimeout(); got != DefaultBusyTimeoutMS {
		t.Fatalf("非法值应回落缺省：%d", got)
	}
	t.Setenv(BusyTimeoutEnv, "-1")
	if got := busyTimeout(); got != DefaultBusyTimeoutMS {
		t.Fatalf("负值应回落缺省：%d", got)
	}
}

// TestConnectAppliesPragmas 断言连接上真正落地的 PRAGMA 值。
func TestConnectAppliesPragmas(t *testing.T) {
	db := connectTemp(t)

	var busyTimeout int
	if err := db.Raw("PRAGMA busy_timeout").Row().Scan(&busyTimeout); err != nil {
		t.Fatalf("读取 busy_timeout 失败：%v", err)
	}
	if busyTimeout != DefaultBusyTimeoutMS {
		t.Fatalf("busy_timeout 应为 %d，实际 %d", DefaultBusyTimeoutMS, busyTimeout)
	}

	var journalMode string
	if err := db.Raw("PRAGMA journal_mode").Row().Scan(&journalMode); err != nil {
		t.Fatalf("读取 journal_mode 失败：%v", err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		t.Fatalf("journal_mode 应为 wal，实际 %s", journalMode)
	}
}

// TestConnectTightensDatabasePermissions 断言存量 0644 的库文件在连接后
// 被收紧为 0600，WAL 日志同样不对其他用户可读。
func TestConnectTightensDatabasePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 不保留 POSIX 文件权限位")
	}
	path := filepath.Join(t.TempDir(), "perm.db")
	// 预创建 0644 的库文件：存量部署的 master.db 实测就是这个权限。
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0644)
	if err != nil {
		t.Fatalf("预创建库文件失败：%v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("关闭库文件失败：%v", err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatalf("设置库文件权限失败：%v", err)
	}

	db, err := Connect(path, false)
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := db.Exec("CREATE TABLE IF NOT EXISTS perm_probe (id INTEGER)").Error; err != nil {
		t.Fatalf("写入探针表失败：%v", err)
	}

	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		info, err := os.Stat(p)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			t.Fatalf("读取 %s 状态失败：%v", p, err)
		}
		if perm := info.Mode().Perm(); perm != 0600 {
			t.Fatalf("%s 权限 = %o，期望 600", p, perm)
		}
	}
}

// TestConcurrentWritesSucceed 断言并发写入不会因为「库被锁」失败。
//
// 单写库 + busy_timeout + BEGIN IMMEDIATE：写者之间排队而不是直接报错。
func TestConcurrentWritesSucceed(t *testing.T) {
	db := connectTemp(t)
	type row struct {
		ID   uint `gorm:"primaryKey"`
		Name string
	}
	if err := db.AutoMigrate(&row{}); err != nil {
		t.Fatalf("迁移失败：%v", err)
	}

	const workers = 8
	const each = 10
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for j := 0; j < each; j++ {
				r := row{ID: uint(w*each + j + 1), Name: "x"}
				if err := db.Create(&r).Error; err != nil {
					errCh <- err
					return
				}
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("并发写入失败：%v", err)
	}

	var count int64
	if err := db.Model(&row{}).Count(&count).Error; err != nil {
		t.Fatalf("统计失败：%v", err)
	}
	if count != workers*each {
		t.Fatalf("写入条数应为 %d，实际 %d", workers*each, count)
	}
}

// TestCheckpointTruncatesWAL 断言 checkpoint 真的把 -wal 日志收干净。
func TestCheckpointTruncatesWAL(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ckpt.db")
	db, err := Connect(path, false)
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	type row struct {
		ID   uint `gorm:"primaryKey"`
		Body string
	}
	if err := db.AutoMigrate(&row{}); err != nil {
		t.Fatalf("迁移失败：%v", err)
	}
	for i := 0; i < 200; i++ {
		r := row{ID: uint(i + 1), Body: strings.Repeat("x", 512)}
		if err := db.Create(&r).Error; err != nil {
			t.Fatalf("写入失败：%v", err)
		}
	}
	walPath := path + "-wal"
	if size := fileSize(t, walPath); size == 0 {
		t.Fatalf("写入后 -wal 应当非空，实际 0")
	}

	busy, err := Checkpoint(db)
	if err != nil {
		t.Fatalf("checkpoint 失败：%v", err)
	}
	if busy {
		t.Fatalf("无并发读时 checkpoint 不应报 busy")
	}
	if size := fileSize(t, walPath); size != 0 {
		t.Fatalf("checkpoint 后 -wal 应被截断，实际 %d 字节", size)
	}
}

// TestStartCheckpointLoopStop 断言停止函数幂等，重复调用不 panic。
func TestStartCheckpointLoopStop(t *testing.T) {
	db := connectTemp(t)
	stop := StartCheckpointLoop(db)
	stop()
	stop()
}

// TestStartCheckpointLoopExitsOnClosedDB 断言库关闭后 checkpoint 协程自行退出，
// 不刷错误日志、不 panic。
func TestStartCheckpointLoopExitsOnClosedDB(t *testing.T) {
	db := connectTemp(t)
	stop := StartCheckpointLoop(db)
	defer stop()
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("取连接池失败：%v", err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatalf("关闭连接池失败：%v", err)
	}
	// 库已关闭：checkpoint 报错，协程应静默退出（不 panic、不刷日志）。
	if _, err := Checkpoint(db); err == nil {
		t.Fatalf("库已关闭时 checkpoint 应当报错")
	} else if !isClosedErr(err) {
		t.Fatalf("错误类型异常：%v", err)
	}
}

// connectTemp 开一个临时库并注册清理。
func connectTemp(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := Connect(filepath.Join(t.TempDir(), "test.db"), false)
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

// fileSize 读文件大小，文件不存在返回 0。
func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatalf("读取文件状态失败：%v", err)
	}
	return st.Size()
}

// TestCheckpointNilDB 断言空库指针安全返回。
func TestCheckpointNilDB(t *testing.T) {
	busy, err := Checkpoint(nil)
	if err != nil || busy {
		t.Fatalf("空库应安全返回：busy=%v err=%v", busy, err)
	}
}

// TestCheckpointIntervalReasonable 断言 checkpoint 周期不会密到打满磁盘。
func TestCheckpointIntervalReasonable(t *testing.T) {
	if CheckpointInterval < time.Minute {
		t.Fatalf("checkpoint 周期过密：%v", CheckpointInterval)
	}
}
