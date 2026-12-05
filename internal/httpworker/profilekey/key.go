// Package profilekey 准备控制面 v2 所需的 RSA 私钥/公钥与 TLS pin。
//
// `--init` 不会调用本包；只有正常启动才生成/加载密钥材料。
package profilekey

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"

	"xuantong/sdk/beaconcrypto"
)

// Material 是控制面启动所需的密钥材料。
type Material struct {
	RSA          *rsa.PrivateKey
	RSAPublicPEM string
	TLSEnabled   bool
	TLSPin       string
	CertFile     string
	KeyFile      string
}

// Prepare 加载/生成 RSA 私钥，并按需解析 TLS 证书与 SPKI pin。
//
// certFile/keyFile 为空时回退 fallbackCert/fallbackKey（pbrpc 自签证书）。
// 显式 pin 与证书不匹配时返回错误，绝不静默生成会连不上的载荷。
func Prepare(rsaPath string, bits int, tlsEnabled bool, certFile, keyFile, pin, fallbackCert, fallbackKey string) (*Material, error) {
	key, err := beaconcrypto.EnsureRSA(rsaPath, bits)
	if err != nil {
		return nil, err
	}
	pubPEM, err := beaconcrypto.PublicKeyPEM(&key.PublicKey)
	if err != nil {
		return nil, err
	}
	m := &Material{RSA: key, RSAPublicPEM: pubPEM, TLSEnabled: tlsEnabled}
	if !tlsEnabled {
		return m, nil
	}
	if certFile == "" {
		certFile = fallbackCert
	}
	if keyFile == "" {
		keyFile = fallbackKey
	}
	if certFile == "" || keyFile == "" {
		return nil, fmt.Errorf("TLS 已启用但缺少证书/私钥文件")
	}
	data, err := os.ReadFile(certFile)
	if err != nil {
		return nil, fmt.Errorf("读取 TLS 证书失败：%w", err)
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("TLS 证书不是 PEM")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("解析 TLS 证书失败：%w", err)
	}
	computed := beaconcrypto.PinFromCertificate(cert)
	if pin == "" {
		pin = computed
	} else if err := beaconcrypto.VerifyPin(cert, pin); err != nil {
		return nil, fmt.Errorf("profile.tls.pin_sha256 与证书不匹配：%w", err)
	}
	m.TLSPin = pin
	m.CertFile = certFile
	m.KeyFile = keyFile
	return m, nil
}
