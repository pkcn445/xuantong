package model

import (
	"fmt"
	"strings"
)

// 代理转发持久状态。运行期的控制隧道在线状态与流量不落库。
const (
	ProxyForwardActive    = "active"     // 监听器已绑定，等待或已接入后门
	ProxyForwardBindError = "bind_error" // 端口重绑失败，退避重试
	ProxyForwardClosed    = "closed"     // 操作员关闭或已删除前状态
)

// 转发目标模式（mode 列）。
//
// port 是存量语义：监听口只转发到一个固定目标；socks5 是 RFC1928 动态目标：
// 监听口按 SOCKS5 协议接入，每个 CONNECT 请求自带目标。
const (
	ProxyForwardModePort   = "port"
	ProxyForwardModeSocks5 = "socks5"
)

// 转发出口模式（exit_mode 列）。
//
// beacon 是缺省与存量语义：由后门拨目标；worker：由代理节点本机拨目标
// （不依赖后门）；upstream：经「代理节点互联通道」由上游代理节点的 SOCKS5
// 出口拨目标（多级接力的基础）。
const (
	ProxyForwardExitBeacon   = "beacon"
	ProxyForwardExitWorker   = "worker"
	ProxyForwardExitUpstream = "upstream"
)

// 0xB5 数据面传输方式（relay_transport 列）。
//
// direct 是缺省：后门直拨代理节点；lateral：后门经横向链路的字节流
// OPEN(connect) 打开到代理节点的通道（不出网内网叶子用）。
const (
	ProxyForwardRelayDirect  = "direct"
	ProxyForwardRelayLateral = "lateral"
)

// ProxyForward 是一条端口转发记录（proxy_worker.db）。
//
// 一条记录对应一个长期监听的 TCP 端口与一个固定目标。KeyCipher 是 16 位转发
// access key 的 AES 密文（用 proxy_worker 自持的 keys.local_key 加密），只在 CreateForward /
// GetForwardTask 时解密，列表与日志均不返回明文。
//
// ClientKeyCipher 是**外部客户端**凭据的密文，与 KeyCipher 完全分离：前者由
// 操作员分发给转发端口的使用者，后者只给后端连控制隧道用。两者面向的受众、
// 生命周期与暴露面都不同，混用会让「后端 key 泄露」与「客户端 key 泄露」
// 互相牵连。列表接口不返回该凭据，只在创建响应与一次性展示接口里回显。
type ProxyForward struct {
	Id              string `gorm:"primaryKey" json:"id"`
	ListenerWorker  string `gorm:"column:listener_worker;index" json:"listener_worker"` // 主机所属监听器节点名（展示/审计）
	HostID          string `gorm:"column:host_id;index" json:"host_id"`
	HostName        string `gorm:"column:host_name" json:"host_name"`
	HostIP          string `gorm:"column:host_ip" json:"host_ip"`
	HostOS          string `gorm:"column:host_os" json:"host_os"`
	Target          string `gorm:"column:target" json:"target"` // 固定目标 host:port；socks5 模式为 "-"
	ListenPort      int    `gorm:"column:listen_port;index" json:"listen_port"`
	Mode            string `gorm:"column:mode" json:"mode"`                               // port / socks5（存量记录为空，读取时归一为 port）
	ExitMode        string `gorm:"column:exit_mode" json:"exit_mode"`                     // beacon / worker / upstream（存量记录为空，归一为 beacon）
	UpstreamLinkID  string `gorm:"column:upstream_link_id;index" json:"upstream_link_id"` // exit_mode=upstream 时的互联通道 ID
	RelayTransport  string `gorm:"column:relay_transport" json:"relay_transport"`         // direct / lateral（存量记录为空，归一为 direct）
	KeyCipher       string `gorm:"column:key_cipher" json:"-"`                            // 转发 key 密文（json 不输出）
	ClientKeyCipher string `gorm:"column:client_key_cipher" json:"-"`                     // 外部客户端凭据密文（json 不输出）
	Status          string `gorm:"column:status;index" json:"status"`                     // active / bind_error / closed
	LastError       string `gorm:"column:last_error" json:"last_error"`
	CreatedBy       string `gorm:"column:created_by" json:"created_by"`
	CreatedAt       int64  `gorm:"column:created_at;index" json:"created_at"`
	ConnectedAt     int64  `gorm:"column:connected_at" json:"connected_at"`
	DisconnectedAt  int64  `gorm:"column:disconnected_at" json:"disconnected_at"`
	Remark          string `gorm:"column:remark" json:"remark"`
}

