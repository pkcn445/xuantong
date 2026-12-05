package beaconapi

import (
	"github.com/gin-gonic/gin"
)

// WSPush 是 WebSocket 通道的推送方向：被控端把回传文件推给文件节点。
//
// 与拉取方向共用同一套帧词汇与状态机（wsTransfer）：传输方向由凭据决定，
// 落盘分区由凭据绑定，帧内声明一律忽略。
//
// 鉴权：必须携带有效的推送凭据（握手帧的操作名为 push，且凭据的授权方向
// 一致）；凭据在握手接受时即消费（并发复用只有第一个成功）。
//
// 密钥：握手之后的数据帧一律用会话密钥加密，凭据不再参与。
func (h *Handler) WSPush(c *gin.Context) {
	h.wsTransfer(c)
}
