// Package rpcserver 实现 NcWorkerService（nc 监听器节点规范）。
//
// 控制面只负责主机记录与操作员凭证的铸发/回收；主机的终端字节流由浏览器
// 凭一次性操作员凭证直连本节点的 WebSocket 数据面，不经过 master，也不经过本 RPC 面。
package rpcserver

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"xuantong/internal/ncworker/hub"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/sysinfo"
	"xuantong/sdk/workersdk"
)

// Server 是 NcWorkerService 的服务端。
type Server struct {
	pb.UnimplementedNcWorkerServiceServer

	Name    string
	Version string
	Started time.Time

	Manager *hub.Manager // 在线连接、操作员凭证与输出缓存

	// PublicAddr 是本节点操作员数据面的对外地址（含端口）。
	PublicAddr string
	// RoutePath 是终端端点的随机路由路径。
	RoutePath string

	logf func(path, msg string) // 落库系统日志
}

// SetLogger 注入落库日志。
func (s *Server) SetLogger(f func(path, msg string)) { s.logf = f }

func (s *Server) log(path, msg string) {
	if s.logf != nil {
		s.logf(path, msg)
	}
}

// GetStatus 返回节点状态（master 探活与添加节点时的身份发现）。
// meta_json 携带操作员终端端点与反弹监听端口；host_count 为当前在线连接数。
func (s *Server) GetStatus(ctx context.Context, _ *pb.Empty) (*pb.WorkerStatus, error) {
	live, total := s.Manager.Counts()
	meta := workersdk.NcMeta{
		PublicAddr: s.PublicAddr,
		RoutePath:  s.RoutePath,
		ShellPorts: s.Manager.ShellPorts(),
	}
	return &pb.WorkerStatus{
		Name:           s.Name,
		Kind:           "nc",
		Spec:           "nc/v1",
		Version:        s.Version,
		HostCount:      int64(live),
		TaskCount:      total,
		UptimeSeconds:  int64(time.Since(s.Started).Seconds()),
		DetailJson:     sysinfo.DetailJSON(),
		MetaJson:       workersdk.MarshalNcMeta(meta),
		CapabilityJson: workersdk.BuiltinCapabilityJSON(workersdk.CapKindNc),
	}, nil
}

// ListHosts 返回主机列表（在线 + 离线历史，或仅在线）。
func (s *Server) ListHosts(ctx context.Context, req *pb.ListNcHostsReq) (*pb.ListNcHostsRsp, error) {
	rows, err := s.Manager.ListHosts(req.GetAliveOnly())
	if err != nil {
		return nil, err
	}
	out := make([]*pb.NcHostMsg, 0, len(rows))
	for _, h := range rows {
		out = append(out, &pb.NcHostMsg{
			Id:             h.ID,
			RemoteIp:       h.RemoteIP,
			RemotePort:     int32(h.RemotePort),
			ListenPort:     int32(h.ListenPort),
			ConnectedAt:    h.ConnectedAt,
			DisconnectedAt: h.DisconnectedAt,
			Alive:          h.Alive,
			Remark:         h.Remark,
			OccupiedBy:     h.OccupiedBy,
			BytesIn:        h.BytesIn,
		})
	}
	return &pb.ListNcHostsRsp{Hosts: out}, nil
}

// SetHostRemark 修改主机备注；空备注表示清空。
func (s *Server) SetHostRemark(ctx context.Context, req *pb.NcHostRemarkReq) (*pb.Ack, error) {
	if req.GetHostId() == "" {
		return &pb.Ack{Ok: false, Message: "缺少主机标识"}, nil
	}
	if err := s.Manager.SetRemark(req.GetHostId(), req.GetRemark()); err != nil {
		return ackErr(err, "保存备注失败"), nil
	}
	s.log("/nc/SetHostRemark", "更新 nc 主机备注 "+req.GetHostId())
	return &pb.Ack{Ok: true, Message: "备注已保存"}, nil
}

// CloseHost 下线在线主机（关闭裸 TCP 并置离线）。
func (s *Server) CloseHost(ctx context.Context, req *pb.NcHostIdReq) (*pb.Ack, error) {
	if req.GetHostId() == "" {
		return &pb.Ack{Ok: false, Message: "缺少主机标识"}, nil
	}
	if err := s.Manager.CloseHost(req.GetHostId()); err != nil {
		return ackErr(err, "下线失败"), nil
	}
	s.log("/nc/CloseHost", "下线 nc 主机 "+req.GetHostId())
	return &pb.Ack{Ok: true, Message: "主机已下线"}, nil
}

// RemoveHost 删除离线记录；在线记录拒绝删除。
func (s *Server) RemoveHost(ctx context.Context, req *pb.NcHostIdReq) (*pb.Ack, error) {
	if req.GetHostId() == "" {
		return &pb.Ack{Ok: false, Message: "缺少主机标识"}, nil
	}
	if err := s.Manager.RemoveHost(req.GetHostId()); err != nil {
		return ackErr(err, "删除失败"), nil
	}
	s.log("/nc/RemoveHost", "删除 nc 主机记录 "+req.GetHostId())
	return &pb.Ack{Ok: true, Message: "主机记录已删除"}, nil
}

