package beaconapi

import (
	"io"

	"xuantong/internal/fileworker/storage"
	"xuantong/pkg/beacondp"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/util"
)

// 文件面传输的服务端状态机：HTTP 与 WebSocket 共用。
//
// 拉取方向（文件节点 → 被控端）：
//
//	hello → helloack（回带总长度）
//	get{off} → chunk{off,len,data}     取数：被控端声明已收到的偏移
//	get{off>=total} → end{total}        取完
//
// 推送方向（被控端 / 监听器 → 文件节点）：
//
//	hello → helloack（回带落盘对象 key）
//	open{name,total} → openok{obj,total}
//	chunk{seq,off,data} → chunkok{off,received}
//	end → endok{obj,size}
//
// 两种传输的帧词汇完全一致，差别只在承载方式：HTTP 每请求一个包，
// WebSocket 每消息一个包。

// handleFSFrame 处理一次传输中的一个帧，返回应答帧与应答数据。
//
// 应答帧为 nil 表示本次没有应答（连接直接结束）。失败以错误帧回执，
// 原因不含任何凭据或密钥材料。
func (h *Handler) handleFSFrame(sess *fsSession, f *beacondp.FSFrame, data []byte, chunkSize int) (*beacondp.FSFrame, []byte) {
	if sess.Direction == pb.TransferDirection_TRANSFER_PULL {
		return h.handlePullFrame(sess, f, chunkSize)
	}
	return h.handlePushFrame(sess, f, data)
}

// handlePullFrame 处理拉取方向的帧。
func (h *Handler) handlePullFrame(sess *fsSession, f *beacondp.FSFrame, chunkSize int) (*beacondp.FSFrame, []byte) {
	switch f.Type {
	case beacondp.FSFrameGet:
		total := sess.Size
		if f.Offset >= total {
			// 已经取完：收尾并回结束帧。
			h.finishPull(sess)
			return &beacondp.FSFrame{Type: beacondp.FSFrameEnd, Total: total}, nil
		}
		if sess.reader == nil {
			r, err := h.Storage.NewReader(sess.Bucket, sess.ObjectKey)
			if err != nil {
				return errFrame("目标文件不存在或已删除"), nil
			}
			sess.reader = r
		}
		size := int64(chunkSize)
		if remain := total - f.Offset; remain < size {
			size = remain
		}
		buf := make([]byte, size)
		n, err := sess.reader.ReadAt(buf, f.Offset)
		if err != nil && err != io.EOF {
			h.log("/fileworker/pull", "读取对象错误！"+err.Error())
			return errFrame("读取对象失败"), nil
		}
		// 末片送达即视为取完：中转对象随即删除（存储文件分区取件不删源）。
		if f.Offset+int64(n) >= total {
			h.finishPull(sess)
		}
		return &beacondp.FSFrame{
			Type:   beacondp.FSFrameChunk,
			Offset: f.Offset,
			Length: int64(n),
			Total:  total,
		}, buf[:n]

	default:
		return errFrame("未知的帧类型：" + f.Type), nil
	}
}

// handlePushFrame 处理推送方向的帧。
func (h *Handler) handlePushFrame(sess *fsSession, f *beacondp.FSFrame, data []byte) (*beacondp.FSFrame, []byte) {
	switch f.Type {
	case beacondp.FSFrameOpen:
		if sess.writer == nil {
			w, err := h.Storage.NewWriter(sess.Bucket, sess.ObjectKey)
			if err != nil {
				h.log("/fileworker/push", "打开对象失败！"+err.Error())
				return errFrame("打开对象失败"), nil
			}
			sess.writer = w
		}
		if f.Name != "" {
			sess.Filename = f.Name
		}
		if f.Extra != "" {
			sess.extra = f.Extra
		}
		return &beacondp.FSFrame{
			Type:      beacondp.FSFrameOpenOK,
			ObjectKey: sess.ObjectKey,
			Total:     f.Total,
		}, nil

	case beacondp.FSFrameChunk:
		if sess.writer == nil {
			return errFrame("尚未打开传输"), nil
		}
		if _, err := sess.writer.WriteAt(data, f.Offset); err != nil {
			h.log("/fileworker/push", "写入对象错误！"+err.Error())
			return errFrame("写入对象失败"), nil
		}
		// 已收字节数按最大偏移推进：同一分片重传不会重复累加。
		if end := f.Offset + int64(len(data)); end > sess.received {
			sess.received = end
		}
		return &beacondp.FSFrame{
			Type:     beacondp.FSFrameChunkOK,
			Offset:   f.Offset,
			Received: sess.received,
		}, nil

	case beacondp.FSFrameEnd:
		return h.finishPush(sess), nil

	default:
		return errFrame("未知的帧类型：" + f.Type), nil
	}
}

// finishPull 收尾一次拉取：中转对象取完即删（存储文件分区取件不删源）。
//
// 幂等：末片送达与「已取完」两个路径都会调它，重复调用不报错。
func (h *Handler) finishPull(sess *fsSession) {
	if sess.pullDone {
		return
	}
	sess.pullDone = true
	sess.closeReader()
	if sess.Bucket == storage.BucketTemp {
		if err := h.Storage.Delete(sess.Bucket, sess.ObjectKey); err != nil {
			h.log("/fileworker/pull", "清理中转文件失败！"+err.Error())
		}
	}
}

// finishPush 收尾一次推送：截断到精确长度并登记元数据。
func (h *Handler) finishPush(sess *fsSession) *beacondp.FSFrame {
	if sess.writer != nil {
		if err := h.Storage.Truncate(sess.Bucket, sess.ObjectKey, sess.received); err != nil {
			h.log("/fileworker/push", "截断对象错误！"+err.Error())
		}
		sess.closeWriter()
	}
	if h.Uploaded != nil {
		h.Uploaded(UploadInfo{
			Filename: sess.Filename,
			Key:      sess.ObjectKey,
			SizeText: util.FormatFileSize(sess.received),
			Bucket:   sess.Bucket,
			Kind:     sess.MetaKind,
			Extra:    sess.extra,
		})
	}
	return &beacondp.FSFrame{
		Type:      beacondp.FSFrameEndOK,
		ObjectKey: sess.ObjectKey,
		Total:     sess.received,
	}
}
