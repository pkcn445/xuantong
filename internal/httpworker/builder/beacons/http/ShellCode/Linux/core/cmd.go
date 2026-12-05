package core

import (
	"os/exec"
)

// 命令执行
func CommandExec(newkey string, task_type string, task_time int64, cmd string) string {
	output, err_exec := exec.Command("sh", "-c", cmd).Output()
	rst := ""
	if err_exec != nil {
		rst = "命令：" + cmd + " 执行失败！报错：" + err_exec.Error()
	} else {
		rst = "命令执行成功!\n" + string(output)
	}
	TaskRetInfo(newkey, rst, task_time)
	return ""
}
