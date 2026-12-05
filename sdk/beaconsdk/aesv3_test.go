package beaconsdk

import (
	"bytes"
	"encoding/hex"
	"strings"
	"sync"
	"testing"
)

const testKey = "pkcnpkcnpkcnpkcn"

// TestAESEncryptStable 验证旧格式的密文仍然确定（固定 IV），
// 保证 master 存储侧与代理转发的存量数据不受迁移影响。
func TestAESEncryptStable(t *testing.T) {
	a := AESEncrypt("hello", testKey)
	b := AESEncrypt("hello", testKey)
	if a == "" {
		t.Fatal("旧格式加密不应返回空串")
	}
	if a != b {
		t.Fatalf("旧格式密文应稳定: %s != %s", a, b)
	}
	if strings.HasPrefix(a, CipherV2Prefix) {
		t.Fatalf("旧格式密文不应带新前缀: %s", a)
	}
}

// TestAESEncryptV2RandomIV 验证新格式每次加密的密文都不同，
// 且都能解开回原文。
func TestAESEncryptV2RandomIV(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 64; i++ {
		ct := AESEncryptV2("hello world", testKey)
		if ct == "" {
			t.Fatal("新格式加密不应返回空串")
		}
		if !strings.HasPrefix(ct, CipherV2Prefix) {
			t.Fatalf("新格式密文应带前缀: %s", ct)
		}
		if seen[ct] {
			t.Fatalf("新格式密文重复: %s", ct)
		}
		seen[ct] = true
		if got := AESDecrypt(ct, testKey); got != "hello world" {
			t.Fatalf("新格式解密结果 = %q", got)
		}
	}
}

// TestDecryptAutoDetect 验证解密侧自动判别新旧两种格式。
func TestDecryptAutoDetect(t *testing.T) {
	legacy := AESEncrypt("cross format", testKey)
	modern := AESEncryptV2("cross format", testKey)

	if got := AESDecrypt(legacy, testKey); got != "cross format" {
		t.Fatalf("旧格式解密结果 = %q", got)
	}
	if got := AESDecrypt(modern, testKey); got != "cross format" {
		t.Fatalf("新格式解密结果 = %q", got)
	}
	// 旧格式密文交给安全版本也必须解开。
	if got, ok := AESDecryptSafe(legacy, testKey); !ok || got != "cross format" {
		t.Fatalf("旧格式安全解密 = %q ok=%v", got, ok)
	}
	if got, ok := AESDecryptSafe(modern, testKey); !ok || got != "cross format" {
		t.Fatalf("新格式安全解密 = %q ok=%v", got, ok)
	}
}

// TestDecryptCrossKeyRejected 验证错误密钥解不开任何格式。
func TestDecryptCrossKeyRejected(t *testing.T) {
	wrong := "abcdefghijklmnop"
	if got := AESDecrypt(AESEncryptV2("secret", testKey), wrong); got != "" {
		t.Fatalf("错误密钥解出新格式明文 = %q", got)
	}
	if got := AESDecrypt(AESEncrypt("secret", testKey), wrong); got != "" {
		t.Fatalf("错误密钥解出旧格式明文 = %q", got)
	}
}

// TestDecryptMalformedNoPanic 验证畸形输入不 panic 且返回空串。
func TestDecryptMalformedNoPanic(t *testing.T) {
	cases := []string{
		"",
		"v2:",
		"v2:zzzz",
		"v2:" + strings.Repeat("00", 16), // 只有 IV，没有密文
		"v2:" + strings.Repeat("00", 17), // 密文长度不是块大小整数倍
		CipherV2Prefix + strings.Repeat("00", 64), // 密文长度合法但 padding 非法
		"nothexatall",
		"aabb",
	}
	for _, in := range cases {
		if got := AESDecrypt(in, testKey); got != "" {
			t.Fatalf("畸形输入 %q 解出明文 %q", in, got)
		}
		if _, ok := AESDecryptSafe(in, testKey); ok {
			t.Fatalf("畸形输入 %q 安全解密判为成功", in)
		}
	}
}

