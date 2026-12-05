package util

import (
	"crypto/rand"
	"encoding/hex"
	"math/big"
)

// keyAlphabet 是随机串的字符表：去掉了容易混淆的 0/O/1/l/I。
const keyAlphabet = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// RandomKey 生成 n 位随机字符串（crypto/rand）。
// 用于端点首启自举时生成后门通讯密钥与节点接入密钥。
func RandomKey(n int) string {
	buf := make([]byte, n)
	max := big.NewInt(int64(len(keyAlphabet)))
	for i := range buf {
		v, err := rand.Int(rand.Reader, max)
		if err != nil {
			// crypto/rand 不可用属于系统级故障，退化为固定字符会削弱安全性，
			// 这里直接 panic 以免悄悄生成弱密钥。
			panic("生成随机密钥失败：" + err.Error())
		}
		buf[i] = keyAlphabet[v.Int64()]
	}
	return string(buf)
}

// RandomHex 生成 n 字节随机数的十六进制文本（2n 个字符，crypto/rand）。
// 用于需要「原始字节以文本承载」的部署密钥（如数据面会话密钥的派生秘密
// 凭据）：十六进制避免转义歧义，长度也能让「配错了」被立即识别。
func RandomHex(n int) string {
	if n <= 0 {
		return ""
	}
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		// 与 RandomKey 同理：随机源不可用是系统级故障，不能退化成弱密钥。
		panic("生成随机密钥失败：" + err.Error())
	}
	return hex.EncodeToString(buf)
}
