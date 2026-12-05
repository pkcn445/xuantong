// Package ncworker 是 nc 监听器节点（NcWorkerService，kind=nc，spec=nc/v1）的开发 SDK。
//
// # 接入模型
//
// 使用者只需要实现 Service 接口——五个方法，对应 master 对反弹主机的列举、
// 备注、下线、删除与「申请终端凭证」调用。节点的其余部分由 SDK 承担：
//
//   - 身份声明：GetStatus 由 SDK 组装，kind=nc、spec=nc/v1 固定；
//   - 公开端点：meta_json 由 SDK 按 NcMeta 结构拼装（终端端点与反弹监听端口）；
//   - 能力清单：capability_json 取该类型的内置清单，可追加自己的操作声明；
//   - 进程脚手架：本地配置、key.txt 接入密钥、单令牌鉴权（明文）、启动横幅。
//
// # 可选能力
//
// SessionReleaser 是可选接口：实现它，节点就额外支持「释放尚未挂载的待接入预占」
// （master 在挂载失败时会调用）。不实现时该 RPC 回 UNIMPLEMENTED，
// master 按既有降级路径处理（不写台账离线原因、不改节点在线状态）。
//
// # 边界
//
// 本 SDK 只覆盖 master 的 RPC 控制面。反弹连接接管（裸 TCP）与操作员终端数据面
// （终端 WebSocket 端点、凭证配对）不在 SDK 范围内——按 docs/rpc-spec.md §5.4
// 由实现者自行提供。
//
// # 最小示例
//
//	type myService struct{}
//
//	func (myService) ListHosts(ctx context.Context, req *pb.ListNcHostsReq) (*pb.ListNcHostsRsp, error) {
//	    return &pb.ListNcHostsRsp{}, nil
//	}
//
//	// 其余四个方法同理。
//
//	func main() {
//	    err := ncworker.Run(context.Background(), myService{}, ncworker.Options{
//	        PublicAddr: "1.2.3.4:27005",
//	        RoutePath:  "/nc/8f3c1d2e",
//	        ShellPorts: []int{4444},
//	    })
//	}
package ncworker

