// Package rpcserver 实现 PtyWorkerService（终端节点规范）。
//
// 终端节点只做会话中继：CreateSession 按会话铸发双侧凭证（后门侧 16 位密钥、
// 操作员侧 token），CloseSession 回收会话。字节流不经 master，也不经本 RPC 面——
// 浏览器与被控端各自直连终端 WebSocket 端点。
package rpcserver

import (
	"context"
	"strings"
	"time"

	"xuantong/internal/ptyworker/pty"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/sysinfo"
	"xuantong/sdk/workersdk"
)

// Server 是 PtyWorkerService 的服务端。
type Server struct {
	pb.UnimplementedPtyWorkerServiceServer

	Name    string
	Version string
	Started time.Time

	Sessions *pty.Manager // 终端会话管理器

	// PublicAddr 是本节点终端数据面的对外地址（含端口），供浏览器与被控端拨号。
	PublicAddr string
	// RoutePath 是终端端点的随机路由路径。
	RoutePath string

	logf func(path, msg string) // 落库审计日志
}

// SetLogger 注入落库日志。
func (s *Server) SetLogger(f func(path, msg string)) { s.logf = f }

func (s *Server) log(path, msg string) {
	if s.logf != nil {
		s.logf(path, msg)
	}
}

// GetStatus 返回节点状态（master 探活与添加节点时的身份发现）。
// meta_json 携带终端端点公开信息，供 master 台账留存与前端展示。
func (s *Server) GetStatus(ctx context.Context, _ *pb.Empty) (*pb.WorkerStatus, error) {
	metaJSON := workersdk.MarshalPtyMeta(workersdk.PtyMeta{
		PublicAddr: s.PublicAddr,
		RoutePath:  s.RoutePath,
		Features:   []string{workersdk.FeatureDPKeyV1},
	})
	return &pb.WorkerStatus{
		Name:           s.Name,
		Kind:           "pty",
		Spec:           "pty/v1",
		Version:        s.Version,
		HostCount:      0,
		TaskCount:      int64(s.Sessions.Count()),
		UptimeSeconds:  int64(time.Since(s.Started).Seconds()),
		DetailJson:     sysinfo.DetailJSON(),
		MetaJson:       metaJSON,
		CapabilityJson: workersdk.BuiltinCapabilityJSON(workersdk.CapKindPty),
	}, nil
}

// CreateSession 预建一个终端会话并返回双侧凭证。
//
// 铸发的凭证：后门侧会话密钥（写入 0xB3 任务内容）、操作员侧 token（交给浏览器）。
// 后门侧密钥由本节点按会话铸发（32 个十六进制字符），仅对该会话有效。
// 两者单次使用，须在配对窗口内各使用一次；节点自身的接入密钥绝不出现在应答里。
// 请求里的 ttl_seconds 可覆盖默认配对窗口（0 取节点默认）。
func (s *Server) CreateSession(ctx context.Context, req *pb.CreateSessionReq) (*pb.CreateSessionRsp, error) {
	if s.Sessions == nil {
		return &pb.CreateSessionRsp{Ok: false, Message: "终端会话管理器未就绪"}, nil
	}
	ttl := time.Duration(req.GetTtlSeconds()) * time.Second
	session, err := s.Sessions.Create(req.GetHostId(), req.GetUsername(), ttl)
	if err != nil {
		return &pb.CreateSessionRsp{Ok: false, Message: "建立终端会话失败：" + err.Error()}, nil
	}
	s.log("/pty/CreateSession",
		"操作员 "+operatorName(req.GetUsername())+" 为主机 "+req.GetHostId()+" 建立终端会话 "+session.ID)

	return &pb.CreateSessionRsp{
		Ok:            true,
		Message:       "会话已建立",
		SessionId:     session.ID,
		WsAddr:        s.wsAddr(),
		BeaconKey:     session.BeaconKey,
		OperatorToken: session.OperatorToken,
		Expires:       session.ExpiresAt().Unix(),
	}, nil
}

// CloseSession 主动结束会话（master 编排失败时回收已铸发的凭证）。
func (s *Server) CloseSession(ctx context.Context, req *pb.SessionIdReq) (*pb.Ack, error) {
	if s.Sessions == nil {
		return &pb.Ack{Ok: false, Message: "终端会话管理器未就绪"}, nil
	}
	s.Sessions.RemoveWithReason(req.GetSessionId(), "master 主动关闭")
	s.log("/pty/CloseSession", "结束终端会话 "+req.GetSessionId())
	return &pb.Ack{Ok: true, Message: "会话已结束"}, nil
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
