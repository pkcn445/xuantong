package rpc

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// TestCertFingerprintStable 同一份证书两次计算的指纹 MUST 一致。
//
// 指纹是操作员核对控制台证书的唯一凭据：不稳定就等于没法核对。
func TestCertFingerprintStable(t *testing.T) {
	certs, err := EnsureCerts(t.TempDir(), nil)
	if err != nil {
		t.Fatalf("生成证书失败：%v", err)
	}
	first, err := CertFingerprint(certs.CertFile)
	if err != nil {
		t.Fatalf("计算指纹失败：%v", err)
	}
	second, err := CertFingerprint(certs.CertFile)
	if err != nil {
		t.Fatalf("计算指纹失败：%v", err)
	}
	if first != second {
		t.Fatalf("指纹不稳定：%q vs %q", first, second)
	}
}

// TestCertFingerprintFormat 指纹 MUST 是 64 位十六进制。
func TestCertFingerprintFormat(t *testing.T) {
	certs, err := EnsureCerts(t.TempDir(), nil)
	if err != nil {
		t.Fatalf("生成证书失败：%v", err)
	}
	pin, err := CertFingerprint(certs.CertFile)
	if err != nil {
		t.Fatalf("计算指纹失败：%v", err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(pin) {
		t.Fatalf("指纹格式应为 64 位小写十六进制，实际 %q", pin)
	}
}

// TestCertFingerprintDiffersByCert 不同证书 MUST 算出不同指纹。
func TestCertFingerprintDiffersByCert(t *testing.T) {
	first, err := EnsureCerts(t.TempDir(), nil)
	if err != nil {
		t.Fatalf("生成证书失败：%v", err)
	}
	second, err := EnsureCerts(t.TempDir(), nil)
	if err != nil {
		t.Fatalf("生成证书失败：%v", err)
	}
	pinA, _ := CertFingerprint(first.CertFile)
	pinB, _ := CertFingerprint(second.CertFile)
	if pinA == pinB {
		t.Fatal("不同证书不应算出相同指纹")
	}
}

// TestCertFingerprintMatchesLocalPin 控制台指纹与节点指纹 MUST 同口径。
func TestCertFingerprintMatchesLocalPin(t *testing.T) {
	certs, err := EnsureCerts(t.TempDir(), nil)
	if err != nil {
		t.Fatalf("生成证书失败：%v", err)
	}
	viaHelper, err := CertFingerprint(certs.CertFile)
	if err != nil {
		t.Fatalf("计算指纹失败：%v", err)
	}
	viaLocal, err := LocalPin(certs)
	if err != nil {
		t.Fatalf("取本机指纹失败：%v", err)
	}
	if viaHelper != viaLocal {
		t.Fatalf("两种口径应一致：%q vs %q", viaHelper, viaLocal)
	}
}

// TestCertFingerprintRejectsBadInput 路径为空或文件不存在时 MUST 报错。
func TestCertFingerprintRejectsBadInput(t *testing.T) {
	if _, err := CertFingerprint(""); err == nil {
		t.Fatal("空路径应报错")
	}
	if _, err := CertFingerprint(filepath.Join(t.TempDir(), "missing.crt")); err == nil {
		t.Fatal("文件不存在应报错")
	}
	bad := filepath.Join(t.TempDir(), "bad.crt")
	if err := os.WriteFile(bad, []byte("not a certificate"), 0600); err != nil {
		t.Fatalf("写入测试文件失败：%v", err)
	}
	if _, err := CertFingerprint(bad); err == nil {
		t.Fatal("非证书文件应报错")
	}
}

// TestAddrPort 取出监听地址的端口部分。
func TestAddrPort(t *testing.T) {
	cases := map[string]string{
		":8080":          "8080",
		"127.0.0.1:80":   "80",
		"localhost:7900": "7900",
		"":               "",
		"8080":           "",
	}
	for addr, want := range cases {
		if got := AddrPort(addr); got != want {
			t.Errorf("AddrPort(%q) = %q，期望 %q", addr, got, want)
		}
	}
}
