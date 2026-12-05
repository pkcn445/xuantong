// Package api 实现文件 worker 的操作员直连面（OSS 风格的数据面）：
// 浏览器凭 master 经 GrantOperatorAccess 铸发的短 TTL 凭据直连本面收发文件字节流。
//
// 本面只有一条端点 /api/v1/object：
//   - GET  下载（凭据走 X-VB-Cred 请求头；带 Range 时回 206 支持断点续传）
//   - HEAD 只读查询（下载方向回大小/ETag，上传方向回已收字节数）
//   - POST 分片上传（multipart 字段 file + index 或 offset；桶与对象 key 由凭证绑定，
//     客户端不可指定）
//
// 凭据只经请求头传递，不再出现在 URL 查询串里——查询串会被浏览器历史、
// 代理日志与 Referer 留存。
//
// 元数据浏览、删除、插件加工等业务语义全部在 FileWorkerService gRPC 里（master 代理调用），
// 本面保持哑管道，不再校验 master 会话、不持有用户概念（操作员身份在凭证里，仅用于审计）。
package api

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"xuantong/internal/fileworker/storage"
	"xuantong/internal/fileworker/transfer"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

// uploadChunkSize 是操作员分片上传的步长（与旧版一致，1MB）。
const uploadChunkSize = 1024 * 1024

// maxUploadChunks 是单次上传允许的最大分片数（分片序号上限）。
//
// 分片序号没有上限时，`index=1073741824` 会在 1 TiB 处写出表观 1 TB 的稀疏
// 对象：磁盘占用极小，但 Stat 出来的大小会写进元数据，控制台显示成一个 1 TB
// 的文件。1024 片 × 1MB = 1 GiB，远超正常上传体量。
const maxUploadChunks = 1024

// maxObjectBytes 是操作员直传面单个对象的长度上限（1 GiB）。
//
// 分片序号上限原本就间接限住了对象长度；开放字节偏移（offset）后偏移不再受
// 分片数约束，这里补一道等价的总长上限——否则一把上传凭据能把节点磁盘
// 无限写满。空洞检查已经排除了稀疏对象，这里限的是总长。
const maxObjectBytes = maxUploadChunks * uploadChunkSize

// MaxUploadBytes 是操作员直传面单次请求允许的最大请求体体积。
//
// 操作员面此前没有任何体积上限（curl 面有），持 file:op 凭据者可把节点磁盘
// 写满。64 MiB 覆盖单片 1MB 分片的合理余量。
const MaxUploadBytes = 64 << 20

// Handler 持有操作员直连面需要的依赖。
type Handler struct {
	Storage   storage.Driver
	Transfers *transfer.Manager
	Logf      func(path, msg string)
}

// NewHandler 构造操作员直连面 handler。
func NewHandler(st storage.Driver, transfers *transfer.Manager) *Handler {
	return &Handler{
		Storage:   st,
		Transfers: transfers,
		Logf:      func(path, msg string) { model.SystemLog(path, msg) },
	}
}

func (h *Handler) log(path, msg string) {
	if h.Logf != nil {
		h.Logf(path, msg)
	}
}

// ---------- 公共小工具 ----------

// CredHeader 是操作员直连面承载访问凭据的请求头。
const CredHeader = "X-VB-Cred"

// peekGrant 校验请求头里的访问凭据（方向必须匹配；不消费——PULL 可续传、PUSH 分片复用）。
// 校验失败时已写响应并返回 false。
func (h *Handler) peekGrant(c *gin.Context, dir pb.TransferDirection) (*transfer.Grant, bool) {
	credential := c.GetHeader(CredHeader)
	g, ok := h.Transfers.PeekOperator(credential, dir)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"code": 401, "message": "无效或已过期的访问凭证！"})
		return nil, false
	}
	// 标记占用：传输期间的凭据不参与内存表的 FIFO 淘汰。
	h.Transfers.Acquire(credential)
	return g, true
}

// releaseGrant 解除凭据的占用标记（传输结束）。
func (h *Handler) releaseGrant(c *gin.Context) {
	h.Transfers.Release(c.GetHeader(CredHeader))
}

// chunkWriter 把顺序写入重定向到指定偏移。
type chunkWriter struct {
	w   storage.Writer
	off int64
}

func (cw *chunkWriter) Write(p []byte) (int, error) {
	n, err := cw.w.WriteAt(p, cw.off)
	cw.off += int64(n)
	return n, err
}

