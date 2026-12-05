package main

import "trojan_for_linux/core"

// 主程序逻辑：shellcode 变体不做防沙箱检测，直接进入统一主循环。
func main() {
	core.MainLoop()
}
