package core

import (
	"os/exec"
	"syscall"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// CommandExec 执行操作员下发的命令并回传输出。
//
// 命令必须原样交给 cmd.exe：Go 的 os/exec 会按 CreateProcess 规则重新拼 argv
// （对每个参数做引号/反斜杠转义），把 "/c" 后面的整条命令当成一个参数再转义一遍，
// 结果命令里的 " 变成 \"、`findstr "x"` 这类写法直接失败。这里用 SysProcAttr.CmdLine
// 传原始命令行，等价于在命令行窗口里手工执行。
//
// 同时用 CombinedOutput 收 stderr：net use、reg 等命令的错误信息都走 stderr，
// 只取 stdout 时失败原因会丢失，只剩一个 "exit status 2"。
func CommandExec(newkey string, task_type string, task_time int64, cmd string) {
	rst := "命令已执行"
	c := exec.Command("cmd.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: "cmd.exe /c " + cmd}
	output, errExec := c.CombinedOutput()
	outputUtf8, errGBK := simplifiedchinese.GBK.NewDecoder().Bytes(output)
	if errGBK != nil {
		outputUtf8 = []byte("命令执行成功但编码转换错误！")
	}
	if errExec != nil {
		rst = "命令：" + cmd + " 执行失败！报错：" + errExec.Error()
		if len(output) > 0 {
			rst += "\n" + string(outputUtf8)
		}
	} else {
		rst = "命令执行成功!\n" + string(outputUtf8)
	}
	TaskRetInfo(newkey, rst, task_time)
}
