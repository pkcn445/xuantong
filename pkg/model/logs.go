package model

import (
	"log"
	"sync"
	"time"

	"xuantong/sdk/util"
)

// SystemLogMaxRows 是系统日志表保留的行数上限。
//
// 系统日志此前没有任何上限：监听器节点的握手失败、nc 节点的接入记录等
// 都是攻击者可以反复触发的写入点——每次触发写一行，无人清理时节点库
// 会持续膨胀，把磁盘吃满，并让真正的运维日志淹没在噪声里。
//
// 上限取值远高于正常运维需要：节点跑几个月也用不到这么多行。
const SystemLogMaxRows = 20000

// systemLogTrimInterval 是两次裁剪之间的最小间隔。
//
// 裁剪要执行一条 DELETE，写入频繁时每次都裁会把库拖慢。按间隔节流：
// 攒够一批再裁一次。
const systemLogTrimInterval = 30 * time.Second

// systemLogTrim 记录上次裁剪的时刻。
var systemLogTrim struct {
	mu   sync.Mutex
	last time.Time
}

// SystemLog 记录系统日志。
func SystemLog(path, loginfo string) {
	syslog := SystemLogModel{
		Id:         util.CreateUUID(),
		SysLogTime: time.Now().Unix(),
		Content:    loginfo,
		Path:       path,
	}
	if err := DB.Create(&syslog).Error; err != nil {
		log.Println("记录系统日志错误！", err.Error())
		return
	}
	trimSystemLog()
}

// TrimSystemLog 裁剪系统日志表，保留最近 SystemLogMaxRows 行。
//
// 独立导出是为了给测试与「日志表异常膨胀时手工收拾」用。
func TrimSystemLog() error {
	var total int64
	if err := DB.Model(&SystemLogModel{}).Count(&total).Error; err != nil {
		return err
	}
	if total <= SystemLogMaxRows {
		return nil
	}
	excess := int(total - SystemLogMaxRows)
	// 按时间升序取最旧的若干行删掉；同一秒内写多行时用主键做次序的兜底
	// 不必要——时间相同的老行与新行内容同样有保留价值。
	var ids []string
	if err := DB.Model(&SystemLogModel{}).
		Order("sys_log_time asc").Limit(excess).Pluck("id", &ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	return DB.Where("id IN ?", ids).Delete(&SystemLogModel{}).Error
}

// trimSystemLog 按间隔节流地裁剪系统日志。
func trimSystemLog() {
	systemLogTrim.mu.Lock()
	now := time.Now()
	if now.Sub(systemLogTrim.last) < systemLogTrimInterval {
		systemLogTrim.mu.Unlock()
		return
	}
	systemLogTrim.last = now
	systemLogTrim.mu.Unlock()

	if err := TrimSystemLog(); err != nil {
		log.Println("裁剪系统日志错误！", err.Error())
	}
}

// UserLoginLogs 记录用户登录日志。
func UserLoginLogs(username, ip, status string) {
	loginlog := UserLoginLog{
		Id:               util.CreateUUID(),
		Username:         username,
		Ip:               ip,
		Status:           status,
		UserLoginLogTime: time.Now().Unix(),
	}
	if err := DB.Create(&loginlog).Error; err != nil {
		log.Println("记录用户登录日志错误！", err.Error())
	}
}
