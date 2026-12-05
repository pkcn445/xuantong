package beaconapi

import (
	"time"

	"xuantong/internal/fileworker/transfer"
	"xuantong/pkg/beacondp"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/util"
)

// 凭据握手：被控端 ↔ 文件节点。
//
// 凭据由文件节点铸造、只存节点内存，形态是 32 位十六进制（解码后 16 字节，
// 正好是 AES-128 的密钥长度）。被控端把凭据当加密密钥加密握手首帧，文件节点
// 拿内存里的每一把候选凭据逐个试解——解出的明文里魔数与凭据指纹同时匹配者
// 即为本次连接的凭据。命中即消费该凭据（单次），并签发一次性会话密钥：
// 后续数据帧一律用会话密钥加密，凭据不再参与。
//
// 两个要点：
//   - 凭据本体从不出现在明文通道上（嗅探者拿到密文也解不开，也没有指纹可用）；
//   - 凭据的价值止于握手那一刻——它已经在任务内容里出现过，握手后即失效。
//
// 握手帧与数据帧都用认证加密格式密封（AES-128-GCM），没有降级协商：
// 附加认证数据在握手阶段不含会话标识（此时会话尚未产生），应答帧因此也能
// 用同一格式——不必为绕开 AAD 绑定而退回无认证的旧格式。

const (
	// CredSessionTTL 是一次数据面会话的存活时长。
	//
	// 会话密钥只在传输期间有意义，传完即销毁；这里给一个宽松的上限兜底。
	CredSessionTTL = 10 * time.Minute
)

// CredSession 是一次数据面会话：会话标识、会话密钥与本次传输的绑定。
type CredSession struct {
	ID        string
	Key       []byte // 16 字节会话密钥（节点独立随机生成，不可由凭据推导）
	Direction pb.TransferDirection
	Bucket    string
	ObjectKey string
	Filename  string
	// MetaKind 是传输完成后要登记的元数据类别（pb.FileMetaKind）。
	// FILE_META_UNSPECIFIED 表示不登记（shellcode 常驻载荷即如此）。
	MetaKind pb.FileMetaKind
	// Size 是本次传输的总字节数（拉取方向在握手应答里回带给被控端）。
	Size      int64
	ExpiresAt time.Time
	// prepareErr 记录会话准备阶段的失败原因（对象不存在等）。
	prepareErr string
}

// acceptHelloFS 试解握手首帧：命中则消费凭据并签发会话。
//
// 返回值依次是会话、命中凭据的原始密钥（用于加密握手应答）与失败原因
// （原因不含任何凭据或会话密钥材料）。
func (h *Handler) acceptHelloFS(pkt []byte) (*fsSession, []byte, string) {
	for _, candidate := range h.Transfers.Candidates() {
		key, ok := beacondp.FSKey(candidate)
		if !ok {
			continue
		}
		frame, _, err := openFS(pkt, key, sessionAAD(beacondp.FSRequest, ""))
		if err != nil {
			// 认证失败即不是这把凭据：换下一把继续试。
			continue
		}
		if frame.Type != beacondp.FSFrameHello || frame.Magic != beacondp.FSMagic {
			continue
		}
		// 指纹必须与该候选凭据对得上：把「能解出帧」收紧为
		//「这把凭据就是本次连接的凭据」。
		if frame.Fingerprint != beacondp.FSFingerprint(candidate) {
			continue
		}
		dir, ok := transferDirectionOf(frame.Op)
		if !ok {
			return nil, nil, "未知的传输方向"
		}
		g, ok := h.Transfers.Claim(candidate, dir)
		if !ok {
			// 命中了指纹但凭据已被消费/过期：单次使用语义，拒绝。
			return nil, nil, "凭据无效或已使用"
		}
		// 纵深防御：即便授权环节放行了不该被控端拉取的分区，数据面也拒绝。
		if dir == pb.TransferDirection_TRANSFER_PULL && !pullBucketAllowed(g.Bucket) {
			return nil, nil, "该分区不开放被控端拉取"
		}
		// 推送方向同理：只允许落回传分区与两个产物分区。
		if dir == pb.TransferDirection_TRANSFER_PUSH && !pushBucketAllowed(g.Bucket) {
			return nil, nil, "该分区不开放推送"
		}
		sess := h.newSession(g)
		if !h.prepareSession(sess) {
			return nil, nil, sess.prepareErr
		}
		return sess, key, ""
	}
	return nil, nil, "凭据无效或已使用"
}

// prepareSession 按方向补齐会话的传输参数。
//
// 拉取方向：确认对象存在并取回总长度（握手应答要回带，被控端据此判断何时收完）。
// 推送方向：对象 key 由服务端定死——凭据绑了固定 key 就用它（常驻载荷按 key
// 直取），没绑则服务端生成一个。
func (h *Handler) prepareSession(sess *fsSession) bool {
	switch sess.Direction {
	case pb.TransferDirection_TRANSFER_PULL:
		st, err := h.Storage.Stat(sess.Bucket, sess.ObjectKey)
		if err != nil {
			sess.prepareErr = "目标文件不存在或已删除"
			return false
		}
		sess.Size = st.Size
		if sess.Filename == "" {
			sess.Filename = st.Filename
		}
	case pb.TransferDirection_TRANSFER_PUSH:
		if sess.ObjectKey == "" {
			sess.ObjectKey = util.CreateUUID()
		}
	}
	return true
}

// newSession 为一次已授权的传输签发会话密钥与会话标识。
//
// 会话密钥是 16 字节随机密钥（AES-128 的密钥长度），由节点独立生成，
// 不与凭据相同、也不可由凭据推导。
func (h *Handler) newSession(g *transfer.Grant) *fsSession {
	return &fsSession{
		CredSession: &CredSession{
			ID:        util.RandomHex(16),
			Key:       []byte(util.RandomKey(16)),
			Direction: g.Direction,
			Bucket:    g.Bucket,
			ObjectKey: g.ObjectKey,
			Filename:  g.Filename,
			MetaKind:  g.MetaKind,
			ExpiresAt: time.Now().Add(CredSessionTTL),
		},
	}
}
