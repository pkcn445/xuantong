//go:build linux

package sysinfo

import (
	"testing"
	"time"
)

func resetCache() {
	cacheMu.Lock()
	cached = SnapshotData{}
	cachedAt = time.Time{}
	cacheMu.Unlock()
}

func TestSnapshot(t *testing.T) {
	resetCache()
	start := time.Now()
	snap := Snapshot()
	first := time.Since(start)
	if !snap.Available {
		t.Fatalf("Linux 上资源采样不可用：%s", snap.Error)
	}
	if snap.CPU.Cores <= 0 {
		t.Fatalf("CPU 核数 = %d", snap.CPU.Cores)
	}
	if snap.Mem.TotalMB <= 0 {
		t.Fatalf("内存总量 = %d", snap.Mem.TotalMB)
	}
	if snap.Master.Arch == "" || snap.Master.Uptime == "" {
		t.Fatalf("主机信息不完整：%+v", snap.Master)
	}
	if first < sampleWindow {
		t.Fatalf("首次采样耗时应不少于采样窗口：%v", first)
	}

	start = time.Now()
	cachedSnap := Snapshot()
	second := time.Since(start)
	if second > 50*time.Millisecond {
		t.Fatalf("第二次采样未命中缓存：%v", second)
	}
	if cachedSnap.Mem.TotalMB != snap.Mem.TotalMB {
		t.Fatalf("缓存内容不一致：%d != %d", cachedSnap.Mem.TotalMB, snap.Mem.TotalMB)
	}
}

func TestSummary(t *testing.T) {
	resetCache()
	summary := Summary()
	if !summary.Available {
		t.Fatal("Linux 上摘要应可用")
	}
	if summary.CPUCores <= 0 || summary.MemTotalMB <= 0 {
		t.Fatalf("摘要不完整：%+v", summary)
	}
	if summary.DiskTotalGB <= 0 {
		t.Fatalf("磁盘总量 = %v", summary.DiskTotalGB)
	}
}
