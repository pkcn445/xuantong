// Package registry 维护 master 侧的 worker 台账与主机归属。
//
// 调用模型（见 docs/rpc-spec.md）：
//   - 节点由操作员在 master 前端按 IP、端口与 16 位接入密钥添加；
//     master 现场探测 GetStatus 发现类型/名称/公开端点后 upsert 落库。
//   - worker 启动时不注册、无周期心跳；master 重启不丢台账，节点死活按需拨号探活。
//   - master→worker 的每次业务调用按需拨号、用完即关，不缓存连接；
//     调用成功刷新 LastSeen，master 与节点没能正常通信时写回 LastError
//     （前端显示离线原因）；节点已应答的业务结果（如 NOT_FOUND）不算离线。
//
// 同时维护 host_id -> http_bind_worker 名 的归属映射：主机在哪个监听器节点上，
// 命令就中转给谁。映射来源于各节点的 GetHostInfo，未命中时现场扫描一遍。
package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"

	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/rpcclient"
	"xuantong/sdk/workersdk"
)

// KindListener / KindPty / KindFile / KindNc 是台账里的 worker 类别标识
// （与 worker.json 的 kind 对应）。
//
// 监听器节点是一类可容纳多种协议实现的节点：内置实现走 HTTP 控制面，
// 第三方可自声明 tcp / dns 等协议。协议身份由各自的规范标识（spec）区分，
// 类别标识不参与协议判定。
const (
	KindListener = "listener"
	KindPty      = "pty"
	KindFile     = "file"
	KindNc       = "nc"
	KindProxy    = "proxy"
)

// KindOf 把 proto 枚举转成台账标识；未知取值返回空串。
func KindOf(k pb.WorkerKind) string {
	switch k {
	case pb.WorkerKind_WORKER_LISTENER:
		return KindListener
	case pb.WorkerKind_WORKER_PTY:
		return KindPty
	case pb.WorkerKind_WORKER_FILE:
		return KindFile
	case pb.WorkerKind_WORKER_NC:
		return KindNc
	case pb.WorkerKind_WORKER_PROXY:
		return KindProxy
	default:
		return ""
	}
}

// Registry 是 master 侧的 worker 台账与按需拨号器（并发安全）。
type Registry struct {
	secKey string // 解密 worker 接入密钥用（keys.secure_key）

	mu        sync.RWMutex
	hostOwner map[string]string // host_id -> 监听器节点名
}

// New 创建台账（数据直接读写 master 库，无内存缓存）。
func New(secKey string) *Registry {
	return &Registry{secKey: secKey, hostOwner: make(map[string]string)}
}

// ---------- 台账（worker 表） ----------

// DiscoverResult 是添加节点时的探测结果。
type DiscoverResult struct {
	// Status 是节点自述的状态快照。
	Status *pb.WorkerStatus
	// Kind 是按实际应答服务确定的节点类型。
	Kind string
}

