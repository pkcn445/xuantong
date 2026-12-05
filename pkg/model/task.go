package model

// 任务日志
type TaskLog struct {
	// 主键是任务 ID：旧版以秒级 task_time 作主键，同秒下发的任务会互相覆盖
	Id          string `json:"id" gorm:"primary_key"`
	HostId      string `json:"host_id" gorm:"index"` // 归属主机，结果按 (host_id,id) 回写，避免跨主机串写
	Username    string `json:"username"`
	Type        string `json:"type"`
	TaskContent string `json:"task_content"`
	Result      string `json:"result"`
	TaskTime    int64  `json:"task_time" gorm:"index"`
	// Token 是下发给后门的匹配令牌，后门原样回带；
	// 老后门不带任务 ID，只能靠它精确匹配（同秒多任务不会串写）
	Token int64 `json:"-" gorm:"index"`
}

func (tasklog TaskLog) TableName() string {
	return "c2_task_log"
}

// 主机任务
type HostTask struct {
	Id          string `json:"id"` // 任务唯一标识，后门原样回带用于结果匹配
	Type        string `json:"type"`
	Time        int64  `json:"time"`
	TaskContent string `json:"task_content"`
}

// 返回执行结果
type TaskRst struct {
	Id     string `json:"id"` // 回带任务标识；为空时按时间戳兜底匹配
	Time   int64  `json:"time"`
	Result string `json:"result"`
	// Sleep 是后门上报时的基础 sleep（0x002 后可变化），用于刷新在线判定余量。
	Sleep int `json:"sleep,omitempty"`
}
