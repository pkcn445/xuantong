package beaconapi

import (
	"encoding/json"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"xuantong/pkg/beacondp"
)

// WebSocket 通道：被控端与文件节点之间的文件收发。
//
// 每条消息是一个加密包（帧头 + 数据的密文），与 HTTP 通道共用同一套帧词汇
// 与同一套状态机：
//
//	hello → helloack
//	get{off} → chunk{off,len,data} / end{total}
//	open{name,total} → openok{obj,total}
//	chunk{seq,off,data} → chunkok{off,received}
//	end → endok{obj,size}
//
// 单条消息上限 1 MiB（超限直接断连）。传完后服务端关闭连接，被控端以连接
// 关闭作为流结束信号。

// WSPull 是 WebSocket 通道的拉取方向：被控端从文件节点取件。
func (h *Handler) WSPull(c *gin.Context) {
	h.wsTransfer(c)
}

// PluginDown 是插件下发的 WebSocket 通道。
//
// 与文件拉取同构，区别仅在于对象常驻（不删除）；插件拉取同样必须持有效的
// 拉取凭据（按对象 key 直取的免凭据路径已下线）。
func (h *Handler) PluginDown(c *gin.Context) {
	h.wsTransfer(c)
}

// wsTransfer 是 WebSocket 通道的公共流程（拉取与推送共用）。
//
// 传输方向由凭据决定：握手帧里的操作名必须与凭据的授权方向一致，节点据此
// 决定本次会话是取件还是收件。
func (h *Handler) wsTransfer(c *gin.Context) {
	ws, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		h.log(c.FullPath(), "升级为 websocket 错误！"+err.Error())
		return
	}
	// 单条消息上限即线上包上限：数据面端口对外可达，超大帧会直接吃满内存。
	ws.SetReadLimit(beacondp.FSWSFrameLimit)
	defer ws.Close()

	// 首帧必须是握手：凭据即首帧的加密密钥。
	_, msg, err := ws.ReadMessage()
	if err != nil {
		return
	}
	sess, credKey, reason := h.acceptHelloFS(msg)
	if sess == nil {
		// 无法确定凭据就没有可用的加密密钥，只能明文回报原因。
		writePlainError(ws, reason)
		return
	}
	// 应答以凭据加密（会话密钥此刻还没确立）。
	pkt, err := sealFS(helloAckFrame(sess.CredSession), nil, credKey, sessionAAD(beacondp.FSResponse, ""))
	if err != nil {
		h.log(c.FullPath(), "封装握手应答失败！"+err.Error())
		return
	}
	if err := ws.WriteMessage(websocket.BinaryMessage, pkt); err != nil {
		return
	}

	for {
		_, msg, err := ws.ReadMessage()
		if err != nil {
			return
		}
		frame, data, err := openFS(msg, sess.Key, sessionAAD(beacondp.FSRequest, sess.ID))
		if err != nil {
			h.log(c.FullPath(), "解密数据面帧失败！"+err.Error())
			return
		}
		reply, payload := h.handleFSFrame(sess, frame, data, beacondp.FSWSChunkSize)
		pkt, err := sealFS(reply, payload, sess.Key, sessionAAD(beacondp.FSResponse, sess.ID))
		if err != nil {
			h.log(c.FullPath(), "封装应答帧失败！"+err.Error())
			return
		}
		if err := ws.WriteMessage(websocket.BinaryMessage, pkt); err != nil {
			return
		}
		// 传完即关连接：被控端以连接关闭作为流结束信号。
		if reply.Type == beacondp.FSFrameEnd || reply.Type == beacondp.FSFrameEndOK {
			return
		}
	}
}

// writePlainError 明文回一条错误。
//
// 只用于握手失败的回包：服务端在无法确定凭据时没有可用的加密密钥，
// 只能明文告知原因。被控端据此区分「凭据无效」与「会话已建立但后续出错」。
func writePlainError(ws *websocket.Conn, reason string) {
	payload, err := json.Marshal(gin.H{"code": "400", "message": reason})
	if err != nil {
		return
	}
	_ = ws.WriteMessage(websocket.TextMessage, payload)
}