// Discover 在添加节点时现场探测目标地址：按 监听器 → PTY → File → NC → Proxy 的顺序
// 尝试各套服务的 GetStatus，用 accessKey 完成鉴权，以实际应答的服务确定节点类别。
// 返回状态快照与发现的类别；所有服务均无有效应答时返回可读错误。
func (r *Registry) Discover(ctx context.Context, addr, accessKey string) (*DiscoverResult, error) {
	if addr == "" {
		return nil, fmt.Errorf("节点地址不能为空")
	}
	if accessKey == "" {
		return nil, fmt.Errorf("接入密钥不能为空")
	}

	probes := []struct {
		kind string
		call func(*grpc.ClientConn) (*pb.WorkerStatus, error)
	}{
		{KindListener, func(conn *grpc.ClientConn) (*pb.WorkerStatus, error) {
			return pb.NewListenerWorkerServiceClient(conn).GetStatus(ctx, &pb.Empty{})
		}},
		{KindPty, func(conn *grpc.ClientConn) (*pb.WorkerStatus, error) {
			return pb.NewPtyWorkerServiceClient(conn).GetStatus(ctx, &pb.Empty{})
		}},
		{KindFile, func(conn *grpc.ClientConn) (*pb.WorkerStatus, error) {
			return pb.NewFileWorkerServiceClient(conn).GetStatus(ctx, &pb.Empty{})
		}},
		{KindNc, func(conn *grpc.ClientConn) (*pb.WorkerStatus, error) {
			return pb.NewNcWorkerServiceClient(conn).GetStatus(ctx, &pb.Empty{})
		}},
		{KindProxy, func(conn *grpc.ClientConn) (*pb.WorkerStatus, error) {
			return pb.NewProxyWorkerServiceClient(conn).GetStatus(ctx, &pb.Empty{})
		}},
	}

	var (
		unauthorized  bool
		unreachable   bool
		unimplemented bool
		lastErr       error
	)
	for _, p := range probes {
		var st *pb.WorkerStatus
		err := rpcclient.Call(ctx, addr, accessKey, func(conn *grpc.ClientConn) error {
			var callErr error
			st, callErr = p.call(conn)
			return callErr
		})
		if err == nil {
			if st == nil {
				return nil, fmt.Errorf("节点状态应答为空")
			}
			self, known := normalizeKind(st.Kind)
			if !known {
				if strings.EqualFold(strings.TrimSpace(st.Kind), "http") {
					return nil, fmt.Errorf("该节点自述类别 %q：这是旧版监听器节点，"+
						"需与 master 同批升级到 ListenerWorkerService 后再添加", st.Kind)
				}
				return nil, fmt.Errorf("节点自述类型 %q 无法识别", st.Kind)
			}
			if self != "" && self != p.kind {
				return nil, fmt.Errorf("节点自述类型 %q 与应答服务 %s 不一致", st.Kind, p.kind)
			}
			if st.Name == "" {
				return nil, fmt.Errorf("节点名不能为空")
			}
			return &DiscoverResult{Status: st, Kind: p.kind}, nil
		}
		lastErr = err
		switch grpcstatus.Code(err) {
		case codes.Unauthenticated:
			unauthorized = true
		case codes.Unimplemented:
			unimplemented = true
		case codes.Unavailable, codes.DeadlineExceeded:
			unreachable = true
		}
		if ctx.Err() != nil {
			break
		}
	}
	switch {
	case unauthorized:
		return nil, fmt.Errorf("接入密钥校验失败，请确认使用的是该节点终端输出的 16 位密钥")
	case unreachable:
		return nil, fmt.Errorf("节点不可达：%v", lastErr)
	case unimplemented:
		return nil, fmt.Errorf("无法识别节点类型：目标未应答任何已实现的 worker 服务" +
			"（若该节点是旧版监听器，请与 master 同批升级）")
	default:
		if lastErr != nil {
			return nil, fmt.Errorf("节点探测失败：%v", lastErr)
		}
		return nil, fmt.Errorf("无法识别节点类型：目标未应答任何 worker 服务" +
			"（若该节点是旧版监听器，请与 master 同批升级）")
	}
}

// normalizeKind 规范化状态应答里的 kind：
//   - 空串：节点未自述，允许按应答服务补全；
//   - listener/pty/file/nc/proxy：已知类别；
//   - http：旧版监听器的类别标识，指引同批升级；
//   - 其它：known=false，调用方必须拒绝。
func normalizeKind(kind string) (normalized string, known bool) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "":
		return "", true
	case "http":
		return "", false
	case KindListener:
		return KindListener, true
	case KindPty:
		return KindPty, true
	case KindFile:
		return KindFile, true
	case KindNc:
		return KindNc, true
	case KindProxy:
		return KindProxy, true
	default:
		return "", false
	}
}

