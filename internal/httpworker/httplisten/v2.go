package httplisten

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"xuantong/internal/httpworker/lateral"
	"xuantong/pkg/model"
	"xuantong/sdk/beaconcrypto"
)

// 握手材料的两种长度布局：
//
//	老格式：[0x02][ts(8)][nonce(16)][key(32)][id(16)] —— 73 字节
//	新格式：老格式 + [payload_salt(16)][proof(32)] —— 121 字节
//
// "是不是新格式"完全由长度判定：监听器不需要额外的版本字段，后端与监听器
// 也不必为"加一个版本位"协商任何东西。其它长度一律拒绝——尾部被塞进多余
// 数据同样不予放行。
const (
	// handshakeBaseLen 是老格式握手材料的长度。
	handshakeBaseLen = 1 + 8 + 16 + 32 + 16
	// handshakeSaltLen 是载荷标识的字节长度（编译期随机生成的 16 字节）。
	handshakeSaltLen = 16
	// handshakeProofLen 是载荷证明的字节长度（HMAC-SHA256 的 32 字节）。
	handshakeProofLen = 32
	// handshakeProvenLen 是新格式握手材料的长度。
	handshakeProvenLen = handshakeBaseLen + handshakeSaltLen + handshakeProofLen
)

// Alive 处理控制面下标 0：RSA 握手阶段或主机信息上报阶段。
func (h *Handler) Alive(c *gin.Context) {
	if strings.EqualFold(c.GetHeader(h.Profile().Crypto.HandshakeHeader), "rsa") {
		h.handshake(c)
		return
	}
	h.alive(c)
}

