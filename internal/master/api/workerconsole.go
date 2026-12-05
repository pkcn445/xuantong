// workerconsole.go 实现监听器节点的控制台命令入口。
//
// 控制台是 master→监听器节点的运维通道：命令语义完全属于节点实现者
// （SDK 的 ConsoleProvider），master 只搬运「一行命令 → 文本输出」，
// 不解释也不校验命令内容——因此入口挂最高档 worker:danger，并以审计
// 留痕（命令行 + 结果，绝不记输出正文）。
package api

import (
	"context"
	"strings"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"

	"xuantong/internal/master/registry"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// WorkerConsole 在监听器节点控制台执行一条命令（POST /api/v1/c2/worker/console）。
//
// 超时接 master.rpc_timeout_seconds（该配置的接线从仅主机列表链路扩到本链路）；
// 节点侧在 deadline 到期前以业务失败回报超时（workersdk.ConsoleMaxExecTime），
// 因此 master 侧不应见到 DeadlineExceeded。旧节点回 UNIMPLEMENTED 时经
// CallListenerOptional 不写台账离线原因，降级为业务提示。
//
// 命令的业务失败（未知命令/超时/引号未闭合）是**成功的一次 master RPC**：
// 回 code 200 + data.ok=false，由前端终端内渲染，不弹全局错误。
func (h *Handler) WorkerConsole(c *gin.Context) {
	if !h.requirePerm(c, PermWorkerDanger) {
		return
	}
	var params struct {
		Kind    string `json:"kind"`
		Name    string `json:"name"`
		Command string `json:"command"`
	}
	c.ShouldBindJSON(&params)

	name := strings.TrimSpace(params.Name)
	command := strings.TrimSpace(params.Command)
	switch {
	case params.Kind != registry.KindListener:
		failJSON(c, 400, "仅监听器节点支持控制台")
		return
	case name == "":
		failJSON(c, 400, "节点名称不能为空！")
		return
	case command == "":
		failJSON(c, 400, "命令不能为空！")
		return
	case len(command) > workersdk.ConsoleMaxCommandBytes:
		failJSON(c, 400, "命令过长！")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), h.rpcTimeout())
	defer cancel()

	var rsp *pb.ConsoleExecRsp
	err := h.Registry.CallListenerOptional(ctx, name, func(cl pb.ListenerWorkerServiceClient) error {
		var e error
		rsp, e = cl.ConsoleExec(ctx, &pb.ConsoleExecReq{Command: command, Operator: h.currentUser(c)})
		return e
	})
	switch {
	case grpcstatus.Code(err) == codes.Unimplemented:
		h.log(c.FullPath(), "节点控制台未实现："+name)
		failJSON(c, 500, "节点未升级或未实现控制台")
	case err != nil:
		// 传输失败/超时/鉴权失败已由 recordCall 写台账离线原因。
		h.log(c.FullPath(), "节点控制台调用失败："+name+"："+err.Error())
		failJSON(c, 500, "执行失败："+err.Error())
	default:
		// 顶层 message 会进执行日志的 message 列：只放成败与原因摘要，
		// 绝不放输出正文（输出由节点开发者命令决定，无法保证不含敏感材料）。
		msg := "命令执行成功"
		if !rsp.GetOk() {
			msg = "命令失败：" + rsp.GetMessage()
		}
		c.JSON(200, gin.H{"code": 200, "message": msg, "data": gin.H{
			"ok": rsp.GetOk(), "message": rsp.GetMessage(), "output": rsp.GetOutput(),
		}})
	}
}