// AddNode 在操作员添加节点时按 (kind, name) upsert 台账。
// 已存在记录时更新地址、密钥密文、公开端点、版本、规范标识与能力清单，
// 保留 Id、添加时间与备注，从而保持“最早添加为缺省目标”的顺序。
//
// capabilityJSON 是节点在 GetStatus 里自述的能力清单；添加节点必须经这里落库。
// 清单校验失败不拒绝节点：
// 落空串并记系统日志，展示与工具组装回落该类型的内置缺省清单。
func (r *Registry) AddNode(kind, name, addr, accessKey, metaJSON, detailJSON, version, spec, capabilityJSON, remark string) error {
	switch kind {
	case KindListener, KindPty, KindFile, KindNc, KindProxy:
	default:
		return fmt.Errorf("未知的 worker 类型：%s", kind)
	}
	if name == "" {
		return fmt.Errorf("worker 名不能为空")
	}
	if addr == "" {
		return fmt.Errorf("worker 地址不能为空")
	}
	if accessKey == "" {
		return fmt.Errorf("worker 接入密钥不能为空")
	}

	keyCipher := crypto.AESEncrypt(accessKey, r.secKey)
	if keyCipher == "" {
		return fmt.Errorf("加密接入密钥失败（secure_key 是否合法？）")
	}
	capability := normalizeCapability(kind, name, capabilityJSON)

	old, err := model.GetWorker(kind, name)
	switch {
	case err == nil:
		old.Addr = addr
		old.KeyCipher = keyCipher
		old.MetaJSON = metaJSON
		if detailJSON != "" {
			old.DetailJSON = detailJSON
		}
		if remark != "" {
			old.Remark = remark
		}
		old.Version = version
		old.Spec = spec
		old.CapabilityJSON = capability
		old.LastSeen = time.Now().Unix()
		old.LastError = ""
		return model.DB.Save(old).Error
	default:
		w := model.NewWorker(kind, name, addr, keyCipher, metaJSON, version, spec, capability)
		w.DetailJSON = detailJSON
		w.Remark = remark
		w.LastSeen = time.Now().Unix()
		return model.DB.Create(w).Error
	}
}

// List 返回某类 worker 台账；kind 为空取全部。
func (r *Registry) List(kind string) []model.Worker {
	list, err := model.ListWorkers(kind)
	if err != nil {
		log.Println("读取 worker 列表失败：", err)
		return nil
	}
	return list
}

// Get 按 kind + name 取台账记录。
func (r *Registry) Get(kind, name string) (*model.Worker, error) {
	return model.GetWorker(kind, name)
}

// FindByName 按实例名在台账中查找 worker（跨类型查找，实例名在各类型内唯一）。
// 用于按名判断节点类型（如终端能力是否由该类型承载）。
func (r *Registry) FindByName(name string) (*model.Worker, error) {
	for _, kind := range []string{KindListener, KindPty, KindFile, KindNc, KindProxy} {
		if w, err := model.GetWorker(kind, name); err == nil {
			return w, nil
		}
	}
	return nil, fmt.Errorf("未找到 worker：%s", name)
}

// Default 返回某类 worker 里最早添加的一条（前端未显式选择时的缺省目标）。
func (r *Registry) Default(kind string) (*model.Worker, error) {
	w, err := model.FirstWorker(kind)
	if err != nil {
		return nil, fmt.Errorf("尚无已添加的 %s worker", kind)
	}
	return w, nil
}

// Delete 删除一条 worker 台账（连同主机归属缓存）。
func (r *Registry) Delete(kind, name string) error {
	if kind == KindListener {
		r.mu.Lock()
		for hostID, owner := range r.hostOwner {
			if owner == name {
				delete(r.hostOwner, hostID)
			}
		}
		r.mu.Unlock()
	}
	return model.DeleteWorker(kind, name)
}

// recordCall 把一次调用的结果写回台账：成功刷新 LastSeen，失败记 LastError。
//
// 用定向更新而不是整行 Save：整行 Save 会把并发写入的其它列
// （探活刷新的 meta_json）用旧值盖回去。
//
// 节点侧**已应答**的一切结果都不算节点故障：业务失败（NOT_FOUND：这个主机
// 不在这台节点、INVALID_ARGUMENT：请求不合法）、可选方法未实现
// （UNIMPLEMENTED）、响应超出收包上限（RESOURCE_EXHAUSTED）、handler panic
// 兜底（INTERNAL）都是节点对请求作出的答复——它活着，只是没有这个东西。
// 照实记成失败会让前端把活着的节点显示成离线（前端以 last_error 是否为空判在线）。
//
// 写离线原因的是「master 没能与节点正常通信」的那些：传输层失败
// （UNAVAILABLE / DEADLINE_EXCEEDED / CANCELED）、身份校验失败（UNAUTHENTICATED，
// 密钥不对）与非 status 错误（UNKNOWN）。
func (r *Registry) recordCall(kind, name string, err error) {
	fields := map[string]any{}
	if err != nil && isNodeFault(err) {
		fields["last_error"] = err.Error()
	} else {
		// 节点已应答（含调用成功）：刷新最后成功时间，失败原因保持为空。
		fields["last_seen"] = time.Now().Unix()
		fields["last_error"] = ""
	}
	_ = model.DB.Model(&model.Worker{}).
		Where("kind = ? AND name = ?", kind, name).
		Updates(fields).Error
}

