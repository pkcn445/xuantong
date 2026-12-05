package api

import (
	"github.com/gin-gonic/gin"

	xtversion "xuantong/pkg/version"
)

// VersionInfo 返回平台发布版本与 RPC 契约版本（无需登录）。
//
// 登录页在拿到会话前就要展示版本号；这里只暴露版本字符串，不含任何部署信息。
// 版本号的事实来源是 pkg/version，master 的 GetStatus/MCP serverInfo 也用它。
func (h *Handler) VersionInfo(c *gin.Context) {
	c.JSON(200, gin.H{
		"code":    200,
		"message": "获取成功！",
		"data": gin.H{
			"version":              xtversion.Version,
			"rpc_protocol_version": xtversion.RPCProtocolVersion,
			"contract_version":     xtversion.Contract,
		},
	})
}
