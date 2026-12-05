// Package listenerworker 是监听器节点（ListenerWorkerService，类别 listener）的开发 SDK。
//
// # 接入模型
//
// 使用者只需要实现 Service 接口——主机列表、主机详情、指令下发、结果查询等九个
// 方法。节点的其余部分由 SDK 承担：
//
//   - 身份声明：GetStatus 由 SDK 组装，类别固定为 listener、协议标识取你声明的值；
//   - 公开端点：meta_json 由 SDK 按 ListenerMeta 结构拼装；
//   - 能力清单：capability_json 取你提供的能力清单（不给则用最小缺省清单）；
//   - 进程脚手架：本地配置、key.txt 接入密钥、单令牌鉴权（明文）、启动横幅。
//
// # 协议中立
//
// **master 不关心监听器如何与后门交互。** 传输协议、加密封装、上线握手、心跳机制
// 全部由你自行定义——内置实现走 HTTP 控制面，第三方可以走 TCP、DNS 或任何自定义
// 通道，master 对此不作任何要求，也不需要为此改动一行代码。
//
// 你向 master 声明的只有两件事：
//
//  1. 协议标识（Options.Protocol，如 "tcp/v1"）——用于区分同类节点的不同协议实现；
//  2. 能力清单（Options.Capability）——声明该节点支持哪些业务操作。
//
// 任务内容（type + content 的格式契约）由 master 拼好，节点只负责排队与送达。
//
// # 可选能力
//
// 每个可选接口各自对应一个行为特征。实现了就必须声明对应特征，声明了就必须
// 实现对应接口——SDK 在启动期校验，不一致直接启动失败：
//
//   - PagedLister（ListHostsPaged）——服务端分页列举主机；
//   - Builder（GetBuilderMenu/GeneratePayload）——标准生成菜单与载荷生成，
//     对应特征 workersdk.FeatureBuilderV1；
//   - ConsoleProvider（ConsoleExec）——节点控制台自定义命令集，
//     对应特征 workersdk.FeatureConsoleV1；
//   - HostCommandProvider（HostExec）——主机后门指令集，
//     对应特征 workersdk.FeatureHostCommandV1；
//   - LateralProvider（四个横向链路方法）——对应特征
//     workersdk.FeatureLateralV1。
//
// 不实现时对应 RPC 回 UNIMPLEMENTED，master 按既有降级路径处理
// （分页降级为整表列举后本地分页；生成菜单回全禁用菜单与原因；控制台回
// 「节点未升级或未实现控制台」；主机指令回「节点未实现主机指令」）。
//
// 未显式提供 Capability 时，SDK 使用**最小缺省清单**：只含 Service 接口保证的
// 核心操作，以及上述可选接口对应的操作；可选接口未实现时对应操作由启动期
// gates 剔除。host.inject、host.clone、host.proc.kill、host.terminal.*、
// proxy.forward.create、host.file.*、plugin.load 依赖具体后门或其它数据面节点，
// 无法从 Service 接口推断，**默认不声明**；需要时必须由实现者显式提供完整清单。
// 使用者提供的完整清单若声明了未实现可选接口对应的操作，启动失败。
//
// # 插件加载（0xA8）
//
// 插件加载是 master 与后门之间的契约，监听器只做**不透明中转**：SendCommand
// 的 content 必须原样入队、原样送达，不得解析、改写或消费其中的文件面凭据。
// 完整标准见 spec/listener-plugin-loading.md；PluginLoadTask 的编解码只供
// 测试、诊断与工具使用，**不得**进入转发路径。
//
// # 边界
//
// 本 SDK 只覆盖 master 的 RPC 控制面。数据面（终端 WebSocket 端点、裸 TCP 反弹
// 接管、文件直传端点、代理隧道）与**后门侧的一切交互**都不在 SDK 范围内——
// 按 docs/rpc-spec.md 对应章节与你的协议设计自行实现。
//
// # 最小示例
//
//	type myService struct{}
//
//	func (myService) ListHosts(ctx context.Context, req *pb.Empty) (*pb.HostList, error) {
//	    return &pb.HostList{}, nil
//	}
//
//	// 其余八个方法同理。
//
//	func main() {
//	    err := listenerworker.Run(context.Background(), myService{}, listenerworker.Options{
//	        Protocol:   "tcp/v1",
//	        PublicAddr: "1.2.3.4:27001",
//	    })
//	}
package listenerworker

