package listenerworker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/sdk/internal/node"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// server 是 ListenerWorkerService 的 gRPC 适配层。
//
// 业务方法转发给使用者的 Service 实现；GetStatus 由 SDK 组装，
// 让使用者无法把类别写错。
type server struct {
	pb.UnimplementedListenerWorkerServiceServer

	svc     Service
	started time.Time

	name       string
	version    string
	kind       string
	spec       string
	metaJSON   string
	capability string
	stats      func() Stats
	// console 是节点控制台执行器；nil 表示使用者未实现 ConsoleProvider。
	console *workersdk.ConsoleExecutor
	// hostcmd 是主机后门指令执行器；nil 表示使用者未实现 HostCommandProvider。
	hostcmd *workersdk.HostCommandExecutor
}

// GetStatus 返回节点状态：master 探活与添加节点时的身份发现。
func (s *server) GetStatus(ctx context.Context, _ *pb.Empty) (*pb.WorkerStatus, error) {
	st := Stats{}
	if s.stats != nil {
		st = s.stats()
	}
	return &pb.WorkerStatus{
		Name:           s.name,
		Kind:           s.kind,
		Spec:           s.spec,
		Version:        s.version,
		HostCount:      st.HostCount,
		TaskCount:      st.TaskCount,
		UptimeSeconds:  int64(time.Since(s.started).Seconds()),
		DetailJson:     node.DetailJSON(),
		MetaJson:       s.metaJSON,
		CapabilityJson: s.capability,
	}, nil
}

// ListHosts 返回本节点全部上线主机。
func (s *server) ListHosts(ctx context.Context, req *pb.Empty) (*pb.HostList, error) {
	return s.svc.ListHosts(ctx, req)
}

// GetHostInfo 返回单主机详情。
func (s *server) GetHostInfo(ctx context.Context, req *pb.HostIdReq) (*pb.HostInfoMsg, error) {
	return s.svc.GetHostInfo(ctx, req)
}

// RemoveHost 移除一条主机记录。
func (s *server) RemoveHost(ctx context.Context, req *pb.HostIdReq) (*pb.Ack, error) {
	return s.svc.RemoveHost(ctx, req)
}

// SetHostRemark 修改主机备注。
func (s *server) SetHostRemark(ctx context.Context, req *pb.SetHostRemarkReq) (*pb.Ack, error) {
	return s.svc.SetHostRemark(ctx, req)
}

// SendCommand 把操作翻译成任务。
func (s *server) SendCommand(ctx context.Context, req *pb.SendCommandReq) (*pb.Ack, error) {
	return s.svc.SendCommand(ctx, req)
}

// GetTaskResults 取回任务结果。
func (s *server) GetTaskResults(ctx context.Context, req *pb.TaskQueryReq) (*pb.TaskResultList, error) {
	return s.svc.GetTaskResults(ctx, req)
}

// ClearTaskResults 清空某台主机的任务结果。
func (s *server) ClearTaskResults(ctx context.Context, req *pb.HostIdReq) (*pb.Ack, error) {
	return s.svc.ClearTaskResults(ctx, req)
}

// GetFileDir 读取目录缓存。
func (s *server) GetFileDir(ctx context.Context, req *pb.HostDirReq) (*pb.HostDirRsp, error) {
	return s.svc.GetFileDir(ctx, req)
}

// ModConfig 修改节点的对外地址。
func (s *server) ModConfig(ctx context.Context, req *pb.ModConfigReq) (*pb.Ack, error) {
	return s.svc.ModConfig(ctx, req)
}

// ListHostsPaged 按页列举主机（可选能力）。
//
// 使用者没实现 PagedLister 时回 UNIMPLEMENTED——master 降级为整表列举后本地分页，
// 且不污染节点离线原因。
func (s *server) ListHostsPaged(ctx context.Context, req *pb.ListHostsReq) (*pb.ListHostsRsp, error) {
	pl, ok := s.svc.(PagedLister)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现分页列举主机")
	}
	return pl.ListHostsPaged(ctx, req)
}

// GetBuilderMenu 返回标准生成参数菜单（可选能力）。
//
// 使用者没实现 Builder 时回 UNIMPLEMENTED——master 回全禁用菜单与原因。
func (s *server) GetBuilderMenu(ctx context.Context, req *pb.BuilderMenuReq) (*pb.BuilderMenuRsp, error) {
	b, ok := s.svc.(Builder)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现载荷生成")
	}
	return b.GetBuilderMenu(ctx, req)
}

// GeneratePayload 按菜单键生成载荷（可选能力）。
func (s *server) GeneratePayload(ctx context.Context, req *pb.GeneratePayloadReq) (*pb.GeneratePayloadRsp, error) {
	b, ok := s.svc.(Builder)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现载荷生成")
	}
	return b.GeneratePayload(ctx, req)
}

