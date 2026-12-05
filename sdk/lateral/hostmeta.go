package lateral

import (
	"encoding/json"
	"strings"
)

// HostLateral 是一台主机在横向链路中的元数据。
//
// 这是「主机信息」里横向字段（ListenerWorkerService 的 HostInfoMsg.lateral，
// 内置实现落库为 c2_hostinfo.lateral_json）的规范形状。监听器节点在叶子主机
// 上线时填它，master 的拓扑视图按它把主机挂到链路上。
//
// 字段口径：
//
//   - LinkID：链路标识（32 位十六进制），非空表示该主机经由链路接入；
//   - ParentHostID：父级主机标识；根为 0；
//   - RootHostID：链路树根（出口后门）的主机标识；直连主机为空；
//   - Depth：根为 0，直接子级为 1；
//   - Transport：smb / tcp；
//   - Direction：bind / reverse；
//   - ParentAddr：父级侧地址（展示用，不含密钥）；
//   - State：链路状态，取本包的状态词表。
type HostLateral struct {
	LinkID       string `json:"link_id"`
	ParentHostID string `json:"parent_host_id"`
	RootHostID   string `json:"root_host_id"`
	Depth        int    `json:"depth"`
	Transport    string `json:"transport"`
	Direction    string `json:"direction"`
	ParentAddr   string `json:"parent_addr"`
	State        string `json:"state"`
}

// ParseHostLateral 解析主机横向元数据 JSON。
//
// 空串返回 nil（直连主机没有横向元数据）；JSON 非法时返回错误，调用方应
// 按「无横向元数据」降级而不是让整条主机记录失败。
func ParseHostLateral(raw string) (*HostLateral, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var out HostLateral
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Validate 检查主机横向元数据是否自洽。
//
// 校验口径：链路标识非空；状态取本包词表；传输与方向取协议常量；深度非负。
func (h *HostLateral) Validate() error {
	if h == nil {
		return nil
	}
	if strings.TrimSpace(h.LinkID) == "" {
		return errHostMeta("链路标识不能为空")
	}
	if !ValidState(h.State) {
		return errHostMeta("链路状态非法：" + h.State)
	}
	switch h.Transport {
	case TransportTCP, TransportSMB:
	default:
		return errHostMeta("链路传输非法：" + h.Transport)
	}
	switch h.Direction {
	case DirectionBind, DirectionReverse:
	default:
		return errHostMeta("链路方向非法：" + h.Direction)
	}
	if h.Depth < 0 {
		return errHostMeta("链路深度不能为负")
	}
	return nil
}

// JSON 序列化主机横向元数据。
func (h *HostLateral) JSON() (string, error) {
	b, err := json.Marshal(h)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// errHostMeta 是主机横向元数据的校验错误。
type errHostMeta string

func (e errHostMeta) Error() string { return string(e) }
