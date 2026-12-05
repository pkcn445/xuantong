package model

type SystemLogModel struct {
	Id         string `json:"id" gorm:"primary_key" gorm:"index"`
	Path       string `json:"path"`
	Content    string `json:"content"`
	SysLogTime int64  `json:"sys_log_time"`
}

func (systemlogmodel SystemLogModel) TableName() string {
	return "system_log"
}

type UserLoginLog struct {
	Id               string `json:"id" gorm:"primary_key" gorm:"index"`
	Username         string `json:"username"`
	Ip               string `json:"ip"`
	Status           string `json:"status"`
	UserLoginLogTime int64  `json:"user_login_log_time"`
}

func (userloginlog UserLoginLog) TableName() string {
	return "user_login_log"
}

// UserOptLog 是 master 侧统一执行日志（表 user_opt_log）。
//
// 旧版只记录用户管理等少量操作；执行日志改造后扩展为所有变更类操作的审计表。
// 旧行没有 action/target/ip/message，新列为空，前端按「历史/其他」展示。
type UserOptLog struct {
	Id             string `json:"id" gorm:"primary_key"`
	Username       string `json:"username" gorm:"index"`
	Ip             string `json:"ip"`
	Action         string `json:"action" gorm:"index"`
	TargetType     string `json:"target_type"`
	TargetId       string `json:"target_id" gorm:"index"`
	TargetName     string `json:"target_name"`
	Content        string `json:"content"`
	Result         string `json:"result"`
	Message        string `json:"message"`
	UserOptLogTime int64  `json:"user_opt_log_time" gorm:"index"`
}

func (useroptlog UserOptLog) TableName() string {
	return "user_opt_log"
}
