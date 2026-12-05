package tempgc

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"xuantong/internal/fileworker/storage"
	"xuantong/internal/fileworker/storage/local"
)

// seed 在指定分区写入一个对象，并把它的最后修改时间改成 age 之前。
func seed(t *testing.T, drv *local.Driver, bucket, key string, age time.Duration, now time.Time) string {
	t.Helper()
	path := filepath.Join(drv.Root(), bucket, key)
	if err := os.WriteFile(path, []byte("payload"), 0644); err != nil {
		t.Fatalf("写入对象失败：%v", err)
	}
	at := now.Add(-age)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatalf("调整对象时间失败：%v", err)
	}
	return path
}

// seedSized 写入一个指定体积的对象，并把它的时间调到 age 之前。
func seedSized(t *testing.T, drv *local.Driver, bucket, key string, size int64, age time.Duration, now time.Time) string {
	t.Helper()
	path := filepath.Join(drv.Root(), bucket, key)
	if err := os.WriteFile(path, make([]byte, size), 0600); err != nil {
		t.Fatalf("写入对象失败：%v", err)
	}
	at := now.Add(-age)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatalf("调整对象时间失败：%v", err)
	}
	return path
}

// exists 判断对象是否还在盘上。
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// TestSweepDeletesOnlyExpiredTempObjects 断言只回收中转分区里超过保留期的对象：
// 未过期的中转对象与其它分区的对象都不受影响。
func TestSweepDeletesOnlyExpiredTempObjects(t *testing.T) {
	drv, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建存储驱动失败：%v", err)
	}
	now := time.Now()
	oldPath := seed(t, drv, storage.BucketTemp, "vb-inject-old", 3*time.Hour, now)
	freshPath := seed(t, drv, storage.BucketTemp, "vb-inject-fresh", 10*time.Minute, now)
	filePath := seed(t, drv, storage.BucketFile, "keep-me", 3*time.Hour, now)

	res, err := Sweep(drv, 2*time.Hour, now)
	if err != nil {
		t.Fatalf("清扫失败：%v", err)
	}
	if len(res.Expired) != 1 || res.Expired[0].Key != "vb-inject-old" {
		t.Fatalf("应只回收过期的中转对象，实际：%+v", res.Expired)
	}
	if exists(oldPath) {
		t.Fatal("过期中转对象应被删除")
	}
	if !exists(freshPath) {
		t.Fatal("未过期的中转对象不应被删除")
	}
	if !exists(filePath) {
		t.Fatal("其它分区的对象不应被删除")
	}
}

// TestSweepDefaultTTL 断言 ttl<=0 时按缺省保留期判定，而不是「立刻全删」。
func TestSweepDefaultTTL(t *testing.T) {
	drv, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建存储驱动失败：%v", err)
	}
	now := time.Now()
	seed(t, drv, storage.BucketTemp, "fresh", time.Minute, now)

	res, err := Sweep(drv, 0, now)
	if err != nil {
		t.Fatalf("清扫失败：%v", err)
	}
	if len(res.Expired) != 0 {
		t.Fatalf("缺省保留期内的对象不应被回收：%+v", res.Expired)
	}
}

// TestSweepEmptyAndMissingBucket 断言空分区/不存在分区不算错误。
func TestSweepEmptyAndMissingBucket(t *testing.T) {
	drv, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建存储驱动失败：%v", err)
	}
	res, err := Sweep(drv, time.Second, time.Now())
	if err != nil {
		t.Fatalf("空分区清扫报错：%v", err)
	}
	if len(res.Expired) != 0 {
		t.Fatalf("空分区不应有回收对象：%+v", res.Expired)
	}
}

// TestDispatchExpiresAfterThirtyMinutes 断言分发物满 30 分钟即失效清理，
// 而同分区非分发物对象仍按原保留期处理。
func TestDispatchExpiresAfterThirtyMinutes(t *testing.T) {
	drv, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建存储驱动失败：%v", err)
	}
	now := time.Now()
	expired := seed(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"expired", 31*time.Minute, now)
	alive := seed(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"alive", 29*time.Minute, now)
	// 非分发物：40 分钟前写入，未到原保留期（2 小时），不应被新规则删掉。
	other := seed(t, drv, storage.BucketTemp, "plugin-staging", 40*time.Minute, now)

	res, err := Sweep(drv, 2*time.Hour, now)
	if err != nil {
		t.Fatalf("清扫失败：%v", err)
	}
	if exists(expired) {
		t.Fatal("满 30 分钟的分发物应被清理")
	}
	if !exists(alive) {
		t.Fatal("未满 30 分钟的分发物不应被清理")
	}
	if !exists(other) {
		t.Fatal("非分发物对象不应被 30 分钟规则波及")
	}
	if len(res.Expired) != 1 || res.Expired[0].Key != storage.DispatchKeyPrefix+"expired" {
		t.Fatalf("应只回收过期分发物，实际：%+v", res.Expired)
	}
}

