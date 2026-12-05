package beaconcrypto

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
)

// PayloadProofDomain 是载荷证明的域分隔前缀。
//
// 与控制面已有的 "vb2-getlive"（监听器回给后端的握手证明）分开，
// 避免两个用途的证明被互相套用。
const PayloadProofDomain = "vb2-payload"

// DerivePayloadKey 由监听器秘密与载荷标识派生载荷密钥。
//
// 载荷标识（payload_salt）是编译期生成的一次性随机值；监听器秘密只保存在
// 监听器本地。二者都不进载荷——载荷里只有派生出的载荷密钥。
func DerivePayloadKey(secret, salt []byte) []byte {
	m := hmac.New(sha256.New, secret)
	_, _ = m.Write(salt)
	return m.Sum(nil)
}

// PayloadProofMaterial 组装载荷证明的覆盖材料。
//
// 覆盖本次握手的全部关键量：时间戳与 nonce 让证明只能用于这一次握手，
// 主机标识让一份证明不能拿去声明另一个主机身份，会话密钥让抓到的证明
// 无法配自己的会话密钥。
func PayloadProofMaterial(ts int64, nonce, beaconID, sessionKey []byte) []byte {
	buf := make([]byte, 0, len(PayloadProofDomain)+8+len(nonce)+len(beaconID)+len(sessionKey))
	buf = append(buf, PayloadProofDomain...)
	var tsBuf [8]byte
	binary.BigEndian.PutUint64(tsBuf[:], uint64(ts))
	buf = append(buf, tsBuf[:]...)
	buf = append(buf, nonce...)
	buf = append(buf, beaconID...)
	buf = append(buf, sessionKey...)
	return buf
}

// PayloadProof 计算载荷证明。
func PayloadProof(payloadKey, material []byte) []byte {
	m := hmac.New(sha256.New, payloadKey)
	_, _ = m.Write(material)
	return m.Sum(nil)
}

// VerifyPayloadProof 常量时间校验载荷证明。
func VerifyPayloadProof(payloadKey, material, proof []byte) bool {
	return hmac.Equal(PayloadProof(payloadKey, material), proof)
}