// isNodeFault 判断一次调用失败是不是「通信失败」。
//
// 判据是 gRPC 状态码，判定方向是**默认已应答**：只有传输层失败与身份校验失败
// 说明 master 没能与节点完成这次请求，其余一切错误码都算节点已应答。
//
// 为什么不用反向的白名单（枚举业务结果码、其余算故障）：gRPC 的状态码空间是
// 开放的，白名单每漏一个就多一个静默故障——响应超出收包上限
// （RESOURCE_EXHAUSTED）与可选方法未实现（UNIMPLEMENTED）就曾各自把活着的
// 节点标成离线。新的状态码必须默认落在「已应答」一侧。
func isNodeFault(err error) bool {
	switch grpcstatus.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded, codes.Canceled,
		codes.Unauthenticated, codes.Unknown:
		return true
	}
	return false
}

// kindLabel 是节点类型的展示名（错误文案用）。
func kindLabel(kind string) string {
	switch kind {
	case KindListener:
		return "http_bind_worker"
	case KindPty:
		return "pty_worker"
	case KindFile:
		return "fileworker"
	case KindNc:
		return "nc_worker"
	case KindProxy:
		return "proxy_worker"
	}
	return kind
}

// callNode 按需拨号调用一个节点。
//
// 通道只加密、不校验对端证书：节点准入由台账里解密出来的接入密钥承担，
// 密钥不对时服务端 fail-closed 拒绝。
func (r *Registry) callNode(ctx context.Context, kind, name string, fn func(*grpc.ClientConn) error) error {
	w, err := r.Get(kind, name)
	if err != nil {
		return fmt.Errorf("未添加的 %s：%s", kindLabel(kind), name)
	}
	if w.Addr == "" {
		return fmt.Errorf("%s %s 没有可拨号地址", kindLabel(kind), name)
	}
	accessKey, err := r.workerKey(w)
	if err != nil {
		return err
	}
	return rpcclient.Call(ctx, w.Addr, accessKey, fn)
}

// applyStatus 在探活成功后刷新节点自述信息；失败路径不调用，避免覆盖已有信息。
func (r *Registry) applyStatus(kind, name string, st *pb.WorkerStatus) {
	if st == nil {
		return
	}
	w, err := model.GetWorker(kind, name)
	if err != nil {
		return
	}
	w.Version = st.Version
	w.Spec = st.Spec
	w.MetaJSON = st.MetaJson
	if st.DetailJson != "" {
		w.DetailJSON = st.DetailJson
	}
	w.CapabilityJSON = normalizeCapability(kind, name, st.CapabilityJson)
	w.LastSeen = time.Now().Unix()
	w.LastError = ""
	_ = model.DB.Save(w).Error
}

// CapabilityOf 返回节点当前的能力清单：优先使用节点自述（校验通过），
// 为空或非法时回落该类型的内置缺省清单。
func (r *Registry) CapabilityOf(kind, name string) *workersdk.CapabilityManifest {
	w, err := model.GetWorker(kind, name)
	if err == nil && strings.TrimSpace(w.CapabilityJSON) != "" {
		if m, err := workersdk.ParseCapabilityManifest(w.CapabilityJSON); err == nil && m.Worker.Kind == kind {
			return m
		}
	}
	return workersdk.BuiltinCapability(kind)
}

// EffectiveCapability 返回节点参与工具目录组装时的**有效**能力清单。
//
// 判定规则：**节点自述优先**——
//   - 节点有合法自述 → 以自述为准，其未声明的操作视为不支持；
//   - 节点没有合法自述（旧节点、清单为空或校验失败）→ 用该类别的内置缺省清单。
//
// 自述优先而非与内置缺省取并集，是因为监听器节点可由第三方实现且协议各异：
// 并集会把内置操作补回自述清单，让 MCP 工具面暴露节点实际不支持的操作
// （尤其是注入、进程克隆这类危险操作）。内置节点自述的清单就是内置清单本身，
// 自述优先对它等价。
//
// 节点未自述清单时回落到内置缺省，因此旧二进制节点不会丢失 master 已支持的操作。
func (r *Registry) EffectiveCapability(kind, name string) *workersdk.CapabilityManifest {
	return r.CapabilityOf(kind, name)
}

