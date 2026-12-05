package workersdk

import (
	"encoding/json"
)

// HttpMeta 是 http_bind_worker 通过 GetStatus 上报的公开端点信息（WorkerStatus.meta_json）。
// master 添加节点时据此落台账；PublicAddr 是后门回连地址（写入后门编译配置）。
//
// 内置 HTTP 监听器在家族级字段之外额外上报协议专属信息（控制面路由），
// 这些信息由节点自行提供，master 只透出展示、不解析其内容做逻辑判断。
type HttpMeta struct {
	PublicAddr string   `json:"public_addr"`        // 写入后门的公网地址，如 1.2.3.4:27001
	Protocol   string   `json:"protocol,omitempty"` // 协议标识，如 http/v1
	Routes     []string `json:"routes"`             // 控制面随机路由（6 条，写入后门 API）

	// Features 是节点自述的行为特征（如 builder_v1 表示具备载荷编译能力）。
	//
	// 与 xt-caps 能力清单分开：那份是「AI 可调用的业务操作」，这份是「节点支持哪些
	// 运维动作」。分开是因为 xt-caps 的并集规则会把旧节点误判为已支持——旧节点回
	// UNIMPLEMENTED，这里则由节点自己声明，master 据此 fail-closed 提示未升级。
	Features []string `json:"features,omitempty"`
}

// ListenerMeta 是监听器节点通过 GetStatus 上报的**家族级**公开端点信息。
//
// 「家族级」指 master 对监听器节点有真实依赖、必须解析的字段：对外可见地址与
// 节点自述的行为特征。协议专属信息（控制面路由、塑形摘要等）由节点放在 Extra
// 或各自的 meta 形态里，master 只透出展示。
//
// 字段名与 HttpMeta 的同名字段一致，因此内置 HTTP 监听器上报的 HttpMeta
// 也能被 ParseListenerMeta 解析出 public_addr 与 features。
type ListenerMeta struct {
	// PublicAddr 是节点对浏览器/被控端可见的地址（后门回连地址）。
	PublicAddr string `json:"public_addr"`

	// Protocol 是节点的协议标识（规范标识），如 http/v1、tcp/v1。
	// 同一监听器类别下可并存多种协议实现，靠它区分。
	Protocol string `json:"protocol,omitempty"`

	// Features 是节点自述的行为特征（如 builder_v1 表示具备载荷编译能力）。
	Features []string `json:"features,omitempty"`

	// Extra 是协议专属的公开元数据，由节点自行组织；master 只透出展示。
	Extra map[string]json.RawMessage `json:"extra,omitempty"`
}

// FeatureBuilderV1 表示该节点具备载荷编译能力（go 工具链可用且后门模板树存在）。
//
// 与菜单选项的可用性分开：garble/UPX/Mangle/mingw 的缺失只影响部分载荷或
// 部分选项，由菜单按选项置灰表达；本特征只回答「这个节点能不能编译」。
//
// 声明只是提前提示，不是生成的前置条件——未声明的旧版本节点可能仍装着
// 完好工具链，生成菜单才是编译可用性的权威探测。
const FeatureBuilderV1 = "builder_v1"

// FeatureDPKeyV1 表示节点支持终端面会话密钥模式（0xB3 的 32 位会话密钥）。
//
// 终端节点在 GetStatus 的 meta_json.features 里自述；master 据此判定能否向
// 该节点编排超级终端会话（未声明即 fail-closed，不回落共享密钥）。
//
// 会话密钥是终端面的**唯一**加密形式：密钥由 pty_worker 按会话铸发，
// 部署级共享密钥已退役。
//
// 该标识**不覆盖文件面**：文件面的会话密钥由数据面握手现场签发，文件节点
// 声明的是 FeatureCredHandshakeV1。
const FeatureDPKeyV1 = "dp_key_v1"

// FeatureProxyStreamKeyV1 表示节点支持代理面 per-stream 密钥下发。
//
// 代理节点在 GetStatus 的 meta_json.features 里自述；master 据此判定能否向
// 该节点编排端口转发（未声明即 fail-closed）。
//
// 数据帧密钥由代理节点按 stream 铸发并经控制帧下发给后门，部署级共享密钥
// 已退役。
const FeatureProxyStreamKeyV1 = "proxy_stream_key_v1"

// FeatureSocksV1 表示节点支持 SOCKS5 动态目标转发（mode=socks5）。
//
// 代理节点在 GetStatus 的 meta_json.features 里自述；master 据此判定能否
// 在该节点上创建 SOCKS5 转发（未声明即 fail-closed）。SOCKS5 监听口按
// RFC1928 支持 CONNECT，用 RFC1929 用户名/口令（转发 ID + 客户端凭据）或
// 来源 IP 票据接入；后门侧需要对应的 proxy_socks_v1 能力。
const FeatureSocksV1 = "socks5_v1"