// TestSweepDoesNotEvictWithinCapacity 断言额度内不淘汰任何分发物。
func TestSweepDoesNotEvictWithinCapacity(t *testing.T) {
	drv, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建存储驱动失败：%v", err)
	}
	now := time.Now()
	seedSized(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"a", 1024, time.Minute, now)
	seedSized(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"b", 1024, 2*time.Minute, now)

	res, err := Sweep(drv, 2*time.Hour, now)
	if err != nil {
		t.Fatalf("清扫失败：%v", err)
	}
	if len(res.Evicted) != 0 {
		t.Fatalf("额度内不应淘汰分发物：%+v", res.Evicted)
	}
}

// TestSweepEvictsOldestWhenOverCapacity 断言超限时从最老的分发物开始淘汰，
// 直到总量回到上限以内，最新的一份始终保留。
func TestSweepEvictsOldestWhenOverCapacity(t *testing.T) {
	drv, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建存储驱动失败：%v", err)
	}
	now := time.Now()
	// 三份各 60 MiB：合计 180 MiB 超过 100 MiB 上限，淘汰两份才回得去。
	// 三份都在 30 分钟时效内，因此它们的消失只能来自容量淘汰。
	oldest := seedSized(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"oldest", 60<<20, 25*time.Minute, now)
	middle := seedSized(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"middle", 60<<20, 15*time.Minute, now)
	newest := seedSized(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"newest", 60<<20, time.Minute, now)

	res, err := Sweep(drv, 2*time.Hour, now)
	if err != nil {
		t.Fatalf("清扫失败：%v", err)
	}
	if exists(oldest) {
		t.Fatal("最老的分发物应被淘汰")
	}
	if exists(middle) {
		t.Fatal("次老的分发物应被淘汰")
	}
	if !exists(newest) {
		t.Fatal("最新的分发物不应被淘汰")
	}
	if len(res.Evicted) != 2 {
		t.Fatalf("应淘汰两份分发物，实际：%+v", res.Evicted)
	}
}

// TestSweepKeepsOversizedNewestDispatch 断言单份分发物自身超过上限时照常落地，
// 全部更老的分发物被清空，磁盘短时超额。
func TestSweepKeepsOversizedNewestDispatch(t *testing.T) {
	drv, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建存储驱动失败：%v", err)
	}
	now := time.Now()
	// 更老的那份仍在时效内（20 分钟），因此它的消失只能来自容量淘汰。
	older := seedSized(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"older", 10<<20, 20*time.Minute, now)
	huge := seedSized(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"huge", 150<<20, time.Minute, now)

	res, err := Sweep(drv, 2*time.Hour, now)
	if err != nil {
		t.Fatalf("清扫失败：%v", err)
	}
	if exists(older) {
		t.Fatal("更老的分发物应被清空")
	}
	if !exists(huge) {
		t.Fatal("超限的新分发物应照常保留")
	}
	if len(res.Evicted) != 1 {
		t.Fatalf("应淘汰一份更老的分发物，实际：%+v", res.Evicted)
	}
}

// TestSweepCapacityIgnoresNonDispatchObjects 断言额度只统计分发物：
// 插件包等非分发物对象不计入额度，也不被淘汰。
func TestSweepCapacityIgnoresNonDispatchObjects(t *testing.T) {
	drv, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建存储驱动失败：%v", err)
	}
	now := time.Now()
	// 一份 80 MiB 的分发物 + 一份 80 MiB 的非分发物：合计远超上限，但额度只
	// 看分发物（80 MiB < 100 MiB），两者都不该被动。
	dispatch := seedSized(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"one", 80<<20, time.Minute, now)
	other := seedSized(t, drv, storage.BucketTemp, "plugin-package", 80<<20, time.Minute, now)

	res, err := Sweep(drv, 2*time.Hour, now)
	if err != nil {
		t.Fatalf("清扫失败：%v", err)
	}
	if len(res.Evicted) != 0 {
		t.Fatalf("非分发物不计入额度，不应淘汰：%+v", res.Evicted)
	}
	if !exists(dispatch) || !exists(other) {
		t.Fatal("额度内的分发物与非分发物都不应被删除")
	}
}

// TestSweepEvictsWithinAliveDispatches 断言时效清理先于容量核算：
// 已过期的分发物先被清掉，容量淘汰只在仍然有效的集合里挑选对象。
func TestSweepEvictsWithinAliveDispatches(t *testing.T) {
	drv, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建存储驱动失败：%v", err)
	}
	now := time.Now()
	// 一份过期分发物（40 MiB，已过 30 分钟）与两份有效分发物（各 40 MiB）。
	expired := seedSized(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"expired", 40<<20, 31*time.Minute, now)
	aliveOld := seedSized(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"alive-old", 40<<20, 10*time.Minute, now)
	aliveNew := seedSized(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"alive-new", 40<<20, 5*time.Minute, now)

	res, err := Sweep(drv, 2*time.Hour, now)
	if err != nil {
		t.Fatalf("清扫失败：%v", err)
	}
	if exists(expired) {
		t.Fatal("过期分发物应被时效清理")
	}
	// 有效集合合计 80 MiB，未超上限，不该淘汰任何有效分发物。
	if len(res.Evicted) != 0 {
		t.Fatalf("有效分发物合计未超上限，不应淘汰：%+v", res.Evicted)
	}
	if !exists(aliveOld) || !exists(aliveNew) {
		t.Fatal("有效分发物不应被淘汰")
	}
}