// TableName 指定表名。
func (ProxyForward) TableName() string {
	return "proxy_forward"
}

// CreateProxyForward 写入一条转发记录。
func CreateProxyForward(f *ProxyForward) error {
	return DB.Create(f).Error
}

// GetProxyForward 按 ID 取转发记录。
func GetProxyForward(id string) (*ProxyForward, error) {
	var f ProxyForward
	if err := DB.Where("id = ?", id).First(&f).Error; err != nil {
		return nil, err
	}
	return &f, nil
}

// ListProxyForwards 返回转发记录：active 优先，其次按创建时间倒序。
// aliveOnly 为 true 时不返回 closed 记录。
func ListProxyForwards(aliveOnly bool) ([]ProxyForward, error) {
	var list []ProxyForward
	q := DB.Order("status = 'active' DESC, created_at DESC")
	if aliveOnly {
		q = q.Where("status <> ?", ProxyForwardClosed)
	}
	err := q.Find(&list).Error
	return list, err
}

// ListActiveProxyForwards 返回所有 active 记录（进程启动恢复监听用）。
func ListActiveProxyForwards() ([]ProxyForward, error) {
	var list []ProxyForward
	err := DB.Where("status = ?", ProxyForwardActive).Order("created_at ASC").Find(&list).Error
	return list, err
}

// UpdateProxyForwardStatus 更新状态与最近错误。
func UpdateProxyForwardStatus(id, status, lastError string) error {
	return DB.Model(&ProxyForward{}).Where("id = ?", id).
		Updates(map[string]any{"status": status, "last_error": lastError}).Error
}

// SetProxyForwardLastError 只更新最近错误，不改变状态（避免与关闭/删除竞态）。
func SetProxyForwardLastError(id, lastError string) error {
	return DB.Model(&ProxyForward{}).Where("id = ?", id).Update("last_error", lastError).Error
}

// MarkProxyForwardConnected 记录一次控制隧道接入时间。
func MarkProxyForwardConnected(id string, at int64) error {
	return DB.Model(&ProxyForward{}).Where("id = ?", id).
		Updates(map[string]any{"connected_at": at, "last_error": ""}).Error
}

// MarkProxyForwardDisconnected 记录控制隧道断开时间。
func MarkProxyForwardDisconnected(id string, at int64) error {
	return DB.Model(&ProxyForward{}).Where("id = ?", id).
		Update("disconnected_at", at).Error
}

// SetProxyForwardRemark 更新备注；空备注表示清空。
func SetProxyForwardRemark(id, remark string) error {
	return DB.Model(&ProxyForward{}).Where("id = ?", id).Update("remark", remark).Error
}

// DeleteProxyForward 删除一条转发记录。
func DeleteProxyForward(id string) error {
	return DB.Where("id = ?", id).Delete(&ProxyForward{}).Error
}

// ApplyModeDefaults 把空的模式列归一为缺省值（存量记录迁移口径）：
// mode=port、exit_mode=beacon、relay_transport=direct。
//
// 存量记录（本次变更前创建）的模式列在库里是空串；读取方（代理节点恢复、
// 列表展示、幂等比较）一律先归一，避免把空串当成第四种模式。
func (f *ProxyForward) ApplyModeDefaults() {
	if f.Mode == "" {
		f.Mode = ProxyForwardModePort
	}
	if f.ExitMode == "" {
		f.ExitMode = ProxyForwardExitBeacon
	}
	if f.RelayTransport == "" {
		f.RelayTransport = ProxyForwardRelayDirect
	}
	if f.Mode == ProxyForwardModeSocks5 && f.Target == "" {
		// SOCKS5 转发的目标段约定为 "-"：后门不使用固定目标。
		f.Target = "-"
	}
}

