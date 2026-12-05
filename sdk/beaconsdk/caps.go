package beaconsdk

import (
	"errors"
	"strings"
)

// errUnknownCap 由 Caps 返回：拼错的能力标识会让对应操作在 master 侧静默
// 不可见，必须在拼装期暴露。
func errUnknownCap(item string) error {
	return errors.New("未知的植入端能力标识：" + item)
}

// 植入端能力标识（caps）。caps 经 HostInfoMsg.caps 上报 master（逗号分隔），
// master 据此 fail-closed 门控：未声明的能力对应操作直接拒绝下发，不会产生
// 永久 pending 的任务。**如实声明**：声明了做不到会导致任务失败，做得到不声明
// 则对应操作对 master 不可见。
//
// 各常量注释里的「门控」是 master 侧的检查点；无门控的自述型能力只影响展示
// 或由监听器 / 文档约定消费。注册表全文见 sdk/spec/beacon-development.md。
const (
	// CapProcListV2：进程列表走 v2 JSON（ProcListV2）回报。门控：进程浏览器
	// 的 v2 展示判定；未声明时按旧格式 "pid,name " 回报。
	CapProcListV2 = "proc_list_v2"
	// CapProcKillV1：支持 0xAA 终止进程。门控：0xAA 下发前检查。
	CapProcKillV1 = "proc_kill_v1"
	// CapProcInjectV1：支持 0xB4 注入 Shellcode（Windows x64）。门控：注入编排。
	CapProcInjectV1 = "proc_inject_v1"
	// CapProcCloneV1：支持 0xA3 进程克隆（Windows x64）。门控：克隆编排。
	CapProcCloneV1 = "proc_clone_v1"
	// CapLinuxMemfdV1：Linux 插件读入内存经 memfd 执行、不落盘（0xA8）。
	// 无 master 硬门控：执行语义由 beacon 自述，插件架构另有双端比对。
	CapLinuxMemfdV1 = "linux_memfd_v1"
	// CapTokenOpsV1：支持 0xB9 令牌操纵（Windows）。门控：0xB9 下发与 0xB8
	// 的 token: 凭据形态。
	CapTokenOpsV1 = "token_ops_v1"
	// CapBofPeV1：支持 bof-pe——`filetype=pe` 整 PE 映像进程内内存加载
	// （0xA8，Windows x64）。门控：master 对 pe 插件下发前检查。
	CapBofPeV1 = "bof_pe_v1"
	// CapDPKeyV1：能接收并使用终端面会话密钥（0xB3 第 2 段 32 位 hex）。
	// 门控：终端编排。
	CapDPKeyV1 = "dp_key_v1"
	// CapFileCredV1：支持文件节点凭据握手。门控：0xA5/0xA6 与 0xA8 下发前检查。
	CapFileCredV1 = "file_cred_v1"
	// CapFileProtoV2：支持文件面协议 v2（统一帧 + 认证加密）。门控：文件 /
	// 插件 / 注入链路的破坏性切换校验（主机与文件节点双方）。
	CapFileProtoV2 = "file_proto_v2"
	// CapProxyStreamKeyV1：能接收并使用代理面 per-stream 密钥（0xB5）。
	// 门控：端口转发编排。
	CapProxyStreamKeyV1 = "proxy_stream_key_v1"
	// CapProxySocksV1：能按 0xB5 的 mode=socks5 解析 open 控制帧里的动态目标
	// 并即时拨号（不再固定目标）。门控：SOCKS5 转发创建前 master 检查主机 caps。
	CapProxySocksV1 = "proxy_socks_v1"
	// CapProxyRelayV1：能用横向链路 OPEN(connect) 的字节流承载代理控制/数据
	// WebSocket（0xB5 的 transport=lateral）。门控：lateral 数据面转发创建前
	// master 检查主机 caps（且主机必须是内网叶子）。
	CapProxyRelayV1 = "proxy_relay_v1"
	// CapDataCipherV3：数据面支持认证加密格式 v3。自述型：终端 / 代理面按
	// 能力声明帧协商，声明即承诺 fail-closed。
	CapDataCipherV3 = "data_cipher_v3"
	// CapHTTPProfileV2：控制面走 HTTP profile v2（内置 HTTP 树自述；第三方
	// beacon 按自有控制面协议决定是否声明）。
	CapHTTPProfileV2 = "http_profile_v2"
	// CapSchedV1：调度器支持 kill date / working hours 等约束（内置 HTTP 树自述）。
	CapSchedV1 = "sched_v1"
	// CapLateralParentV1：可作横向链路父级（0xB6 / 0xB8 字节搬运）。
	// 门控：0xB6 建链与 0xB8 投递编排。
	CapLateralParentV1 = "lateral_parent_v1"
	// CapLateralLeafV1：横向叶子后门（由监听器在编译 / 上线时写入与校验，
	// 见 sdk/spec/lateral-movement.md；普通直连 beacon 不声明）。
	CapLateralLeafV1 = "lateral_leaf_v1"
	// CapLateralTCPV1：横向链路支持 TCP 传输（SMB / TCP 二选一或都支持）。
	CapLateralTCPV1 = "lateral_tcp_v1"
	// CapLateralSMBV1：横向链路支持 SMB 命名管道传输（Windows）。
	CapLateralSMBV1 = "lateral_smb_v1"
	// CapLateralMultiHopV1：可作下一层叶子的父级（多跳，可选能力）。
	CapLateralMultiHopV1 = "lateral_multi_hop_v1"
	// CapLateralRelayV1：叶子可请求监听器节点代拨数据面（OPEN(connect)，
	// 仅命中节点白名单时放行）。无 master 门控：由监听器配置与链路协商消费。
	CapLateralRelayV1 = "lateral_relay_v1"
	// CapLateralSMBReverseV1：支持 SMB reverse（父级监听、叶子拨管道）。
	// 未实现时 MUST NOT 声明。无 master 门控：链路建立时按传输协商。
	CapLateralSMBReverseV1 = "lateral_smb_reverse_v1"
	// CapLateralExecSSHV1：父级支持 ssh 技术的横向投递（0xB8，Linux）。
	// 门控：0xB8 技术矩阵。
	CapLateralExecSSHV1 = "lateral_exec_ssh_v1"
	// CapLateralExecPsexecV1：父级支持 psexec 技术的横向投递（0xB8，Windows）。
	// 门控：0xB8 技术矩阵。
	CapLateralExecPsexecV1 = "lateral_exec_psexec_v1"
	// CapPluginCtlV1：支持 0xAB 插件治理——运行中插件登记、列出与操作员终止。
	// 门控：0xAB 下发与插件治理操作面（控制台 / MCP / 主机指令）。
	CapPluginCtlV1 = "plugin_ctl_v1"
)

