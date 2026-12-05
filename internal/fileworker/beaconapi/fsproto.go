package beaconapi

import (
	"encoding/hex"

	"xuantong/internal/fileworker/storage"
	"xuantong/pkg/beacondp"
	"xuantong/pkg/crypto"
	pb "xuantong/sdk/proto"
)

// 文件面协议的服务端侧封装。
//
// 帧格式与常量由 pkg/beacondp 提供（事实来源），四棵后门模板树各存一份
// 逐字节一致的副本（tools/fsproto.go），由 builder 的 parity 测试守护。
// 本文件只做两件事：把加密原语绑定到协议上，以及维护一次传输的服务端状态。

// sealFS 封装一帧：文件面只用认证加密格式（AES-128-GCM），没有降级协商。
func sealFS(f *beacondp.FSFrame, data []byte, key []byte, aad string) ([]byte, error) {
	return beacondp.EncodeFrame(f, data, key, aad, crypto.SealV3Raw)
}

// openFS 解封一帧。
func openFS(pkt []byte, key []byte, aad string) (*beacondp.FSFrame, []byte, error) {
	return beacondp.DecodeFrame(pkt, key, aad, crypto.OpenV3Raw)
}

// fsSession 是一次数据面传输的服务端状态。
//
// 凭据握手通过后建立，此后所有帧都以会话密钥加密、会话标识参与认证。
type fsSession struct {
	*CredSession

	// writer 是推送方向的落盘句柄（拉取方向为 nil）。
	writer storage.Writer
	// reader 是拉取方向的读取句柄（推送方向为 nil）。
	reader storage.Reader
	// received 是推送方向已落盘的最大偏移（不含长度）：重传不重复累加，
	// 传输结束时按它截断对象到精确长度。
	received int64
	// extra 是推送方向随 open 帧带来的元数据附加字段（产物：operator|arch|payload_salt）。
	extra string
	// pullDone 标记拉取方向已收尾（避免重复删除中转对象）。
	pullDone bool
}

// closeWriter 关闭推送方向的落盘句柄。
func (s *fsSession) closeWriter() {
	if s.writer != nil {
		_ = s.writer.Close()
		s.writer = nil
	}
}

// closeReader 关闭拉取方向的读取句柄。
func (s *fsSession) closeReader() {
	if s.reader != nil {
		_ = s.reader.Close()
		s.reader = nil
	}
}

// helloAckFrame 构造握手应答帧：回带会话标识、会话密钥、对象 key 与总长度。
//
// 应答以**凭据**加密（会话密钥此刻还没确立）：帧的附加认证数据里不含会话
// 标识，因此认证加密格式可以照常用——不需要为绕开 AAD 绑定而退回旧格式。
func helloAckFrame(s *CredSession) *beacondp.FSFrame {
	return &beacondp.FSFrame{
		Type:      beacondp.FSFrameHelloAck,
		Session:   s.ID,
		Key:       hex.EncodeToString(s.Key),
		ObjectKey: s.ObjectKey,
		Total:     s.Size,
		Name:      s.Filename,
	}
}

// errFrame 构造错误回执帧：原因不含任何凭据或密钥材料。
func errFrame(reason string) *beacondp.FSFrame {
	return &beacondp.FSFrame{Type: beacondp.FSFrameErr, Error: reason}
}

// sessionAAD 返回该会话的数据帧附加认证数据。
//
// 方向区分请求与应答，会话标识区分不同传输——同一把会话密钥下不同方向、
// 不同会话的帧互不接受。
func sessionAAD(direction, sessionID string) string {
	return beacondp.FSAAD(direction, sessionID)
}

// pullBucketAllowed 是被控端拉取方向允许的分区白名单。
//
// 中转分区（取完即删）、存储文件分区（取件不删源）、插件分区与 shellcode
// 产物分区。回传分区、后门产物分区与凭据分区不开放给被控端——凭据本只经
// 控制面 RPC 读写，被控端永远触不到凭据。
func pullBucketAllowed(bucket string) bool {
	return bucket == storage.BucketTemp || bucket == storage.BucketFile ||
		bucket == storage.BucketPlugin || bucket == storage.BucketShellcode
}

// pushBucketAllowed 是推送方向允许落盘的分区白名单：
// 回传分区（被控端回传）、后门产物分区、shellcode 常驻分区（产物推送），
// 以及中转分区（注入载荷按本次请求独立 key 中转，被控端取走后即删）。
// 凭据分区不开放——被控端不能往凭据本里写东西。
func pushBucketAllowed(bucket string) bool {
	return bucket == storage.BucketSync || bucket == storage.BucketTrojan ||
		bucket == storage.BucketShellcode || bucket == storage.BucketTemp
}

// transferDirectionOf 把协议里的操作名映射成授权方向。
func transferDirectionOf(op string) (pb.TransferDirection, bool) {
	switch op {
	case beacondp.FSOpPull:
		return pb.TransferDirection_TRANSFER_PULL, true
	case beacondp.FSOpPush:
		return pb.TransferDirection_TRANSFER_PUSH, true
	default:
		return pb.TransferDirection_TRANSFER_UNSPECIFIED, false
	}
}
