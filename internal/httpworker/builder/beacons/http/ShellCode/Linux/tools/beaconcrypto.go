package tools

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"
	"fmt"
)

// SealGCM 用 AES-GCM 密封明文，返回 nonce(12)||ciphertext。
func SealGCM(key, plaintext, aad []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plaintext, aad), nil
}

// OpenGCM 打开 nonce(12)||ciphertext。
func OpenGCM(key, blob, aad []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(blob) < gcm.NonceSize() {
		return nil, fmt.Errorf("密文过短")
	}
	nonce, ciphertext := blob[:gcm.NonceSize()], blob[gcm.NonceSize():]
	return gcm.Open(nil, nonce, ciphertext, aad)
}

// RSAEncryptOAEP 用 PKIX 公钥 PEM 加密。
func RSAEncryptOAEP(pubPEM string, data []byte) ([]byte, error) {
	block, _ := pem.Decode([]byte(pubPEM))
	if block == nil {
		return nil, fmt.Errorf("公钥不是 PEM")
	}
	pubAny, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	pub, ok := pubAny.(*rsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("公钥不是 RSA")
	}
	return rsa.EncryptOAEP(sha256.New(), rand.Reader, pub, data, nil)
}

// HMACProof 返回 HMAC-SHA256(key, material)。
func HMACProof(key, material []byte) []byte {
	m := hmac.New(sha256.New, key)
	_, _ = m.Write(material)
	return m.Sum(nil)
}

// VerifyHMAC 常量时间比较 HMAC。
func VerifyHMAC(key, material, proof []byte) bool {
	return hmac.Equal(HMACProof(key, material), proof)
}

// PadFrame 在明文前加 2 字节大端随机填充长度与随机字节。maxBytes<=0 时原样返回。
func PadFrame(plain []byte, maxBytes int) ([]byte, error) {
	if maxBytes <= 0 {
		return plain, nil
	}
	buf := make([]byte, 2)
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}
	padLen := int(binary.BigEndian.Uint16(buf)) % (maxBytes + 1)
	pad := make([]byte, padLen)
	if padLen > 0 {
		if _, err := rand.Read(pad); err != nil {
			return nil, err
		}
	}
	out := make([]byte, 2+padLen+len(plain))
	binary.BigEndian.PutUint16(out[:2], uint16(padLen))
	copy(out[2:], pad)
	copy(out[2+padLen:], plain)
	return out, nil
}

// UnpadFrame 剥离 PadFrame 的帧头。
func UnpadFrame(framed []byte, maxBytes int) ([]byte, error) {
	if maxBytes <= 0 {
		return framed, nil
	}
	if len(framed) < 2 {
		return nil, fmt.Errorf("padding 帧过短")
	}
	padLen := int(binary.BigEndian.Uint16(framed[:2]))
	if padLen > maxBytes || 2+padLen > len(framed) {
		return nil, fmt.Errorf("padding 长度非法")
	}
	return framed[2+padLen:], nil
}

// SHA256Hex 返回 SHA-256 十六进制串。
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// RandomHex 生成 n 字节十六进制随机串。
func RandomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// PayloadProofDomain 是载荷证明的域分隔前缀。
//
// 与控制面已有的 "vb2-getlive"（监听器回给后端的握手证明）分开，
// 避免两个用途的证明被互相套用。
const PayloadProofDomain = "vb2-payload"

// PayloadProofMaterial 组装载荷证明的覆盖材料。
//
// 覆盖本次握手的全部关键量：时间戳与 nonce 让证明只能用于这一次握手，
// 主机标识让一份证明不能拿去声明另一个主机身份，会话密钥让抓到的证明
// 无法配自己的会话密钥。
//
// 与 pkg/beaconcrypto 的同名函数保持一致（后门侧与监听器侧必须算出同一份证明）。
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

// PayloadProof 计算载荷证明（HMAC-SHA256）。
func PayloadProof(payloadKey, material []byte) []byte {
	m := hmac.New(sha256.New, payloadKey)
	_, _ = m.Write(material)
	return m.Sum(nil)
}
