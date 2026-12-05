// Package rpcserver 实现 ProxyWorkerService（端口转发代理节点规范）。
//
// 控制面只负责转发记录的创建/关闭/删除/备注与重新下发内容的取得；转发字节流
// 由外部客户端与后门直连本节点的 WebSocket 数据面，不经过 master，也不经过本 RPC 面。
package rpcserver

import (
	"context"
	"time"

	"xuantong/internal/proxyworker/forward"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/sysinfo"
	"xuantong/sdk/workersdk"
)

// Server 是 ProxyWorkerService 的服务端。
type Server struct {
	pb.UnimplementedProxyWorkerServiceServer

	Name    string
	Version string
	Started time.Time

	Manager *forward.Manager

	// PublicAddr / RoutePath 是控制/数据隧道端点。
	PublicAddr string
	RoutePath  string

	// ForwardBind / ForwardPublicHost / PortMin / PortMax 透传给 master 与前端。
	ForwardBind       string
	ForwardPublicHost string
	PortMin           int
	PortMax           int

	logf func(path, msg string)
}

// SetLogger 注入落库日志。
func (s *Server) SetLogger(f func(path, msg string)) { s.logf = f }

func (s *Server) log(path, msg string) {
	if s.logf != nil {
		s.logf(path, msg)
	}
}

// GetStatus 返回节点状态（master 探活与添加节点时的身份发现）。
// HostCount 为 active 转发数，TaskCount 为当前数据 stream 数。
//
// features 自述本轮新增的行为：SOCKS5 动态目标（socks5_v1）、代理节点互联通道
// （upstream_v1）与端口探测（port_probe_v1）。master 据此决定是否放开对应入口
// （未声明即 fail-closed）。
func (s *Server) GetStatus(ctx context.Context, _ *pb.Empty) (*pb.WorkerStatus, error) {
	active, streams := s.Manager.Stats()
	meta := workersdk.ProxyMeta{
		PublicAddr:        s.PublicAddr,
		RoutePath:         s.RoutePath,
		ForwardBind:       s.ForwardBind,
		ForwardPublicHost: s.ForwardPublicHost,
		PortMin:           s.PortMin,
		PortMax:           s.PortMax,
		Features: []string{
			workersdk.FeatureProxyStreamKeyV1,
			workersdk.FeatureSocksV1,
			workersdk.FeatureUpstreamV1,
			workersdk.FeaturePortProbeV1,
		},
	}
	return &pb.WorkerStatus{
		Name:           s.Name,
		Kind:           "proxy",
		Spec:           "proxy/v1",
		Version:        s.Version,
		HostCount:      int64(active),
		TaskCount:      int64(streams),
		UptimeSeconds:  int64(time.Since(s.Started).Seconds()),
		DetailJson:     sysinfo.DetailJSON(),
		MetaJson:       workersdk.MarshalProxyMeta(meta),
		CapabilityJson: workersdk.BuiltinCapabilityJSON(workersdk.CapKindProxy),
	}, nil
}

// CreateForward 创建或幂等返回一条转发；access key 只在本次应答返回。
func (s *Server) CreateForward(ctx context.Context, req *pb.CreateForwardReq) (*pb.CreateForwardRsp, error) {
	if req.GetForwardId() == "" {
		return &pb.CreateForwardRsp{Ok: false, Message: "缺少 forward_id"}, nil
	}
	res, err := s.Manager.Create(forward.CreateRequest{
		ForwardID:      req.GetForwardId(),
		ListenerWorker: req.GetListenerWorker(),
		HostID:         req.GetHostId(),
		HostName:       req.GetHostName(),
		HostIP:         req.GetHostIp(),
		HostOS:         req.GetHostOs(),
		CreatedBy:      req.GetUsername(),
		ListenPort:     int(req.GetListenPort()),
		Target:         req.GetTarget(),
		Remark:         req.GetRemark(),
		Mode:           req.GetMode(),
		ExitMode:       req.GetExitMode(),
		UpstreamLinkID: req.GetUpstreamLinkId(),
		RelayTransport: req.GetRelayTransport(),
	})
	if err != nil {
		return &pb.CreateForwardRsp{Ok: false, Message: err.Error(), ForwardId: req.GetForwardId()}, nil
	}
	s.log("/proxy/CreateForward", "创建代理转发 "+res.Row.Id)
	return &pb.CreateForwardRsp{
		Ok:            true,
		Message:       "转发已创建",
		ForwardId:     res.Row.Id,
		ControlWsAddr: res.ControlWSAddr,
		AccessKey:     res.AccessKey,
		PublicAddr:    res.PublicAddr,
		ListenPort:    int32(res.Row.ListenPort),
		Target:        res.Row.Target,
		Status:        res.Row.Status,
		// 外部客户端凭据：只在本次应答返回，操作员据此分发给端口使用者。
		ClientKey: res.ClientKey,
		Mode:      res.Row.ModeOrDefault(),
		ExitMode:  res.Row.ExitModeOrDefault(),
	}, nil
}

