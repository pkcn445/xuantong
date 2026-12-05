package model

// 代理 TOP 编排任务状态。
const (
	ProxyTopDraft   = "draft"   // 草稿，可编辑
	ProxyTopRunning = "running" // 执行中，不可编辑
	ProxyTopSuccess = "success" // 全部步骤成功
	ProxyTopFailed  = "failed"  // 某一步失败后终止
	ProxyTopAborted = "aborted" // 操作员手动终止
)

// ProxyTopPlan 是代理 TOP 的编排草稿/任务（master.db）。
//
// 一台代理节点只保留一份 plan（Worker 唯一索引）：保存草稿是覆盖式，
// 执行时把执行前的图快照写进 SnapshotJSON，失败/中止后可按快照恢复。
// GraphJSON / SnapshotJSON / ProgressJSON 均为前端约定的图 JSON 文本，
// 不含任何凭据。
type ProxyTopPlan struct {
	Id           string `gorm:"primaryKey" json:"id"`
	Worker       string `gorm:"column:worker;uniqueIndex" json:"worker"`
	Name         string `gorm:"column:name" json:"name"`
	GraphJSON    string `gorm:"column:graph_json" json:"-"`
	SnapshotJSON string `gorm:"column:snapshot_json" json:"-"`
	ProgressJSON string `gorm:"column:progress_json" json:"-"`
	Status       string `gorm:"column:status;index" json:"status"`
	Error        string `gorm:"column:error" json:"error"`
	CreatedBy    string `gorm:"column:created_by" json:"created_by"`
	CreatedAt    int64  `gorm:"column:created_at" json:"created_at"`
	UpdatedAt    int64  `gorm:"column:updated_at;index" json:"updated_at"`
	StartedAt    int64  `gorm:"column:started_at" json:"started_at"`
	FinishedAt   int64  `gorm:"column:finished_at" json:"finished_at"`
}

// TableName 指定表名。
func (ProxyTopPlan) TableName() string { return "proxy_top_plan" }

// GetProxyTopPlan 按代理节点名取 plan（不存在返回 (nil, nil)）。
func GetProxyTopPlan(worker string) (*ProxyTopPlan, error) {
	var p ProxyTopPlan
	err := DB.Where("worker = ?", worker).First(&p).Error
	if err != nil {
		if err.Error() == "record not found" {
			return nil, nil
		}
		return nil, err
	}
	return &p, nil
}

// SaveProxyTopPlan 新建或覆盖式保存指定节点的 plan。
func SaveProxyTopPlan(p *ProxyTopPlan) error {
	old, err := GetProxyTopPlan(p.Worker)
	if err != nil {
		return err
	}
	if old == nil {
		return DB.Create(p).Error
	}
	p.Id = old.Id
	p.CreatedAt = old.CreatedAt
	return DB.Model(&ProxyTopPlan{}).Where("id = ?", old.Id).
		Select("name", "graph_json", "snapshot_json", "progress_json", "status", "error",
			"updated_at", "started_at", "finished_at", "created_by").
		Updates(p).Error
}

// UpdateProxyTopPlanRun 更新执行态字段。
func UpdateProxyTopPlanRun(id, status, error, progressJSON string, updatedAt, startedAt, finishedAt int64) error {
	return DB.Model(&ProxyTopPlan{}).Where("id = ?", id).Updates(map[string]any{
		"status": status, "error": error, "progress_json": progressJSON,
		"updated_at": updatedAt, "started_at": startedAt, "finished_at": finishedAt,
	}).Error
}
