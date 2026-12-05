package httplisten

import (
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// HandshakeReject 是一次被拒绝的握手，供排障使用。
//
// 后门握手失败时不会留下任何主机记录，操作员在控制台上只能看到「节点在线、
// 但没有主机」。最常见的失败原因是目标机时钟偏差（时间戳越界）——旧实现里
// 这种情况只回一个 stale handshake，节点侧不写日志、探活详情里也看不到，
// 只能靠猜。这里把最近若干次拒绝留在内存里，随 GetStatus 的 detail_json
// 上报，控制台/探活即可直接看到原因。
type HandshakeReject struct {
	Time   int64  `json:"time"`
	Reason string `json:"reason"`
	IP     string `json:"ip"`
	Beacon string `json:"beacon,omitempty"` // 主机标识前 12 位，便于对应载荷
	Skew   int64  `json:"skew_seconds,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// rejectRingSize 是保留的拒绝记录条数：够看清最近几台机器的问题，又不至于
// 把 detail_json 撑大（节点状态每次探活都会带上它）。
const rejectRingSize = 20

// rejectRing 是固定容量的环形缓冲，零值可用。
type rejectRing struct {
	mu  sync.Mutex
	buf []HandshakeReject
	pos int
}

func (r *rejectRing) add(ev HandshakeReject) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.buf) < rejectRingSize {
		r.buf = append(r.buf, ev)
		return
	}
	r.buf[r.pos] = ev
	r.pos = (r.pos + 1) % rejectRingSize
}

// snapshot 按时间倒序返回最近的拒绝记录（新的在前）。
func (r *rejectRing) snapshot(limit int) []HandshakeReject {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := len(r.buf)
	if n == 0 {
		return nil
	}
	if limit <= 0 || limit > n {
		limit = n
	}
	out := make([]HandshakeReject, 0, limit)
	// buf 满时 pos 指向最旧的一条；未满时 0 就是最旧的。
	start := 0
	if n == rejectRingSize {
		start = r.pos
	}
	for i := 0; i < n && len(out) < limit; i++ {
		idx := (start + n - 1 - i) % n
		out = append(out, r.buf[idx])
	}
	return out
}

// RecentHandshakeRejects 返回最近被拒绝的握手（新的在前，最多 10 条）。
func (h *Handler) RecentHandshakeRejects() []HandshakeReject {
	return h.rejects.snapshot(10)
}

// shortBeacon 取主机标识前 12 位用于日志/详情，避免长串刷屏。
func shortBeacon(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

func absInt64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// rejectHandshake 记录一次拒绝并回写错误响应。
//
// 日志与内存记录都带来源 IP（握手失败时还没有主机记录，IP 是唯一可关联线索），
// detail 里避免任何凭据/密钥材料。
func (h *Handler) rejectHandshake(c *gin.Context, reason, detail, beacon string, skew int64) {
	h.rejects.add(HandshakeReject{
		Time:   time.Now().Unix(),
		Reason: reason,
		IP:     c.ClientIP(),
		Beacon: beacon,
		Skew:   skew,
		Detail: detail,
	})
	msg := "拒绝握手：" + reason
	if detail != "" {
		msg += "（" + detail + "）"
	}
	msg += " 来源 " + c.ClientIP()
	if beacon != "" {
		msg += " 主机标识 " + beacon
	}
	h.log(c.FullPath(), msg)
	h.writeError(c, h.Profile().Response.StatusError, reason)
}