// CloseForward 关闭转发（关监听、控制 WS 4001、全部 stream）。
func (s *Server) CloseForward(ctx context.Context, req *pb.ForwardIdReq) (*pb.Ack, error) {
	if req.GetForwardId() == "" {
		return &pb.Ack{Ok: false, Message: "缺少转发标识"}, nil
	}
	if err := s.Manager.Close(req.GetForwardId()); err != nil {
		return ackErr(err, "关闭转发失败"), nil
	}
	s.log("/proxy/CloseForward", "关闭代理转发 "+req.GetForwardId())
	return &pb.Ack{Ok: true, Message: "转发已关闭"}, nil
}

// RemoveForward 关停并删除记录（回滚/清理）。
func (s *Server) RemoveForward(ctx context.Context, req *pb.ForwardIdReq) (*pb.Ack, error) {
	if req.GetForwardId() == "" {
		return &pb.Ack{Ok: false, Message: "缺少转发标识"}, nil
	}
	if err := s.Manager.Remove(req.GetForwardId()); err != nil {
		return ackErr(err, "删除转发失败"), nil
	}
	s.log("/proxy/RemoveForward", "删除代理转发 "+req.GetForwardId())
	return &pb.Ack{Ok: true, Message: "转发记录已删除"}, nil
}

// ListForwards 返回转发列表；不含 access key、控制 WS 地址与任何凭据。
func (s *Server) ListForwards(ctx context.Context, req *pb.ListForwardsReq) (*pb.ListForwardsRsp, error) {
	rows, err := s.Manager.List(req.GetAliveOnly())
	if err != nil {
		return nil, err
	}
	out := make([]*pb.ForwardMsg, 0, len(rows))
	for _, v := range rows {
		out = append(out, &pb.ForwardMsg{
			Id:               v.Id,
			ListenerWorker:   v.ListenerWorker,
			HostId:           v.HostID,
			HostName:         v.HostName,
			HostIp:           v.HostIP,
			HostOs:           v.HostOS,
			Target:           v.Target,
			ListenPort:       int32(v.ListenPort),
			PublicAddr:       v.PublicAddr,
			Status:           v.Status,
			ControlConnected: v.ControlConnected,
			ActiveConns:      int32(v.ActiveConns),
			BytesIn:          v.BytesIn,
			BytesOut:         v.BytesOut,
			CreatedAt:        v.CreatedAt,
			ConnectedAt:      v.ConnectedAt,
			DisconnectedAt:   v.DisconnectedAt,
			CreatedBy:        v.CreatedBy,
			Remark:           v.Remark,
			LastError:        v.LastError,
			Mode:             v.Mode,
			ExitMode:         v.ExitMode,
			UpstreamLinkId:   v.UpstreamLinkID,
			UpstreamLinkName: v.UpstreamLinkName,
			Socks5:           v.Socks5,
			RelayTransport:   v.RelayTransport,
		})
	}
	return &pb.ListForwardsRsp{Forwards: out}, nil
}

// SetForwardRemark 修改备注；空备注表示清空。
func (s *Server) SetForwardRemark(ctx context.Context, req *pb.SetForwardRemarkReq) (*pb.Ack, error) {
	if req.GetForwardId() == "" {
		return &pb.Ack{Ok: false, Message: "缺少转发标识"}, nil
	}
	if err := s.Manager.SetRemark(req.GetForwardId(), req.GetRemark()); err != nil {
		return ackErr(err, "保存备注失败"), nil
	}
	s.log("/proxy/SetForwardRemark", "更新代理转发备注 "+req.GetForwardId())
	return &pb.Ack{Ok: true, Message: "备注已保存"}, nil
}