// TestBadKeyLengthNoPanic 验证密钥长度不合法时返回空串。
func TestBadKeyLengthNoPanic(t *testing.T) {
	for _, key := range []string{"", "short", strings.Repeat("k", 32)} {
		if got := AESEncrypt("x", key); got != "" {
			t.Fatalf("密钥长度 %d 加密返回 %q", len(key), got)
		}
		if got := AESEncryptV2("x", key); got != "" {
			t.Fatalf("密钥长度 %d 新格式加密返回 %q", len(key), got)
		}
		if got := AESDecrypt("aabb", key); got != "" {
			t.Fatalf("密钥长度 %d 解密返回 %q", len(key), got)
		}
	}
}

// TestCipherVersionOf 验证格式判别只看 ASCII 前缀。
func TestCipherVersionOf(t *testing.T) {
	if v := CipherVersionOf(AESEncryptV2("x", testKey)); v != 2 {
		t.Fatalf("新格式版本 = %d", v)
	}
	if v := CipherVersionOf(AESEncrypt("x", testKey)); v != 1 {
		t.Fatalf("旧格式版本 = %d", v)
	}
}

// TestSupportsCipherV2 验证能力通告头的解析。
func TestSupportsCipherV2(t *testing.T) {
	cases := map[string]bool{
		"":    false,
		"1":   false,
		"2":   true,
		" 2 ": true,
		"3":   true,
		"abc": false,
		"2,1": false,
	}
	for in, want := range cases {
		if got := SupportsCipherV2(in); got != want {
			t.Fatalf("SupportsCipherV2(%q) = %v，期望 %v", in, got, want)
		}
	}
}

// TestEmptyPlaintextRoundTrip 验证空明文也能往返。
func TestEmptyPlaintextRoundTrip(t *testing.T) {
	ct := AESEncryptV2("", testKey)
	if ct == "" {
		t.Fatal("空明文加密不应返回空串")
	}
	if got := AESDecrypt(ct, testKey); got != "" {
		t.Fatalf("空明文解密 = %q", got)
	}
}

// TestCipherStateNegotiation 验证连接级协商状态：
// 初始按旧格式上行；观察到新格式后改用新格式；旧格式密文不改变结论。
func TestCipherStateNegotiation(t *testing.T) {
	cs := NewCipherState()
	if cs.PeerV2() {
		t.Fatal("初始状态不应认为对端支持新格式")
	}
	if got := cs.Encrypt("payload", testKey); strings.HasPrefix(got, CipherV2Prefix) {
		t.Fatalf("首帧应是旧格式: %s", got)
	}
	cs.Observe(AESEncryptV2("payload", testKey))
	if !cs.PeerV2() {
		t.Fatal("观察到新格式后应置位")
	}
	if got := cs.Encrypt("payload", testKey); !strings.HasPrefix(got, CipherV2Prefix) {
		t.Fatalf("观察到新格式后上行应改用新格式: %s", got)
	}
	// 旧格式密文不改变状态。
	cs2 := NewCipherState()
	cs2.Observe(AESEncrypt("payload", testKey))
	if cs2.PeerV2() {
		t.Fatal("旧格式密文不应置位")
	}
	// 服务端按能力请求头直接设置。
	cs3 := NewCipherState()
	cs3.SetPeerV2(true)
	if got := cs3.Encrypt("payload", testKey); !strings.HasPrefix(got, CipherV2Prefix) {
		t.Fatalf("声明能力后上行应直接用新格式: %s", got)
	}
	// 空指针安全。
	var nilState *CipherState
	nilState.Observe("v2:00")
	if nilState.PeerV2() {
		t.Fatal("空状态不应报告能力")
	}
	if got := nilState.Encrypt("payload", testKey); got == "" {
		t.Fatal("空状态应回落到旧格式加密")
	}
}

// TestCipherStateConcurrent 验证协商状态在读写两个协程间共享时不出数据竞争。
func TestCipherStateConcurrent(t *testing.T) {
	cs := NewCipherState()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			cs.Observe(AESEncryptV2("payload", testKey))
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			cs.Encrypt("payload", testKey)
			cs.PeerV2()
		}
	}()
	wg.Wait()
	if !cs.PeerV2() {
		t.Fatal("并发观察后应置位")
	}
}

