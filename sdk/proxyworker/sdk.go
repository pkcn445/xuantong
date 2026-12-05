// Package proxyworker 是端口转发代理节点（ProxyWorkerService，kind=proxy，spec=proxy/v1）的开发 SDK。
//
// # 接入模型
//
// 使用者只需要实现 Service 接口——六个方法，对应 master 对转发记录的创建、
// 关闭、删除、列举、备注与「重新下发内容」调用。节点的其余部分由 SDK 承担：
//
//   - 身份声明：GetStatus 由 SDK 组装，kind=proxy、spec=proxy/v1 固定；
//   - 公开端点：meta_json 由 SDK 按 ProxyMeta 结构拼装（隧道端点、转发绑定与端口区间）；
//   - 能力清单：capability_json 取该类型的内置清单，可追加自己的操作声明；
//   - 进程脚手架：本地配置、key.txt 接入密钥、单令牌鉴权（明文）、启动横幅。
//
// # 边界
//
// 本 SDK 只覆盖 master 的 RPC 控制面。代理数据面（控制隧道与数据 WebSocket 的
// 握手协议、字节流转发）不在 SDK 范围内——按 docs/rpc-spec.md §5.5 由实现者自行提供。
//
// # 最小示例
//
//	type myService struct{}
//
//	func (myService) CreateForward(ctx context.Context, req *pb.CreateForwardReq) (*pb.CreateForwardRsp, error) {
//	    return &pb.CreateForwardRsp{Ok: true, ForwardId: req.GetForwardId()}, nil
//	}
//
//	// 其余五个方法同理。
//
//	func main() {
//	    err := proxyworker.Run(context.Background(), myService{}, proxyworker.Options{
//	        PublicAddr: "1.2.3.4:27006",
//	        RoutePath:  "/proxy/8f3c1d2e",
//	    })
//	}
package proxyworker