import (
	"context"
	"regexp"

	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// Kind 是监听器节点的类别标识。
//
// 由 SDK 固定并写进 GetStatus：master 按类别路由到对应服务，
// 使用者无法填写错误的标识。
const Kind = "listener"

// protocolPattern 约束协议标识的形状：<协议名>/v<主版本>。
//
// 协议名只允许小写字母、数字与连字符（tcp、dns、http、icmp…），
// 版本段为 v 加正整数。协议标识是 master 区分同类节点不同协议实现的唯一依据，
// 形状统一便于台账与控制台呈现。
var protocolPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,15}/v[0-9]{1,3}$`)

// ValidateProtocol 校验协议标识的形状是否合法。
//
// 合法示例："http/v1"、"tcp/v1"、"dns/v1"。
func ValidateProtocol(protocol string) error {
	if !protocolPattern.MatchString(protocol) {
		return errProtocolInvalid(protocol)
	}
	return nil
}

// Service 是监听器节点的业务接口——实现它即得到一个可被 master 添加的监听器节点。
//
// 方法与 ListenerWorkerService 逐字对应（同名、同参、同返）：
//
//   - ListHosts：列出本节点全部上线主机。
//   - GetHostInfo：返回单主机详情（含进程与目录缓存）。
//   - RemoveHost / SetHostRemark：移除主机与修改备注。
//   - SendCommand：把操作翻译成任务，等你的通道把内容送达后门。
//   - GetTaskResults / ClearTaskResults：取回与清空任务结果。
//   - GetFileDir：读取目录缓存。
//   - ModConfig：修改节点的对外地址（同步写入后续编译）。
//
// 业务失败用「Ok=false + message」表达，不要用 gRPC 错误码——
// 错误码会被 master 当作节点故障（写台账离线原因）。
//
// 任务内容（type + content 的格式契约）由 master 拼好，节点只负责排队与送达。
// 节点自身的接入密钥绝不出现在任何应答里。
type Service interface {
	// ListHosts 返回本节点全部上线主机。
	ListHosts(ctx context.Context, req *pb.Empty) (*pb.HostList, error)

	// GetHostInfo 返回单主机详情。
	GetHostInfo(ctx context.Context, req *pb.HostIdReq) (*pb.HostInfoMsg, error)

	// RemoveHost 移除一条主机记录。
	RemoveHost(ctx context.Context, req *pb.HostIdReq) (*pb.Ack, error)

	// SetHostRemark 修改主机备注。
	SetHostRemark(ctx context.Context, req *pb.SetHostRemarkReq) (*pb.Ack, error)

	// SendCommand 把操作翻译成任务。
	SendCommand(ctx context.Context, req *pb.SendCommandReq) (*pb.Ack, error)

	// GetTaskResults 取回任务结果。
	GetTaskResults(ctx context.Context, req *pb.TaskQueryReq) (*pb.TaskResultList, error)

	// ClearTaskResults 清空某台主机的任务结果。
	ClearTaskResults(ctx context.Context, req *pb.HostIdReq) (*pb.Ack, error)

	// GetFileDir 读取目录缓存。
	GetFileDir(ctx context.Context, req *pb.HostDirReq) (*pb.HostDirRsp, error)

	// ModConfig 修改节点的对外地址。
	ModConfig(ctx context.Context, req *pb.ModConfigReq) (*pb.Ack, error)
}

// PagedLister 是可选能力：服务端分页列举主机。
//
// 实现它并把它加进 Service 实现的类型里，节点就支持 ListHostsPaged。
// master 优先走这条路径；不实现时该 RPC 回 UNIMPLEMENTED，master 降级为
// 「整表列举 + master 侧本地过滤分页」，且不污染节点离线原因。
type PagedLister interface {
	// ListHostsPaged 按页返回主机列表，并给出过滤后的计数。
	ListHostsPaged(ctx context.Context, req *pb.ListHostsReq) (*pb.ListHostsRsp, error)
}

// Builder 是可选能力：标准生成参数菜单与通用载荷生成。
//
// 实现它并把它加进 Service 实现的类型里，节点就支持 GetBuilderMenu 与
// GeneratePayload。同时必须在 Options.Features 里声明
// workersdk.FeatureBuilderV1——master 据此在节点列表与生成器页显示「编译」徽标。
//
// 该能力与协议无关：无论你的监听器走 HTTP 还是 TCP，都可以在本节点编译载荷。
//
// 菜单必须是标准五段式（目标系统、系统架构、编译选项、载荷生成、特殊参数），
// 且满足 workersdk.ValidateBuilderMenu 的约束；master 侧会二次校验，
// 不合法的菜单会被拒绝并给出可读原因。
//
// 不实现时这两个 RPC 回 UNIMPLEMENTED，master 回全禁用菜单与原因
// （「监听器节点版本过旧」）。
type Builder interface {
	// GetBuilderMenu 返回按当前目标系统/架构求值的标准五段式菜单。
	GetBuilderMenu(ctx context.Context, req *pb.BuilderMenuReq) (*pb.BuilderMenuRsp, error)

	// GeneratePayload 按菜单键生成载荷。
	GeneratePayload(ctx context.Context, req *pb.GeneratePayloadReq) (*pb.GeneratePayloadRsp, error)
}

// ConsoleProvider 是可选能力：节点控制台自定义命令集。
//
// 实现它并把它加进 Service 实现的类型里，节点就支持 ConsoleExec——
// master 的节点管理页「控制台」入口即可向本节点发送你定义的运维命令。
// 同时必须在 Options.Features 里声明 workersdk.FeatureConsoleV1
// （启动期一致性校验，不符即拒绝启动）；master 据此显示「控制台」徽标。
//
// help 是 SDK 固定保留命令（列出全部命令与摘要），注册名不得与其冲突。
// 执行护栏（引号解析、单命令超时、panic 恢复、输出截断）由 workersdk
// 执行器统一承担；Run 的并发安全由实现者负责（允许并发执行）。
//
// 不实现时该 RPC 回 UNIMPLEMENTED，master 提示节点未升级或未实现控制台，
// 不写台账离线原因。
type ConsoleProvider interface {
	// ConsoleCommands 返回本节点的控制台命令集；SDK 在启动期校验
	// （名称形状、保留名、重名、摘要与执行函数非空），任一不符拒绝启动。
	ConsoleCommands() []workersdk.ConsoleCommand
}

// HostCommandProvider 是可选能力：主机后门指令集。
//
// 实现它并把它加进 Service 实现的类型里，节点就支持 HostExec——操作员在
// 主机详情输入「shell <命令>」「execute <路径> [参数...]」「help」或你注册
// 的扩展指令，master 只把整行透传给本节点。同时必须在 Options.Features
// 声明 workersdk.FeatureHostCommandV1（启动期一致性校验，不符即拒绝启动）。
//
// 固定指令 shell / execute 必须注册：shell 声明 RawArgs=true（命令名之后的
// 余下原文透传），execute 声明 RawArgs=false（引号感知分词，第一个参数是
// 路径）。help 由 SDK 固定渲染，不得注册。其余指令完全由你定义，可返回
// 即时文本输出，或返回至多一条任务；任务经 SDK 适配层调用 Service.SendCommand
// 入队，任务日志、队列上限与结果匹配与 master 直接下发时完全一致。
//
// 不实现时该 RPC 回 UNIMPLEMENTED，master 返回可读错误，不写台账离线原因。
type HostCommandProvider interface {
	// HostCommands 返回本节点的主机指令集；SDK 在启动期校验
	// （名称形状、保留名、重名、摘要、执行函数、固定指令与 RawArgs 规则），
	// 任一不符拒绝启动。
	HostCommands() []workersdk.HostCommand
}

// LateralProvider 是可选能力：横向链路的创建、撤销、列举与任务取回。
//
// 实现它 MUST 在 Options.Features 声明 workersdk.FeatureLateralV1（lateral_v1）；
// 声明与实现不一致时 SDK 拒绝启动。实现横向链路的节点 MUST 同时实现 Builder，
// 因为叶子载荷必须由本节点编译（内嵌本节点的 RSA 公钥、beacon salt 与 per-link
// link_key）；SDK 在启动期校验该蕴含关系。
//
// 未实现时四个 RPC 回 UNIMPLEMENTED，master 按既有可选能力降级。
// 本接口只覆盖节点本地链路铸造、载荷编译、链路会话与台账，不承担 master 侧
// 编排（权限、审计、MCP、浏览器凭证）。
type LateralProvider interface {
	CreateLateralLink(ctx context.Context, req *pb.CreateLateralLinkReq) (*pb.CreateLateralLinkRsp, error)
	RevokeLateralLink(ctx context.Context, req *pb.LateralLinkReq) (*pb.Ack, error)
	ListLateralLinks(ctx context.Context, req *pb.ListLateralLinksReq) (*pb.LateralLinkList, error)
	GetLateralTask(ctx context.Context, req *pb.LateralLinkReq) (*pb.LateralTaskRsp, error)
}

// Options 是节点装配选项。
//
// 除 Sets 外，其余字段是**配置文件首次创建时的初始值**；配置文件已存在时
// 以文件为准（--set 在最后写回，仍可覆盖）。这样安装器注入的部署期值
// 不会被代码里写死的默认值盖掉。
type Options struct {
	// ConfigPath 是本地配置文件路径，缺省 ./listener_sdk.json（首次运行自动生成）。
	ConfigPath string

	// Sets 是 --set 的配置覆盖（由 RunCLI 传入），在写盘前应用。
	// 直接调用 New/Run 时通常为 nil。
	Sets []string

	// Name 是节点名，缺省取配置文件里的值。
	Name string

	// Listen 是后门回连数据面的本地监听地址（如 :27001）。SDK 不启动该
	// 服务，它供实现者绑定，并让安装脚本能按端口推导 public_addr。
	// 缺省取配置文件里的值。
	Listen string

	// Version 是节点版本标识，缺省 workersdk.Version（当前 1.0.0）。
	Version string

	// PublicAddr 是后门回连地址（含端口），如 1.2.3.4:27001。
	// 它进 meta_json，并被写入后门编译配置。
	// 缺省取配置文件里的值。
	PublicAddr string

	// Protocol 是本节点的协议标识（必填），形如 "tcp/v1"、"dns/v1"。
	//
	// 它是 master 区分同类节点不同协议实现的唯一依据：同一类别下可并存多种协议
	// 的监听器节点，操作员在控制台按它分辨。格式非法时启动失败。
	Protocol string

	// ExtraMeta 是协议专属的公开元数据（可为 nil），进 meta_json 的 extra 段。
	//
	// master 只透出展示、不解析其内容做逻辑判断——需要 master 真正解析的字段
	// 只有对外地址（PublicAddr）与行为特征（Features）。
	ExtraMeta map[string]any

	// Features 是节点自述的行为特征。
	//
	// 实现了 Builder / ConsoleProvider / HostCommandProvider / LateralProvider
	// 必须分别声明 workersdk.FeatureBuilderV1 / FeatureConsoleV1 /
	// FeatureHostCommandV1 / FeatureLateralV1；声明了却没实现（或反之）会让
	// 启动失败。
	Features []string

	// Capability 是该节点上报的**完整**能力清单（可为 nil）。
	//
	// 语义是「整体采用」而非「内置清单 + 追加」：你给的清单就是该节点支持的操作
	// 集合，master 不会把内置操作补进来。这样才能表达「我的后门不支持注入 /
	// 进程克隆 / 终端会话」——否则工具目录会为你的节点暴露实际不可用的操作。
	//
	// 为 nil 时使用 SDK 的**最小缺省清单**：核心 Service 操作 + 已实现可选接口
	// 对应操作。host.inject / host.clone / host.terminal.* / proxy.forward.create /
	// host.file.* 等依赖具体后门或其它数据面节点的操作不会被默认声明。
	// 非 nil 时校验其 kind 为 listener、spec 与 Protocol 一致，且符合 xt-caps/v1；
	// 声明了未实现可选能力对应的操作（如没有 Builder 却声明 implant.generate）
	// 也会让启动失败。任一项不符即启动失败。
	Capability *workersdk.CapabilityManifest

	// Stats 返回节点当前的计数（在线主机数与队列任务数），可为 nil（上报 0）。
	Stats func() Stats
}

// Stats 是节点上报的业务计数。
type Stats struct {
	// HostCount 是本节点在线的主机数。
	HostCount int64
	// TaskCount 是本节点队列里的任务数。
	TaskCount int64
}