// TestAESEncryptV3RoundTrip 断言 v3 格式加解密往返。
func TestAESEncryptV3RoundTrip(t *testing.T) {
	key := "0123456789abcdef"
	aad := "vb3|req|obj-1"
	plain := "hello data plane"

	ct := AESEncryptV3(plain, key, aad)
	if !strings.HasPrefix(ct, CipherV3Prefix) {
		t.Fatalf("密文应以 %s 开头，实际 %q", CipherV3Prefix, ct)
	}
	got, ok := AESDecryptV3Safe(strings.TrimPrefix(ct, CipherV3Prefix), key, aad)
	if !ok {
		t.Fatal("正确 AAD 下应解密成功")
	}
	if got != plain {
		t.Fatalf("明文 = %q，期望 %q", got, plain)
	}
}

// TestAESEncryptV3DetectsTampering 断言密文被篡改时被检出。
//
// 这是 v3 相对 v1/v2 的核心收益：CBC 没有认证，翻转一位只能靠 padding
// 合法性偶然察觉；GCM 的 tag 会确定地拒绝。
func TestAESEncryptV3DetectsTampering(t *testing.T) {
	key := "0123456789abcdef"
	aad := "vb3|req|obj-1"
	ct := AESEncryptV3("hello data plane", key, aad)

	raw, err := hex.DecodeString(strings.TrimPrefix(ct, CipherV3Prefix))
	if err != nil {
		t.Fatalf("密文不是合法 hex：%v", err)
	}
	// 翻转密文中间的一个字节。
	raw[len(raw)/2] ^= 0x01
	tampered := CipherV3Prefix + hex.EncodeToString(raw)
	if _, ok := AESDecryptV3Safe(strings.TrimPrefix(tampered, CipherV3Prefix), key, aad); ok {
		t.Fatal("被篡改的密文不应解密通过")
	}
}

// TestAESEncryptV3AADBinding 断言 AAD 不匹配时解密失败。
//
// AAD 绑定方向与内容标识：被篡改的帧无法跨方向、跨对象重放。
func TestAESEncryptV3AADBinding(t *testing.T) {
	key := "0123456789abcdef"
	ct := AESEncryptV3("payload", key, "vb3|req|obj-1")

	if _, ok := AESDecryptV3Safe(strings.TrimPrefix(ct, CipherV3Prefix), key, "vb3|req|obj-2"); ok {
		t.Fatal("AAD 不匹配（换对象）不应解密通过")
	}
	if _, ok := AESDecryptV3Safe(strings.TrimPrefix(ct, CipherV3Prefix), key, "vb3|rsp|obj-1"); ok {
		t.Fatal("AAD 不匹配（换方向）不应解密通过")
	}
}

// TestAESEncryptV3UniqueNonce 断言同一密钥两次加密的密文不同。
//
// GCM 的 nonce 复用是灾难性的：同密钥下会泄露明文异或关系，并让伪造
// 变得可行。因此 nonce 必须每条消息独立。
func TestAESEncryptV3UniqueNonce(t *testing.T) {
	key := "0123456789abcdef"
	aad := "vb3|req|obj-1"
	first := AESEncryptV3("same plaintext", key, aad)
	second := AESEncryptV3("same plaintext", key, aad)
	if first == second {
		t.Fatal("两次加密的密文不应相同（nonce 复用）")
	}
}

// TestCipherVersionOfDetectsV3 断言版本判别覆盖三种格式。
func TestCipherVersionOfDetectsV3(t *testing.T) {
	key := "0123456789abcdef"
	if got := CipherVersionOf(AESEncryptV3("x", key, "aad")); got != 3 {
		t.Fatalf("v3 版本号 = %d，期望 3", got)
	}
	if got := CipherVersionOf(AESEncryptV2("x", key)); got != 2 {
		t.Fatalf("v2 版本号 = %d，期望 2", got)
	}
	if got := CipherVersionOf(AESEncrypt("x", key)); got != 1 {
		t.Fatalf("v1 版本号 = %d，期望 1", got)
	}
}