// serveObject 把存储对象作为附件返回给浏览器，支持 HTTP Range 断点续传。
//
// 语义（RFC 7233）：
//   - 无 Range 头 → 200 全量；
//   - Range 命中 → 206 与 Content-Range，响应体是对象的那一段；
//   - Range 语法非法或范围单位不认识 → 忽略该头，回 200 全量；
//   - 范围整体落在对象之外 → 416 与 Content-Range: bytes */<size>。
//
// If-Range 与当前 ETag 不一致时（对象已被覆盖写）回 200 全量：按旧偏移
// 续下去会拼出「前半旧、后半新」的坏文件。
//
// HEAD 请求只回元信息（Content-Length/ETag/Accept-Ranges），不回字节流。
func (h *Handler) serveObject(c *gin.Context, bucket, key, filename string) {
	if !storage.ValidKey(key) {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误！"})
		return
	}
	info, err := h.Storage.Stat(bucket, key)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "文件不存在或已删除！"})
		return
	}
	if filename == "" {
		filename = key
	}
	etag := objectETag(info)
	c.Header("Content-Disposition", attachmentHeader(filename))
	c.Header("Accept-Ranges", "bytes")
	c.Header("ETag", etag)

	// HEAD：只回元信息。下载方向的客户端靠它先知道对象有多大、能不能续。
	if c.Request.Method == http.MethodHead {
		c.Header("Content-Length", strconv.FormatInt(info.Size, 10))
		c.Status(http.StatusOK)
		c.Writer.WriteHeaderNow()
		return
	}

	size := info.Size
	kind, start, end := parseRange(c.GetHeader("Range"), size)
	if kind == rangeUnsatisfiable {
		c.Header("Content-Range", fmt.Sprintf("bytes */%d", size))
		c.AbortWithStatus(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	if kind == rangePartial {
		// 对象变了就别按旧偏移续传。
		if ir := strings.TrimSpace(c.GetHeader("If-Range")); ir != "" && ir != etag {
			kind = rangeNone
		}
	}

	r, err := h.Storage.NewReader(bucket, key)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "文件不存在或已删除！"})
		return
	}
	defer r.Close()

	if kind == rangePartial {
		length := end - start + 1
		c.Header("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
		c.DataFromReader(http.StatusPartialContent, length, "application/octet-stream",
			io.NewSectionReader(r, start, length), nil)
		return
	}
	c.DataFromReader(http.StatusOK, size, "application/octet-stream", r, nil)
}

// objectSize 返回对象当前长度；对象不存在时返回 0。
//
// 上传方向用它当「已收字节数」的真值：取自盘上对象而不是内存计数——
// 文件节点重启后内存计数清零，盘上对象仍在，以盘上长度为准续传口径才不漂移。
func (h *Handler) objectSize(bucket, key string) int64 {
	if !storage.ValidKey(key) {
		return 0
	}
	info, err := h.Storage.Stat(bucket, key)
	if err != nil {
		return 0
	}
	return info.Size
}

// objectETag 由对象指纹派生 ETag。
//
// 指纹含大小与修改时间：同一对象被覆盖写后指纹必变，续传据此发现
// 「对象已变」而不是把新旧两段拼成一个坏文件。
func objectETag(info storage.ObjectInfo) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s/%s|%d|%d",
		info.Bucket, info.Key, info.Size, info.ModTime.UnixNano())))
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

// rangeKind 是一次 Range 解析的结果分类。
type rangeKind int

const (
	// rangeNone：没有 Range 头，或该头语法非法／范围单位不认识——回全量。
	rangeNone rangeKind = iota
	// rangePartial：命中范围——回 206。
	rangePartial
	// rangeUnsatisfiable：范围整体落在对象之外——回 416。
	rangeUnsatisfiable
)

// parseRange 解析 Range 头（只认 bytes 单位、单段范围）。
//
// 支持 bytes=start-end、bytes=start- 与 bytes=-suffix 三种写法。
// 多段范围与非法语法一律按「忽略该头」处理（RFC 允许服务端忽略）——
// 回 416 会让客户端把「我发错了」误读成「资源变了」，反而更坏。
func parseRange(header string, size int64) (rangeKind, int64, int64) {
	header = strings.TrimSpace(header)
	if header == "" {
		return rangeNone, 0, 0
	}
	const prefix = "bytes="
	if !strings.HasPrefix(strings.ToLower(header), prefix) {
		return rangeNone, 0, 0
	}
	spec := strings.TrimSpace(header[len(prefix):])
	if spec == "" || strings.Contains(spec, ",") {
		return rangeNone, 0, 0
	}
	dash := strings.Index(spec, "-")
	if dash < 0 {
		return rangeNone, 0, 0
	}
	startRaw := strings.TrimSpace(spec[:dash])
	endRaw := strings.TrimSpace(spec[dash+1:])

	if startRaw == "" {
		// 后缀范围：最后 N 字节。
		n, err := strconv.ParseInt(endRaw, 10, 64)
		if err != nil {
			return rangeNone, 0, 0
		}
		if n <= 0 || size == 0 {
			return rangeUnsatisfiable, 0, 0
		}
		if n > size {
			n = size
		}
		return rangePartial, size - n, size - 1
	}

	start, err := strconv.ParseInt(startRaw, 10, 64)
	if err != nil || start < 0 {
		return rangeNone, 0, 0
	}
	if start >= size {
		return rangeUnsatisfiable, 0, 0
	}
	end := size - 1
	if endRaw != "" {
		v, err := strconv.ParseInt(endRaw, 10, 64)
		if err != nil || v < 0 {
			return rangeNone, 0, 0
		}
		if v < start {
			return rangeNone, 0, 0
		}
		if v < end {
			end = v
		}
	}
	return rangePartial, start, end
}

// attachmentHeader 生成兼容中文文件名的下载头。
func attachmentHeader(filename string) string {
	return "attachment; filename=\"" + filename + "\"; filename*=UTF-8''" + url.PathEscape(filename)
}
