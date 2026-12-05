//go:build !linux

package sysinfo

// Snapshot 在非 Linux 平台返回明确的不可用状态，不进行任何采样。
func Snapshot() SnapshotData {
	return SnapshotData{Available: false, Error: "当前平台不支持资源采样（仅支持 Linux）"}
}

// Summary 在非 Linux 平台返回明确的不可用状态。
func Summary() SummaryData {
	return SummaryData{Available: false}
}