// ModeOrDefault 返回归一后的目标模式。
func (f *ProxyForward) ModeOrDefault() string {
	if f.Mode == "" {
		return ProxyForwardModePort
	}
	return f.Mode
}

// ExitModeOrDefault 返回归一后的出口模式。
func (f *ProxyForward) ExitModeOrDefault() string {
	if f.ExitMode == "" {
		return ProxyForwardExitBeacon
	}
	return f.ExitMode
}

// RelayTransportOrDefault 返回归一后的数据面传输方式。
func (f *ProxyForward) RelayTransportOrDefault() string {
	if f.RelayTransport == "" {
		return ProxyForwardRelayDirect
	}
	return f.RelayTransport
}

// RequiresBeacon 表示该转发是否依赖后门控制隧道（exit_mode=beacon）。
//
// worker / upstream 出口由代理节点自己拨号，没有后门参与：这类转发的
// 「控制隧道在线」恒为 true，列表状态直接是 forwarding。
func (f *ProxyForward) RequiresBeacon() bool {
	return f.ExitModeOrDefault() == ProxyForwardExitBeacon
}

// IsSocks5 表示监听口按 SOCKS5 协议接入（mode=socks5）。
func (f *ProxyForward) IsSocks5() bool {
	return f.ModeOrDefault() == ProxyForwardModeSocks5
}

// NormalizeProxyForwardModes 返回一组合法且已归一的 (mode, exitMode, relayTransport)；
// 任一取值非法时返回错误。
//
// 归一与校验放在模型包：代理节点 RPC 层与 master 编排层都按同一张表判定，
// 避免两侧对「空串等于什么」的理解漂移。
func NormalizeProxyForwardModes(mode, exitMode, relayTransport string) (string, string, string, error) {
	mode = strings.TrimSpace(mode)
	if mode == "" {
		mode = ProxyForwardModePort
	}
	switch mode {
	case ProxyForwardModePort, ProxyForwardModeSocks5:
	default:
		return "", "", "", fmt.Errorf("目标模式非法：%q（仅支持 port / socks5）", mode)
	}

	exitMode = strings.TrimSpace(exitMode)
	if exitMode == "" {
		exitMode = ProxyForwardExitBeacon
	}
	switch exitMode {
	case ProxyForwardExitBeacon, ProxyForwardExitWorker, ProxyForwardExitUpstream:
	default:
		return "", "", "", fmt.Errorf("出口模式非法：%q（仅支持 beacon / worker / upstream）", exitMode)
	}

	relayTransport = strings.TrimSpace(relayTransport)
	if relayTransport == "" {
		relayTransport = ProxyForwardRelayDirect
	}
	switch relayTransport {
	case ProxyForwardRelayDirect, ProxyForwardRelayLateral:
	default:
		return "", "", "", fmt.Errorf("数据面传输方式非法：%q（仅支持 direct / lateral）", relayTransport)
	}
	// 横向链路传输只对「后门出口」有意义：worker / upstream 出口由代理节点
	// 自己拨号，不经后门，也就不存在横向链路中转。
	if relayTransport == ProxyForwardRelayLateral && exitMode != ProxyForwardExitBeacon {
		return "", "", "", fmt.Errorf("数据面传输方式 lateral 仅适用于 exit_mode=beacon")
	}
	return mode, exitMode, relayTransport, nil
}

// UpdateProxyForwardModes 补写模式列（存量记录迁移与归一用）。
func UpdateProxyForwardModes(id, mode, exitMode, relayTransport string) error {
	return DB.Model(&ProxyForward{}).Where("id = ?", id).
		Updates(map[string]any{
			"mode":            mode,
			"exit_mode":       exitMode,
			"relay_transport": relayTransport,
		}).Error
}
