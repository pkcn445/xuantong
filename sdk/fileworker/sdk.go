// Package fileworker 是文件管理节点（FileWorkerService，kind=file，spec=file/v1）的开发 SDK。
//
// # 接入模型
//
// 使用者只需要实现 Service 接口——对象读写、元数据浏览、直传授权与插件加工。
// 节点的其余部分由 SDK 承担：
//
//   - 身份声明：GetStatus 由 SDK 组装，kind=file、spec=file/v1 固定；
//   - 公开端点：meta_json 由 SDK 按 FileMeta 结构拼装（操作员面地址、
//     被控端数据面地址与数据面路由）；
//   - 能力清单：capability_json 取该类型的内置清单，可追加自己的操作声明；
//   - 进程脚手架：本地配置、key.txt 接入密钥、单令牌鉴权（明文）、启动横幅。
//
// # 可选能力
//
// CurlUploadGranter 是可选接口：实现它，节点就额外支持「临时上传凭证」
// （面向只有 curl 的目标机）。不实现时这三个 RPC 回 UNIMPLEMENTED，
// master 按既有降级路径提示「文件节点版本过低」，且**不写台账离线原因**。
//
// 能力清单按实际实现的方法集生成：未实现 CurlUploadGranter 时，内置清单里的
// file.curlkey.* 会被裁掉，master 侧不会出现「工具可见但调用必回 UNIMPLEMENTED」
// 的条目。在 Options.ExtraCapability 里显式声明这些操作会让启动失败。
//
// # 边界
//
// 本 SDK 只覆盖 master 的 RPC 控制面。操作员数据面与被控端数据面
// （/api/v1/object 的直传端点、临时上传端点）不在 SDK 范围内——按
// docs/rpc-spec.md §6.6、§6.8 由实现者自行提供。
//
// # 最小示例
//
//	type myService struct{}
//
//	func (myService) StatObject(ctx context.Context, req *pb.StatObjectReq) (*pb.ObjectInfoMsg, error) {
//	    return &pb.ObjectInfoMsg{Ok: true, Bucket: req.GetBucket(), Key: req.GetKey()}, nil
//	}
//
//	// 其余方法同理（PutObject/GetObject 是流式方法）。
//
//	func main() {
//	    err := fileworker.Run(context.Background(), myService{}, fileworker.Options{
//	        PublicAddrBeacon: "1.2.3.4:27003",
//	    })
//	}
package fileworker