// normalizeCapability 校验并规范化能力清单；空值或非法值返回空串。
func normalizeCapability(kind, name, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	m, err := workersdk.ParseCapabilityManifest(raw)
	if err != nil {
		log.Printf("节点 %s 的能力清单校验失败，回落内置缺省：%v", name, err)
		return ""
	}
	if m.Worker.Kind != kind {
		log.Printf("节点 %s 的能力清单自述类型 %s 与台账类型 %s 不一致，回落内置缺省", name, m.Worker.Kind, kind)
		return ""
	}
	canonical, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(canonical)
}

// workerKey 解密台账里的接入密钥。
func (r *Registry) workerKey(w *model.Worker) (string, error) {
	accessKey := crypto.AESDecrypt(w.KeyCipher, r.secKey)
	if accessKey == "" {
		return "", fmt.Errorf("worker %s 的接入密钥无法解密（secure_key 是否变更过？）", w.Name)
	}
	return accessKey, nil
}

// ---------- 按需调用 ----------

// CallListener 按需拨号调用指定监听器节点（master→worker），用完即关；
// 结果自动写回台账。fn 内的错误原样返回，调用方判断业务失败。
func (r *Registry) CallListener(ctx context.Context, name string, fn func(pb.ListenerWorkerServiceClient) error) error {
	err := r.callNode(ctx, KindListener, name, func(conn *grpc.ClientConn) error {
		return fn(pb.NewListenerWorkerServiceClient(conn))
	})
	r.recordCall(KindListener, name, err)
	return err
}

// CallListenerOptional 与 CallListener 相同，但把 UNIMPLEMENTED 视为“该节点不支持此可选能力”：
// 不写入台账离线原因，避免旧节点被菜单/能力探测误判离线；其他错误仍照常写回。
func (r *Registry) CallListenerOptional(ctx context.Context, name string, fn func(pb.ListenerWorkerServiceClient) error) error {
	err := r.callNode(ctx, KindListener, name, func(conn *grpc.ClientConn) error {
		return fn(pb.NewListenerWorkerServiceClient(conn))
	})
	if grpcstatus.Code(err) == codes.Unimplemented {
		return err
	}
	r.recordCall(KindListener, name, err)
	return err
}

// CallListenerQuiet 按需拨号调用监听器节点，但**不把结果写回台账**。
//
// 只用于「展示细节的补充查询」：例如会话树/拓扑为内网主机补链路摘要。
// 这类查询失败只会让某个字段退化为空，不能据此改变节点的在线判定；而
// CallListenerOptional 仍会把传输层失败记成离线原因，不适用于这里。
func (r *Registry) CallListenerQuiet(ctx context.Context, name string, fn func(pb.ListenerWorkerServiceClient) error) error {
	return r.callNode(ctx, KindListener, name, func(conn *grpc.ClientConn) error {
		return fn(pb.NewListenerWorkerServiceClient(conn))
	})
}

// CallPty 按需拨号调用指定 pty_worker（master→worker），用完即关；结果写回台账。
func (r *Registry) CallPty(ctx context.Context, name string, fn func(pb.PtyWorkerServiceClient) error) error {
	err := r.callNode(ctx, KindPty, name, func(conn *grpc.ClientConn) error {
		return fn(pb.NewPtyWorkerServiceClient(conn))
	})
	r.recordCall(KindPty, name, err)
	return err
}

// CallFile 按需拨号调用指定 fileworker（master→worker），用完即关；结果写回台账。
func (r *Registry) CallFile(ctx context.Context, name string, fn func(pb.FileWorkerServiceClient) error) error {
	err := r.callNode(ctx, KindFile, name, func(conn *grpc.ClientConn) error {
		return fn(pb.NewFileWorkerServiceClient(conn))
	})
	r.recordCall(KindFile, name, err)
	return err
}