import (
	"context"

	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// Spec 是 nc 节点的协议标识。
//
// 由 SDK 固定并写进 GetStatus：master 按 spec 路由到对应服务，
// 使用者无法填写错误的标识。
const (
	// Kind 是台账里的节点类型标识。
	Kind = "nc"
	// Spec 是协议规范标识。
	Spec = "nc/v1"
)

// Service 是 nc 节点的业务接口——实现它即得到一个可被 master 添加的 nc 节点。
//
// 方法与 NcWorkerService 逐字对应（同名、同参、同返）：
//
//   - ListHosts：列举反弹主机（含离线历史）。
//   - SetHostRemark：修改主机备注，空备注表示清空。
//   - CloseHost：下线一条在线主机（关闭裸 TCP 并置离线，历史记录保留）。
//   - RemoveHost：删除一条离线主机记录。
//   - CreateOperatorSession：为在线主机铸发终端凭证。凭证单次使用、短 TTL，
//     同一主机同一时刻只允许一个操作员占用。
//
// 业务失败用「Ok=false + message」表达，不要用 gRPC 错误码——
// 错误码会被 master 当作节点故障（写台账离线原因）。
//
// 32 位操作员 token 只在 CreateOperatorSession 的应答里返回一次，
// 交给浏览器直连本节点的数据面；列表与日志都不得回显它。
// 节点自身的接入密钥绝不出现在任何应答里。
type Service interface {
	// ListHosts 返回反弹主机列表。
	ListHosts(ctx context.Context, req *pb.ListNcHostsReq) (*pb.ListNcHostsRsp, error)

	// SetHostRemark 修改主机备注。
	SetHostRemark(ctx context.Context, req *pb.NcHostRemarkReq) (*pb.Ack, error)

	// CloseHost 下线一条在线主机。
	CloseHost(ctx context.Context, req *pb.NcHostIdReq) (*pb.Ack, error)

	// RemoveHost 删除一条离线主机记录。
	RemoveHost(ctx context.Context, req *pb.NcHostIdReq) (*pb.Ack, error)

	// CreateOperatorSession 铸发终端凭证。
	CreateOperatorSession(ctx context.Context, req *pb.CreateNcSessionReq) (*pb.CreateNcSessionRsp, error)
}

// SessionReleaser 是可选能力：释放尚未挂载的操作员终端预占。
//
// 实现它并把它加进 Service 实现的类型里，节点就支持 ReleaseOperatorSession：
// master 在终端挂载失败时会调用它，把「待接入」占用立即还回去（否则要等凭证 TTL 到期）。
//
// 语义约束：
//   - 只释放「待接入」预占（凭证铸发后、终端挂载前的占用）；
//   - 只认凭证本身——凭证与主机不匹配即拒绝，避免一次调用踢掉别人的占用；
//   - 终端已挂载（凭证已被消费）时拒绝释放：挂载后的占用随连接断开释放。
//
// 不实现时该 RPC 回 UNIMPLEMENTED，master 按可选能力降级处理。
type SessionReleaser interface {
	// ReleaseOperatorSession 释放一条尚未挂载的待接入预占。
	ReleaseOperatorSession(ctx context.Context, req *pb.ReleaseNcSessionReq) (*pb.Ack, error)
}

// AccessCredentialIssuer 是可选能力：铸发反弹接入凭据。
//
// 实现它并把它加进 Service 实现的类型里，节点就支持 CreateAccessCredential：
// master 据此给操作员一条可直接编进反弹命令的一次性凭据。
//
// 语义约束：
//   - 凭据由节点自行生成，master 只转发调用与结果；
//   - 凭据单次使用、有到期时间、绑定到具体反弹端口；
//   - 凭据只存在于节点内存：不落库、不进日志、不在任何列表响应里回显。
//
// 不实现时该 RPC 回 UNIMPLEMENTED，master 按可选能力降级处理（明确提示
// 该节点未升级、不支持接入鉴权）。
type AccessCredentialIssuer interface {
	// CreateAccessCredential 铸发一条反弹接入凭据。
	CreateAccessCredential(ctx context.Context, req *pb.CreateNcCredentialReq) (*pb.CreateNcCredentialRsp, error)
}

// Options 是节点装配选项。
//
// 除 Sets 外，其余字段是**配置文件首次创建时的初始值**；配置文件已存在时
// 以文件为准（--set 在最后写回，仍可覆盖）。
type Options struct {
	// ConfigPath 是本地配置文件路径，缺省 ./nc_sdk.json（首次运行自动生成）。
	ConfigPath string

	// Sets 是 --set 的配置覆盖（由 RunCLI 传入），在写盘前应用。
	Sets []string

	// Name 是节点名，缺省取配置文件里的值。
	Name string

	// Listen 是操作员数据面的本地监听地址（如 :27005）。SDK 不启动该
	// WebSocket 服务，它供实现者绑定，并让安装脚本能按端口推导 public_addr。
	// 缺省取配置文件里的值。
	Listen string

	// Version 是节点版本标识，缺省 workersdk.Version（当前 1.0.0）。
	Version string

	// PublicAddr 是操作员数据面的对外地址（含端口），如 1.2.3.4:27005。
	// 它进 meta_json，master 台账与前端据此展示。
	// 缺省取配置文件里的值。
	PublicAddr string

	// RoutePath 是终端端点的随机路由路径，如 /nc/8f3c1d2e。
	// 缺省取配置文件里的值；两处都为空时由 Run 生成随机前缀并写回配置。
	RoutePath string

	// ShellPorts 是裸 TCP 反弹监听端口集合，如 []int{4444, 5555}。
	// 它进 meta_json，供节点详情展示与操作员核对。
	// 缺省取配置文件里的值。
	ShellPorts []int

	// Features 是节点自述的行为特征（可为 nil）。
	Features []string

	// ExtraCapability 是追加到内置能力清单上的操作声明（可为 nil）。
	//
	// 内置清单会先按实际实现的可选接口裁剪（SessionReleaser 不改变能力清单），
	// 再与这里声明的操作按 id 合并。合并后的清单会先经
	// workersdk.ValidateCapabilityManifest 校验，不合规直接让启动失败。
	ExtraCapability *workersdk.CapabilityManifest

	// Stats 返回节点当前的计数（主机数与任务数），可为 nil（上报 0）。
	Stats func() Stats
}

// Stats 是节点上报的业务计数。
type Stats struct {
	// HostCount 是该节点接管的主机数。
	HostCount int64
	// TaskCount 是该节点在途的任务数。
	TaskCount int64
}
