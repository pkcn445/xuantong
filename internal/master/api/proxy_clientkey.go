package api

import (
	"context"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

// ProxyForwardClientKey 取回一条转发的外部客户端凭据。
//
// 凭据在创建转发时只给一次；操作员可能弄丢了它，只给一次的话转发就废了。
// 本接口让操作员重新取回——但每一次取回都留痕（执行日志记动作，不记凭据本体）。
//
// 权限要 `proxy:danger`：凭据是外部客户端使用转发端口的全部授权。
func (h *Handler) ProxyForwardClientKey(c *gin.Context) {
	if !h.requirePerm(c, PermProxyDanger) {
		return
	}
	var params struct {
		Worker    string `json:"worker"`
		ForwardId string `json:"forward_id"`
	}
	c.ShouldBindJSON(&params)
	forwardID := strings.TrimSpace(params.ForwardId)
	if forwardID == "" {
		failJSON(c, 400, "缺少转发标识")
		return
	}
	w, ok := h.proxyWorker(c, params.Worker)
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var rsp *pb.ClientKeyRsp
	err := h.Registry.CallProxyOptional(ctx, w.Name, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		rsp, callErr = client.GetClientKey(ctx, &pb.ForwardIdReq{ForwardId: forwardID})
		return callErr
	})
	if err != nil {
		if status.Code(err) == codes.Unimplemented {
			// 旧节点不支持：明确提示，不静默失败。
			// CallProxyOptional 保证此时不写台账离线原因、不改节点在线状态。
			msg := "该节点未升级、不支持取回客户端凭据，请升级代理节点后重试"
			h.auditProxy(c, model.AuditActionProxyClientKey, w.Name, forwardID, "", "", 0,
				"取回转发客户端凭据失败（节点 "+w.Name+"）："+msg, false, msg)
			failJSON(c, 400, msg)
			return
		}
		msg := "代理节点不可用：" + err.Error()
		h.auditProxy(c, model.AuditActionProxyClientKey, w.Name, forwardID, "", "", 0,
			"取回转发客户端凭据失败（节点 "+w.Name+"）："+err.Error(), false, err.Error())
		failJSON(c, 500, msg)
		return
	}
	if rsp == nil || !rsp.GetOk() {
		msg := "代理节点拒绝返回客户端凭据"
		if rsp != nil && rsp.GetMessage() != "" {
			msg = rsp.GetMessage()
		}
		h.auditProxy(c, model.AuditActionProxyClientKey, w.Name, forwardID, "", "", 0,
			"取回转发客户端凭据失败（节点 "+w.Name+"）："+msg, false, msg)
		failJSON(c, 400, msg)
		return
	}
	if rsp.GetClientKey() == "" {
		msg := "代理节点返回的客户端凭据为空"
		h.auditProxy(c, model.AuditActionProxyClientKey, w.Name, forwardID, "", "", 0,
			"取回转发客户端凭据失败（节点 "+w.Name+"）："+msg, false, msg)
		failJSON(c, 500, msg)
		return
	}

	// 留痕：日志只记节点与转发标识，凭据本体不入日志。
	h.auditProxy(c, model.AuditActionProxyClientKey, w.Name, forwardID, "", "", 0,
		"取回代理节点 "+w.Name+" 上转发 "+forwardID+" 的外部客户端凭据", true, "")

	c.JSON(200, gin.H{
		"code":    200,
		"message": "已取回客户端凭据",
		"data": gin.H{
			"forward_id":      forwardID,
			"client_key":      rsp.GetClientKey(),
			"client_key_hint": clientKeyHint,
			// 换票地址（不含凭据本体）：与创建响应同源，便于直接拼装换票命令。
			"client_key_auth_url": proxyClientKeyAuthURL(w, forwardID),
		},
	})
}