// allCaps 是常量全集，供 Caps 校验与测试使用。
var allCaps = map[string]bool{
	CapProcListV2: true, CapProcKillV1: true, CapProcInjectV1: true, CapProcCloneV1: true,
	CapLinuxMemfdV1: true, CapTokenOpsV1: true, CapDPKeyV1: true, CapFileCredV1: true,
	CapFileProtoV2: true, CapProxyStreamKeyV1: true, CapProxySocksV1: true,
	CapProxyRelayV1: true, CapDataCipherV3: true,
	CapHTTPProfileV2: true, CapSchedV1: true,
	CapLateralParentV1: true, CapLateralLeafV1: true, CapLateralTCPV1: true,
	CapLateralSMBV1: true, CapLateralMultiHopV1: true,
	CapLateralRelayV1: true, CapLateralSMBReverseV1: true,
	CapLateralExecSSHV1: true, CapLateralExecPsexecV1: true,
	CapBofPeV1: true, CapPluginCtlV1: true,
}

// Caps 把能力标识拼成 HostInfoMsg.caps 的逗号分隔串：按输入顺序去重、剔除
// 空项；未知标识返回错误而不是静默丢弃——拼错的能力名会让对应操作在 master
// 侧静默不可见，尽早暴露。
func Caps(items ...string) (string, error) {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		if !allCaps[item] {
			return "", errUnknownCap(item)
		}
		seen[item] = true
		out = append(out, item)
	}
	return strings.Join(out, ","), nil
}

// HasCaps 判断逗号分隔的 caps 串是否含某项能力（精确匹配分隔项）。
func HasCaps(caps, cap string) bool {
	if cap == "" {
		return false
	}
	for _, item := range strings.Split(caps, ",") {
		if strings.TrimSpace(item) == cap {
			return true
		}
	}
	return false
}