// GetForwardTask 返回重新下发所需的六段内容：
// 控制WS地址|16位转发key|目标地址或 -|转发ID|模式|传输方式。
// 只对 active、exit_mode=beacon 且控制隧道未连接的转发开放。
func (s *Server) GetForwardTask(ctx context.Context, req *pb.ForwardIdReq) (*pb.ForwardTaskRsp, error) {
	if req.GetForwardId() == "" {
		return &pb.ForwardTaskRsp{Ok: false, Message: "缺少转发标识"}, nil
	}
	content, err := s.Manager.GetForwardTask(req.GetForwardId())
	if err != nil {
		return &pb.ForwardTaskRsp{Ok: false, Message: err.Error()}, nil
	}
	s.log("/proxy/GetForwardTask", "生成代理转发重新下发内容 "+req.GetForwardId())
	return &pb.ForwardTaskRsp{Ok: true, Message: "已生成重新下发内容", Content: content}, nil
}

// GetClientKey 取回一条转发的外部客户端凭据。
//
// 凭据由操作员分发给转发端口的使用者；操作员可能弄丢了它，只在创建时给
// 一次的话转发就废了。凭据只在本方法的应答里出现——转发列表与任何其它
// 接口都不返回它。
//
// 系统日志只记转发标识与结果，绝不记凭据本体。
func (s *Server) GetClientKey(ctx context.Context, req *pb.ForwardIdReq) (*pb.ClientKeyRsp, error) {
	if req.GetForwardId() == "" {
		return &pb.ClientKeyRsp{Ok: false, Message: "缺少转发标识"}, nil
	}
	key := s.Manager.ClientKeyFor(req.GetForwardId())
	if key == "" {
		// 存量转发（升级前创建）没有客户端凭据：明确提示，不回落无鉴权。
		return &pb.ClientKeyRsp{
			Ok: false, ForwardId: req.GetForwardId(),
			Message: "该转发创建于接入鉴权功能之前，没有客户端凭据，请重新创建转发",
		}, nil
	}
	s.log("/proxy/GetClientKey", "取回代理转发的外部客户端凭据 "+req.GetForwardId())
	return &pb.ClientKeyRsp{
		Ok: true, Message: "已取回客户端凭据",
		ForwardId: req.GetForwardId(), ClientKey: key,
	}, nil
}

// ProbePort 探测转发监听端口：port=0 推荐可用端口，port>0 检查指定端口。
//
// 应答带端口区间与当前占用端口，前端据此提示；**不含任何凭据**。
func (s *Server) ProbePort(ctx context.Context, req *pb.ProbePortReq) (*pb.ProbePortRsp, error) {
	res, err := s.Manager.ProbePort(int(req.GetPort()))
	if err != nil {
		return &pb.ProbePortRsp{Ok: false, Message: err.Error()}, nil
	}
	taken := make([]int32, 0, len(res.TakenPorts))
	for _, p := range res.TakenPorts {
		taken = append(taken, int32(p))
	}
	message := "端口可用"
	if req.GetPort() == 0 {
		message = "已推荐空闲端口"
	} else if !res.Available {
		message = res.Reason
	}
	return &pb.ProbePortRsp{
		Ok:         true,
		Message:    message,
		Port:       int32(res.Port),
		Available:  res.Available,
		Reason:     res.Reason,
		PortMin:    int32(res.PortMin),
		PortMax:    int32(res.PortMax),
		TakenPorts: taken,
	}, nil
}

// ProbeForwardTarget 经一条 SOCKS5 转发探测目标连通性（TOP 编排的探测边用）。
//
// 只返回 RTT 与可读结果：不返回转发 key、控制 WS 地址或任何凭据。
func (s *Server) ProbeForwardTarget(ctx context.Context, req *pb.ProbeForwardReq) (*pb.ProbeForwardRsp, error) {
	if req.GetForwardId() == "" {
		return &pb.ProbeForwardRsp{Ok: false, Message: "缺少转发标识"}, nil
	}
	timeout := time.Duration(req.GetTimeoutMs()) * time.Millisecond
	rtt, err := s.Manager.ProbeForwardTarget(req.GetForwardId(), req.GetTarget(), timeout)
	if err != nil {
		return &pb.ProbeForwardRsp{Ok: false, Message: err.Error()}, nil
	}
	return &pb.ProbeForwardRsp{Ok: true, Message: "探测成功", RttMs: rtt.Milliseconds()}, nil
}