// FeatureUpstreamV1 表示节点支持「代理节点互联通道」（exit_mode=upstream）。
//
// 代理节点在 GetStatus 的 meta_json.features 里自述；master 据此判定能否在
// 该节点上创建/管理互联通道（未声明即 fail-closed）。通道凭据只在本节点
// 加密落库，列表与日志绝不回显。
const FeatureUpstreamV1 = "upstream_v1"

// FeaturePortProbeV1 表示节点支持转发端口探测（ProbePort 可选方法）。
//
// 代理节点在 GetStatus 的 meta_json.features 里自述；master 据此决定新建
// 转发弹窗是否走「自动推荐端口 / 失焦校验」交互（未声明即 fail-closed，
// 由操作员手工填写端口）。
const FeaturePortProbeV1 = "port_probe_v1"

// FeatureCredHandshakeV1 表示节点支持文件数据面的凭据握手。
//
// 文件节点在 GetStatus 的 meta_json.features 里自述；master 据此判定能否向
// 该节点编排文件上下传、插件加载与进程注入类任务（未声明即 fail-closed）。
const FeatureCredHandshakeV1 = "cred_handshake_v1"

// FeatureFsProtoV2 表示节点支持文件面协议 v2（统一帧协议 + 认证加密）。
//
// 文件面协议是破坏性切换：文件节点在 GetStatus 的 meta_json.features 里自述
// 支持的协议版本，master 据此判定能否向该节点编排文件上下传、插件加载与
// 进程注入类任务（未声明即 fail-closed）。后端侧对应的主机能力标识是
// file_proto_v2。
const FeatureFsProtoV2 = "fs_proto_v2"

// FeatureConsoleV1 表示该节点提供节点控制台（ConsoleExec 可选方法）。
//
// 监听器节点在 GetStatus 的 meta_json.features 里自述；实现者经
// ConsoleProvider 注册自定义命令后由 SDK 装配声明。
//
// 声明只是提前提示（前端据此显示「控制台」徽标），不是入口显隐的硬性
// 依据——features 只在探活/添加时刷新进台账，硬门槛会让升级后未探活的
// 节点看起来不可用；未实现时 ConsoleExec 回 UNIMPLEMENTED，由 master
// 兜底成可读提示。
const FeatureConsoleV1 = "console_v1"

// FeatureLateralV1 表示该节点支持横向链路（LateralProvider 四个可选方法）。
//
// 实现 LateralProvider 的监听器节点必须在 Options.Features 声明本特征；
// SDK 在启动期校验声明与实现一致。实现横向链路的节点同时必须实现 Builder
// （叶子载荷由本节点编译），SDK 在启动期做蕴含校验。
const FeatureLateralV1 = "lateral_v1"

// FeatureLateralRelayV1 表示节点支持叶子数据面 CONNECT 中转。
const FeatureLateralRelayV1 = "lateral_relay_v1"

// FeatureCredStoreV1 表示文件节点支持平台级凭据本（PutCredential /
// ListCredentials / GetCredential / DelCredential 四个可选方法）。
//
// 凭据密文只存文件节点的 cred 分区与本地库，供 master 编排 0xB8 投递时
// 复用；master 不持明文。实现该能力的文件节点必须在 Options.Features 声明
// 本特征；SDK 在启动期校验声明与实现一致。
const FeatureCredStoreV1 = "cred_store_v1"

// FeatureHostCommandV1 表示监听器节点实现了主机后门指令执行（HostExec 可选方法）。
//
// 实现 HostCommandProvider 的监听器节点必须声明本特征；SDK 在启动期校验
// 声明与实现一致。该特征进入 meta_json.features 供节点自述与排查使用，
// MUST NOT 作为 HostExec 入口的硬门控（未实现节点靠 UNIMPLEMENTED 识别）。
const FeatureHostCommandV1 = "host_command_v1"

// FileMeta 是 fileworker 通过 GetStatus 上报的公开端点信息。
//   - APIAddr：master 代理操作员文件请求时拨号用（内网可达即可）
//   - PublicAddrAPI：浏览器直连操作员接口的地址（回带浏览器时补成绝对 URL）
//   - PublicAddrBeacon：被控端直连数据面的地址（写进任务内容/后门编译配置）
type FileMeta struct {
	APIAddr          string   `json:"api_addr"`
	PublicAddrAPI    string   `json:"public_addr_api"`
	PublicAddrBeacon string   `json:"public_addr_beacon"`
	Routes           []string `json:"routes"` // 数据面随机路由（7 条，写入后门 RAPI）
	// Features 是节点自述的行为特征（如 cred_handshake_v1 表示支持凭据握手）。
	Features []string `json:"features,omitempty"`
}