import (
	"context"

	"google.golang.org/grpc"

	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// Spec 是文件节点的协议标识。
//
// 由 SDK 固定并写进 GetStatus：master 按 spec 路由到对应服务，
// 使用者无法填写错误的标识。文件节点只有一个规范版本——可选方法
// （CurlUploadGranter、CredentialStore）的有无由自述能力清单体现，
// 不占用规范标识的版本位。
const (
	// Kind 是台账里的节点类型标识。
	Kind = "file"
	// Spec 是协议规范标识。
	Spec = "file/v1"
)

// Service 是文件节点的业务接口——实现它即得到一个可被 master 添加的文件节点。
//
// 方法与 FileWorkerService 逐字对应（同名、同参、同返）：
//
//   - PutObject / GetObject：对象字节流的写入与读取（流式）。
//   - StatObject / DeleteObject / ListObjects：单个对象的元信息、删除与列举。
//   - GetPluginMeta / ListFileMeta / DeleteFileMeta / RegisterFileMeta：插件与
//     文件元数据的浏览、删除与登记。
//   - GrantTransfer：为被控端铸发一次性直传凭证（拉取或推送）。
//   - GrantOperatorAccess：为操作员浏览器铸发直连本节点的临时访问凭证。
//   - ProcessPlugin：解包 temp 桶里的插件包并登记元数据。
//
// 业务失败用「Ok=false + message」表达，不要用 gRPC 错误码——
// 错误码会被 master 当作节点故障（写台账离线原因）。
//
// 直传凭证（token / key）只出现在对应方法的应答里一次，不得写进列表、日志或
// 任何长期存储。节点自身的接入密钥绝不出现在任何应答里。
type Service interface {
	// PutObject 写入对象分片（客户端流式）。
	PutObject(stream grpc.ClientStreamingServer[pb.PutChunk, pb.ObjectInfoMsg]) error

	// GetObject 读取对象分片（服务端流式）。
	GetObject(req *pb.GetObjectReq, stream grpc.ServerStreamingServer[pb.GetChunk]) error

	// StatObject 返回对象的元信息。
	StatObject(ctx context.Context, req *pb.StatObjectReq) (*pb.ObjectInfoMsg, error)

	// DeleteObject 删除一个对象。
	DeleteObject(ctx context.Context, req *pb.DeleteObjectReq) (*pb.Ack, error)

	// ListObjects 列举某个桶下的对象。
	ListObjects(ctx context.Context, req *pb.ListObjectsReq) (*pb.ObjectListRsp, error)

	// GetPluginMeta 返回插件元数据。
	GetPluginMeta(ctx context.Context, req *pb.GetPluginMetaReq) (*pb.PluginMetaMsg, error)

	// ListFileMeta 按类别列举文件元数据。
	ListFileMeta(ctx context.Context, req *pb.ListFileMetaReq) (*pb.ListFileMetaRsp, error)

	// DeleteFileMeta 删除一条文件元数据。
	DeleteFileMeta(ctx context.Context, req *pb.DeleteFileMetaReq) (*pb.Ack, error)

	// RegisterFileMeta 登记一条文件元数据。
	RegisterFileMeta(ctx context.Context, req *pb.RegisterFileMetaReq) (*pb.Ack, error)

	// GrantTransfer 为被控端铸发一次性直传凭证。
	GrantTransfer(ctx context.Context, req *pb.GrantTransferReq) (*pb.GrantTransferRsp, error)

	// GrantOperatorAccess 为操作员浏览器铸发直连凭证。
	//
	// req.Capabilities 是 master 解析出的调用方权限点清单，req.UseCapabilities
	// 标记是否按清单判定——实现者应独立复核权限，不要只信 role。
	GrantOperatorAccess(ctx context.Context, req *pb.GrantOperatorAccessReq) (*pb.GrantOperatorAccessRsp, error)

	// ProcessPlugin 解包 temp 桶里的插件包并登记元数据。
	ProcessPlugin(ctx context.Context, req *pb.ProcessPluginReq) (*pb.Ack, error)
}

// CurlUploadGranter 是可选能力：临时上传凭证（面向只有 curl 的目标机）。
//
// 实现它并把它加进 Service 实现的类型里，节点就支持这三个 RPC：
// master 给目标机签发一把一次性 16 位凭证，目标机凭它用 curl 把文件直接推到
// 本节点的数据面（字节流不经 master）。
//
// 不实现时这三个 RPC 回 UNIMPLEMENTED，master 按可选能力降级处理
// （提示「文件节点版本过低」，不写台账离线原因）。
type CurlUploadGranter interface {
	// GrantCurlUpload 签发一把临时上传凭证。
	//
	// 凭证本体只在这里出现一次：节点只留内存态、受理即失效。
	GrantCurlUpload(ctx context.Context, req *pb.GrantCurlUploadReq) (*pb.GrantCurlUploadRsp, error)

	// ListCurlUploads 列举存活的临时上传凭证。
	//
	// 应答只含非秘密的标识、申请人、有效期与状态，不得回显凭证本体。
	ListCurlUploads(ctx context.Context, req *pb.ListCurlUploadsReq) (*pb.ListCurlUploadsRsp, error)

	// RevokeCurlUpload 撤销一把临时上传凭证。
	RevokeCurlUpload(ctx context.Context, req *pb.RevokeCurlUploadReq) (*pb.Ack, error)
}

// CredentialStore 是可选能力：平台级凭据本（凭据资产的存取）。
//
// 实现它并把它加进 Service 实现的类型里，节点就支持这四个 RPC：master 在
// 编排横向投递（0xB8）时凭凭据 id 向本节点取明文，浏览器与 AI 经控制台管理
// 凭据条目。
//
// 信任模型：凭据密文只存节点本地（cred 分区对象 + 本地元数据表），加密密钥
// 由节点本地秘密经域分离派生、绝不轮换；Get 的明文仅供 master 编排时内存
// 经手，实现者 MUST 对每次读取写节点侧审计（系统日志只记凭据 id 与操作员）。
//
// 不实现时这四个 RPC 回 UNIMPLEMENTED，master 按可选能力降级处理
// （提示「文件节点未升级」，不写台账离线原因）。
type CredentialStore interface {
	// PutCredential 新增或替换一条凭据；应答只回 id，不回显明文。
	PutCredential(ctx context.Context, req *pb.PutCredentialReq) (*pb.CredentialAck, error)

	// ListCredentials 列举凭据元数据；应答 MUST NOT 含明文或密文。
	ListCredentials(ctx context.Context, req *pb.ListCredentialsReq) (*pb.CredentialList, error)

	// GetCredential 返回一条凭据的明文，供 master 编排消费与控制台/MCP 按需回显。
	GetCredential(ctx context.Context, req *pb.GetCredentialReq) (*pb.CredentialSecretRsp, error)

	// DelCredential 删除一条凭据（幂等）。
	DelCredential(ctx context.Context, req *pb.DelCredentialReq) (*pb.Ack, error)
}

// Options 是节点装配选项。
//
// 除 Sets 外，其余字段是**配置文件首次创建时的初始值**；配置文件已存在时
// 以文件为准（--set 在最后写回，仍可覆盖）。
type Options struct {
	// ConfigPath 是本地配置文件路径，缺省 ./file_sdk.json（首次运行自动生成）。
	ConfigPath string

	// Sets 是 --set 的配置覆盖（由 RunCLI 传入），在写盘前应用。
	Sets []string

	// Name 是节点名，缺省取配置文件里的值。
	Name string

	// Version 是节点版本标识，缺省 workersdk.Version（当前 1.0.0）。
	Version string

	// APIAddr 是 master 代理操作员文件请求时拨号用的地址（内网可达即可）。
	// 缺省取配置文件里的值。
	APIAddr string

	// PublicAddrAPI 是浏览器直连操作员接口的地址（回带浏览器时补成绝对 URL）。
	// 缺省取配置文件里的值。
	PublicAddrAPI string

	// PublicAddrBeacon 是被控端直连数据面的地址（写进任务内容）。
	// 缺省取配置文件里的值。
	PublicAddrBeacon string

	// Routes 是数据面随机路由（7 条，写进后门的 RAPI 配置）。
	// 缺省取配置文件里的值。
	Routes []string

	// Features 是节点自述的行为特征。文件节点 MUST 同时声明两项：
	//
	//   - workersdk.FeatureCredHandshakeV1：支持数据面凭据握手；
	//   - workersdk.FeatureFsProtoV2：支持文件面协议 v2（统一帧 + 认证加密，
	//     文件面的唯一形态）。
	//
	// 缺任一项 master 都会 fail-closed：缺凭据握手拒绝文件/插件/注入任务，
	// 缺 fs_proto_v2 拒绝文件投递/回传与注入类任务（并提示节点未升级）。
	// 两个特征描述的是使用者的数据面实现，SDK 无法代为推断，必须显式声明。
	Features []string

	// ExtraCapability 是追加到内置能力清单上的操作声明（可为 nil）。
	//
	// 内置清单会先按实际实现的可选接口裁剪（未实现 CurlUploadGranter 时
	// 不含 file.curlkey.*），再与这里声明的操作按 id 合并。
	// 合并后的清单会先经 workersdk.ValidateCapabilityManifest 校验，
	// 不合规直接让启动失败——不合规清单会被 master 静默丢弃并回落内置清单。
	// 声明了未实现可选能力对应的操作（如没有 CurlUploadGranter 却声明
	// file.curlkey.create）同样会启动失败。
	ExtraCapability *workersdk.CapabilityManifest

	// Stats 返回节点当前的计数（对象数与任务数），可为 nil（上报 0）。
	Stats func() Stats
}

// Stats 是节点上报的业务计数。
type Stats struct {
	// HostCount 是该节点存储的对象数。
	HostCount int64
	// TaskCount 是该节点在途的任务数。
	TaskCount int64
}
