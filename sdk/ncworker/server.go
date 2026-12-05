package ncworker

import (
	"context"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/sdk/internal/node"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// server 是 NcWorkerService 的 gRPC 适配层。
//
// 业务方法转发给使用者的 Service 实现；GetStatus 由 SDK 组装，
// 让使用者无法把 kind/spec 写错。
type server struct {
	pb.UnimplementedNcWorkerServiceServer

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

// ListHosts 返回反弹主机列表。
func (s *server) ListHosts(ctx context.Context, req *pb.ListNcHostsReq) (*pb.ListNcHostsRsp, error) {
	return s.svc.ListHosts(ctx, req)
}

// SetHostRemark 修改主机备注。
func (s *server) SetHostRemark(ctx context.Context, req *pb.NcHostRemarkReq) (*pb.Ack, error) {
	return s.svc.SetHostRemark(ctx, req)
}

// CloseHost 下线一条在线主机。
func (s *server) CloseHost(ctx context.Context, req *pb.NcHostIdReq) (*pb.Ack, error) {
	return s.svc.CloseHost(ctx, req)
}

// RemoveHost 删除一条离线主机记录。
func (s *server) RemoveHost(ctx context.Context, req *pb.NcHostIdReq) (*pb.Ack, error) {
	return s.svc.RemoveHost(ctx, req)
}

// CreateOperatorSession 铸发终端凭证。
func (s *server) CreateOperatorSession(ctx context.Context, req *pb.CreateNcSessionReq) (*pb.CreateNcSessionRsp, error) {
	return s.svc.CreateOperatorSession(ctx, req)
}

// ReleaseOperatorSession 释放尚未挂载的待接入预占（可选能力）。
//
// 使用者没实现 SessionReleaser 时回 UNIMPLEMENTED——master 按可选能力降级处理：
// 不写台账离线原因、不改节点在线状态。
func (s *server) ReleaseOperatorSession(ctx context.Context, req *pb.ReleaseNcSessionReq) (*pb.Ack, error) {
	rel, ok := s.svc.(SessionReleaser)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现释放操作员会话")
	}
	return rel.ReleaseOperatorSession(ctx, req)
}

// CreateAccessCredential 铸发反弹接入凭据（可选能力）。
//
// 使用者没实现 AccessCredentialIssuer 时回 UNIMPLEMENTED——master 据此
// 明确提示该节点未升级、不支持接入鉴权，不写台账离线原因。
func (s *server) CreateAccessCredential(ctx context.Context, req *pb.CreateNcCredentialReq) (*pb.CreateNcCredentialRsp, error) {
	issuer, ok := s.svc.(AccessCredentialIssuer)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现反弹接入凭据")
	}
	return issuer.CreateAccessCredential(ctx, req)
}

// buildMeta 组装进 meta_json 的公开端点信息。
func buildMeta(publicAddr, routePath string, shellPorts []int) string {
	return workersdk.MarshalNcMeta(workersdk.NcMeta{
		PublicAddr: publicAddr,
		RoutePath:  routePath,
		ShellPorts: shellPorts,
	})
}
