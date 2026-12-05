package beaconsdk

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"strings"
	"testing"
)

// testSeal 是测试用的密封实现（与服务端 crypto.SealV3Raw 同算法）。
func testSeal(plaintext, key []byte, aad string) ([]byte, error) {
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
	out := make([]byte, 0, len(nonce)+len(plaintext)+gcm.Overhead())
	out = append(out, nonce...)
	return gcm.Seal(out, nonce, plaintext, []byte(aad)), nil
}

// testOpen 是测试用的解封实现。
func testOpen(sealed, key []byte, aad string) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(sealed) < gcm.NonceSize()+gcm.Overhead() {
		return nil, errShort
	}
	return gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], []byte(aad))
}

var errShort = &shortError{}

type shortError struct{}

func (*shortError) Error() string { return "密文过短" }

// TestFrameRoundTrip 断言帧头与数据能完整往返。
func TestFrameRoundTrip(t *testing.T) {
	key := []byte("0123456789abcdef")
	f := &FSFrame{Type: FSFrameChunk, Session: "sess-1", Seq: 3, Offset: 4096, Length: 5, Total: 100, Name: "报告.pdf"}
	data := []byte("hello")

	pkt, err := EncodeFrame(f, data, key, FSAAD(FSRequest, "sess-1"), testSeal)
	if err != nil {
		t.Fatalf("编码失败：%v", err)
	}
	got, gotData, err := DecodeFrame(pkt, key, FSAAD(FSRequest, "sess-1"), testOpen)
	if err != nil {
		t.Fatalf("解码失败：%v", err)
	}
	if got.Type != f.Type || got.Session != f.Session || got.Seq != f.Seq ||
		got.Offset != f.Offset || got.Length != f.Length || got.Total != f.Total || got.Name != f.Name {
		t.Fatalf("帧头不一致：%+v", got)
	}
	if !bytes.Equal(gotData, data) {
		t.Fatalf("数据 = %q，期望 %q", gotData, data)
	}
}

// TestFrameHeaderHiddenOnWire 断言帧头不出现在密文外。
func TestFrameHeaderHiddenOnWire(t *testing.T) {
	key := []byte("0123456789abcdef")
	f := &FSFrame{Type: FSFrameChunk, Name: "机密文件名.pdf", Total: 123456}
	pkt, err := EncodeFrame(f, nil, key, FSAAD(FSRequest, ""), testSeal)
	if err != nil {
		t.Fatalf("编码失败：%v", err)
	}
	if bytes.Contains(pkt, []byte("机密文件名.pdf")) {
		t.Fatal("文件名不得出现在密文外")
	}
	if bytes.Contains(pkt, []byte("chunk")) {
		t.Fatal("帧类型不得出现在密文外")
	}
}

// TestFrameAADBinding 断言 AAD 绑定方向与会话标识。
func TestFrameAADBinding(t *testing.T) {
	key := []byte("0123456789abcdef")
	f := &FSFrame{Type: FSFrameChunk, Session: "s1"}
	pkt, err := EncodeFrame(f, []byte("x"), key, FSAAD(FSRequest, "s1"), testSeal)
	if err != nil {
		t.Fatalf("编码失败：%v", err)
	}
	for _, aad := range []string{
		FSAAD(FSResponse, "s1"),
		FSAAD(FSRequest, "s2"),
		"vb3|req|s1",
	} {
		if _, _, err := DecodeFrame(pkt, key, aad, testOpen); err == nil {
			t.Fatalf("AAD = %q 时必须拒绝", aad)
		}
	}
}

// TestFrameDetectsTampering 断言密文被篡改即被拒。
func TestFrameDetectsTampering(t *testing.T) {
	key := []byte("0123456789abcdef")
	pkt, err := EncodeFrame(&FSFrame{Type: FSFrameChunk}, []byte("data"), key, FSAAD(FSRequest, ""), testSeal)
	if err != nil {
		t.Fatalf("编码失败：%v", err)
	}
	pkt[len(pkt)-1] ^= 0xff
	if _, _, err := DecodeFrame(pkt, key, FSAAD(FSRequest, ""), testOpen); err == nil {
		t.Fatal("被篡改的包必须被拒绝")
	}
}

// TestChunkSizeRespectsFrameLimit 断言分片块长加协议开销后不超包上限。
func TestChunkSizeRespectsFrameLimit(t *testing.T) {
	key := []byte("0123456789abcdef")
	cases := []struct {
		name  string
		limit int
		size  int
	}{
		{"http", FSHTTPFrameLimit, FSHTTPChunkSize},
		{"ws", FSWSFrameLimit, FSWSChunkSize},
	}
	for _, c := range cases {
		// 用接近预算上限的帧头（长文件名）计算包大小。
		f := &FSFrame{Type: FSFrameChunk, Name: strings.Repeat("名", 320)}
		pkt, err := EncodeFrame(f, make([]byte, c.size), key, FSAAD(FSRequest, ""), testSeal)
		if err != nil {
			t.Fatalf("%s：编码失败：%v", c.name, err)
		}
		if len(pkt) > c.limit {
			t.Fatalf("%s：包大小 %d 超过上限 %d", c.name, len(pkt), c.limit)
		}
	}
}

// TestEncodeRejectsOversizedHeader 断言超预算帧头被拒。
func TestEncodeRejectsOversizedHeader(t *testing.T) {
	key := []byte("0123456789abcdef")
	f := &FSFrame{Type: FSFrameChunk, Name: strings.Repeat("x", FSHeaderBudget+10)}
	if _, err := EncodeFrame(f, nil, key, FSAAD(FSRequest, ""), testSeal); err == nil {
		t.Fatal("超预算帧头必须被拒绝")
	}
}

// TestHelloFrameCarriesCredentialEvidence 断言握手首帧带魔数与凭据指纹。
func TestHelloFrameCarriesCredentialEvidence(t *testing.T) {
	const credential = "30313233343536373839616263646566"
	f, err := NewHelloFrame(credential, FSOpPull)
	if err != nil {
		t.Fatalf("构造握手帧失败：%v", err)
	}
	if f.Magic != FSMagic || f.Type != FSFrameHello || f.Op != FSOpPull {
		t.Fatalf("握手帧字段不对：%+v", f)
	}
	if f.Fingerprint != FSFingerprint(credential) || len(f.Fingerprint) != 16 {
		t.Fatalf("凭据指纹不对：%q", f.Fingerprint)
	}
	if f.Nonce == "" {
		t.Fatal("握手帧必须带随机数")
	}
	if _, err := NewHelloFrame("不是十六进制", FSOpPull); err == nil {
		t.Fatal("非法凭据必须被拒绝")
	}
}

// TestFingerprintStable 断言凭据指纹稳定且不泄露凭据。
func TestFingerprintStable(t *testing.T) {
	const credential = "30313233343536373839616263646566"
	if FSFingerprint(credential) != FSFingerprint(credential) {
		t.Fatal("同一凭据应派生出相同指纹")
	}
	if FSFingerprint(credential) == FSFingerprint("00000000000000000000000000000000") {
		t.Fatal("不同凭据应派生出不同指纹")
	}
	if strings.Contains(FSFingerprint(credential), credential) {
		t.Fatal("指纹不得包含凭据本体")
	}
}