// PtyMeta 是 pty_worker 通过 GetStatus 上报的公开端点信息。
// PublicAddr 是终端数据面的对外地址（浏览器与被控端拨号用），
// RoutePath 是终端端点的随机路由路径（两段拼成 ws://<addr><route_path>）。
type PtyMeta struct {
	PublicAddr string `json:"public_addr"` // 终端数据面对外地址，如 1.2.3.4:27004
	RoutePath  string `json:"route_path"`  // 终端端点路径，如 /pty/<uuid>
	// Features 是节点自述的行为特征（如 dp_key_v1 表示支持会话密钥模式）。
	Features []string `json:"features,omitempty"`
}

// NcMeta 是 nc_worker 通过 GetStatus 上报的公开端点信息。
// PublicAddr + RoutePath 是操作员终端端点的对外地址；ShellPorts 是部署时配置的
// 裸 TCP 反弹监听端口，供节点详情展示与操作员核对。
type NcMeta struct {
	PublicAddr string `json:"public_addr"` // 操作员数据面对外地址，如 1.2.3.4:27005
	RoutePath  string `json:"route_path"`  // 终端端点路径，如 /nc/<uuid>
	ShellPorts []int  `json:"shell_ports"` // 反弹监听端口，如 [4444, 5555]
}

// ProxyMeta 是 proxy_worker 通过 GetStatus 上报的公开端点信息。
// PublicAddr + RoutePath 是控制/数据 WebSocket 端点；ForwardBind 是转发监听
// 绑定地址，ForwardPublicHost 是操作员访问转发端口时使用的对外主机，
// PortMin/PortMax 是允许创建的监听端口区间。
type ProxyMeta struct {
	PublicAddr        string `json:"public_addr"`         // 数据面对外地址，如 1.2.3.4:27006
	RoutePath         string `json:"route_path"`          // 隧道端点路径，如 /proxy/<uuid>
	ForwardBind       string `json:"forward_bind"`        // 转发监听绑定地址，如 0.0.0.0
	ForwardPublicHost string `json:"forward_public_host"` // 对外展示主机，如 1.2.3.4
	PortMin           int    `json:"port_min"`
	PortMax           int    `json:"port_max"`
	// Features 是节点自述的行为特征（如 proxy_stream_key_v1 表示支持
	// per-stream 密钥下发）。
	Features []string `json:"features,omitempty"`
}

// MarshalHttpMeta 序列化为 WorkerStatus.meta_json。
func MarshalHttpMeta(m HttpMeta) string { return mustJSON(m) }

// MarshalListenerMeta 序列化为 WorkerStatus.meta_json。
func MarshalListenerMeta(m ListenerMeta) string { return mustJSON(m) }

// MarshalFileMeta 序列化为 WorkerStatus.meta_json。
func MarshalFileMeta(m FileMeta) string { return mustJSON(m) }

// MarshalPtyMeta 序列化为 WorkerStatus.meta_json。
func MarshalPtyMeta(m PtyMeta) string { return mustJSON(m) }

// MarshalNcMeta 序列化为 WorkerStatus.meta_json。
func MarshalNcMeta(m NcMeta) string { return mustJSON(m) }

// MarshalProxyMeta 序列化为 WorkerStatus.meta_json。
func MarshalProxyMeta(m ProxyMeta) string { return mustJSON(m) }

// ParseHttpMeta 解析 master 台账里的 meta_json（损坏时返回空值）。
func ParseHttpMeta(s string) HttpMeta {
	var m HttpMeta
	_ = json.Unmarshal([]byte(s), &m)
	return m
}

// ParseListenerMeta 解析 master 台账里的 meta_json，取出家族级字段
// （损坏时返回空值）。
//
// 容忍未知字段：内置 HTTP 监听器上报的 HttpMeta（含控制面路由与塑形摘要）
// 与 SDK 监听器上报的 ListenerMeta 都能被本函数解析出 public_addr 与 features。
func ParseListenerMeta(s string) ListenerMeta {
	var m ListenerMeta
	_ = json.Unmarshal([]byte(s), &m)
	return m
}

// ParseFileMeta 解析 master 台账里的 meta_json（损坏时返回空值）。
func ParseFileMeta(s string) FileMeta {
	var m FileMeta
	_ = json.Unmarshal([]byte(s), &m)
	return m
}

// ParsePtyMeta 解析 master 台账里的 meta_json（损坏时返回空值）。
func ParsePtyMeta(s string) PtyMeta {
	var m PtyMeta
	_ = json.Unmarshal([]byte(s), &m)
	return m
}

// ParseNcMeta 解析 master 台账里的 meta_json（损坏时返回空值）。
func ParseNcMeta(s string) NcMeta {
	var m NcMeta
	_ = json.Unmarshal([]byte(s), &m)
	return m
}

// ParseProxyMeta 解析 master 台账里的 meta_json（损坏时返回空值）。
func ParseProxyMeta(s string) ProxyMeta {
	var m ProxyMeta
	_ = json.Unmarshal([]byte(s), &m)
	return m
}

func mustJSON(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(data)
}