// CreateOperatorSession 为一条在线主机铸发一次性操作员终端凭证。
// 铸发即预占主机；同一主机已有操作员或待接入凭证时返回可读失败。
func (s *Server) CreateOperatorSession(ctx context.Context, req *pb.CreateNcSessionReq) (*pb.CreateNcSessionRsp, error) {
	if req.GetHostId() == "" {
		return &pb.CreateNcSessionRsp{Ok: false, Message: "缺少主机标识"}, nil
	}
	wsAddr := s.wsAddr()
	if wsAddr == "" {
		return &pb.CreateNcSessionRsp{Ok: false, Message: "节点未配置操作员数据面对外地址"}, nil
	}
	ttl := time.Duration(req.GetTtlSeconds()) * time.Second
	res := s.Manager.CreateOperatorSession(req.GetHostId(), req.GetUsername(), ttl)
	if !res.Ok {
		return &pb.CreateNcSessionRsp{Ok: false, Message: res.Message, HostId: req.GetHostId()}, nil
	}
	s.log("/nc/CreateOperatorSession",
		"操作员 "+operatorName(req.GetUsername())+" 为 nc 主机 "+req.GetHostId()+" 铸发终端凭证")
	return &pb.CreateNcSessionRsp{
		Ok:            true,
		Message:       "会话已建立",
		HostId:        res.HostID,
		WsAddr:        wsAddr,
		OperatorToken: res.Token,
		Expires:       res.Expires.Unix(),
	}, nil
}

// CreateAccessCredential 铸发一次性的反弹接入凭据。
//
// 凭据由本节点生成：master 只转发调用与结果，不持有生成材料。
// 凭据单次使用、有效期上限 10 分钟、绑定到指定反弹端口，只存在于节点内存——
// 不落库、不进日志、不在任何列表响应里回显。
//
// 系统日志只记端口与结果，绝不记凭据本体。
func (s *Server) CreateAccessCredential(ctx context.Context, req *pb.CreateNcCredentialReq) (*pb.CreateNcCredentialRsp, error) {
	if req.GetListenPort() <= 0 {
		return &pb.CreateNcCredentialRsp{Ok: false, Message: "缺少反弹端口"}, nil
	}
	ttl := time.Duration(req.GetTtlSeconds()) * time.Second
	credential, expires, err := s.Manager.MintAccessCredential(
		int(req.GetListenPort()), req.GetSubject(), ttl)
	if err != nil {
		return &pb.CreateNcCredentialRsp{
			Ok:      false,
			Message: "铸发接入凭据失败：" + err.Error(),
		}, nil
	}
	s.log("/nc/CreateAccessCredential",
		"为反弹端口 "+strconv.Itoa(int(req.GetListenPort()))+" 铸发接入凭据")
	return &pb.CreateNcCredentialRsp{
		Ok:         true,
		Message:    "接入凭据已铸发",
		Credential: credential,
		Expires:    expires.Unix(),
	}, nil
}

// ReleaseOperatorSession 释放一条尚未挂载的操作员终端预占。
//
// 语义（见 openspec/specs/nc-listener）：只认凭证持有者、只释放待接入预占、
// 已挂载的终端不受影响、重复释放幂等（可读失败但不改变状态）。
// 系统日志只记主机标识与结果，绝不记凭证本体。
func (s *Server) ReleaseOperatorSession(ctx context.Context, req *pb.ReleaseNcSessionReq) (*pb.Ack, error) {
	if req.GetHostId() == "" || req.GetOperatorToken() == "" {
		return &pb.Ack{Ok: false, Message: "缺少主机标识或操作员凭证"}, nil
	}
	if err := s.Manager.ReleaseOperatorSession(req.GetHostId(), req.GetOperatorToken()); err != nil {
		return ackErr(err, "释放终端占用失败"), nil
	}
	s.log("/nc/ReleaseOperatorSession", "释放 nc 主机 "+req.GetHostId()+" 的待接入终端预占")
	return &pb.Ack{Ok: true, Message: "终端占用已释放"}, nil
}

// ackErr 把领域错误转成可读 Ack；未知错误也以业务失败返回，避免 gRPC 错误。
func ackErr(err error, fallback string) *pb.Ack {
	switch {
	case errors.Is(err, hub.ErrHostNotFound):
		return &pb.Ack{Ok: false, Message: "主机不存在"}
	case errors.Is(err, hub.ErrHostOnline):
		return &pb.Ack{Ok: false, Message: "主机在线，请先下线"}
	case errors.Is(err, hub.ErrLeaseNotFound):
		return &pb.Ack{Ok: false, Message: "操作员凭证不存在、已释放或已被终端消费"}
	case errors.Is(err, hub.ErrLeaseMismatch):
		return &pb.Ack{Ok: false, Message: "操作员凭证与主机不匹配"}
	case errors.Is(err, hub.ErrLeaseConsumed):
		return &pb.Ack{Ok: false, Message: "终端已挂载或正在接入，占用随连接断开释放"}
	case err != nil:
		return &pb.Ack{Ok: false, Message: fallback + "：" + err.Error()}
	default:
		return &pb.Ack{Ok: false, Message: fallback}
	}
}

// wsAddr 拼出终端端点的对外 WebSocket 地址（不含查询串）。
// 已带 scheme 的对外地址原样拼接（便于将来走 wss 反代）。
func (s *Server) wsAddr() string {
	addr := strings.TrimSpace(s.PublicAddr)
	if addr == "" {
		return ""
	}
	if strings.Contains(addr, "://") {
		return addr + s.RoutePath
	}
	return "ws://" + addr + s.RoutePath
}

// operatorName 兜底操作员显示名，避免审计日志出现空值。
func operatorName(name string) string {
	if name == "" {
		return "unknown"
	}
	return name
}