// TestAcceptsCipherVersionRejectsDowngrade 断言声明 v3 后拒绝旧格式。
//
// 没有这条，中间人只要剥掉能力通告头就能让整条会话降级回无认证的 CBC。
func TestAcceptsCipherVersionRejectsDowngrade(t *testing.T) {
	key := "0123456789abcdef"
	v3ct := AESEncryptV3("x", key, "aad")
	v2ct := AESEncryptV2("x", key)
	v1ct := AESEncrypt("x", key)

	// 声明 v3：只接受 v3。
	if !AcceptsCipherVersion(3, v3ct) {
		t.Fatal("声明 v3 后应接受 v3 密文")
	}
	if AcceptsCipherVersion(3, v2ct) {
		t.Fatal("声明 v3 后不应接受 v2 密文")
	}
	if AcceptsCipherVersion(3, v1ct) {
		t.Fatal("声明 v3 后不应接受 v1 密文")
	}
	// 未声明（0）：旧格式照常工作。
	if !AcceptsCipherVersion(0, v1ct) {
		t.Fatal("未声明能力时应接受 v1 密文")
	}
	if !AcceptsCipherVersion(0, v2ct) {
		t.Fatal("未声明能力时应接受 v2 密文")
	}
}

// TestAESEncryptV3RejectsBadInput 断言非法输入返回空串而非 panic。
func TestAESEncryptV3RejectsBadInput(t *testing.T) {
	if got := AESEncryptV3("x", "short", "aad"); got != "" {
		t.Fatalf("非法密钥应返回空串，实际 %q", got)
	}
	if got := AESEncryptV3("x", "0123456789abcdef", "aad"); got == "" {
		t.Fatal("合法输入应返回密文")
	}
	if _, ok := AESDecryptV3Safe("not-hex", "0123456789abcdef", "aad"); ok {
		t.Fatal("非法 hex 应解密失败")
	}
}

// TestAESDecryptSafeRejectsV3WithoutAAD 断言无 AAD 时不盲解 v3。
func TestAESDecryptSafeRejectsV3WithoutAAD(t *testing.T) {
	key := "0123456789abcdef"
	ct := AESEncryptV3("x", key, "aad")
	if _, ok := AESDecryptSafe(ct, key); ok {
		t.Fatal("无 AAD 不应解密 v3 密文")
	}
}

// TestCipherStateFailClosedOnDowngrade 断言声明 v3 后拒绝更弱的格式。
//
// 没有这条，中间人只要让对端降级，整条会话就退回无认证的 CBC，
// 而双方都以为还在用新格式。
func TestCipherStateFailClosedOnDowngrade(t *testing.T) {
	key := "0123456789abcdef"
	aad := "vb3|req|sess-1"

	cs := NewCipherState()
	cs.SetDeclared(3)
	cs.SetPeerV3(true)

	// v3 密文正常解密。
	ct3 := AESEncryptV3("payload", key, aad)
	if _, ok := cs.DecryptAAD(ct3, key, aad); !ok {
		t.Fatal("声明 v3 后应能解密 v3 密文")
	}

	// 降级来的 v1/v2 密文一律拒收。
	if _, ok := cs.DecryptAAD(AESEncrypt("payload", key), key, aad); ok {
		t.Fatal("声明 v3 后不应接受降级的 v1 密文")
	}
	if _, ok := cs.DecryptAAD(AESEncryptV2("payload", key), key, aad); ok {
		t.Fatal("声明 v3 后不应接受降级的 v2 密文")
	}
}

// TestCipherStateNoDowngradeWithoutDeclaration 断言未声明时不误拒旧格式。
//
// 存量后端不声明能力：节点必须仍能与它互通，不能因为 fail-closed 就断掉。
func TestCipherStateNoDowngradeWithoutDeclaration(t *testing.T) {
	key := "0123456789abcdef"

	cs := NewCipherState()
	plain, ok := cs.DecryptAAD(AESEncrypt("payload", key), key, "vb3|req|sess-1")
	if !ok || plain != "payload" {
		t.Fatalf("未声明能力时应能解密旧格式：%q ok=%v", plain, ok)
	}
}