// TestSweepIsIdempotent 断言重复清扫不报错。
func TestSweepIsIdempotent(t *testing.T) {
	drv, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建存储驱动失败：%v", err)
	}
	now := time.Now()
	seedSized(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"a", 120<<20, time.Minute, now)
	seedSized(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"b", 10<<20, 2*time.Minute, now)

	if _, err := Sweep(drv, 2*time.Hour, now); err != nil {
		t.Fatalf("首次清扫失败：%v", err)
	}
	res, err := Sweep(drv, 2*time.Hour, now)
	if err != nil {
		t.Fatalf("二次清扫报错：%v", err)
	}
	if len(res.Evicted) != 0 {
		t.Fatalf("二次清扫不应再淘汰：%+v", res.Evicted)
	}
}

// TestSweepLogsDistinguishReasons 断言两类删除在日志里可区分，且日志不含凭据。
func TestSweepLogsDistinguishReasons(t *testing.T) {
	drv, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建存储驱动失败：%v", err)
	}
	now := time.Now()
	seedSized(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"expired", 1024, 31*time.Minute, now)
	seedSized(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"old", 120<<20, 20*time.Minute, now)
	seedSized(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"new", 1024, time.Minute, now)

	var logs []string
	logf := func(msg string) { logs = append(logs, msg) }
	res, err := Sweep(drv, 2*time.Hour, now)
	if err != nil {
		t.Fatalf("清扫失败：%v", err)
	}
	if len(res.Expired) != 1 || len(res.Evicted) != 1 {
		t.Fatalf("应分别记下一份过期删除与一份容量淘汰，实际：%+v", res)
	}
	logResult(logf, res)
	if len(logs) != 2 {
		t.Fatalf("应输出两行日志，实际：%v", logs)
	}
	// 两类删除的原因在日志里必须可区分。
	if !strings.Contains(logs[0], "过期") || !strings.Contains(logs[0], storage.DispatchKeyPrefix+"expired") {
		t.Fatalf("过期删除的日志应点名对象：%s", logs[0])
	}
	if !strings.Contains(logs[1], "容量淘汰") || !strings.Contains(logs[1], storage.DispatchKeyPrefix+"old") {
		t.Fatalf("容量淘汰的日志应点名对象：%s", logs[1])
	}
	// 日志含字节数，不含任何 32 位十六进制凭据串。
	if !strings.Contains(logs[0], "1024") {
		t.Fatalf("日志应记录字节数：%s", logs[0])
	}
	credRe := regexp.MustCompile(`[0-9a-f]{32}`)
	for _, l := range logs {
		if credRe.MatchString(l) {
			t.Fatalf("日志不应包含凭据串：%s", l)
		}
	}
}

// TestEnforceCapacityOnLanding 断言落地即核算：一个新的分发物落地后立刻触发
// 容量核算，最老的分发物当场被淘汰（不等到下一轮清扫）。
func TestEnforceCapacityOnLanding(t *testing.T) {
	drv, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建存储驱动失败：%v", err)
	}
	now := time.Now()
	old := seedSized(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"old", 80<<20, 5*time.Minute, now)

	// 新分发物落地：合计 160 MiB，超上限。
	newer := seedSized(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"new", 80<<20, time.Minute, now)

	evicted, err := EnforceCapacity(drv)
	if err != nil {
		t.Fatalf("容量核算失败：%v", err)
	}
	if len(evicted) != 1 || evicted[0].Key != storage.DispatchKeyPrefix+"old" {
		t.Fatalf("应淘汰最老的分发物，实际：%+v", evicted)
	}
	if exists(old) {
		t.Fatal("最老的分发物应被立即淘汰")
	}
	if !exists(newer) {
		t.Fatal("新落地的分发物不应被淘汰")
	}
}

// TestEnforceCapacityKeepsWithinLimit 断言额度内不淘汰任何对象。
func TestEnforceCapacityKeepsWithinLimit(t *testing.T) {
	drv, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建存储驱动失败：%v", err)
	}
	now := time.Now()
	keep := seedSized(t, drv, storage.BucketTemp, storage.DispatchKeyPrefix+"keep", 1024, time.Minute, now)

	evicted, err := EnforceCapacity(drv)
	if err != nil {
		t.Fatalf("容量核算失败：%v", err)
	}
	if len(evicted) != 0 {
		t.Fatalf("额度内不应淘汰：%+v", evicted)
	}
	if !exists(keep) {
		t.Fatal("额度内的分发物不应被删除")
	}
}
