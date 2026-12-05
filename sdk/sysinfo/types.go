// Package sysinfo 采集 master / worker 所在主机的资源快照。
//
// 实现只依赖标准库与 Linux /proc，不引入第三方依赖；非 Linux 平台返回
// Available=false 而不是 panic 或伪造数据。快照在 2 秒内复用缓存，
// 避免控制台高频刷新时反复采样。
package sysinfo

// Snapshot 是一次主机资源采样的结果。
type SnapshotData struct {
	Available bool      `json:"available"`
	Error     string    `json:"error,omitempty"`
	Master    Host      `json:"master"`
	CPU       CPU       `json:"cpu"`
	Mem       Mem       `json:"mem"`
	Disks     []Disk    `json:"disks"`
	Net       Net       `json:"net"`
	Processes []Process `json:"processes"`
}

// Host 描述采样主机本身。
type Host struct {
	Name      string `json:"name"`
	IP        string `json:"ip"`
	OS        string `json:"os"`
	Kernel    string `json:"kernel"`
	Arch      string `json:"arch"`
	Uptime    string `json:"uptime"`
	GoVersion string `json:"goVersion"`
}

// CPU 描述 CPU 使用率与负载。
type CPU struct {
	Model   string  `json:"model"`
	Cores   int     `json:"cores"`
	Threads int     `json:"threads"`
	Used    float64 `json:"used"`
	Load1   float64 `json:"load1"`
	Load5   float64 `json:"load5"`
	Load15  float64 `json:"load15"`
}

// Mem 描述内存与交换分区（单位 MB）。
type Mem struct {
	TotalMB     int64 `json:"total"`
	UsedMB      int64 `json:"used"`
	SwapTotalMB int64 `json:"swapTotal"`
	SwapUsedMB  int64 `json:"swapUsed"`
}

// Disk 描述一个挂载分区的占用（单位 GB）。
type Disk struct {
	Mount   string  `json:"mount"`
	UsedGB  float64 `json:"used"`
	TotalGB float64 `json:"total"`
	FS      string  `json:"fs"`
}

// Net 描述默认网卡的实时吞吐（单位 KB/s）。
type Net struct {
	RxKBps float64 `json:"rx"`
	TxKBps float64 `json:"tx"`
	Iface  string  `json:"iface"`
}

// Process 是进程排行中的一项。
type Process struct {
	PID  int     `json:"pid"`
	Name string  `json:"name"`
	Cmd  string  `json:"cmd"`
	User string  `json:"user"`
	CPU  float64 `json:"cpu"`
	Mem  float64 `json:"mem"`
}

// Summary 是随 worker 状态上报的轻量系统摘要。
type SummaryData struct {
	Available     bool    `json:"available"`
	OS            string  `json:"os"`
	Arch          string  `json:"arch"`
	CPUCores      int     `json:"cpu_cores"`
	Threads       int     `json:"threads"`
	MemTotalMB    int64   `json:"mem_total"`
	MemUsedMB     int64   `json:"mem_used"`
	Load1         float64 `json:"load1"`
	DiskUsedGB    float64 `json:"disk_used"`
	DiskTotalGB   float64 `json:"disk_total"`
	UptimeSeconds int64   `json:"uptime_seconds"`
}

// Summary 从完整快照汇总出轻量摘要，磁盘按所有分区求和。
func (s SnapshotData) Summary() SummaryData {
	out := SummaryData{
		Available: s.Available, OS: s.Master.OS, Arch: s.Master.Arch,
		CPUCores: s.CPU.Cores, Threads: s.CPU.Threads,
		MemTotalMB: s.Mem.TotalMB, MemUsedMB: s.Mem.UsedMB, Load1: s.CPU.Load1,
	}
	for _, d := range s.Disks {
		out.DiskUsedGB += d.UsedGB
		out.DiskTotalGB += d.TotalGB
	}
	if s.Master.Uptime != "" {
		out.UptimeSeconds = parseUptimeString(s.Master.Uptime)
	}
	return out
}
