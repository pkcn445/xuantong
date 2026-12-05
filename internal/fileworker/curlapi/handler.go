// Package curlapi 实现文件节点的临时上传端点：
//
// 面向「只有 curl 的目标机」——操作员（或 AI）在控制台申请一把一次性凭证，
// 把它连同一条 curl 命令交给目标机，目标机用 curl 把文件直接推到文件节点的
// **数据面**，文件落回传分区并登记元数据，随后在控制台的「回传文件」列表里
// 与被控端回传的文件完全同构。
//
// 字节流只发生在目标机与文件节点之间，不经 master；master 只负责铸发与编排。
//
// 请求形态：
//
//	POST /api/v1/curl/<curl_route>?key=<16位凭证>&name=<展示文件名>
//	PUT  /api/v1/curl/<curl_route>            （同上）
//	  - 裸请求体：curl --data-binary @/etc/passwd
//	  - multipart：curl -F file=@/etc/passwd
//
// 凭证也可放在请求头 X-VB-Curl-Key（给不便在 URL 里放凭证的调用方留的备选）。
//
// 消费时机：先做不消耗凭证的廉价校验（方法、请求类型、体积上限、展示文件名），
// 通过后以单次原子操作完成「校验凭证 + 消费凭证」。凭证消费之后的失败
// （落盘失败、连接中断）不恢复凭证——恢复会让一把泄露的 key 可以被无限重试。
package curlapi

import (
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"xuantong/internal/fileworker/storage"
	"xuantong/internal/fileworker/transfer"
	"xuantong/pkg/httplimit"
	"xuantong/sdk/util"
)

// HeaderKey 是携带凭证的请求头（主用方式是 query 的 key 参数）。
const HeaderKey = "X-VB-Curl-Key"

// maxDisplayName 是展示文件名的最大字节数（超出部分截断）。
const maxDisplayName = 64

// maxRawDisplayName 是展示文件名的合法长度上限（字节）。
const maxRawDisplayName = 255

// Handler 是临时上传端点的处理器。
type Handler struct {
	Storage   storage.Driver
	Transfers *transfer.Manager
	// MaxBytes 是单次上传的体积上限（字节）。
	MaxBytes int64

	// Logf 写系统日志（只允许出现凭证标识、对象 key 与大小，绝不出现凭证本体）。
	Logf func(path, msg string)
	// Uploaded 在文件接收完整后回调（用于登记回传文件元数据）。
	Uploaded func(filename, key, sizeText string)
}

// NewHandler 构造处理器；maxBytes<=0 时取 64 MiB。
func NewHandler(st storage.Driver, transfers *transfer.Manager, maxBytes int64) *Handler {
	if maxBytes <= 0 {
		maxBytes = 64 << 20
	}
	return &Handler{Storage: st, Transfers: transfers, MaxBytes: maxBytes}
}

// Upload 处理一次临时上传。
func (h *Handler) Upload(c *gin.Context) {
	// ① 方法：只接受 POST / PUT。
	if m := c.Request.Method; m != http.MethodPost && m != http.MethodPut {
		h.fail(c, http.StatusMethodNotAllowed, "不支持的上传方法")
		return
	}

	// ② 取凭证（query 优先，其次请求头）。
	token := strings.TrimSpace(c.Query("key"))
	if token == "" {
		token = strings.TrimSpace(c.GetHeader(HeaderKey))
	}
	if token == "" {
		h.fail(c, http.StatusUnauthorized, "凭证无效")
		return
	}

	// ③ 廉价校验：体积上限。超限时凭证**不消费**，操作员可以换把新的一次次试。
	if !httplimit.MaxBytes(c, h.MaxBytes) {
		h.fail(c, http.StatusRequestEntityTooLarge, "文件超过体积上限")
		return
	}

	// ③ 廉价校验：请求体形态与展示文件名。
	multipartForm := strings.HasPrefix(strings.ToLower(c.GetHeader("Content-Type")), "multipart/form-data")
	queryName := strings.TrimSpace(c.Query("name"))
	if !validDisplayName(queryName) {
		h.fail(c, http.StatusBadRequest, "非法的文件名")
		return
	}

	var (
		src      io.Reader
		partName string
	)
	if multipartForm {
		mr, err := c.Request.MultipartReader()
		if err != nil {
			h.fail(c, http.StatusBadRequest, "无法解析 multipart 请求")
			return
		}
		part, err := firstFilePart(mr)
		if err != nil {
			h.fail(c, http.StatusBadRequest, "未找到上传文件")
			return
		}
		partName = part.FileName()
		if !validDisplayName(partName) {
			h.fail(c, http.StatusBadRequest, "非法的文件名")
			return
		}
		src = part
	} else {
		src = c.Request.Body
	}

	// 展示名优先级：?name= > multipart 文件名 > 对象 key。
	displayName := queryName
	if displayName == "" {
		displayName = partName
	}
	displayName = sanitizeDisplayName(displayName)

	// ④ 原子消费凭证：同一把锁内完成「存在？未过期？未用过？→ 摘除」。
	grant, st := h.Transfers.ConsumeCurl(token)
	if st != transfer.CurlOK {
		h.fail(c, http.StatusUnauthorized, curlRejectMessage(st))
		return
	}

	// ⑤ 落盘：对象 key 一律由服务端生成，客户端只提供展示名。
	key := util.CreateUUID()
	written, err := h.writeObject(key, src)
	if err != nil {
		// 消费后的失败不恢复凭证；残留的半截对象直接丢弃。
		_ = h.Storage.Delete(storage.BucketSync, key)
		h.log(c.FullPath(), "curl 上传落盘失败："+err.Error())
		h.fail(c, http.StatusInternalServerError, "文件写入失败")
		return
	}

	// ⑥ 登记回传文件元数据（与被控端回传完全同构）。
	sizeText := util.FormatFileSize(written)
	if h.Uploaded != nil {
		h.Uploaded(displayName, key, sizeText)
	}
	h.log(c.FullPath(), "curl 上传入库："+storage.BucketSync+"/"+key+"（凭证 "+grant.ID+"）")

	// ⑦ 回包：只回对象 key、展示名与大小，**不回凭证本体**。
	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "上传成功",
		"data": gin.H{
			"key":       key,
			"filename":  displayName,
			"size":      written,
			"size_text": sizeText,
		},
	})
}

