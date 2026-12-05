package proxyworker

import (
	"context"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/sdk/internal/node"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// server 是 ProxyWorkerService 的 gRPC 适配层。
//
// 业务方法转发给使用者的 Service 实现；GetStatus 由 SDK 组装，
// 让使用者无法把 kind/spec 写错。
type server struct {
	pb.UnimplementedProxyWorkerServiceServer

	svc     Service
	started time.Time

	name       string
	version    string
	metaJSON   string
	capability string
	stats      func() Stats
}

// GetStatus 返回节点状态：master 探活与添加节点时的身份发现。
func (s *server) GetStatus(ctx context.Context, _ *pb.Empty) (*pb.WorkerStatus, error) {
	st := Stats{}
	if s.stats != nil {
		st = s.stats()
	}
	return &pb.WorkerStatus{
		Name:           s.name,
		Kind:           Kind,
		Spec:           Spec,
		Version:        s.version,
		HostCount:      st.HostCount,
		TaskCount:      st.TaskCount,
		UptimeSeconds:  int64(time.Since(s.started).Seconds()),
		DetailJson:     node.DetailJSON(),
		MetaJson:       s.metaJSON,
		CapabilityJson: s.capability,
	}, nil
}

// CreateForward 创建或幂等返回一条转发。
func (s *server) CreateForward(ctx context.Context, req *pb.CreateForwardReq) (*pb.CreateForwardRsp, error) {
	return s.svc.CreateForward(ctx, req)
}

// CloseForward 关闭转发。
func (s *server) CloseForward(ctx context.Context, req *pb.ForwardIdReq) (*pb.Ack, error) {
	return s.svc.CloseForward(ctx, req)
}

// RemoveForward 关停并删除转发记录。
func (s *server) RemoveForward(ctx context.Context, req *pb.ForwardIdReq) (*pb.Ack, error) {
	return s.svc.RemoveForward(ctx, req)
}

// ListForwards 返回转发列表。
func (s *server) ListForwards(ctx context.Context, req *pb.ListForwardsReq) (*pb.ListForwardsRsp, error) {
	return s.svc.ListForwards(ctx, req)
}

// SetForwardRemark 修改备注。
func (s *server) SetForwardRemark(ctx context.Context, req *pb.SetForwardRemarkReq) (*pb.Ack, error) {
	return s.svc.SetForwardRemark(ctx, req)
}

// GetClientKey 取回外部客户端凭据（可选能力）。
//
// 使用者没实现 ClientKeyProvider 时回 UNIMPLEMENTED——master 据此明确
// 提示该节点未升级，不写台账离线原因。
func (s *server) GetClientKey(ctx context.Context, req *pb.ForwardIdReq) (*pb.ClientKeyRsp, error) {
	provider, ok := s.svc.(ClientKeyProvider)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现取回客户端凭据")
	}
	return provider.GetClientKey(ctx, req)
}

// GetForwardTask 返回重新下发所需的六段任务内容（兼容旧四段）：
// 控制WS地址|16位转发key|目标地址或 -|转发ID|模式|传输方式。
func (s *server) GetForwardTask(ctx context.Context, req *pb.ForwardIdReq) (*pb.ForwardTaskRsp, error) {
	return s.svc.GetForwardTask(ctx, req)
}

// ProbePort 探测转发监听端口（可选能力）。
//
// 使用者没实现 PortProber 时回 UNIMPLEMENTED——master 据此降级为操作员
// 手工填写端口，不把节点标成离线。
func (s *server) ProbePort(ctx context.Context, req *pb.ProbePortReq) (*pb.ProbePortRsp, error) {
	provider, ok := s.svc.(PortProber)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现端口探测")
	}
	return provider.ProbePort(ctx, req)
}

// ProbeForwardTarget 经一条 active 转发探测目标（可选能力；mode=port / socks5 均可用）。
func (s *server) ProbeForwardTarget(ctx context.Context, req *pb.ProbeForwardReq) (*pb.ProbeForwardRsp, error) {
	provider, ok := s.svc.(ForwardTargetProber)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现目标探测")
	}
	return provider.ProbeForwardTarget(ctx, req)
}

// CreateUpstreamLink 创建代理互联通道（可选能力）。
func (s *server) CreateUpstreamLink(ctx context.Context, req *pb.CreateUpstreamLinkReq) (*pb.UpstreamLinkRsp, error) {
	provider, ok := s.svc.(UpstreamLinkProvider)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现代理互联通道")
	}
	return provider.CreateUpstreamLink(ctx, req)
}

// ListUpstreamLinks 列举代理互联通道（可选能力）。
func (s *server) ListUpstreamLinks(ctx context.Context, req *pb.Empty) (*pb.ListUpstreamLinksRsp, error) {
	provider, ok := s.svc.(UpstreamLinkProvider)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现代理互联通道")
	}
	return provider.ListUpstreamLinks(ctx, req)
}

// RemoveUpstreamLink 删除代理互联通道（可选能力）。
func (s *server) RemoveUpstreamLink(ctx context.Context, req *pb.UpstreamLinkIdReq) (*pb.Ack, error) {
	provider, ok := s.svc.(UpstreamLinkProvider)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现代理互联通道")
	}
	return provider.RemoveUpstreamLink(ctx, req)
}

// buildMeta 组装进 meta_json 的公开端点信息。
func buildMeta(m workersdk.ProxyMeta) string {
	return workersdk.MarshalProxyMeta(m)
}
