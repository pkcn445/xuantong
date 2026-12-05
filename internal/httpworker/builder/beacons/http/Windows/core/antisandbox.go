package core

import (
	"github.com/shirou/gopsutil/cpu"
	"github.com/shirou/gopsutil/disk"
	"github.com/shirou/gopsutil/mem"
	"time"
)

// 获取内存信息
func GetMemoryInfo() int {
	v, err := mem.VirtualMemory()
	if err != nil {
		return 0
	}
	// 将内存转化成MB
	totalMB := v.Total / (1024 * 1024)
	if totalMB < uint64(1024) {
		return 0
	}
	return 1
}

// 获取CPU信息
func GetCPUInfo() int {
	count_nological, err_cpu_nological := cpu.Counts(false)
	if err_cpu_nological != nil {
		return 0
	}
	if count_nological < 2 {
		return 0
	}
	count_logical, err_cpu_logical := cpu.Counts(true)
	if err_cpu_logical != nil {
		return 0
	}
	if count_logical < 4 {
		return 0
	}
	return 1
}

// 获取磁盘
func GetDiskInfo() int {
	partition := "c:\\"
	// 获取分区的使用情况
	usage, err := disk.Usage(partition)
	if err != nil {
		return 0
	}
	totalMB := usage.Total / (1024 * 1024)
	// 打印结果
	if totalMB < uint64(5120) {
		return 0
	}
	return 1
}

// sandboxDelaySeconds 是启动时的延时检测秒数（3 分钟，用于检测沙箱加速时钟）。
const sandboxDelaySeconds = 180

// TimeSleep 延时若干秒并校验时钟未被篡改（沙箱可能加速时钟）。
func TimeSleep() int {
	timenow := time.Now().Unix()
	time.Sleep(time.Second * time.Duration(sandboxDelaySeconds))
	timeend := time.Now().Unix()
	if timeend-timenow == sandboxDelaySeconds {
		return 1
	}
	return 0
}
