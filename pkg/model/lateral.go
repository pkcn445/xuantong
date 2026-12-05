package model

import "gorm.io/gorm"

// LateralLink 是一条横向链路在监听器节点本地的台账。
//
// 密钥不落库：link_key/relay_key 由节点秘密 + link_id 派生（或实现者用
// 节点本地密钥加密存储）。本表只记录编排与展示所需的公开元数据。
type LateralLink struct {
	LinkId       string `gorm:"primaryKey" json:"link_id"`
	ParentHostId string `gorm:"index" json:"parent_host_id"`
	ChildHostId  string `gorm:"index" json:"child_host_id"`
	Transport    string `json:"transport"`
	Direction    string `json:"direction"`
	ParentAddr   string `json:"parent_addr"`
	LeafAddr     string `json:"leaf_addr"`
	Technique    string `json:"technique"`
	State        string `gorm:"index" json:"state"`
	Depth        int    `json:"depth"`
	ObjectKey    string `json:"object_key"`
	Filename     string `json:"filename"`
	Sha256       string `json:"sha256"`
	SizeBytes    int64  `json:"size_bytes"`
	Remark       string `json:"remark"`
	Operator     string `json:"operator"`
	LastError    string `json:"last_error"`
	CreatedAt    int64  `json:"created_at"`
	UpdatedAt    int64  `json:"updated_at"`
}

// TableName 指定表名。
func (LateralLink) TableName() string { return "lateral_link" }

// 横向投递台账的终态。
const (
	// LateralDeliveryAccepted 是投递已受理、后台管线仍在等结果。
	LateralDeliveryAccepted = "accepted"
	// LateralDeliverySucceeded 是投递成功。
	LateralDeliverySucceeded = "succeeded"
	// LateralDeliveryFailed 是投递失败。
	LateralDeliveryFailed = "failed"
	// LateralDeliveryTimeout 是等待结果超时（任务可能仍在执行）。
	LateralDeliveryTimeout = "timeout"
)

// LateralDelivery 是 master 侧的一键横向投递（0xB8）结构化台账。
//
// 与执行日志（user_opt_log）双轨：审计是人读的中文句子，本表是机器读的
// 终态，供拓扑视图与 MCP 按 link_id 关联投递推进状态。
//
// 明文口令、PULL 凭据、数据面路由与载荷摘要绝不落库——detail 只取 0xB8
// 结果首行，与审计内容同口径。
type LateralDelivery struct {
	LinkId       string `gorm:"primaryKey" json:"link_id"`
	Worker       string `gorm:"index" json:"worker"`
	ParentHostId string `gorm:"index" json:"parent_host_id"`
	Target       string `json:"target"`
	Technique    string `json:"technique"`
	Operator     string `json:"operator"`
	State        string `gorm:"index" json:"state"`
	Detail       string `json:"detail"`
	AutoStart    bool   `json:"auto_start"`
	AcceptedAt   int64  `json:"accepted_at"`
	FinishedAt   int64  `json:"finished_at"`
}

// TableName 指定表名。
func (LateralDelivery) TableName() string { return "lateral_delivery" }

// UpsertLateralDelivery 写入或更新一条投递台账（按 link_id 主键）。
//
// 受理点写 accepted，终态回写 succeeded/failed/timeout。返回错误由调用方
// 决定如何降级——台账写失败不应改变投递编排本身的语义。
func UpsertLateralDelivery(row *LateralDelivery) error {
	if row == nil || row.LinkId == "" {
		return gorm.ErrRecordNotFound
	}
	return DB.Save(row).Error
}

// GetLateralDelivery 按 link_id 取一条投递台账记录。
func GetLateralDelivery(linkID string) (*LateralDelivery, error) {
	var row LateralDelivery
	if err := DB.Where("link_id = ?", linkID).First(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// ListLateralDeliveries 返回全部投递台账记录（按受理时间倒序）。
func ListLateralDeliveries() ([]LateralDelivery, error) {
	var list []LateralDelivery
	err := DB.Order("accepted_at desc").Find(&list).Error
	return list, err
}

// LateralDeliveryMap 按 link_id 索引投递台账，供拓扑聚合一次性关联多条边。
func LateralDeliveryMap() (map[string]LateralDelivery, error) {
	list, err := ListLateralDeliveries()
	if err != nil {
		return nil, err
	}
	out := make(map[string]LateralDelivery, len(list))
	for _, row := range list {
		out[row.LinkId] = row
	}
	return out, nil
}
