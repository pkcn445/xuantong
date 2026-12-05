package hub

// ringBuffer 是每连接一份的有界字节 FIFO：保留最近 max 字节的输出，
// 供操作员挂载时回放。未挂载时的输出不会阻塞裸 TCP 读循环。
type ringBuffer struct {
	buf []byte
	max int
}

func newRing(max int) *ringBuffer {
	if max < 0 {
		max = 0
	}
	return &ringBuffer{max: max}
}

// Write 追加数据；超过上限时从头部丢弃最旧的数据。
func (r *ringBuffer) Write(p []byte) {
	if r.max <= 0 || len(p) == 0 {
		return
	}
	if len(p) >= r.max {
		r.buf = append(r.buf[:0], p[len(p)-r.max:]...)
		return
	}
	if over := len(r.buf) + len(p) - r.max; over > 0 {
		// append 到自身前部，copy 支持重叠区间。
		r.buf = append(r.buf[:0], r.buf[over:]...)
	}
	r.buf = append(r.buf, p...)
}

// Snapshot 返回当前内容的副本，调用方可安全地异步写出。
func (r *ringBuffer) Snapshot() []byte {
	if len(r.buf) == 0 {
		return nil
	}
	out := make([]byte, len(r.buf))
	copy(out, r.buf)
	return out
}

// Len 返回当前缓存字节数。
func (r *ringBuffer) Len() int { return len(r.buf) }