// CallFileOptional 与 CallFile 相同，但把 UNIMPLEMENTED 视为“该节点不支持此可选能力”：
// 不写入台账离线原因，避免旧节点被可选能力调用误判离线；其他错误仍照常写回。
//
// 临时上传凭证（GrantCurlUpload/ListCurlUploads/RevokeCurlUpload）是这类可选能力：
// 老节点回 UNIMPLEMENTED 是正常降级，不是节点故障。
func (r *Registry) CallFileOptional(ctx context.Context, name string, fn func(pb.FileWorkerServiceClient) error) error {
	err := r.callNode(ctx, KindFile, name, func(conn *grpc.ClientConn) error {
		return fn(pb.NewFileWorkerServiceClient(conn))
	})
	if grpcstatus.Code(err) == codes.Unimplemented {
		return err
	}
	r.recordCall(KindFile, name, err)
	return err
}

// CallNc 按需拨号调用指定 nc_worker（master→worker），用完即关；结果写回台账。
func (r *Registry) CallNc(ctx context.Context, name string, fn func(pb.NcWorkerServiceClient) error) error {
	err := r.callNode(ctx, KindNc, name, func(conn *grpc.ClientConn) error {
		return fn(pb.NewNcWorkerServiceClient(conn))
	})
	r.recordCall(KindNc, name, err)
	return err
}

// CallNcOptional 与 CallNc 相同，但把 UNIMPLEMENTED 视为“该节点不支持此可选能力”：
// 不写入台账离线原因，避免旧节点被可选能力探测误判离线；其他错误仍照常写回。
func (r *Registry) CallNcOptional(ctx context.Context, name string, fn func(pb.NcWorkerServiceClient) error) error {
	err := r.callNode(ctx, KindNc, name, func(conn *grpc.ClientConn) error {
		return fn(pb.NewNcWorkerServiceClient(conn))
	})
	if grpcstatus.Code(err) == codes.Unimplemented {
		return err
	}
	r.recordCall(KindNc, name, err)
	return err
}

// CallProxy 按需拨号调用指定 proxy_worker（master→worker），用完即关；结果写回台账。
func (r *Registry) CallProxy(ctx context.Context, name string, fn func(pb.ProxyWorkerServiceClient) error) error {
	err := r.callNode(ctx, KindProxy, name, func(conn *grpc.ClientConn) error {
		return fn(pb.NewProxyWorkerServiceClient(conn))
	})
	r.recordCall(KindProxy, name, err)
	return err
}

// CallProxyOptional 与 CallProxy 相同，但把 UNIMPLEMENTED 视为“该节点不支持此可选能力”：
// 不写入台账离线原因，避免旧节点被可选能力探测误判离线；其他错误仍照常写回。
func (r *Registry) CallProxyOptional(ctx context.Context, name string, fn func(pb.ProxyWorkerServiceClient) error) error {
	err := r.callNode(ctx, KindProxy, name, func(conn *grpc.ClientConn) error {
		return fn(pb.NewProxyWorkerServiceClient(conn))
	})
	if grpcstatus.Code(err) == codes.Unimplemented {
		return err
	}
	r.recordCall(KindProxy, name, err)
	return err
}

// ProbeListener 探活一个监听器节点（用户点击节点时调用），返回状态快照。
// 成功时同步刷新台账中的版本、规范标识与公开端点信息。
func (r *Registry) ProbeListener(ctx context.Context, name string) (*pb.WorkerStatus, error) {
	var st *pb.WorkerStatus
	err := r.CallListener(ctx, name, func(c pb.ListenerWorkerServiceClient) error {
		var err error
		st, err = c.GetStatus(ctx, &pb.Empty{})
		return err
	})
	if err == nil {
		r.applyStatus(KindListener, name, st)
	}
	return st, err
}

// ProbePty 探活一个 pty_worker，成功时刷新台账自述信息。
func (r *Registry) ProbePty(ctx context.Context, name string) (*pb.WorkerStatus, error) {
	var st *pb.WorkerStatus
	err := r.CallPty(ctx, name, func(c pb.PtyWorkerServiceClient) error {
		var err error
		st, err = c.GetStatus(ctx, &pb.Empty{})
		return err
	})
	if err == nil {
		r.applyStatus(KindPty, name, st)
	}
	return st, err
}

// ProbeFile 探活一个 fileworker，成功时刷新台账自述信息。
func (r *Registry) ProbeFile(ctx context.Context, name string) (*pb.WorkerStatus, error) {
	var st *pb.WorkerStatus
	err := r.CallFile(ctx, name, func(c pb.FileWorkerServiceClient) error {
		var err error
		st, err = c.GetStatus(ctx, &pb.Empty{})
		return err
	})
	if err == nil {
		r.applyStatus(KindFile, name, st)
	}
	return st, err
}

