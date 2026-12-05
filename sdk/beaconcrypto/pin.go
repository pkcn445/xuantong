package beaconcrypto

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"os"
)

// PinFromCertFile 读取 PEM 证书并返回 SPKI SHA-256 十六进制 pin。
func PinFromCertFile(certFile string) (string, error) {
	data, err := os.ReadFile(certFile)
	if err != nil {
		return "", err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return "", fmt.Errorf("证书不是 PEM")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return "", err
	}
	return PinFromCertificate(cert), nil
}

// PinFromCertificate 返回叶证书 SPKI SHA-256 十六进制 pin。
func PinFromCertificate(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(sum[:])
}

// ParsePin 解析 64 位十六进制 pin。
func ParsePin(s string) ([]byte, error) {
	if len(s) != 64 {
		return nil, fmt.Errorf("pin 必须是 64 位十六进制")
	}
	out, err := hex.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("pin 含非十六进制字符")
	}
	return out, nil
}

// VerifyPin 比较证书 SPKI 与期望 pin。
func VerifyPin(cert *x509.Certificate, pinHex string) error {
	want, err := ParsePin(pinHex)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	if len(want) != len(sum) {
		return fmt.Errorf("pin 长度不匹配")
	}
	diff := byte(0)
	for i := range sum {
		diff |= sum[i] ^ want[i]
	}
	if diff != 0 {
		return fmt.Errorf("证书 SPKI pin 不匹配")
	}
	return nil
}
