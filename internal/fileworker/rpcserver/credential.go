package rpcserver

import (
	"context"

	"xuantong/internal/fileworker/credential"
	pb "xuantong/sdk/proto"
)

// PutCredential 新增/替换一条凭据（凭据本可选能力）。
//
// 明文随请求进来，加密后落 cred 分区对象与 file_cred 元数据行；应答只回
// 凭据 id，不回显明文。业务失败用 ok=false 表达（不用 gRPC 错误码——错误码
// 会被 master 当作节点故障写台账离线原因）。
func (s *Server) PutCredential(ctx context.Context, req *pb.PutCredentialReq) (*pb.CredentialAck, error) {
	if s.Creds == nil {
		return &pb.CredentialAck{Ok: false, Message: "本节点未启用凭据本"}, nil
	}
	id, err := s.Creds.Put(credential.PutIn{
		ID: req.GetId(), Username: req.GetUsername(), Kind: req.GetKind(),
		Secret: req.GetSecret(), Remark: req.GetRemark(), Operator: req.GetOperator(),
	})
	if err != nil {
		return &pb.CredentialAck{Ok: false, Message: err.Error()}, nil
	}
	return &pb.CredentialAck{Ok: true, Id: id}, nil
}

// ListCredentials 列举凭据元数据（不含明文与密文）。
func (s *Server) ListCredentials(ctx context.Context, req *pb.ListCredentialsReq) (*pb.CredentialList, error) {
	if s.Creds == nil {
		return &pb.CredentialList{}, nil
	}
	rows, err := s.Creds.List()
	if err != nil {
		return &pb.CredentialList{}, nil
	}
	out := &pb.CredentialList{Creds: make([]*pb.CredentialMsg, 0, len(rows))}
	for i := range rows {
		r := rows[i]
		out.Creds = append(out.Creds, &pb.CredentialMsg{
			Id: r.Id, Username: r.Username, Kind: r.Kind, Remark: r.Remark,
			CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt,
			LastUsedAt: r.LastUsedAt, UseCount: r.UseCount,
		})
	}
	return out, nil
}

// GetCredential 取凭据明文供 master 编排（节点侧审计每次读取）。
//
// 明文只在本应答里出现一次：master 拿它拼装任务内容，不落库、不回显。
func (s *Server) GetCredential(ctx context.Context, req *pb.GetCredentialReq) (*pb.CredentialSecretRsp, error) {
	if s.Creds == nil {
		return &pb.CredentialSecretRsp{Ok: false, Message: "本节点未启用凭据本"}, nil
	}
	row, plain, err := s.Creds.Get(req.GetId(), req.GetOperator())
	if err != nil {
		return &pb.CredentialSecretRsp{Ok: false, Message: err.Error()}, nil
	}
	return &pb.CredentialSecretRsp{Ok: true, Username: row.Username, Kind: row.Kind, Secret: string(plain)}, nil
}

// DelCredential 删除一条凭据（幂等）。
func (s *Server) DelCredential(ctx context.Context, req *pb.DelCredentialReq) (*pb.Ack, error) {
	if s.Creds == nil {
		return &pb.Ack{Ok: false, Message: "本节点未启用凭据本"}, nil
	}
	if err := s.Creds.Del(req.GetId(), req.GetOperator()); err != nil {
		return &pb.Ack{Ok: false, Message: err.Error()}, nil
	}
	return &pb.Ack{Ok: true}, nil
}