// ProbeNc 探活一个 nc_worker，成功时刷新台账自述信息。
func (r *Registry) ProbeNc(ctx context.Context, name string) (*pb.WorkerStatus, error) {
	var st *pb.WorkerStatus
	err := r.CallNc(ctx, name, func(c pb.NcWorkerServiceClient) error {
		var err error
		st, err = c.GetStatus(ctx, &pb.Empty{})
		return err
	})
	if err == nil {
		r.applyStatus(KindNc, name, st)
	}
	return st, err
}

// ProbeProxy 探活一个 proxy_worker，成功时刷新台账自述信息。
func (r *Registry) ProbeProxy(ctx context.Context, name string) (*pb.WorkerStatus, error) {
	var st *pb.WorkerStatus
	err := r.CallProxy(ctx, name, func(c pb.ProxyWorkerServiceClient) error {
		var err error
		st, err = c.GetStatus(ctx, &pb.Empty{})
		return err
	})
	if err == nil {
		r.applyStatus(KindProxy, name, st)
	}
	return st, err
}

// ListenerMetaOf / FileMetaOf / NcMetaOf / ProxyMetaOf 解析台账里的公开端点信息。
//
// ListenerMetaOf 取的是**家族级**信息（对外地址、协议标识、行为特征）：
// 内置 HTTP 监听器上报的 HttpMeta 与第三方上报的 ListenerMeta 都能被它解析出
// 同名字段，协议专属信息（控制面路由、塑形摘要）不在此处解析。
func (r *Registry) ListenerMetaOf(name string) (workersdk.ListenerMeta, error) {
	w, err := r.Get(KindListener, name)
	if err != nil {
		return workersdk.ListenerMeta{}, fmt.Errorf("未添加的监听器节点：%s", name)
	}
	return workersdk.ParseListenerMeta(w.MetaJSON), nil
}

// FileMetaOf 解析台账里的公开端点信息。
func (r *Registry) FileMetaOf(name string) (workersdk.FileMeta, error) {
	w, err := r.Get(KindFile, name)
	if err != nil {
		return workersdk.FileMeta{}, fmt.Errorf("未添加的 fileworker：%s", name)
	}
	return workersdk.ParseFileMeta(w.MetaJSON), nil
}

// NcMetaOf 解析 nc_worker 台账里的公开端点信息。
func (r *Registry) NcMetaOf(name string) (workersdk.NcMeta, error) {
	w, err := r.Get(KindNc, name)
	if err != nil {
		return workersdk.NcMeta{}, fmt.Errorf("未添加的 nc_worker：%s", name)
	}
	return workersdk.ParseNcMeta(w.MetaJSON), nil
}

// ProxyMetaOf 解析 proxy_worker 台账里的公开端点信息。
func (r *Registry) ProxyMetaOf(name string) (workersdk.ProxyMeta, error) {
	w, err := r.Get(KindProxy, name)
	if err != nil {
		return workersdk.ProxyMeta{}, fmt.Errorf("未添加的 proxy_worker：%s", name)
	}
	return workersdk.ParseProxyMeta(w.MetaJSON), nil
}

// ResolveFile 解析目标 fileworker：name 为空时取缺省（最早添加）的一条。
func (r *Registry) ResolveFile(name string) (*model.Worker, error) {
	if name == "" {
		return r.Default(KindFile)
	}
	w, err := r.Get(KindFile, name)
	if err != nil {
		return nil, fmt.Errorf("未添加的 fileworker：%s", name)
	}
	return w, nil
}

// ---------- 主机归属 ----------

// RememberHost 记录主机归属。
func (r *Registry) RememberHost(hostID, worker string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hostOwner[hostID] = worker
}

// ForgetHost 移除主机归属（主机被删除时）。
func (r *Registry) ForgetHost(hostID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.hostOwner, hostID)
}

// locateNodeTimeout 是主机归属扫描时单个监听器节点的独立超时。
//
// 取值只需覆盖一个健康节点的应答时间（毫秒级），它真正的用途是给不可达的
// 节点封顶——共用一段 deadline 时，一台黑洞节点会吃光整段预算。
//
// 声明为变量而非常量，便于单测把它调小。
var locateNodeTimeout = 2 * time.Second

