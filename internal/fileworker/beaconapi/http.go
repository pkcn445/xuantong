package beaconapi

import (
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"xuantong/pkg/beacondp"
	"xuantong/pkg/httplimit"
	pb "xuantong/sdk/proto"
)

// HTTP 通道：被控端与文件节点之间的文件收发。
//
// 请求体与响应体都是**一个加密包**（帧头 + 数据的密文），不再是 JSON 信封：
//   - 首个请求不带会话标识头 → 凭据握手（hello / helloack）；
//   - 后续请求带 X-VB-Session 头 → 会话内的帧（get/chunk/open/end……）。
//
// 线上包上限 512 KiB（超限直接 413）。HTTP 通道每请求独立，会话靠请求头串起来。

// HttpPull 是 HTTP 通道的拉取方向：被控端从文件节点取件。
func (h *Handler) HttpPull(c *gin.Context) {
	if c.GetHeader(beacondp.SessionHeader) == "" {
		h.httpHello(c, pb.TransferDirection_TRANSFER_PULL)
		return
	}
	sess, ok := h.httpSession(c)
	if !ok {
		return
	}
	frame, data, ok := h.readSessionFrame(c, sess)
	if !ok {
		return
	}
	reply, payload := h.handleFSFrame(sess, frame, data, beacondp.FSHTTPChunkSize)
	h.writeSessionFrame(c, sess, reply, payload)
	h.finishHTTPSession(sess, reply)
}

// HttpPush 是 HTTP 通道的推送方向：被控端（或监听器）把文件推给文件节点。
func (h *Handler) HttpPush(c *gin.Context) {
	if c.GetHeader(beacondp.SessionHeader) == "" {
		h.httpHello(c, pb.TransferDirection_TRANSFER_PUSH)
		return
	}
	sess, ok := h.httpSession(c)
	if !ok {
		return
	}
	frame, data, ok := h.readSessionFrame(c, sess)
	if !ok {
		return
	}
	reply, payload := h.handleFSFrame(sess, frame, data, beacondp.FSHTTPChunkSize)
	h.writeSessionFrame(c, sess, reply, payload)
	h.finishHTTPSession(sess, reply)
}

// finishHTTPSession 在一次传输结束时注销 HTTP 会话。
//
// HTTP 通道每请求独立，会话状态只存在会话表里：传输结束即注销，状态不留在
// 内存里等过期（会话表容量有限，长期挂着会挤掉正在等待取件的会话）。
func (h *Handler) finishHTTPSession(sess *fsSession, reply *beacondp.FSFrame) {
	if reply == nil {
		return
	}
	if reply.Type == beacondp.FSFrameEnd || reply.Type == beacondp.FSFrameEndOK {
		h.sessions.remove(sess.ID)
	}
}

// httpHello 处理凭据握手：首帧以凭据加密，命中后签发会话并回带应答。
func (h *Handler) httpHello(c *gin.Context, want pb.TransferDirection) {
	pkt, ok := h.readPacket(c)
	if !ok {
		return
	}
	sess, credKey, reason := h.acceptHelloFS(pkt)
	if sess == nil {
		rejectDataPlane(c, reason)
		return
	}
	// 方向必须与通道一致：拉取通道只接受拉取握手，推送通道只接受推送握手。
	if sess.Direction != want {
		rejectDataPlane(c, "传输方向与通道不符")
		return
	}
	h.sessions.put(sess)
	// 应答以凭据加密（会话密钥此刻还没确立，附加认证数据里不含会话标识）。
	pkt, err := sealFS(helloAckFrame(sess.CredSession), nil, credKey, sessionAAD(beacondp.FSResponse, ""))
	if err != nil {
		h.log(c.FullPath(), "封装握手应答失败！"+err.Error())
		rejectDataPlane(c, "会话初始化失败")
		return
	}
	c.Data(http.StatusOK, "application/octet-stream", pkt)
}

// httpSession 取本次请求携带的会话（会话标识头 + 会话密钥解密）。
func (h *Handler) httpSession(c *gin.Context) (*fsSession, bool) {
	sessionID := c.GetHeader(beacondp.SessionHeader)
	if sessionID == "" {
		rejectDataPlane(c, "请求缺少会话标识")
		return nil, false
	}
	sess, ok := h.sessions.get(sessionID)
	if !ok {
		rejectDataPlane(c, "会话不存在或已过期")
		return nil, false
	}
	return sess, true
}

// readPacket 读取请求体（一个加密包）。
//
// 请求体上限即线上包上限：超限直接 413——数据面端口对外可达，无上限时
// 一个超大 body 就能把节点内存打爆。
func (h *Handler) readPacket(c *gin.Context) ([]byte, bool) {
	if !httplimit.MaxBytes(c, beacondp.FSHTTPFrameLimit) {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"code": "413", "message": "请求体过大"})
		return nil, false
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		rejectDataPlane(c, "读取请求体失败")
		return nil, false
	}
	if len(body) == 0 {
		rejectDataPlane(c, "请求体为空")
		return nil, false
	}
	if int64(len(body)) > beacondp.FSHTTPFrameLimit {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"code": "413", "message": "请求体过大"})
		return nil, false
	}
	return body, true
}

// readSessionFrame 读取并解密一个会话内的帧。
func (h *Handler) readSessionFrame(c *gin.Context, sess *fsSession) (*beacondp.FSFrame, []byte, bool) {
	pkt, ok := h.readPacket(c)
	if !ok {
		return nil, nil, false
	}
	frame, data, err := openFS(pkt, sess.Key, sessionAAD(beacondp.FSRequest, sess.ID))
	if err != nil {
		h.log(c.FullPath(), "解密数据面帧失败！"+err.Error())
		rejectDataPlane(c, "数据帧无法解密")
		return nil, nil, false
	}
	return frame, data, true
}

// writeSessionFrame 加密并写出一个应答帧。
func (h *Handler) writeSessionFrame(c *gin.Context, sess *fsSession, frame *beacondp.FSFrame, payload []byte) {
	if frame == nil {
		rejectDataPlane(c, "无应答")
		return
	}
	pkt, err := sealFS(frame, payload, sess.Key, sessionAAD(beacondp.FSResponse, sess.ID))
	if err != nil {
		h.log(c.FullPath(), "封装应答帧失败！"+err.Error())
		rejectDataPlane(c, "应答封装失败")
		return
	}
	c.Data(http.StatusOK, "application/octet-stream", pkt)
}
