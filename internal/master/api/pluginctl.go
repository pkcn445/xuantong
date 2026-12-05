package api

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	pb "xuantong/sdk/proto"
)

// 插件治理（0xAB）：列出主机上运行中的插件、终止指定插件。
//
// 结果经任务日志回流：接口受理即回 task_id，前端与 MCP 凭任务日志读取 0xAB
// 的 JSON（list）或人读文案（kill）。不为 0xAB 新建带外回报通道。
// 任务内容无凭据，摘要与任务日志原样回显。

// HostPluginList 列出目标主机上运行中的插件。
func (h *Handler) HostPluginList(c *gin.Context) {
	if !h.requirePerm(c, PermHostView) {
		return
	}
	var params struct {
		Id string `json:"id"`
	}
	c.ShouldBindJSON(&params)
	if params.Id == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	if code, msg := h.checkPluginCtlHost(params.Id); code != 0 {
		failJSON(c, code, msg)
		return
	}
	h.task(c, params.Id, "0xAB", "list")
}

// HostPluginKill 终止目标主机上指定编号的运行中插件。
func (h *Handler) HostPluginKill(c *gin.Context) {
	if !h.requirePerm(c, PermHostDanger) {
		return
	}
	var params struct {
		Id     string `json:"id"`
		Plugin string `json:"plugin"`
	}
	c.ShouldBindJSON(&params)
	if params.Id == "" || strings.TrimSpace(params.Plugin) == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	id, err := strconv.ParseUint(strings.TrimSpace(params.Plugin), 10, 32)
	if err != nil || id == 0 {
		failJSON(c, 400, "插件编号必须为正整数")
		return
	}
	if code, msg := h.checkPluginCtlHost(params.Id); code != 0 {
		failJSON(c, code, msg)
		return
	}
	h.task(c, params.Id, "0xAB", "kill|"+strconv.FormatUint(id, 10))
}

// checkPluginCtlHost 校验主机在线且后门声明 plugin_ctl_v1（fail-closed）。
func (h *Handler) checkPluginCtlHost(hostID string) (int, string) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var info *pb.HostInfoMsg
	err := h.callHost(ctx, hostID, func(client pb.ListenerWorkerServiceClient) error {
		var err error
		info, err = client.GetHostInfo(ctx, &pb.HostIdReq{HostId: hostID})
		return err
	})
	if err != nil {
		return 500, "查询主机信息错误"
	}
	if !info.Online {
		return 400, "主机不在线"
	}
	if !hasCap(info.Caps, "plugin_ctl_v1") {
		return 400, "该主机后门版本过旧，请重新生成后门"
	}
	return 0, ""
}
