// Package beaconcrypto 实现控制面 v2 的密码学原语：RSA-OAEP 握手、
// AES-256-GCM 载荷、SPKI pin 与十六进制随机数。
//
// 模板树中的 tools/beaconcrypto.go 是这些原语的 Beacon 侧副本，两边的
// 线格式必须保持一致：GCM 输出 nonce(12)||ciphertext，RSA 使用 OAEP-SHA256，
// padding 帧为 2 字节大端长度 + 随机字节 + 明文。
package beaconcrypto

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
)

// EnsureRSA 加载或生成 RSA 私钥（PKCS#8 PEM，0600）。
// 文件存在但无法解析时返回错误，绝不静默重新生成。
func EnsureRSA(path string, bits int) (*rsa.PrivateKey, error) {
	if path == "" {
		return nil, fmt.Errorf("RSA 私钥路径为空")
	}
	if bits == 0 {
		bits = 2048
	}
	data, err := os.ReadFile(path)
	if err == nil {
		key, perr := parseRSAPrivateKey(data)
		if perr != nil {
			return nil, fmt.Errorf("解析 RSA 私钥 %s 失败：%w", path, perr)
		}
		if key.N.BitLen() != bits {
			return nil, fmt.Errorf("RSA 私钥位数 %d 与配置 %d 不一致", key.N.BitLen(), bits)
		}
		return key, nil
	}
	if !os.IsNotExist(err) {
		return nil, err
	}
	key, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, err
		}
	}
	block := &pem.Block{Type: "PRIVATE KEY", Bytes: der}
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0600); err != nil {
		return nil, err
	}
	return key, nil
}

func parseRSAPrivateKey(data []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("不是 PEM 私钥")
	}
	if key, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		rsaKey, ok := key.(*rsa.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("私钥不是 RSA")
		}
		return rsaKey, nil
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	return nil, fmt.Errorf("不支持的私钥格式")
}

// PublicKeyPEM 返回 PKIX 公钥 PEM。
func PublicKeyPEM(pub *rsa.PublicKey) (string, error) {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), nil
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

// RSADecryptOAEP 解密 OAEP-SHA256 密文。
func RSADecryptOAEP(priv *rsa.PrivateKey, data []byte) ([]byte, error) {
	return rsa.DecryptOAEP(sha256.New(), rand.Reader, priv, data, nil)
}

// RandomHex 生成 n 字节的十六进制随机串。
func RandomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