// handshake 处理 RSA-OAEP 第一阶段，登记 pending 会话并返回 HMAC 证明。
//
// 顺序是这里的核心：载荷身份校验（证明 + 绑定）必须在建立任何会话之前完成——
// 证明不通过时既不写 pending、也不建主机条目、也不落任何状态。
func (h *Handler) handshake(c *gin.Context) {
	if h.RSAKey == nil {
		h.writeError(c, h.Profile().Response.StatusError, "listener not initialized")
		return
	}
	// 来源限流：必须在任何 RSA 运算之前。
	//
	// 私钥运算发生在解密握手材料时，成本与请求数成正比且不受认证保护。
	// 限流放在最前面，被限流的来源连一次私钥运算都驱动不了。
	if !h.HandshakeLimiter.Allow(c.ClientIP()) {
		h.writeError(c, h.Profile().Response.StatusError, "too many handshakes")
		return
	}
	id := h.beaconID(c)
	if id == "" {
		h.rejectHandshake(c, "missing beacon id", "", "", 0)
		return
	}
	idRaw, err := hex.DecodeString(id)
	if err != nil || len(idRaw) != 16 {
		h.rejectHandshake(c, "invalid beacon id", "", "", 0)
		return
	}
	dataField, err := h.readEnvelope(c)
	if err != nil {
		h.rejectHandshake(c, "bad envelope", "", "", 0)
		return
	}
	ct, err := h.Profile().Decode(dataField)
	if err != nil {
		h.rejectHandshake(c, "bad encoding", shortBeacon(id), "", 0)
		return
	}
	material, err := beaconcrypto.RSADecryptOAEP(h.RSAKey, ct)
	if err != nil {
		h.rejectHandshake(c, "bad handshake", "RSA 解密失败（密钥不匹配或报文损坏）", shortBeacon(id), 0)
		return
	}
	if len(material) < handshakeBaseLen || material[0] != 0x02 {
		h.rejectHandshake(c, "bad handshake", "握手材料格式不符", shortBeacon(id), 0)
		return
	}
	if len(material) != handshakeBaseLen && len(material) != handshakeProvenLen {
		h.rejectHandshake(c, "bad handshake", "握手材料长度不符", shortBeacon(id), 0)
		return
	}
	ts := int64(binary.BigEndian.Uint64(material[1:9]))
	nonce := material[9:25]
	key := material[25:57]
	gotID := material[57:73]
	if !bytes.Equal(gotID, idRaw) {
		h.rejectHandshake(c, "beacon id mismatch", "报文内标识与请求头不一致", shortBeacon(id), 0)
		return
	}
	skew := int64(h.Profile().Crypto.TimestampSkewSeconds)
	now := time.Now().Unix()
	if skew > 0 && (ts < now-skew || ts > now+skew) {
		diff := now - ts
		h.rejectHandshake(c, "stale handshake",
			fmt.Sprintf("时间戳越界：目标机比监听器%s %d 秒（允许 ±%d 秒），请先校正目标机时间",
				map[bool]string{true: "慢", false: "快"}[diff > 0], absInt64(diff), skew),
			shortBeacon(id), diff)
		return
	}
	// 握手报文防重放：登记本次握手用的 nonce。
	//
	// 时间戳窗口是 ±300 秒，抓到一份握手报文的人在这段时间内可以原样重放。
	// 重放本身拿不到会话密钥（那部分由 RSA 保护），但它能重置该标识的
	// pending 会话——把受害者已经建立的上线状态打回待确认，等于一次
	// 拒绝服务。登记 nonce 后，同一份报文第二次到达即被拒。
	//
	// 握手 nonce（材料里的 16 字节）与 alive 路径的 GCM nonce（密文前 12 字节）
	// 是两个不同的空间：前者由后端在握手时生成，后者逐帧变化，不会互相误伤。
	ttl := time.Duration(h.Profile().Crypto.ReplayTTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	if !h.Hosts.CheckNonce(id, hex.EncodeToString(nonce), ttl) {
		h.rejectHandshake(c, "replayed handshake", "握手报文防重放命中（同一 nonce 已用过）",
			shortBeacon(id), 0)
		return
	}
	// 载荷身份校验：必须在建立任何会话之前完成。
	if len(material) == handshakeProvenLen {
		salt := material[handshakeBaseLen : handshakeBaseLen+handshakeSaltLen]
		proof := material[handshakeBaseLen+handshakeSaltLen:]
		if !h.verifyPayloadProof(c.FullPath(), ts, nonce, idRaw, key, salt, proof) {
			h.rejectHandshake(c, "bad payload proof",
				"载荷证明不匹配：载荷由其它监听器/其它部署生成，或监听器秘密已更换",
				shortBeacon(id), 0)
			return
		}
		if !h.checkPayloadBinding(c.FullPath(), id, salt) {
			h.rejectHandshake(c, "payload binding conflict",
				"载荷标识已绑定其它主机标识（payload_bind=strict）", shortBeacon(id), 0)
			return
		}
		h.Hosts.MarkProofVerified(id)
	} else {
		// 老格式（无载荷证明）：required 模式拒绝，optional 模式放行但留痕。
		if h.proofRequired() {
			h.rejectHandshake(c, "payload proof required",
				"该载荷为旧格式（不带载荷证明），节点要求 proof=required", shortBeacon(id), 0)
			return
		}
		h.log(c.FullPath(), "接受无载荷证明的握手（payload_proof=optional）：主机标识 "+id)
	}
	// 该标识已有活跃会话却重新握手：可能是后端进程重启（正常），
	// 也可能是第三方冒充（异常）。两种情况都照常登记 pending——后端重启后
	// 需要靠新握手恢复；但要留痕，让操作员能看见。
	if h.Hosts.HasActive(id) {
		h.log(c.FullPath(), "已有活跃会话的主机标识被重新握手："+id)
	}
	h.Hosts.PutPending(id, key)
	proofMaterial := append([]byte("vb2-getlive"), material[1:9]...)
	proofMaterial = append(proofMaterial, nonce...)
	proofMaterial = append(proofMaterial, idRaw...)
	proof := beaconcrypto.HMACProof(key, proofMaterial)
	h.writeEnvelope(c, h.Profile().Response.StatusOK, h.Profile().Encode(proof), "ok")
}

// verifyPayloadProof 用监听器秘密重新派生载荷密钥并校验载荷证明。
//
// 证明覆盖本次握手的 ts、nonce、主机标识与会话密钥：抓包重放无效，
// 一份证明也不能拿去声明另一个主机身份。比较用常量时间实现。
func (h *Handler) verifyPayloadProof(path string, ts int64, nonce, idRaw, key, salt, proof []byte) bool {
	if len(h.PayloadSecret) == 0 {
		h.log(path, "监听器秘密缺失，无法校验载荷证明：主机标识 "+hex.EncodeToString(idRaw))
		return false
	}
	payloadKey := beaconcrypto.DerivePayloadKey(h.PayloadSecret, salt)
	material := beaconcrypto.PayloadProofMaterial(ts, nonce, idRaw, key)
	if beaconcrypto.VerifyPayloadProof(payloadKey, material, proof) {
		return true
	}
	h.log(path, "载荷证明校验失败：主机标识 "+hex.EncodeToString(idRaw)+
		" 载荷标识 "+shortSalt(salt))
	return false
}

// checkPayloadBinding 按绑定策略处理「载荷标识 → 主机标识」的绑定。
// 返回 false 表示本次握手必须被拒绝。
//
// 宽松策略（缺省）下同一载荷标识可以对应多个主机标识——保留"一份载荷投放
// 多台"的运维习惯，绑定只作溯源记录；严格策略下换主机标识的握手被拒绝，
// 且既有绑定绝不被改写。
func (h *Handler) checkPayloadBinding(path, beaconID string, salt []byte) bool {
	if h.DB == nil {
		// 拿不到绑定存储就没有判据：严格策略下不放行。
		if h.bindStrict() {
			h.log(path, "绑定存储不可用，严格绑定策略下拒绝握手：主机标识 "+beaconID)
			return false
		}
		h.log(path, "绑定存储不可用，跳过载荷标识绑定检查：主机标识 "+beaconID)
		return true
	}
	saltHex := hex.EncodeToString(salt)
	conflict, err := model.BindPayloadSalt(h.DB, saltHex, beaconID, time.Now().Unix())
	if err != nil {
		h.log(path, "载荷标识绑定写入失败："+err.Error())
		// 写不进去不等于冲突，但严格策略需要这份判据：拿不到就不放行。
		if h.bindStrict() {
			return false
		}
		return true
	}
	if !conflict {
		return true
	}
	if h.bindStrict() {
		h.log(path, "载荷标识绑定冲突（strict），拒绝握手：载荷标识 "+shortSaltHex(saltHex)+
			" 主机标识 "+beaconID)
		return false
	}
	h.log(path, "载荷标识绑定冲突（loose），仅记录不拒绝：载荷标识 "+shortSaltHex(saltHex)+
		" 主机标识 "+beaconID)
	return true
}

// shortSalt 返回载荷标识的十六进制短形式（只用于日志与告警）。
func shortSalt(salt []byte) string {
	return shortSaltHex(hex.EncodeToString(salt))
}

// shortSaltHex 截断十六进制串：日志里只需要能对上产物元数据的短标识，
// 不必把整串载荷标识铺开。
func shortSaltHex(s string) string {
	const keep = 16
	if len(s) <= keep {
		return s
	}
	return s[:keep]
}

// alive 处理第二阶段：用会话密钥解开主机信息并落库。
//
// 顺序是这里的核心：先用候选密钥把上线载荷解封、并通过时间戳与 nonce 校验，
// 校验通过之后才允许把待确认会话提升为活跃会话。已有活跃会话时，活跃会话不被
// 顶替——即使待确认密钥能把载荷解开，也按"会话失效"拒绝，让后端重新握手。
func (h *Handler) alive(c *gin.Context) {
	id := h.beaconID(c)
	if id == "" {
		h.invalidSession(c)
		return
	}
	// 请求体只能读一次：先把密文读出来，再依次试候选密钥。
	blob, err := h.readSealedBlob(c)
	if err != nil {
		h.writeError(c, h.Profile().Response.StatusError, "bad payload")
		h.log(c.FullPath(), "上线载荷读取失败："+err.Error())
		return
	}
	activeKey, hasActive := h.Hosts.ActiveKey(id)
	pendingKey, hasPending := h.Hosts.PendingKey(id)
	if !hasActive && !hasPending {
		h.invalidSession(c)
		return
	}

	var key []byte
	var data json.RawMessage
	if hasActive {
		opened, err := h.openSealed(blob, activeKey, "alive", id)
		switch {
		case err == nil:
			key, data = activeKey, opened
		case errors.Is(err, ErrReplay):
			// 时间戳越界或 nonce 重放：换密钥重试也不会通过。
			h.writeError(c, h.Profile().Response.StatusError, "replayed payload")
			h.log(c.FullPath(), "上线载荷校验失败："+err.Error())
			return
		default:
			h.log(c.FullPath(), "活跃会话密钥解封失败，改试待确认会话："+err.Error())
		}
	}
	if data == nil && hasPending {
		opened, err := h.openSealed(blob, pendingKey, "alive", id)
		switch {
		case err == nil:
			if hasActive {
				// 活跃会话存在：待确认会话不得顶替它。回会话失效，后端会重新握手，
				// 旧会话按存活期到期后自然恢复。
				h.log(c.FullPath(), "已有活跃会话的主机标识重新握手，待确认会话不予提升："+id)
				h.invalidSession(c)
				return
			}
			key, data = pendingKey, opened
		case errors.Is(err, ErrReplay):
			h.writeError(c, h.Profile().Response.StatusError, "replayed payload")
			h.log(c.FullPath(), "上线载荷校验失败："+err.Error())
			return
		default:
			h.log(c.FullPath(), "上线载荷校验失败："+err.Error())
		}
	}
	if data == nil {
		h.writeError(c, h.Profile().Response.StatusError, "bad payload")
		return
	}

	var info model.HostInfo
	if err := json.Unmarshal(data, &info); err != nil {
		h.writeError(c, h.Profile().Response.StatusError, "bad host info")
		return
	}
	if info.BeaconId != "" && info.BeaconId != id {
		h.writeError(c, h.Profile().Response.StatusError, "beacon id mismatch")
		return
	}
	if info.Hostname == "" && info.Username == "" {
		h.writeError(c, h.Profile().Response.StatusError, "empty host info")
		return
	}
	now := time.Now().Unix()
	info.Id = id
	info.BeaconId = ""
	info.AliveTime = now
	info.RemoteIp = c.RemoteIP()
	if info.SleepTime == "" {
		info.SleepTime = strconv.Itoa(h.Profile().Scheduler.SleepSeconds)
	}
	if h.Profile().Crypto.PersistSession {
		info.SessionKey = hex.EncodeToString(key)
	} else {
		info.SessionKey = ""
	}
	// 横向链路：从虚拟连接上下文取 link_id，由节点按链路台账写入元数据；
	// 后门自报的字段不可信，一律覆盖。
	if h.Lateral != nil {
		if linkID, ok := lateral.LinkIDFromContext(c.Request.Context()); ok {
			if err := h.Lateral.ApplyHost(&info, linkID); err != nil {
				h.log(c.FullPath(), "横向链路绑定失败："+err.Error())
				h.writeError(c, h.Profile().Response.StatusError, "lateral bind failed")
				return
			}
		}
	}

	var existing model.HostInfo
	err = h.DB.Where("id=?", id).First(&existing).Error
	switch {
	case err == gorm.ErrRecordNotFound:
		// 新主机：先确认台账里还有位置，放不下就拒绝建行（也不建会话）。
		if !h.reserveHostSlot() {
			h.log(c.FullPath(), "受控主机台账已达容量上限，拒绝为新主机建行："+id)
			h.writeError(c, h.Profile().Response.StatusError, "host ledger full")
			return
		}
		if err := h.DB.Create(&info).Error; err != nil {
			h.log(c.FullPath(), "写入上线主机信息错误！"+err.Error())
			h.writeError(c, h.Profile().Response.StatusError, "db write failed")
			return
		}
	case err != nil:
		h.log(c.FullPath(), "查询主机信息错误！"+err.Error())
		h.writeError(c, h.Profile().Response.StatusError, "db query failed")
		return
	default:
		updates := map[string]interface{}{
			"hostname": info.Hostname, "username": info.Username,
			"os_version": info.OsVersion, "os_type": info.OsType, "cpu": info.Cpu,
			"local_ip": info.LocalIp, "remote_ip": info.RemoteIp,
			"code_type": info.CodeType, "sleep_time": info.SleepTime,
			"alive_time": info.AliveTime, "remark": existing.Remark,
			"caps": info.Caps, "jitter_percent": info.JitterPercent,
			"session_key": info.SessionKey, "lateral_json": info.LateralJSON,
		}
		if info.CurrentProcess != "" {
			updates["current_process"] = info.CurrentProcess
		}
		if err := h.DB.Model(&model.HostInfo{}).Where("id=?", id).Updates(updates).Error; err != nil {
			h.log(c.FullPath(), "更新上线主机信息错误！"+err.Error())
			h.writeError(c, h.Profile().Response.StatusError, "db update failed")
			return
		}
	}

	// 载荷校验通过、主机信息也落库之后，才谈得上"把会话变成活跃"。
	if hasActive {
		h.Hosts.Touch(id)
	} else {
		sleep := h.Profile().Scheduler.SleepSeconds
		if sec, err := strconv.Atoi(strings.TrimSpace(info.SleepTime)); err == nil && sec >= 0 {
			sleep = sec
		}
		h.Hosts.PromoteSession(id, key, sleep, info.JitterPercent)
	}

	sealed, err := h.sealResponse("alive", id, key, nil)
	if err != nil {
		h.writeError(c, h.Profile().Response.StatusError, "seal failed")
		return
	}
	h.writeEnvelope(c, h.Profile().Response.StatusOK, sealed, "ok")
}

// reserveHostSlot 为新的受控主机在台账里腾位。
//
// 台账有容量上限：到限后先清理最久未上线的离线主机行（在线行不动），
// 清理后仍然放不下就返回 false——此时拒绝建行，且不会为该标识创建会话。
func (h *Handler) reserveHostSlot() bool {
	if h.MaxHosts <= 0 || h.DB == nil {
		return true
	}
	var count int64
	if err := h.DB.Model(&model.HostInfo{}).Count(&count).Error; err != nil {
		// 统计失败不阻塞上线：容量治理是保护措施，不是准入条件。
		return true
	}
	if count < int64(h.MaxHosts) {
		return true
	}
	// 单次清理量取上限的一成，避免长事务。
	batch := h.MaxHosts / 10
	if batch < 1 {
		batch = 1
	}
	removed, err := model.PruneOfflineHosts(h.DB, true, batch)
	if err != nil {
		h.log("hostmgr", "清理离线主机行失败："+err.Error())
		return true
	}
	if removed > 0 {
		h.log("hostmgr", "受控主机台账达到上限 "+strconv.Itoa(h.MaxHosts)+
			"，已清理 "+strconv.FormatInt(removed, 10)+" 条最久未上线的离线主机行")
	}
	if err := h.DB.Model(&model.HostInfo{}).Count(&count).Error; err != nil {
		return true
	}
	return count < int64(h.MaxHosts)
}
