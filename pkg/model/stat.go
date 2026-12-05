package model

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// TaskStat 是 master 侧按日累计的任务下发计数（master.db）。
//
// 只统计经 master 成功排入 worker 队列的任务；独立操作员客户端直连 worker
// 下发的任务不计入。日期使用服务器本地日期（YYYY-MM-DD）。
type TaskStat struct {
	Date    string `gorm:"primaryKey" json:"date"`
	Count   int64  `json:"count"`
	Updated int64  `json:"updated"`
}

// TableName 指定表名。
func (TaskStat) TableName() string {
	return "task_stat"
}

// DashboardDaily 是仪表盘按日留存的主机快照。
//
// 快照在每次处理聚合请求时按当天 upsert，历史日期不回填、不插值。
type DashboardDaily struct {
	Date        string `gorm:"primaryKey" json:"date"`
	HostsTotal  int    `json:"hosts_total"`
	HostsOnline int    `json:"hosts_online"`
	Updated     int64  `json:"updated"`
}

// TableName 指定表名。
func (DashboardDaily) TableName() string {
	return "dashboard_daily"
}

// RecordTaskStat 把某日的任务计数加一；不存在时插入。
func RecordTaskStat(date string) error {
	now := time.Now().Unix()
	return DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "date"}},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"count":   gorm.Expr("count + 1"),
			"updated": now,
		}),
	}).Create(&TaskStat{Date: date, Count: 1, Updated: now}).Error
}

// TaskStatTotals 返回任务下发总数与指定日期（通常为今天）的计数。
func TaskStatTotals(date string) (total, day int64, err error) {
	if err = DB.Model(&TaskStat{}).Select("COALESCE(SUM(count), 0)").Scan(&total).Error; err != nil {
		return 0, 0, err
	}
	var row TaskStat
	if err = DB.Where("date = ?", date).First(&row).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return total, 0, nil
		}
		return 0, 0, err
	}
	return total, row.Count, nil
}

// TaskStatByDates 按日期批量取任务计数；缺失日期不出现在返回的 map 中。
func TaskStatByDates(dates []string) (map[string]int64, error) {
	out := make(map[string]int64)
	if len(dates) == 0 {
		return out, nil
	}
	var rows []TaskStat
	if err := DB.Where("date IN ?", dates).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.Date] = row.Count
	}
	return out, nil
}

// UpsertDashboardDaily 写入或更新某日的主机快照。
func UpsertDashboardDaily(date string, hostsTotal, hostsOnline int) error {
	now := time.Now().Unix()
	return DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "date"}},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"hosts_total":  hostsTotal,
			"hosts_online": hostsOnline,
			"updated":      now,
		}),
	}).Create(&DashboardDaily{
		Date: date, HostsTotal: hostsTotal, HostsOnline: hostsOnline, Updated: now,
	}).Error
}

// DashboardDailyByDates 按日期批量取主机快照；缺失日期不出现在返回的 map 中。
func DashboardDailyByDates(dates []string) (map[string]DashboardDaily, error) {
	out := make(map[string]DashboardDaily)
	if len(dates) == 0 {
		return out, nil
	}
	var rows []DashboardDaily
	if err := DB.Where("date IN ?", dates).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.Date] = row
	}
	return out, nil
}
