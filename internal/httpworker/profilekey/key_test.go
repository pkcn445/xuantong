package profilekey

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"xuantong/sdk/beaconcrypto"
)

func TestPrepareWithoutTLS(t *testing.T) {
	dir := t.TempDir()
	m, err := Prepare(filepath.Join(dir, "beacon_rsa.pem"), 2048, false, "", "", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if m.RSA == nil || m.RSAPublicPEM == "" {
		t.Fatal("RSA 材料未生成")
	}
	if m.TLSEnabled || m.TLSPin != "" {
		t.Fatalf("未启用 TLS 时不应有 pin: %+v", m)
	}
}

func TestPrepareWithTLS(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile, cert := writeSelfSigned(t, dir)
	m, err := Prepare(filepath.Join(dir, "beacon_rsa.pem"), 2048, true, certFile, keyFile, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !m.TLSEnabled || m.TLSPin == "" || m.CertFile != certFile {
		t.Fatalf("TLS 材料不完整: %+v", m)
	}
	if err := beaconcrypto.VerifyPin(cert, m.TLSPin); err != nil {
		t.Fatalf("自动计算的 pin 不正确: %v", err)
	}

	// 显式 pin 匹配时通过；不匹配时失败。
	if _, err := Prepare(filepath.Join(dir, "beacon_rsa.pem"), 2048, true, certFile, keyFile, m.TLSPin, "", ""); err != nil {
		t.Fatalf("匹配的显式 pin 应通过: %v", err)
	}
	if _, err := Prepare(filepath.Join(dir, "beacon_rsa.pem"), 2048, true, certFile, keyFile, "00"+m.TLSPin[2:], "", ""); err == nil {
		t.Fatal("不匹配的显式 pin 应报错")
	}
}

func writeSelfSigned(t *testing.T, dir string) (string, string, *x509.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certFile := filepath.Join(dir, "server.crt")
	keyFile := filepath.Join(dir, "server.key")
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0600); err != nil {
		t.Fatal(err)
	}
	return certFile, keyFile, cert
}
