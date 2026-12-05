package model

// ProxyUpstream 是一条「代理节点互联通道」记录（proxy_worker.db）。
//
// 它指向一台上游代理节点的 SOCKS5 出口：下游代理节点用这条通道把外部连接
// 接力到上游节点的网络。PasswordCipher 是上游转发的一次性外部客户端凭据的
// AES 密文（用本节点 keys.local_key 加密），只在运行时解密，列表与日志均不返回。
type ProxyUpstream struct {
	Id             string `gorm:"primaryKey" json:"id"`
	Name           string `gorm:"column:name" json:"name"`
	PeerAddr       string `gorm:"column:peer_addr" json:"peer_addr"`
	PeerForwardID  string `gorm:"column:peer_forward_id" json:"peer_forward_id"`
	Username       string `gorm:"column:username" json:"username"`   // SOCKS5 用户名（= 上游转发 ID，可展示）
	PasswordCipher string `gorm:"column:password_cipher" json:"-"`   // 上游客户端凭据密文（json 不输出）
	Status         string `gorm:"column:status;index" json:"status"` // active / error
	LastError      string `gorm:"column:last_error" json:"last_error"`
	CreatedBy      string `gorm:"column:created_by" json:"created_by"`
	CreatedAt      int64  `gorm:"column:created_at;index" json:"created_at"`
	LastOkAt       int64  `gorm:"column:last_ok_at" json:"last_ok_at"`
	Remark         string `gorm:"column:remark" json:"remark"`
}

// TableName 指定表名。
func (ProxyUpstream) TableName() string { return "proxy_upstream" }

// 互联通道运行状态。
const (
	ProxyUpstreamActive = "active"
	ProxyUpstreamError  = "error"
)

// CreateProxyUpstream 写入一条互联通道。
func CreateProxyUpstream(u *ProxyUpstream) error { return DB.Create(u).Error }

// ListProxyUpstreams 返回全部互联通道（按创建时间倒序）。
func ListProxyUpstreams() ([]ProxyUpstream, error) {
	var list []ProxyUpstream
	err := DB.Order("created_at DESC").Find(&list).Error
	return list, err
}

// GetProxyUpstream 按 ID 取互联通道。
func GetProxyUpstream(id string) (*ProxyUpstream, error) {
	var u ProxyUpstream
	if err := DB.Where("id = ?", id).First(&u).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

// DeleteProxyUpstream 删除一条互联通道。
func DeleteProxyUpstream(id string) error {
	return DB.Where("id = ?", id).Delete(&ProxyUpstream{}).Error
}

// UpdateProxyUpstreamStatus 更新状态与最近错误。
func UpdateProxyUpstreamStatus(id, status, lastError string) error {
	return DB.Model(&ProxyUpstream{}).Where("id = ?", id).
		Updates(map[string]any{"status": status, "last_error": lastError}).Error
}

// MarkProxyUpstreamOK 记录一次成功握手时间并清空错误。
func MarkProxyUpstreamOK(id string, at int64) error {
	return DB.Model(&ProxyUpstream{}).Where("id = ?", id).
		Updates(map[string]any{"status": ProxyUpstreamActive, "last_error": "", "last_ok_at": at}).Error
}