// TestCipherCapabilityFrameRoundTrip 断言能力声明帧的编解码往返。
func TestCipherCapabilityFrameRoundTrip(t *testing.T) {
	plain := CipherCapabilityFrame(CipherVersion3Int)
	ver, ok := ParseCipherCapabilityFrame(plain)
	if !ok {
		t.Fatal("能力声明帧应能解析")
	}
	if ver != CipherVersion3Int {
		t.Fatalf("声明版本 = %d，期望 %d", ver, CipherVersion3Int)
	}
	// 不是能力声明帧的内容不误判。
	if _, ok := ParseCipherCapabilityFrame("普通终端输入"); ok {
		t.Fatal("普通内容不应被识别为能力声明帧")
	}
}

// TestCipherSubjectFromKeyStable 断言内容标识由密钥稳定派生。
//
// 终端面的 AAD 内容标识必须是双方都能算出来的：pty_worker 铸发会话密钥、
// 后端经 0xB3 拿到同一把密钥，两边各自算出同一个指纹。
func TestCipherSubjectFromKeyStable(t *testing.T) {
	first := CipherSubjectFromKey("0123456789abcdef")
	second := CipherSubjectFromKey("0123456789abcdef")
	if first != second {
		t.Fatal("同一密钥应派生出相同的内容标识")
	}
	if first == CipherSubjectFromKey("fedcba9876543210") {
		t.Fatal("不同密钥应派生出不同的内容标识")
	}
}

// TestSealV3RawRoundTrip 断言原始字节版认证加密的往返。
func TestSealV3RawRoundTrip(t *testing.T) {
	key := []byte("0123456789abcdef")
	plain := []byte("文件分片载荷")
	aad := "vb2fs|req|session-1"

	sealed, err := SealV3Raw(plain, key, aad)
	if err != nil {
		t.Fatalf("封装失败：%v", err)
	}
	if len(sealed) != 12+len(plain)+16 {
		t.Fatalf("密文长度 = %d，期望 %d", len(sealed), 12+len(plain)+16)
	}
	got, err := OpenV3Raw(sealed, key, aad)
	if err != nil {
		t.Fatalf("解封失败：%v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("明文 = %q，期望 %q", got, plain)
	}
}

// TestSealV3RawDetectsTampering 断言密文被篡改即被拒。
func TestSealV3RawDetectsTampering(t *testing.T) {
	key := []byte("0123456789abcdef")
	sealed, err := SealV3Raw([]byte("payload"), key, "vb2fs|req|s")
	if err != nil {
		t.Fatalf("封装失败：%v", err)
	}
	sealed[len(sealed)-1] ^= 0xff
	if _, err := OpenV3Raw(sealed, key, "vb2fs|req|s"); err == nil {
		t.Fatal("被篡改的密文必须被拒绝")
	}
}

// TestSealV3RawAADBinding 断言 AAD 不匹配即被拒（方向与内容隔离）。
func TestSealV3RawAADBinding(t *testing.T) {
	key := []byte("0123456789abcdef")
	sealed, err := SealV3Raw([]byte("payload"), key, "vb2fs|req|s1")
	if err != nil {
		t.Fatalf("封装失败：%v", err)
	}
	for _, aad := range []string{"vb2fs|rsp|s1", "vb2fs|req|s2", "vb3|req|s1"} {
		if _, err := OpenV3Raw(sealed, key, aad); err == nil {
			t.Fatalf("AAD = %q 时必须拒绝", aad)
		}
	}
}

// TestSealV3RawRejectsBadInput 断言非法输入被拒且不 panic。
func TestSealV3RawRejectsBadInput(t *testing.T) {
	if _, err := SealV3Raw([]byte("x"), []byte("short"), "aad"); err == nil {
		t.Fatal("非法密钥长度必须被拒绝")
	}
	if _, err := OpenV3Raw([]byte{1, 2, 3}, []byte("0123456789abcdef"), "aad"); err == nil {
		t.Fatal("过短密文必须被拒绝")
	}
}