// ConsoleExec 执行节点控制台命令（可选能力）。
//
// 使用者没实现 ConsoleProvider 时回 UNIMPLEMENTED——master 提示节点未升级
// 或未实现控制台，且不污染节点离线原因。执行护栏（引号解析、固定 help、
// 单命令超时、panic 恢复、输出截断）在 workersdk 执行器统一实现；
// 业务失败以 ok=false + message 表达，绝不用 gRPC 错误码。
func (s *server) ConsoleExec(ctx context.Context, req *pb.ConsoleExecReq) (*pb.ConsoleExecRsp, error) {
	if s.console == nil {
		return nil, status.Error(codes.Unimplemented, "该节点未实现节点控制台")
	}
	res := s.console.Exec(ctx, req.GetCommand(), req.GetOperator())
	return &pb.ConsoleExecRsp{Ok: res.OK, Message: res.Message, Output: res.Output}, nil
}

// HostExec 执行主机后门指令（可选能力）。
//
// 使用者没实现 HostCommandProvider 时回 UNIMPLEMENTED——master 返回可读错误，
// 且不污染节点离线原因。适配层只负责「取主机视图 + 调执行器 + 把任务交给
// SendCommand」；解析、help、护栏与超时都在 workersdk 执行器里。
func (s *server) HostExec(ctx context.Context, req *pb.HostExecReq) (*pb.HostExecRsp, error) {
	if s.hostcmd == nil {
		return nil, status.Error(codes.Unimplemented, "该节点未实现主机指令")
	}
	hostID := strings.TrimSpace(req.GetHostId())
	if hostID == "" {
		return &pb.HostExecRsp{Ok: false, Message: "主机标识不能为空"}, nil
	}
	info, err := s.svc.GetHostInfo(ctx, &pb.HostIdReq{HostId: hostID})
	if err != nil {
		return nil, err
	}
	if info == nil || strings.TrimSpace(info.GetId()) == "" {
		return &pb.HostExecRsp{Ok: false, Message: "主机不存在"}, nil
	}
	view := workersdk.HostView{
		ID:       info.GetId(),
		Hostname: info.GetHostname(),
		OS:       info.GetOsType(),
		Arch:     info.GetCpu(),
		Caps:     splitHostCaps(info.GetCaps()),
		Online:   info.GetOnline(),
	}
	res := s.hostcmd.Exec(ctx, workersdk.HostExecRequest{
		Host: view, Line: req.GetCommand(), Operator: req.GetOperator(),
	}, func(ctx context.Context, taskType, content string) (string, error) {
		ack, err := s.svc.SendCommand(ctx, &pb.SendCommandReq{
			HostId: hostID, Type: taskType, Content: content, Operator: req.GetOperator(),
		})
		if err != nil {
			return "", err
		}
		if !ack.GetOk() {
			return "", errors.New(ack.GetMessage())
		}
		return ack.GetTaskId(), nil
	})
	return &pb.HostExecRsp{
		Ok: res.OK, Message: res.Message, Output: res.Output,
		TaskId: res.TaskID, Queued: res.Queued, TaskType: res.TaskType,
	}, nil
}

// splitHostCaps 把 HostInfoMsg.caps 的逗号分隔串拆成清理后的切片。
func splitHostCaps(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// CreateLateralLink 创建横向链路并编译叶子载荷（可选能力）。
func (s *server) CreateLateralLink(ctx context.Context, req *pb.CreateLateralLinkReq) (*pb.CreateLateralLinkRsp, error) {
	lp, ok := s.svc.(LateralProvider)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现横向链路")
	}
	return lp.CreateLateralLink(ctx, req)
}

// RevokeLateralLink 撤销/删除横向链路（可选能力）。
func (s *server) RevokeLateralLink(ctx context.Context, req *pb.LateralLinkReq) (*pb.Ack, error) {
	lp, ok := s.svc.(LateralProvider)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现横向链路")
	}
	return lp.RevokeLateralLink(ctx, req)
}

// ListLateralLinks 列举横向链路（可选能力）。
func (s *server) ListLateralLinks(ctx context.Context, req *pb.ListLateralLinksReq) (*pb.LateralLinkList, error) {
	lp, ok := s.svc.(LateralProvider)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现横向链路")
	}
	return lp.ListLateralLinks(ctx, req)
}

// GetLateralTask 取 0xB6 内容（可选能力）。
func (s *server) GetLateralTask(ctx context.Context, req *pb.LateralLinkReq) (*pb.LateralTaskRsp, error) {
	lp, ok := s.svc.(LateralProvider)
	if !ok {
		return nil, status.Error(codes.Unimplemented, "该节点未实现横向链路")
	}
	return lp.GetLateralTask(ctx, req)
}

// buildMeta 组装进 meta_json 的公开端点信息。
func buildMeta(m workersdk.ListenerMeta) string {
	return workersdk.MarshalListenerMeta(m)
}

// errProtocolInvalid 构造协议标识不合法的错误。
func errProtocolInvalid(protocol string) error {
	return fmt.Errorf("协议标识 %q 不合法：须形如 <协议名>/v<主版本>（如 tcp/v1、dns/v1）", protocol)
}
