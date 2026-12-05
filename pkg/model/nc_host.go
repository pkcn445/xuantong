package model

import (
	"time"
)

// NcHost 是一条 nc 反弹主机记录（nc_worker.db）。
//
// 一条记录对应一次裸 TCP 连接：连接建立时写入并把 Alive 置为 true，
// 连接结束（EOF / RST / 主动下线 / 进程退出）时置为 false 并写入 DisconnectedAt。
// 记录不按 IP 合并——裸 TCP 没有稳定的主机标识，同一 IP 重连会生成新记录。
// Remark 属于记录级，重连不继承；ring buffer 与终端占用是内存态，不落库。
type NcHost struct {
	Id             string `gorm:"primaryKey" json:"id"`
	RemoteIP       string `gorm:"column:remote_ip;index" json:"remote_ip"`     // 反弹端 IP
	RemotePort     int    `gorm:"column:remote_port" json:"remote_port"`       // 反弹端源端口
	ListenPort     int    `gorm:"column:listen_port;index" json:"listen_port"` // 接入的监听端口
	ConnectedAt    int64  `gorm:"column:connected_at;index" json:"connected_at"`
	DisconnectedAt int64  `gorm:"column:disconnected_at" json:"disconnected_at"`
	Alive          bool   `gorm:"column:alive;index" json:"alive"`
	Remark         string `gorm:"column:remark" json:"remark"`
}

// TableName 指定表名（与其它模型一致显式声明）。
func (NcHost) TableName() string {
	return "nc_host"
}

// CreateNcHost 写入一条新的主机记录。
func CreateNcHost(h *NcHost) error {
	return DB.Create(h).Error
}

// GetNcHost 按连接级 ID 取主机记录。
func GetNcHost(id string) (*NcHost, error) {
	var h NcHost
	if err := DB.Where("id = ?", id).First(&h).Error; err != nil {
		return nil, err
	}
	return &h, nil
}

// ListNcHosts 返回主机记录：在线优先，其次按上线时间倒序。
// aliveOnly 为 true 时只返回在线记录。
func ListNcHosts(aliveOnly bool) ([]NcHost, error) {
	var list []NcHost
	q := DB.Order("alive DESC, connected_at DESC")
	if aliveOnly {
		q = q.Where("alive = ?", true)
	}
	err := q.Find(&list).Error
	return list, err
}

// MarkNcHostOffline 把一条记录置为离线并写入下线时间。
func MarkNcHostOffline(id string, at int64) error {
	if at <= 0 {
		at = time.Now().Unix()
	}
	return DB.Model(&NcHost{}).
		Where("id = ? AND alive = ?", id, true).
		Updates(map[string]any{"alive": false, "disconnected_at": at}).Error
}

// MarkAllNcHostsOffline 把库中遗留的在线记录全部置离线（进程启动时调用）。
// 返回被更新的记录数。
func MarkAllNcHostsOffline(at int64) (int64, error) {
	if at <= 0 {
		at = time.Now().Unix()
	}
	res := DB.Model(&NcHost{}).
		Where("alive = ?", true).
		Updates(map[string]any{"alive": false, "disconnected_at": at})
	return res.RowsAffected, res.Error
}

// SetNcHostRemark 更新备注；空备注表示清空。
func SetNcHostRemark(id, remark string) error {
	return DB.Model(&NcHost{}).Where("id = ?", id).Update("remark", remark).Error
}

// DeleteNcHost 删除一条记录。
func DeleteNcHost(id string) error {
	return DB.Where("id = ?", id).Delete(&NcHost{}).Error
}

// CountNcHosts 返回历史记录总数。
func CountNcHosts() (int64, error) {
	var n int64
	err := DB.Model(&NcHost{}).Count(&n).Error
	return n, err
}

// TrimOfflineHistory 淘汰最早上线且已离线的记录，直到离线记录数回到上限以内。
//
// 反弹端口是对外暴露的：每接入一条裸 TCP 就写一行 nc_host，此前没有任何速率或
// 条数限制，扫描器持续建连/断开就能让节点库无限增长，随后主机列表全量回灌
// master。离线记录受本上限约束，limit<=0 表示不限制。
//
// 返回被淘汰的记录数。
func TrimOfflineHistory(limit int) (int, error) {
	if limit <= 0 {
		return 0, nil
	}
	var offline int64
	if err := DB.Model(&NcHost{}).Where("alive = ?", false).Count(&offline).Error; err != nil {
		return 0, err
	}
	if offline <= int64(limit) {
		return 0, nil
	}
	excess := int(offline - int64(limit))
	var ids []string
	if err := DB.Model(&NcHost{}).Where("alive = ?", false).
		Order("connected_at asc").Limit(excess).Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	res := DB.Where("id IN ?", ids).Delete(&NcHost{})
	return int(res.RowsAffected), res.Error
}
