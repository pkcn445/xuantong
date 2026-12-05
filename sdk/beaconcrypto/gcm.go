package beaconcrypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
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

// OpenGCM 打开 nonce(12)||ciphertext；失败返回错误，绝不 panic。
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

// UnpadFrame 剥离 PadFrame 的帧头。maxBytes<=0 时原样返回。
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

// Encode 按 profile 编码输出字符串。
func Encode(data []byte, encoding string) string {
	switch encoding {
	case "hex":
		return hex.EncodeToString(data)
	case "base64url":
		return base64.RawURLEncoding.EncodeToString(data)
	default:
		return base64.StdEncoding.EncodeToString(data)
	}
}

// Decode 解析 profile 编码；非法输入返回错误。
func Decode(s, encoding string) ([]byte, error) {
	switch encoding {
	case "hex":
		return hex.DecodeString(s)
	case "base64url":
		return base64.RawURLEncoding.DecodeString(s)
	default:
		return base64.StdEncoding.DecodeString(s)
	}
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

// SHA256Hex 返回数据的 SHA-256 十六进制串。
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
