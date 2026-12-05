// Package beaconapi 实现文件 worker 的后门数据面：
// 后门从这里拉取要落地的文件、推送回传的文件。
//
// 线上形态：后门先以临时访问凭据加密握手首帧与文件节点建立会话，文件节点
// 签发一次性会话密钥，之后的数据帧一律用会话密钥加密（凭据不再参与）。
//
// 帧结构只有一套（pkg/beacondp/fsproto.go，事实来源；四棵后门模板树各存一份
// 逐字节一致的副本）：HTTP 与 WebSocket 是同一协议的两个传输外壳，帧类型、
// 握手流程与状态机完全一致，差别只在「怎么把一个包发出去」与「谁发起下一次
// 取数」。
package beaconapi

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"xuantong/internal/fileworker/storage"
	"xuantong/internal/fileworker/transfer"
	pb "xuantong/sdk/proto"
)

// upgrader 允许任意来源，后门不携带 Origin。
var upgrader = websocket.Upgrader{
	ReadBufferSize:  1 << 10,
	WriteBufferSize: 1 << 10,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

// ResidentPayloadKey 是 Windows 全量载荷在 shellcode 分区的固定对象 key。
//
// 该载荷由通用生成链路的 windows_shellcode 菜单项产出，供 C stager 经 RAPI[5]
// 分段拉取（StagePull）取用，也是产物推送凭据绑定的常驻对象。文件节点不再提供
// 任何固定路径的免凭据下载入口（原 /api/v1/getcode 已删除）。
// `stager` 常驻 key 保存的是 stager 加载器产物本身，不由这里提供。
const ResidentPayloadKey = "windows"

// UploadInfo 是一次上传完成后的登记信息。
type UploadInfo struct {
	Filename string
	Key      string
	SizeText string
	// Bucket 是对象落地的分区。
	Bucket string
	// Kind 是要登记的元数据类别（pb.FileMetaKind）；
	// FILE_META_UNSPECIFIED 表示不登记（shellcode 常驻载荷即如此）。
	Kind pb.FileMetaKind
	// Extra 是元数据附加字段（产物：operator|arch|payload_salt）。
	Extra string
}

// Handler 持有数据面需要的依赖。
type Handler struct {
	Storage   storage.Driver
	Logf      func(path, msg string) // 落库日志，可为 nil
	Uploaded  func(UploadInfo)       // 收到完整文件后的登记回调，可为 nil
	Transfers *transfer.Manager      // 临时访问凭据表（文件节点铸造）
	sessions  *sessionRegistry

	// stage 分段拉取的累计 CRC 索引缓存（只存分片边界的 CRC，不缓存解码后的载荷）。
	stageMu sync.Mutex
	stage   *stageIndex
}

// NewHandler 构造数据面 handler。
func NewHandler(s storage.Driver, transfers *transfer.Manager) *Handler {
	if transfers == nil {
		transfers = transfer.NewManager(0)
	}
	return &Handler{
		Storage:   s,
		Transfers: transfers,
		sessions:  newSessionRegistry(),
	}
}

func (h *Handler) log(path, msg string) {
	if h.Logf != nil {
		h.Logf(path, msg)
	}
}

// sessionRegistry 记录进行中的 HTTP 数据面会话（会话标识 -> 会话）。
//
// WebSocket 通道的会话绑定在连接上（连接即会话），不需要进这张表；
// HTTP 通道每请求独立，只能靠会话标识把多次请求串到同一个会话上。
type sessionRegistry struct {
	mu sync.Mutex
	m  map[string]*fsSession
}

func newSessionRegistry() *sessionRegistry {
	return &sessionRegistry{m: make(map[string]*fsSession)}
}

// maxHTTPSessions 是 HTTP 数据面会话表的容量上限。
//
// 超出后淘汰最早到期的会话，而不是整体清空——整体清空会把**所有**客户端的
// 在途会话一次性作废（一个客户端批量开够会话就能打断其它客户端）。
const maxHTTPSessions = 1024

func (r *sessionRegistry) put(s *fsSession) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	// 先逐条淘汰已过期的会话（过期会话在 get() 里只判过期、不删除）。
	for id, old := range r.m {
		if now.After(old.ExpiresAt) {
			delete(r.m, id)
		}
	}

	// 仍未到上限时（并发批量开会话），淘汰最早到期的那些。
	for len(r.m) >= maxHTTPSessions {
		oldestID := ""
		var oldest time.Time
		for id, sess := range r.m {
			if oldestID == "" || sess.ExpiresAt.Before(oldest) {
				oldestID = id
				oldest = sess.ExpiresAt
			}
		}
		if oldestID == "" {
			break
		}
		delete(r.m, oldestID)
	}
	r.m[s.ID] = s
}

func (r *sessionRegistry) get(id string) (*fsSession, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.m[id]
	if !ok {
		return nil, false
	}
	if time.Now().After(s.ExpiresAt) {
		return nil, false
	}
	return s, true
}

func (r *sessionRegistry) remove(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.m, id)
}

// rejectDataPlane 拒绝一次数据面请求并回报可读原因（原因不含任何凭据或密钥材料）。
// 后门侧会把响应体里的 message 呈现到任务结果里，操作员据此区分「凭据无效」
// 与「节点未配置」这类事故。
func rejectDataPlane(c *gin.Context, reason string) {
	c.JSON(http.StatusBadRequest, gin.H{"code": "400", "message": reason})
}
