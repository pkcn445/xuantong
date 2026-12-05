package beaconcrypto

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRSAEnsureAndRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rsa.pem")
	key, err := EnsureRSA(path, 2048)
	if err != nil {
		t.Fatal(err)
	}
	again, err := EnsureRSA(path, 2048)
	if err != nil {
		t.Fatal(err)
	}
	if key.N.Cmp(again.N) != 0 {
		t.Fatal("重复加载的 RSA 私钥不一致")
	}
	pubPEM, err := PublicKeyPEM(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	plain := []byte("hello beacon")
	ct, err := RSAEncryptOAEP(pubPEM, plain)
	if err != nil {
		t.Fatal(err)
	}
	got, err := RSADecryptOAEP(again, ct)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(plain) {
		t.Fatalf("解密结果 = %q", got)
	}
}

func TestRSARejectsCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rsa.pem")
	if err := os.WriteFile(path, []byte("not a key"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureRSA(path, 2048); err == nil {
		t.Fatal("损坏的 RSA 文件应报错而不是静默重生成")
	}
}

func TestGCMRoundTripAndTamper(t *testing.T) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	aad := []byte("vb2|route|heartbeat|req|id")
	ct, err := SealGCM(key, []byte(`{"ts":1}`), aad)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := OpenGCM(key, ct, aad)
	if err != nil {
		t.Fatal(err)
	}
	if string(plain) != `{"ts":1}` {
		t.Fatalf("明文 = %q", plain)
	}
	ct[len(ct)-1] ^= 0xff
	if _, err := OpenGCM(key, ct, aad); err == nil {
		t.Fatal("篡改密文未被拒绝")
	}
	ct2, _ := SealGCM(key, []byte("x"), aad)
	if _, err := OpenGCM(key, ct2, []byte("other")); err == nil {
		t.Fatal("错误 AAD 未被拒绝")
	}
}

func TestPadFrame(t *testing.T) {
	for _, max := range []int{0, 1, 64} {
		framed, err := PadFrame([]byte("payload"), max)
		if err != nil {
			t.Fatal(err)
		}
		plain, err := UnpadFrame(framed, max)
		if err != nil {
			t.Fatal(err)
		}
		if string(plain) != "payload" {
			t.Fatalf("max=%d 解帧 = %q", max, plain)
		}
	}
	if _, err := UnpadFrame([]byte{1}, 8); err == nil {
		t.Fatal("过短 padding 帧未被拒绝")
	}
}

func TestEncodingRoundTrip(t *testing.T) {
	data := []byte{0, 1, 2, 250, 255}
	for _, enc := range []string{"base64", "base64url", "hex"} {
		s := Encode(data, enc)
		got, err := Decode(s, enc)
		if err != nil {
			t.Fatalf("%s: %v", enc, err)
		}
		if string(got) != string(data) {
			t.Fatalf("%s 往返失败", enc)
		}
	}
}

func TestPinFromCertificate(t *testing.T) {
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
	pin := PinFromCertificate(cert)
	if err := VerifyPin(cert, pin); err != nil {
		t.Fatalf("正确 pin 校验失败：%v", err)
	}
	bad := pin[:len(pin)-2] + "00"
	if err := VerifyPin(cert, bad); err == nil {
		t.Fatal("错误 pin 未被拒绝")
	}
}
