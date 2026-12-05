// Package ptyworker 是终端节点（PtyWorkerService，kind=pty，spec=pty/v1）的开发 SDK。
//
// # 接入模型
//
// 使用者只需要实现 Service 接口——两个方法，分别对应 master 的「建立会话」与
// 「关闭会话」调用。节点的其余部分由 SDK 承担：
//
//   - 身份声明：GetStatus 由 SDK 组装，kind=pty、spec=pty/v1 固定，使用者无法写错；
//   - 公开端点：meta_json 由 SDK 按 PtyMeta 结构拼装（公开地址 + 终端端点路径）；
//   - 能力清单：capability_json 取该类型的内置清单，可追加自己的操作声明；
//   - 进程脚手架：本地配置、key.txt 接入密钥、单令牌鉴权（明文）、启动横幅。
//
// # 边界
//
// 本 SDK 只覆盖 master 的 RPC 控制面。终端数据面（浏览器与被控端各自直连的
// 终端 WebSocket 端点、0xB3 会话密钥配对）不在 SDK 范围内——按
// docs/rpc-spec.md §5.3 由实现者自行提供。
//
// # 最小示例
//
//	type myService struct{}
//
//	func (myService) CreateSession(ctx context.Context, req *pb.CreateSessionReq) (*pb.CreateSessionRsp, error) {
//	    return &pb.CreateSessionRsp{Ok: true, SessionId: "s1", WsAddr: "ws://1.2.3.4:27004/pty/x"}, nil
//	}
//
//	func (myService) CloseSession(ctx context.Context, req *pb.SessionIdReq) (*pb.Ack, error) {
//	    return &pb.Ack{Ok: true}, nil
//	}
//
//	func main() {
//	    err := ptyworker.Run(context.Background(), myService{}, ptyworker.Options{
//	        PublicAddr: "1.2.3.4:27004",
//	        RoutePath:  "/pty/8f3c1d2e",
//	    })
//	}
package ptyworker

import (
	"context"

	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// Spec 是终端节点的协议标识。
//
// 由 SDK 固定并写进 GetStatus：master 按 spec 路由到对应服务，
// 使用者无法填写错误的标识。
const (
	// Kind 是台账里的节点类型标识。
	Kind = "pty"
	// Spec 是协议规范标识。
	Spec = "pty/v1"
)

// Service 是终端节点的业务接口——实现它即得到一个可被 master 添加的终端节点。
//
// 方法与 PtyWorkerService 逐字对应（同名、同参、同返）：
//
//   - CreateSession：master 为一台主机申请终端会话，节点铸发双侧凭证
//     （后门侧密钥写入 0xB3 任务内容、操作员侧 token 交给浏览器）。
//     两侧凭证各自单次使用、短 TTL。
//   - CloseSession：master 编排失败时回收已铸发的凭证。
//
// 业务失败用「Ok=false + message」表达，不要用 gRPC 错误码——
// 错误码会被 master 当作节点故障（写台账离线原因）。
//
// 节点自身的接入密钥绝不出现在任何应答里。
type Service interface {
	// CreateSession 预建一个终端会话并返回双侧凭证。
	CreateSession(ctx context.Context, req *pb.CreateSessionReq) (*pb.CreateSessionRsp, error)

	// CloseSession 主动结束会话（master 编排失败时回收已铸发的凭证）。
	CloseSession(ctx context.Context, req *pb.SessionIdReq) (*pb.Ack, error)
}

// Options 是节点装配选项。
//
// 除 Sets 外，其余字段是**配置文件首次创建时的初始值**；配置文件已存在时
// 以文件为准（--set 在最后写回，仍可覆盖）。
type Options struct {
	// ConfigPath 是本地配置文件路径，缺省 ./pty_sdk.json（首次运行自动生成）。
	ConfigPath string

	// Sets 是 --set 的配置覆盖（由 RunCLI 传入），在写盘前应用。
	Sets []string

	// Name 是节点名，缺省取配置文件里的值。
	Name string

	// Listen 是终端数据面的本地监听地址（如 :27004）。SDK 不启动该
	// WebSocket 服务，它供实现者绑定，并让安装脚本能按端口推导 public_addr。
	// 缺省取配置文件里的值。
	Listen string

	// Version 是节点版本标识，缺省 workersdk.Version（当前 1.0.0）。
	Version string

	// PublicAddr 是终端数据面的对外地址（含端口），如 1.2.3.4:27004。
	// 浏览器与被控端各自直连该地址——它进 meta_json，master 台账与前端据此展示。
	// 缺省取配置文件里的值。
	PublicAddr string

	// RoutePath 是终端端点的随机路由路径，如 /pty/8f3c1d2e。
	// 缺省取配置文件里的值；两处都为空时由 Run 生成随机前缀并写回配置。
	RoutePath string

	// Features 是节点自述的行为特征。
	//
	// 终端节点目前只有一项：workersdk.FeatureDPKeyV1（支持数据面会话密钥）。
	// 会话密钥是终端面的唯一加密形式——不声明即 fail-closed，master 会在
	// 编排超级终端时拦截并要求重新编译载荷。
	Features []string

	// ExtraCapability 是追加到内置能力清单上的操作声明（可为 nil）。
	//
	// 内置清单会先按实际实现的可选接口裁剪，再与这里声明的操作按 id 合并。
	// 合并后的清单会先经 workersdk.ValidateCapabilityManifest 校验，
	// 不合规直接让启动失败——不合规清单会被 master 静默丢弃并回落内置清单。
	ExtraCapability *workersdk.CapabilityManifest

	// Stats 返回节点当前的计数（主机数与任务数），可为 nil（上报 0）。
	Stats func() Stats
}

// Stats 是节点上报的业务计数。
type Stats struct {
	// HostCount 是该节点承载的主机数。
	HostCount int64
	// TaskCount 是该节点在途的任务数。
	TaskCount int64
}
