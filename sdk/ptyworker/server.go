package ptyworker

import (
	"context"
	"time"

	"xuantong/sdk/internal/node"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// server 是 PtyWorkerService 的 gRPC 适配层。
//
// 业务方法转发给使用者的 Service 实现；GetStatus 由 SDK 组装，
// 让使用者无法把 kind/spec 写错。
type server struct {
	pb.UnimplementedPtyWorkerServiceServer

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

// CreateSession 预建一个终端会话并返回双侧凭证。
func (s *server) CreateSession(ctx context.Context, req *pb.CreateSessionReq) (*pb.CreateSessionRsp, error) {
	return s.svc.CreateSession(ctx, req)
}

// CloseSession 主动结束会话。
func (s *server) CloseSession(ctx context.Context, req *pb.SessionIdReq) (*pb.Ack, error) {
	return s.svc.CloseSession(ctx, req)
}

// buildMeta 组装进 meta_json 的公开端点信息。
func buildMeta(publicAddr, routePath string, features []string) string {
	return workersdk.MarshalPtyMeta(workersdk.PtyMeta{
		PublicAddr: publicAddr,
		RoutePath:  routePath,
		Features:   features,
	})
}
