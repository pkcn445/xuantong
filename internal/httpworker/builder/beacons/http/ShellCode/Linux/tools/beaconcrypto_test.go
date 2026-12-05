package tools

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"testing"
)

func TestGCMRoundTripAndTamper(t *testing.T) {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	aad := []byte("vb2|heartbeat|req|id")
	blob, err := SealGCM(key, []byte(`{"ts":1}`), aad)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := OpenGCM(key, blob, aad)
	if err != nil || string(plain) != `{"ts":1}` {
		t.Fatalf("GCM 往返失败: %q %v", plain, err)
	}
	blob[len(blob)-1] ^= 0xff
	if _, err := OpenGCM(key, blob, aad); err == nil {
		t.Fatal("篡改密文未被拒绝")
	}
}

func TestPadFrame(t *testing.T) {
	for _, max := range []int{0, 1, 64} {
		framed, err := PadFrame([]byte("payload"), max)
		if err != nil {
			t.Fatal(err)
		}
		plain, err := UnpadFrame(framed, max)
		if err != nil || string(plain) != "payload" {
			t.Fatalf("max=%d 解帧失败: %q %v", max, plain, err)
		}
	}
}

func TestRSAOAEP(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	pubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	ct, err := RSAEncryptOAEP(pubPEM, []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := rsa.DecryptOAEP(sha256.New(), rand.Reader, key, ct, nil)
	if err != nil || string(plain) != "hello" {
		t.Fatalf("RSA 往返失败: %q %v", plain, err)
	}
}

func TestHMAC(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	proof := HMACProof(key, []byte("material"))
	if !VerifyHMAC(key, []byte("material"), proof) {
		t.Fatal("HMAC 校验失败")
	}
	if VerifyHMAC(key, []byte("other"), proof) {
		t.Fatal("错误材料不应通过")
	}
}