import (
	"context"

	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// Spec 是代理节点的协议标识。
//
// 由 SDK 固定并写进 GetStatus：master 按 spec 路由到对应服务，
// 使用者无法填写错误的标识。
const (
	// Kind 是台账里的节点类型标识。
	Kind = "proxy"
	// Spec 是协议规范标识。
	Spec = "proxy/v1"
)

// Service 是代理节点的业务接口——实现它即得到一个可被 master 添加的代理节点。
//
// 方法与 ProxyWorkerService 逐字对应（同名、同参、同返）：
//
//   - CreateForward：创建一条转发。req.ForwardId 是 master 生成的幂等键——
//     同 ID 同参数应返回既有记录与同一把 16 位转发 key。
//   - CloseForward：关闭转发（关监听、清理隧道），记录保留。
//   - RemoveForward：关停并删除记录（回滚/清理）。
//   - ListForwards：列举转发。应答不得含 access key 与控制 WS 地址。
//   - SetForwardRemark：修改备注，空备注表示清空。
//   - GetForwardTask：取回「重新下发」所需的六段任务内容
//     （控制 WS 地址 | 16 位转发 key | 目标地址或 - | 转发 ID | 模式 | 传输方式）。
//     只对 active、exit_mode=beacon 且控制隧道未连接的转发开放。
//
// 业务失败用「Ok=false + message」表达，不要用 gRPC 错误码——
// 错误码会被 master 当作节点故障（写台账离线原因）。
//
// 16 位转发 key 只在 CreateForward 与 GetForwardTask 的应答里返回，
// 由 master 写进 0xB5 任务内容下发给后门；列表与日志都不得回显它。
// 节点自身的接入密钥绝不出现在任何应答里。
type Service interface {
	// CreateForward 创建或幂等返回一条转发。
	CreateForward(ctx context.Context, req *pb.CreateForwardReq) (*pb.CreateForwardRsp, error)

	// CloseForward 关闭转发（关监听、清理隧道）。
	CloseForward(ctx context.Context, req *pb.ForwardIdReq) (*pb.Ack, error)

	// RemoveForward 关停并删除转发记录。
	RemoveForward(ctx context.Context, req *pb.ForwardIdReq) (*pb.Ack, error)

	// ListForwards 返回转发列表（不含 access key 与控制 WS 地址）。
	ListForwards(ctx context.Context, req *pb.ListForwardsReq) (*pb.ListForwardsRsp, error)

	// SetForwardRemark 修改备注；空备注表示清空。
	SetForwardRemark(ctx context.Context, req *pb.SetForwardRemarkReq) (*pb.Ack, error)

	// GetForwardTask 返回重新下发所需的六段任务内容（兼容旧四段）。
	GetForwardTask(ctx context.Context, req *pb.ForwardIdReq) (*pb.ForwardTaskRsp, error)
}

// ClientKeyProvider 是可选能力：取回外部客户端凭据。
//
// 实现它并把它加进 Service 实现的类型里，节点就支持 GetClientKey：
// 操作员可取回转发端口的客户端凭据（凭据创建时只给一次，操作员可能弄丢）。
//
// 语义约束：
//   - 凭据只在本方法的应答里出现，列表与其它接口都不返回；
//   - 凭据与后端侧 access key 完全分离，两者面向的受众不同。
//
// 不实现时该 RPC 回 UNIMPLEMENTED，master 据此明确提示「该节点未升级」。
type ClientKeyProvider interface {
	// GetClientKey 取回一条转发的外部客户端凭据。
	GetClientKey(ctx context.Context, req *pb.ForwardIdReq) (*pb.ClientKeyRsp, error)
}

// PortProber 是可选能力：转发端口探测（ProbePort）。
//
// port=0 时在节点允许的端口区间内推荐一个空闲端口；port>0 时校验该端口是否
// 可用。实现它并声明 workersdk.FeaturePortProbeV1，master 才会在新建转发
// 弹窗里启用「自动推荐端口 / 失焦校验」交互。
//
// 应答不得包含任何凭据；探测不得长期占用端口。
//
// 不实现时 ProbePort 回 UNIMPLEMENTED，master 降级为操作员手工填写端口。
type PortProber interface {
	// ProbePort 探测转发监听端口：port=0 推荐，port>0 检查。
	ProbePort(ctx context.Context, req *pb.ProbePortReq) (*pb.ProbePortRsp, error)
}

// ForwardTargetProber 是可选能力：经一条 active 转发探测目标（ProbeForwardTarget）。
//
// mode=socks5：以 SOCKS5 客户端身份连本机监听口 CONNECT 到 target 并回 RTT；
// mode=port：target 必须等于该转发自己的固定目标，节点为自身回连地址自签票据、
// 连本机监听口探测（exit_mode=worker/upstream 时以节点/上游拨号成功为可达）。
// 探测不得改变转发记录与状态。
//
// 不实现时 ProbeForwardTarget 回 UNIMPLEMENTED，master 的 TOP 探测边降级。
type ForwardTargetProber interface {
	// ProbeForwardTarget 经一条 active 转发探测目标连通性。
	ProbeForwardTarget(ctx context.Context, req *pb.ProbeForwardReq) (*pb.ProbeForwardRsp, error)
}

// UpstreamLinkProvider 是可选能力：代理节点互联通道（exit_mode=upstream 的基础）。
//
// 三个方法分别对应 CreateUpstreamLink / ListUpstreamLinks / RemoveUpstreamLink。
// password（上游转发的客户端凭据）必须加密落库、不得回显或写日志；列表应答
// 只能含元数据与状态。
//
// 实现它并声明 workersdk.FeatureUpstreamV1，master 才会启用互联通道与
// upstream 出口。不实现时三个 RPC 回 UNIMPLEMENTED。
type UpstreamLinkProvider interface {
	// CreateUpstreamLink 创建一条到上游代理节点的 SOCKS5 互联通道。
	CreateUpstreamLink(ctx context.Context, req *pb.CreateUpstreamLinkReq) (*pb.UpstreamLinkRsp, error)
	// ListUpstreamLinks 列举互联通道（不含凭据）。
	ListUpstreamLinks(ctx context.Context, req *pb.Empty) (*pb.ListUpstreamLinksRsp, error)
	// RemoveUpstreamLink 删除互联通道（幂等）。
	RemoveUpstreamLink(ctx context.Context, req *pb.UpstreamLinkIdReq) (*pb.Ack, error)
}

// Options 是节点装配选项。
//
// 除 Sets 外，其余字段是**配置文件首次创建时的初始值**；配置文件已存在时
// 以文件为准（--set 在最后写回，仍可覆盖）。
type Options struct {
	// ConfigPath 是本地配置文件路径，缺省 ./proxy_sdk.json（首次运行自动生成）。
	ConfigPath string

	// Sets 是 --set 的配置覆盖（由 RunCLI 传入），在写盘前应用。
	Sets []string

	// Name 是节点名，缺省取配置文件里的值。
	Name string

	// Listen 是控制/数据隧道的本地监听地址（如 :27006）。SDK 不启动该
	// WebSocket 服务，它供实现者绑定，并让安装脚本能按端口推导 public_addr。
	// 缺省取配置文件里的值。
	Listen string

	// Version 是节点版本标识，缺省 workersdk.Version（当前 1.0.0）。
	Version string

	// PublicAddr 是控制/数据隧道端点的对外地址（含端口），如 1.2.3.4:27006。
	// 它进 meta_json，master 台账与前端据此展示。
	// 缺省取配置文件里的值。
	PublicAddr string

	// RoutePath 是隧道端点的随机路由路径，如 /proxy/8f3c1d2e。
	// 缺省取配置文件里的值；两处都为空时由 Run 生成随机前缀并写回配置。
	RoutePath string

	// ForwardBind 是转发监听端口的绑定地址，如 0.0.0.0。
	// 缺省取配置文件里的值。
	ForwardBind string

	// ForwardPublicHost 是操作员访问转发端口时使用的对外主机名，如 1.2.3.4。
	// 缺省取配置文件里的值。
	ForwardPublicHost string

	// PortMin 与 PortMax 是允许创建的监听端口区间。
	// 缺省取配置文件里的值。
	PortMin int
	PortMax int

	// Features 是节点自述的行为特征（可为 nil）。
	//
	// 代理节点应声明 workersdk.FeatureProxyStreamKeyV1（支持 per-stream 密钥
	// 下发）：数据帧密钥由节点按 stream 铸发，不依赖任何部署级共享密钥。
	// 不声明即 fail-closed——master 会在编排端口转发时拦截。
	//
	// 另外按实际实现声明本轮新增的特征：
	//   - workersdk.FeatureSocksV1：监听口支持 SOCKS5 动态目标（由使用者实现，
	//     数据面不在 SDK 范围内）；
	//   - workersdk.FeaturePortProbeV1：实现 PortProber 时必须声明；
	//   - workersdk.FeatureUpstreamV1：实现 UpstreamLinkProvider 时必须声明。
	Features []string

	// ExtraCapability 是追加到内置能力清单上的操作声明（可为 nil）。
	//
	// 内置清单会先按实际实现的可选接口裁剪，再与这里声明的操作按 id 合并。
	// 合并后的清单会先经 workersdk.ValidateCapabilityManifest 校验，
	// 不合规直接让启动失败——不合规清单会被 master 静默丢弃并回落内置清单。
	ExtraCapability *workersdk.CapabilityManifest

	// Stats 返回节点当前的计数（转发数与数据流数），可为 nil（上报 0）。
	Stats func() Stats
}

// Stats 是节点上报的业务计数。
type Stats struct {
	// HostCount 是当前活跃的转发数。
	HostCount int64
	// TaskCount 是当前数据流数。
	TaskCount int64
}
