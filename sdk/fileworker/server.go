package fileworker

import (
	"context"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/sdk/internal/node"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// server 是 FileWorkerService 的 gRPC 适配层。
//
// 业务方法转发给使用者的 Service 实现；GetStatus 由 SDK 组装，
// 让使用者无法把 kind/spec 写错。
type server struct {
	pb.UnimplementedFileWorkerServiceServer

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

// PutObject 写入对象分片。
func (s *server) PutObject(stream grpc.ClientStreamingServer[pb.PutChunk, pb.ObjectInfoMsg]) error {
	return s.svc.PutObject(stream)
}

// GetObject 读取对象分片。
func (s *server) GetObject(req *pb.GetObjectReq, stream grpc.ServerStreamingServer[pb.GetChunk]) error {
	return s.svc.GetObject(req, stream)
}

// StatObject 返回对象的元信息。
func (s *server) StatObject(ctx context.Context, req *pb.StatObjectReq) (*pb.ObjectInfoMsg, error) {
	return s.svc.StatObject(ctx, req)
}

// DeleteObject 删除一个对象。
func (s *server) DeleteObject(ctx context.Context, req *pb.DeleteObjectReq) (*pb.Ack, error) {
	return s.svc.DeleteObject(ctx, req)
}

// ListObjects 列举某个桶下的对象。
func (s *server) ListObjects(ctx context.Context, req *pb.ListObjectsReq) (*pb.ObjectListRsp, error) {
	return s.svc.ListObjects(ctx, req)
}

// GetPluginMeta 返回插件元数据。
func (s *server) GetPluginMeta(ctx context.Context, req *pb.GetPluginMetaReq) (*pb.PluginMetaMsg, error) {
	return s.svc.GetPluginMeta(ctx, req)
}

// ListFileMeta 按类别列举文件元数据。
func (s *server) ListFileMeta(ctx context.Context, req *pb.ListFileMetaReq) (*pb.ListFileMetaRsp, error) {
	return s.svc.ListFileMeta(ctx, req)
}

// DeleteFileMeta 删除一条文件元数据。
func (s *server) DeleteFileMeta(ctx context.Context, req *pb.DeleteFileMetaReq) (*pb.Ack, error) {
	return s.svc.DeleteFileMeta(ctx, req)
}

// RegisterFileMeta 登记一条文件元数据。
func (s *server) RegisterFileMeta(ctx context.Context, req *pb.RegisterFileMetaReq) (*pb.Ack, error) {
	return s.svc.RegisterFileMeta(ctx, req)
}

// GrantTransfer 为被控端铸发一次性直传凭证。
func (s *server) GrantTransfer(ctx context.Context, req *pb.GrantTransferReq) (*pb.GrantTransferRsp, error) {
	return s.svc.GrantTransfer(ctx, req)
}

// GrantOperatorAccess 为操作员浏览器铸发直连凭证。
func (s *server) GrantOperatorAccess(ctx context.Context, req *pb.GrantOperatorAccessReq) (*pb.GrantOperatorAccessRsp, error) {
	return s.svc.GrantOperatorAccess(ctx, req)
}

// ProcessPlugin 解包 temp 桶里的插件包并登记元数据。
func (s *server) ProcessPlugin(ctx context.Context, req *pb.ProcessPluginReq) (*pb.Ack, error) {
	return s.svc.ProcessPlugin(ctx, req)
}

// GrantCurlUpload 签发一把临时上传凭证（可选能力）。
//
// 使用者没实现 CurlUploadGranter 时回 UNIMPLEMENTED——master 按可选能力降级处理：
// 不写台账离线原因、不改节点在线状态。
func (s *server) GrantCurlUpload(ctx context.Context, req *pb.GrantCurlUploadReq) (*pb.GrantCurlUploadRsp, error) {
	gr, ok := s.svc.(CurlUploadGranter)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现临时上传凭证")
	}
	return gr.GrantCurlUpload(ctx, req)
}

// ListCurlUploads 列举存活的临时上传凭证（可选能力）。
func (s *server) ListCurlUploads(ctx context.Context, req *pb.ListCurlUploadsReq) (*pb.ListCurlUploadsRsp, error) {
	gr, ok := s.svc.(CurlUploadGranter)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现临时上传凭证")
	}
	return gr.ListCurlUploads(ctx, req)
}

// RevokeCurlUpload 撤销一把临时上传凭证（可选能力）。
func (s *server) RevokeCurlUpload(ctx context.Context, req *pb.RevokeCurlUploadReq) (*pb.Ack, error) {
	gr, ok := s.svc.(CurlUploadGranter)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现临时上传凭证")
	}
	return gr.RevokeCurlUpload(ctx, req)
}

// PutCredential 新增/替换一条凭据（可选能力）。
//
// 使用者没实现 CredentialStore 时回 UNIMPLEMENTED——master 按可选能力降级处理：
// 不写台账离线原因、不改节点在线状态。
func (s *server) PutCredential(ctx context.Context, req *pb.PutCredentialReq) (*pb.CredentialAck, error) {
	cs, ok := s.svc.(CredentialStore)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现凭据本")
	}
	return cs.PutCredential(ctx, req)
}

// ListCredentials 列举凭据元数据（可选能力）。
func (s *server) ListCredentials(ctx context.Context, req *pb.ListCredentialsReq) (*pb.CredentialList, error) {
	cs, ok := s.svc.(CredentialStore)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现凭据本")
	}
	return cs.ListCredentials(ctx, req)
}

// GetCredential 取凭据明文供编排（可选能力；节点侧审计每次读取）。
func (s *server) GetCredential(ctx context.Context, req *pb.GetCredentialReq) (*pb.CredentialSecretRsp, error) {
	cs, ok := s.svc.(CredentialStore)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现凭据本")
	}
	return cs.GetCredential(ctx, req)
}

// DelCredential 删除一条凭据（可选能力）。
func (s *server) DelCredential(ctx context.Context, req *pb.DelCredentialReq) (*pb.Ack, error) {
	cs, ok := s.svc.(CredentialStore)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现凭据本")
	}
	return cs.DelCredential(ctx, req)
}

// buildMeta 组装进 meta_json 的公开端点信息。
func buildMeta(m workersdk.FileMeta) string {
	return workersdk.MarshalFileMeta(m)
}
