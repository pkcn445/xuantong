package model

import (
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PayloadBinding 是监听器侧的「载荷标识 → 主机标识」绑定表。
//
// 用途：让监听器记住"这份载荷标识上线过哪台主机"。绑定策略为宽松时它只作
// 溯源记录；为严格时它同时是准入条件——同一载荷标识换主机标识的握手被拒绝。
//
// 表里**只存公开值**：载荷标识（后门握手上报的那串随机 hex）与主机标识。
// 载荷密钥、监听器秘密、会话密钥一律不落库——它们是"谁能冒充这份载荷"的
// 判据，落进数据库就等于把判据交了出去。
type PayloadBinding struct {
	// PayloadSalt 是载荷标识（hex 32 字符）：每次编译生成一份载荷就换一个。
	PayloadSalt string `gorm:"primaryKey;size:64" json:"payload_salt"`
	// BeaconID 是该载荷标识首次上线时使用的主机标识。
	BeaconID string `gorm:"index;size:64" json:"beacon_id"`
	// FirstBoundAt 是首次绑定时间（Unix 秒）。
	FirstBoundAt int64 `json:"first_bound_at"`
	// LastHandshakeAt 是最近一次握手时间（Unix 秒）。
	LastHandshakeAt int64 `json:"last_handshake_at"`
}

// TableName 指定表名（与其它模型一致显式声明）。
func (PayloadBinding) TableName() string {
	return "payload_binding"
}

// BindPayloadSalt 记录一次「载荷标识 → 主机标识」的绑定。
//
// 返回值 conflict 为 true 表示该载荷标识此前已绑定到**另一个**主机标识：
// 调用方在严格模式下必须拒绝这次握手。既有绑定在任何模式下都**不改写**——
// 只刷新最近握手时间，避免"后来者"把先来者的绑定抢走。
//
// 同一载荷标识反复连接同一主机标识是幂等的（conflict=false）。
func BindPayloadSalt(db *gorm.DB, salt, beaconID string, now int64) (conflict bool, err error) {
	if db == nil || salt == "" || beaconID == "" {
		return false, nil
	}
	row := PayloadBinding{
		PayloadSalt:     salt,
		BeaconID:        beaconID,
		FirstBoundAt:    now,
		LastHandshakeAt: now,
	}
	// 最多重试两轮：插入与查询之间若被并发删除/改写，再来一次即可收敛。
	for attempt := 0; attempt < 3; attempt++ {
		// 首次绑定：插入成功即完成；已存在则走下面的冲突判定。
		res := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
		if res.Error != nil {
			return false, res.Error
		}
		if res.RowsAffected > 0 {
			return false, nil
		}
		var existing PayloadBinding
		if err := db.Where("payload_salt = ?", salt).First(&existing).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				// 与上面的插入并发后被别人抢先写掉了：重试一轮。
				continue
			}
			return false, err
		}
		// 既有绑定绝不改写，只刷新握手时间。
		if err := db.Model(&PayloadBinding{}).
			Where("payload_salt = ?", salt).
			Update("last_handshake_at", now).Error; err != nil {
			return false, err
		}
		return existing.BeaconID != beaconID, nil
	}
	return false, errors.New("载荷标识绑定写入未收敛")
}

// LookupPayloadBinding 查出某载荷标识的绑定记录；不存在时返回 (nil, nil)。
func LookupPayloadBinding(db *gorm.DB, salt string) (*PayloadBinding, error) {
	if db == nil || salt == "" {
		return nil, nil
	}
	var row PayloadBinding
	err := db.Where("payload_salt = ?", salt).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}
