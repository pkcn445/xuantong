package auth

import (
	"strings"
	"testing"

	"xuantong/pkg/crypto"
)

const testSecureKey = "0123456789abcdef"

// TestHashPasswordVerifies 断言哈希后的口令能校验通过、错误口令不能。
func TestHashPasswordVerifies(t *testing.T) {
	hashed, err := HashPassword("Vb7kQ2mZr9xW")
	if err != nil {
		t.Fatalf("计算口令哈希失败：%v", err)
	}
	if !VerifyPassword(hashed, "Vb7kQ2mZr9xW", testSecureKey) {
		t.Fatal("正确口令应校验通过")
	}
	if VerifyPassword(hashed, "WrongPass12345", testSecureKey) {
		t.Fatal("错误口令不应校验通过")
	}
}

// TestHashPasswordIsSalted 断言同一条口令两次哈希结果不同。
//
// bcrypt 自带随机盐：不加盐的话，同一条口令在库里只有一份密文，
// 攻击者拿到库就能一眼看出哪些账号共用了同一个口令。
func TestHashPasswordIsSalted(t *testing.T) {
	first, err := HashPassword("Vb7kQ2mZr9xW")
	if err != nil {
		t.Fatalf("计算口令哈希失败：%v", err)
	}
	second, err := HashPassword("Vb7kQ2mZr9xW")
	if err != nil {
		t.Fatalf("计算口令哈希失败：%v", err)
	}
	if first == second {
		t.Fatal("同一口令两次哈希不应相同")
	}
	// 但两者都能校验通过同一口令。
	if !VerifyPassword(first, "Vb7kQ2mZr9xW", testSecureKey) ||
		!VerifyPassword(second, "Vb7kQ2mZr9xW", testSecureKey) {
		t.Fatal("两条哈希都应校验通过原口令")
	}
}

// TestHashPasswordRejectsEmptyAndOverlong 断言空口令与超长口令被拒。
func TestHashPasswordRejectsEmptyAndOverlong(t *testing.T) {
	if _, err := HashPassword(""); err == nil {
		t.Fatal("空口令应被拒绝")
	}
	// bcrypt 只看前 72 字节，超长口令必须拒绝而不是静默截断。
	tooLong := strings.Repeat("a", BcryptMaxPasswordBytes+1)
	if _, err := HashPassword(tooLong); err == nil {
		t.Fatal("超长口令应被拒绝")
	}
	// 刚好到上限的口令正常受理。
	if _, err := HashPassword(strings.Repeat("a", BcryptMaxPasswordBytes)); err != nil {
		t.Fatalf("上限长度的口令应可哈希：%v", err)
	}
}

// TestVerifyPasswordSupportsLegacyFormat 断言旧格式（AES 密文）仍能校验。
//
// 存量库里的口令是可逆 AES 密文，升级后必须仍能登录，否则升级即锁死。
func TestVerifyPasswordSupportsLegacyFormat(t *testing.T) {
	legacy := crypto.AESEncrypt("Vb7kQ2mZr9xW", testSecureKey)
	if !IsLegacyPassword(legacy) {
		t.Fatal("旧格式应被识别为 legacy")
	}
	if !VerifyPassword(legacy, "Vb7kQ2mZr9xW", testSecureKey) {
		t.Fatal("旧格式口令应校验通过")
	}
	if VerifyPassword(legacy, "WrongPass12345", testSecureKey) {
		t.Fatal("旧格式的错误口令不应校验通过")
	}
	// 旧格式的明文可解（启动轮换要用）。
	if plain := LegacyPlaintext(legacy, testSecureKey); plain != "Vb7kQ2mZr9xW" {
		t.Fatalf("旧格式明文 = %q，期望 Vb7kQ2mZr9xW", plain)
	}
}

// TestNewFormatIsNotLegacy 断言新格式不被误判为旧格式。
func TestNewFormatIsNotLegacy(t *testing.T) {
	hashed, err := HashPassword("Vb7kQ2mZr9xW")
	if err != nil {
		t.Fatalf("计算口令哈希失败：%v", err)
	}
	if IsLegacyPassword(hashed) {
		t.Fatal("新格式不应被识别为 legacy")
	}
	// 新格式解不出明文。
	if plain := LegacyPlaintext(hashed, testSecureKey); plain != "" {
		t.Fatalf("新格式不应解出明文，得到 %q", plain)
	}
}
