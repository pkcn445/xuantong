//go:build !linux

package sysinfo

import "testing"

func TestSnapshotUnavailable(t *testing.T) {
	snap := Snapshot()
	if snap.Available {
		t.Fatal("非 Linux 平台不应声称资源可用")
	}
	if snap.Error == "" {
		t.Fatal("非 Linux 平台应返回不可用原因")
	}
	if Summary().Available {
		t.Fatal("非 Linux 平台的摘要不应声称可用")
	}
}
