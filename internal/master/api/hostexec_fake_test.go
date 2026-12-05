package api

import (
	"context"
	"strings"

	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// fakeHostExec 是 master 测试用假节点的 HostExec 实现：按固定指令把整行翻译
// 成 0xA1 / 0xB2 后调用假节点的 SendCommand，并模拟 help 输出。
//
// 只覆盖测试用到的固定指令；自定义指令统一报未知。
func fakeHostExec(ctx context.Context, req *pb.HostExecReq,
	send func(context.Context, *pb.SendCommandReq) (*pb.Ack, error),
	hostInfo *pb.HostInfoMsg) (*pb.HostExecRsp, error) {
	hostID := strings.TrimSpace(req.GetHostId())
	if hostID == "" || hostInfo == nil || hostInfo.GetId() == "" {
		return &pb.HostExecRsp{Ok: false, Message: "主机不存在"}, nil
	}
	line := strings.TrimSpace(req.GetCommand())
	if line == "" {
		return &pb.HostExecRsp{Ok: false, Message: "空指令"}, nil
	}
	if strings.EqualFold(line, "help") {
		return &pb.HostExecRsp{
			Ok: true,
			Output: "可用后门指令（3 条，help <指令名> 查看单条用法）：\n" +
				"  shell     在目标系统 shell 中执行命令\n" +
				"  execute   直接执行程序\n" +
				"  help      显示指令列表或单条指令用法\n",
		}, nil
	}
	name, rest := splitFakeHostCommand(line)
	var taskType, content string
	switch strings.ToLower(name) {
	case workersdk.HostCmdShell:
		taskType, content = "0xA1", rest
	case workersdk.HostCmdExecute:
		args, err := workersdk.ParseCommandLine(rest)
		if err != nil || len(args) == 0 {
			return &pb.HostExecRsp{Ok: false, Message: "用法：execute <路径> [参数...]"}, nil
		}
		taskType, content = "0xB2", args[0]+"|"+strings.Join(args[1:], " ")
	default:
		return &pb.HostExecRsp{Ok: false, Message: "未知指令：" + name}, nil
	}
	ack, err := send(ctx, &pb.SendCommandReq{
		HostId: hostID, Type: taskType, Content: content, Operator: req.GetOperator(),
	})
	if err != nil {
		return nil, err
	}
	if !ack.GetOk() {
		return &pb.HostExecRsp{Ok: false, Message: ack.GetMessage()}, nil
	}
	return &pb.HostExecRsp{
		Ok: true, Message: "任务已下发", Queued: true,
		TaskId: ack.GetTaskId(), TaskType: taskType,
	}, nil
}

// splitFakeHostCommand 按首个空白拆指令名与余下原文。
func splitFakeHostCommand(line string) (string, string) {
	idx := strings.IndexAny(line, " \t")
	if idx < 0 {
		return line, ""
	}
	return line[:idx], strings.TrimSpace(line[idx:])
}
