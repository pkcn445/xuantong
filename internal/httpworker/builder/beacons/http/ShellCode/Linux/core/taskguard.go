package core

import "fmt"

// runTask 在独立协程里执行任务体，并兜住 panic。
//
// 后门崩掉不是小事：会话随之丢失，主机要等监听器侧 TTL 过期才重新上线，
// 期间操作员看到的是「主机离线」。一个畸形任务就能远程杀掉后门，
// 所以任务体统一走这里，不允许 panic 逃出任务协程。
func runTask(newkey string, taskTime int64, fn func()) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				reportTaskCrash(newkey, taskTime, r)
			}
		}()
		fn()
	}()
}

// reportTaskCrash 把崩溃转成一条失败结果：操作员要看到这条任务失败，
// 而不是永远没有结果。上报本身再崩也不能带走进程。
func reportTaskCrash(newkey string, taskTime int64, r interface{}) {
	defer func() { _ = recover() }()
	TaskRetInfo(newkey, "任务执行异常："+fmt.Sprint(r), taskTime)
}