// CreateUpstreamLink 创建到上游代理节点的 SOCKS5 互联通道。
//
// 口令（上游转发的客户端凭据）只在请求里出现一次：节点加密落库，系统日志
// 只记链路标识与状态，绝不记凭据本体。
func (s *Server) CreateUpstreamLink(ctx context.Context, req *pb.CreateUpstreamLinkReq) (*pb.UpstreamLinkRsp, error) {
	if req.GetLinkId() == "" {
		return &pb.UpstreamLinkRsp{Ok: false, Message: "缺少 link_id"}, nil
	}
	view, err := s.Manager.CreateUpstreamLink(forward.CreateUpstreamLinkRequest{
		LinkID:        req.GetLinkId(),
		Name:          req.GetName(),
		PeerAddr:      req.GetPeerAddr(),
		PeerForwardID: req.GetPeerForwardId(),
		Username:      req.GetUsername(),
		Password:      req.GetPassword(),
		CreatedBy:     req.GetCreatedBy(),
		Remark:        req.GetRemark(),
	})
	if err != nil {
		return &pb.UpstreamLinkRsp{Ok: false, Message: err.Error()}, nil
	}
	s.log("/proxy/CreateUpstreamLink", "创建代理互联通道 "+view.ID)
	return &pb.UpstreamLinkRsp{Ok: true, Message: "互联通道已创建", Link: upstreamLinkMsg(*view)}, nil
}

// ListUpstreamLinks 列举互联通道；应答不含任何凭据。
func (s *Server) ListUpstreamLinks(ctx context.Context, _ *pb.Empty) (*pb.ListUpstreamLinksRsp, error) {
	views, err := s.Manager.ListUpstreamLinks()
	if err != nil {
		return nil, err
	}
	out := make([]*pb.UpstreamLinkMsg, 0, len(views))
	for _, v := range views {
		out = append(out, upstreamLinkMsg(v))
	}
	return &pb.ListUpstreamLinksRsp{Links: out}, nil
}

// RemoveUpstreamLink 删除互联通道（幂等）。
func (s *Server) RemoveUpstreamLink(ctx context.Context, req *pb.UpstreamLinkIdReq) (*pb.Ack, error) {
	if req.GetLinkId() == "" {
		return &pb.Ack{Ok: false, Message: "缺少互联通道标识"}, nil
	}
	if err := s.Manager.RemoveUpstreamLink(req.GetLinkId()); err != nil {
		return ackErr(err, "删除互联通道失败"), nil
	}
	s.log("/proxy/RemoveUpstreamLink", "删除代理互联通道 "+req.GetLinkId())
	return &pb.Ack{Ok: true, Message: "互联通道已删除"}, nil
}

// upstreamLinkMsg 把互联通道路由视图转换为 RPC 消息（不含凭据）。
func upstreamLinkMsg(v forward.UpstreamLinkView) *pb.UpstreamLinkMsg {
	return &pb.UpstreamLinkMsg{
		Id:            v.ID,
		Name:          v.Name,
		PeerAddr:      v.PeerAddr,
		PeerForwardId: v.PeerForwardID,
		Status:        v.Status,
		LastError:     v.LastError,
		CreatedAt:     v.CreatedAt,
		CreatedBy:     v.CreatedBy,
		Remark:        v.Remark,
		BytesIn:       v.BytesIn,
		BytesOut:      v.BytesOut,
		ActiveConns:   int32(v.ActiveConns),
		LastOkAt:      v.LastOKAt,
	}
}

// ackErr 把领域错误转成可读 Ack，避免用 gRPC 错误表达业务失败。
func ackErr(err error, fallback string) *pb.Ack {
	if err == nil {
		return &pb.Ack{Ok: true, Message: fallback}
	}
	return &pb.Ack{Ok: false, Message: fallback + "：" + err.Error()}
}