// writeObject 把请求体写入回传分区的新对象，返回写入字节数。
//
// 对象 key 由服务端生成；写完必须 Truncate——本地驱动的 NewWriter 是
// O_WRONLY|O_CREATE（没有 O_TRUNC），不截断会残留上一次的字节。
func (h *Handler) writeObject(key string, src io.Reader) (int64, error) {
	w, err := h.Storage.NewWriter(storage.BucketSync, key)
	if err != nil {
		return 0, err
	}
	closed := false
	defer func() {
		if !closed {
			_ = w.Close()
		}
	}()

	n, err := io.Copy(&seqWriter{w: w}, src)
	if err != nil {
		return n, err
	}
	if err := w.Close(); err != nil {
		closed = true
		return n, err
	}
	closed = true
	if err := h.Storage.Truncate(storage.BucketSync, key, n); err != nil {
		return n, err
	}
	return n, nil
}

// firstFilePart 取 multipart 里第一个带文件名的分段。
func firstFilePart(mr *multipart.Reader) (*multipart.Part, error) {
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			return nil, io.EOF
		}
		if err != nil {
			return nil, err
		}
		if p.FileName() == "" {
			continue // 普通表单字段，忽略
		}
		return p, nil
	}
}

// seqWriter 把顺序写入重定向到从 0 开始的连续偏移。
type seqWriter struct {
	w   storage.Writer
	off int64
}

func (sw *seqWriter) Write(p []byte) (int, error) {
	n, err := sw.w.WriteAt(p, sw.off)
	sw.off += int64(n)
	return n, err
}

// validDisplayName 校验展示文件名：不含路径分隔符与控制字符，长度受限。
//
// 路径分隔符一律拒绝而不是静默取 basename——带分隔符的名字说明调用方
// 混淆了「展示名」与「落盘路径」，静默改写会让操作员拿到与预期不同的文件。
func validDisplayName(name string) bool {
	if name == "" {
		return true
	}
	if len(name) > maxRawDisplayName {
		return false
	}
	if name == "." || name == ".." {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return false
		}
		if r == '/' || r == '\\' {
			return false
		}
	}
	return true
}

// sanitizeDisplayName 把展示名截断到 64 字节（不切碎多字节字符）。
func sanitizeDisplayName(name string) string {
	if len(name) <= maxDisplayName {
		return name
	}
	b := []byte(name[:maxDisplayName])
	for len(b) > 0 && !utf8.Valid(b) {
		b = b[:len(b)-1]
	}
	return string(b)
}

// curlRejectMessage 把凭证校验结果翻译成可读文案。
//
// 「已被使用」「已撤销」「已过期」与「凭证无效」必须可区分：目标机上看到
// 一句笼统的「凭证无效」时无法判断该重新申请还是地址写错了。
func curlRejectMessage(st transfer.CurlStatus) string {
	switch st {
	case transfer.CurlUsed:
		return "凭证已被使用（一把凭证只能上传一次）"
	case transfer.CurlExpired:
		return "凭证已过期"
	case transfer.CurlRevoked:
		return "凭证已被撤销或已被新的凭证取代"
	default:
		return "凭证无效"
	}
}

// fail 回结构化错误（**不走伪装页**）：目标机要能分辨「路径错了」与「凭证错了」。
func (h *Handler) fail(c *gin.Context, code int, msg string) {
	c.JSON(code, gin.H{"code": code, "message": msg})
}

// log 写系统日志。调用方只传不含凭证本体的内容。
func (h *Handler) log(path, msg string) {
	if h.Logf != nil {
		h.Logf(path, msg)
	}
}
