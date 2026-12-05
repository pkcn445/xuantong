package core

import (
	"os/exec"
	"strings"
)

// 命令执行
func ExecFile(newkey string, task_type string, task_time int64, cmd string) {
	cmdlines := strings.SplitN(cmd, "|", 2)
	// 内容格式是「路径|参数」，缺分隔符说明任务畸形：
	// 直接取 cmdlines[1] 会越界 panic，把后门带走。
	if len(cmdlines) < 2 {
		TaskRetInfo(newkey, "执行程序任务参数错误：缺少参数分隔符", task_time)
		return
	}
	args := strings.Fields(cmdlines[1])
	rst := cmdlines[0] + "已执行"
	output, err_exec := exec.Command(cmdlines[0], args...).Output()
	if err_exec != nil {
		rst = "程序：" + cmdlines[0] + " 执行失败！报错：" + err_exec.Error()
	} else {
		rst = "执行成功!\n" + string(output)
	}
	TaskRetInfo(newkey, rst, task_time)
	return
}