// ErrNodesUnreachable 表示所有监听器节点都无法应答。
//
// 它与 ErrHostNotFound 是两回事：前者是节点侧的问题（要修节点），后者是主机
// 不在任何节点（要查主机）。两者混在一起会让排查从一开始就走错方向——节点挂
// 掉时报「主机不存在」，操作员会去查一台根本没掉线的机器。
var ErrNodesUnreachable = errors.New("所有监听器节点均不可达")

// HostInfoMatches 判断节点应答是否真的认领了这台主机。
//
// SDK 约定 GetHostInfo 在主机不存在时返回 nil/空消息 + nil error（见
// sdk/spec/rpc/listenerworker.md §3.1），内置 http 监听器则回 codes.NotFound。
// 因此「RPC 成功」不等于「主机在本节点」：应答里必须有与请求一致的主机标识，
// 否则归属扫描会把所有正常应答的节点都当成属主，谁先返回谁赢。
func HostInfoMatches(info *pb.HostInfoMsg, hostID string) bool {
	return info != nil && info.GetId() == hostID
}

// Locate 返回主机所在的 http_bind_worker 名。
// 缓存未命中时并发探测全部已添加的 http_bind_worker（master 重启后第一台主机查询走这里）。
//
// 探测受调用方 ctx 的 deadline 约束：单节点超时取 min(locateNodeTimeout, ctx 剩余)，
// 父 ctx 取消时全部探测立即收敛。并发探测让解析耗时不随节点数量线性增长，也不再
// 受台账顺序影响——排在前面那台死节点不会拖垮整体解析。
//
// 扫描里节点回 NOT_FOUND 是**正常应答**（「这台主机不归我管」），不是节点故障：
// recordCall 按业务应答处理，不会把它当成离线原因写进台账——否则 N 个监听器节点里
// 每查一次主机详情就有 N-1 个节点被误标成离线（归属映射是纯内存的，master 重启后
// 第一次查任何主机都必走扫描）。
//
// 同理，按 SDK 约定返回空 HostInfoMsg + nil error 的节点也没有认领主机：不能把
// 「RPC 成功」当「主机在本节点」，否则一次查询就会随机命中某个节点并写错归属。
func (r *Registry) Locate(ctx context.Context, hostID string) (string, error) {
	r.mu.RLock()
	name, ok := r.hostOwner[hostID]
	r.mu.RUnlock()
	if ok {
		return name, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	list := r.List(KindListener)
	if len(list) == 0 {
		return "", fmt.Errorf("%w：%s", ErrHostNotFound, hostID)
	}

	type probeResult struct {
		name  string
		found bool
		alive bool // 节点应答过（业务失败也算应答）
	}
	results := make(chan probeResult, len(list))
	for _, w := range list {
		go func(w model.Worker) {
			pctx, cancel := context.WithTimeout(ctx, locateNodeTimeout)
			defer cancel()
			found := false
			err := r.CallListener(pctx, w.Name, func(c pb.ListenerWorkerServiceClient) error {
				info, e := c.GetHostInfo(pctx, &pb.HostIdReq{HostId: hostID})
				found = e == nil && HostInfoMatches(info, hostID)
				return e
			})
			results <- probeResult{
				name:  w.Name,
				found: found,
				alive: err == nil || !isNodeFault(err),
			}
		}(w)
	}

	anyAlive := false
	for range list {
		p := <-results
		if p.alive {
			anyAlive = true
		}
		if p.found {
			r.RememberHost(hostID, p.name)
			return p.name, nil
		}
	}
	// 调用方的请求已经取消/超时：直接如实回报，不再自造一个语义。
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !anyAlive {
		return "", fmt.Errorf("%w：%s", ErrNodesUnreachable, hostID)
	}
	return "", fmt.Errorf("%w：%s", ErrHostNotFound, hostID)
}

// ErrHostNotFound 表示主机不在任何监听器节点的台账里（已移除或从未上线）。
//
// 调用方（如插件加载的主机校验）据此把「主机不存在」与「节点不可达」区分开：
// 前者是操作员可纠正的输入问题，应返回业务错误而不是 500。
var ErrHostNotFound = errors.New("主机不存在或未归属任何监听器节点")

// Close 保留以匹配旧调用点（本实现无连接缓存，无需清理）。
func (r *Registry) Close() {}
