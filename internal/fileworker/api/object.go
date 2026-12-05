package api

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	pb "xuantong/sdk/proto"
)

// ObjectGet 凭临时访问凭据下载对象（浏览器直连，字节流不经 master）。
//
//	GET /api/v1/object      （X-VB-Cred: <32 位凭据>）
//
// 凭据在 TTL 内可多次使用：既可整份重下，也可带 Range 只取缺失的一段
// （断点续传，见 serveObject）。下载不触发 temp 桶"取完即删"
// ——那是被控端数据面的语义，操作员面的删除统一走元数据删除接口。
func (h *Handler) ObjectGet(c *gin.Context) {
	g, ok := h.peekGrant(c, pb.TransferDirection_TRANSFER_PULL)
	if !ok {
		return
	}
	defer h.releaseGrant(c)
	h.serveObject(c, g.Bucket, g.ObjectKey, g.Filename)
}

// ObjectHead 只读查询：按凭据方向返回元信息，不回字节流。
//
//	HEAD /api/v1/object     （X-VB-Cred: <32 位凭据>）
//
// 下载方向给 Content-Length/ETag/Accept-Ranges，上传方向给 X-VB-Received
// （已收字节数）——客户端断线后据此与服务端对齐真值再续。
func (h *Handler) ObjectHead(c *gin.Context) {
	credential := c.GetHeader(CredHeader)
	g, ok := h.Transfers.PeekOperatorAny(credential)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"code": 401, "message": "无效或已过期的访问凭证！"})
		return
	}
	// 标记占用：查询期间的凭据不参与内存表的 FIFO 淘汰。
	h.Transfers.Acquire(credential)
	defer h.Transfers.Release(credential)

	switch g.Direction {
	case pb.TransferDirection_TRANSFER_PULL:
		h.serveObject(c, g.Bucket, g.ObjectKey, g.Filename)
	case pb.TransferDirection_TRANSFER_PUSH:
		c.Header("X-VB-Received", strconv.FormatInt(h.objectSize(g.Bucket, g.ObjectKey), 10))
		c.Status(http.StatusOK)
		c.Writer.WriteHeaderNow()
	default:
		c.JSON(http.StatusUnauthorized, gin.H{"code": 401, "message": "无效或已过期的访问凭证！"})
	}
}

// ObjectPost 凭临时访问凭据分片上传（multipart 字段 file + index 或 offset）。
//
//	POST /api/v1/object     （X-VB-Cred: <32 位凭据>）
//
// 桶与对象 key 由凭证绑定（PUSH 凭证签发时服务端生成），客户端不可指定；
// 写入位置取自 offset（字节偏移）或 index（分片序号，1MB 步长），
// 上传完成后由操作员经 master 走 RegisterFileMeta 登记元数据。
//
// 断点续传：写入位置 MUST NOT 越过已收字节数（越过即回 409 并给出期望位置），
// 响应回带服务端真值 received，客户端据此对齐后续写入。
func (h *Handler) ObjectPost(c *gin.Context) {
	g, ok := h.peekGrant(c, pb.TransferDirection_TRANSFER_PUSH)
	if !ok {
		return
	}
	defer h.releaseGrant(c)
	file, fh, err := c.Request.FormFile("file")
	if err != nil {
		h.log(c.FullPath(), "获取文件信息错误!"+err.Error())
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "获取文件信息错误"})
		return
	}
	defer file.Close()

	off, err := writeOffset(c)
	if err != nil {
		h.log(c.FullPath(), "无效的写入位置："+err.Error())
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": err.Error()})
		return
	}

	// 单对象总长上限：字节偏移不再受分片数约束，没有这道闸，一把上传凭据
	// 能把节点磁盘无限写满。
	if off+fh.Size > maxObjectBytes {
		c.JSON(http.StatusBadRequest, gin.H{
			"code": 400, "message": "写入位置超出单对象长度上限",
		})
		return
	}

	// 空洞检查：写入位置越过已收字节数即拒绝。
	//
	// 允许空洞的话，对象长度就不再等价于「已收到的连续字节数」，客户端无法
	// 从服务端状态推断该从哪儿继续，续传就会拼出带零字节的坏对象。
	received := h.objectSize(g.Bucket, g.ObjectKey)
	if off > received {
		c.JSON(http.StatusConflict, gin.H{
			"code": 409, "message": "写入位置超出已接收长度",
			"expected_offset": received,
		})
		return
	}

	w, err := h.Storage.NewWriter(g.Bucket, g.ObjectKey)
	if err != nil {
		h.log(c.FullPath(), "创建对象错误！"+err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "创建文件错误"})
		return
	}
	defer w.Close()

	written, err := io.Copy(&chunkWriter{w: w, off: off}, file)
	if err != nil {
		h.log(c.FullPath(), "写入对象错误！"+err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "写入文件错误"})
		return
	}
	// 收尾截断到本次写入的结束偏移：写句柄是 O_CREATE 而非 O_TRUNC，
	// 短内容覆盖长内容会留下上一次写入的尾部字节。
	//
	// 截断目标是「本次写入的结束」而不是「凭据历史最大结束」：空洞检查已经
	// 保证写入位置不超过已收长度，两者的差别只在同一把凭据先传过更长的内容
	// 再传更短内容时——按历史最大值截断会把旧内容留在对象里。
	if end := off + written; end > 0 {
		if err := h.Storage.Truncate(g.Bucket, g.ObjectKey, end); err != nil {
			h.log(c.FullPath(), "截断对象错误！"+err.Error())
		}
	}
	h.log(c.FullPath(), "操作员直传分片入库："+g.Bucket+"/"+g.ObjectKey+"（"+g.Username+"）")
	c.JSON(http.StatusOK, gin.H{
		"status": "200", "msg": "文件上传成功",
		// received 是服务端真值（对象在盘上的长度），客户端据此续传。
		"received": h.objectSize(g.Bucket, g.ObjectKey),
	})
}

// writeOffset 解析本次写入的字节偏移。
//
// 优先取 offset（字节偏移，续传用）；没有 offset 时取 index（分片序号，
// 1MB 步长）——index 只是 offset 的一个特例，两者并存以兼容既有调用方。
func writeOffset(c *gin.Context) (int64, error) {
	if raw := strings.TrimSpace(c.PostForm("offset")); raw != "" {
		off, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || off < 0 {
			return 0, errors.New("无效的写入偏移")
		}
		return off, nil
	}
	raw := strings.TrimSpace(c.PostForm("index"))
	if raw == "" {
		return 0, errors.New("缺少写入位置")
	}
	index, err := strconv.Atoi(raw)
	if err != nil || index < 0 {
		return 0, errors.New("无效的分片索引")
	}
	if index >= maxUploadChunks {
		return 0, errors.New("分片序号超出允许范围")
	}
	return int64(index) * uploadChunkSize, nil
}
