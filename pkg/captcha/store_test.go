package captcha

import (
	"testing"
	"time"
)

// newTestStore 构造可注入时钟与有效期的存储。
func newTestStore(now func() time.Time) *Store {
	store := NewStore()
	if now != nil {
		store.now = now
	}
	return store
}

// TestStoreIssueVerify 断言签发-校验往返，且校验不区分大小写。
func TestStoreIssueVerify(t *testing.T) {
	store := newTestStore(nil)
	id, code, ok := store.Issue("192.0.2.1")
	if !ok {
		t.Fatal("签发验证码失败")
	}
	if len(id) != 32 {
		t.Fatalf("验证码标识长度 = %d，期望 32 位十六进制", len(id))
	}
	if len(code) != CodeLength {
		t.Fatalf("答案长度 = %d，期望 %d", len(code), CodeLength)
	}
	if !hasLetter(code) || !hasDigit(code) {
		t.Fatalf("答案 %q 不是字母数字混合", code)
	}
	if !store.Verify(id, code) {
		t.Fatal("正确答案校验应通过")
	}
	if store.Verify(id, code) {
		t.Fatal("同一张验证码不应能二次使用")
	}
}

// TestStoreVerifyCaseInsensitive 断言提交小写答案同样通过。
func TestStoreVerifyCaseInsensitive(t *testing.T) {
	store := newTestStore(nil)
	id, code, _ := store.Issue("192.0.2.1")
	lower := make([]byte, len(code))
	for i := 0; i < len(code); i++ {
		c := code[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		lower[i] = c
	}
	if !store.Verify(id, string(lower)) {
		t.Fatal("小写答案应校验通过")
	}
}

// TestStoreWrongAnswerConsumesChallenge 断言答错也消费挑战，必须换一张。
func TestStoreWrongAnswerConsumesChallenge(t *testing.T) {
	store := newTestStore(nil)
	id, code, _ := store.Issue("192.0.2.1")
	if store.Verify(id, "000000") {
		t.Fatal("错误答案不应通过")
	}
	if store.Verify(id, code) {
		t.Fatal("答错后同一张验证码应已失效")
	}
}

// TestStoreExpired 断言过期验证码不可用。
func TestStoreExpired(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	store := newTestStore(func() time.Time { return now })
	store.ttl = time.Minute
	id, code, ok := store.Issue("192.0.2.1")
	if !ok {
		t.Fatal("签发验证码失败")
	}
	now = now.Add(2 * time.Minute)
	if store.Verify(id, code) {
		t.Fatal("过期验证码不应通过")
	}
}

// TestStoreUnknownID 断言不存在的标识直接失败。
func TestStoreUnknownID(t *testing.T) {
	store := newTestStore(nil)
	if store.Verify("deadbeef", "ABC234") {
		t.Fatal("不存在的验证码标识不应通过")
	}
	if store.Verify("", "ABC234") {
		t.Fatal("空标识不应通过")
	}
}

// TestStoreIssueRateLimited 断言签发接口按来源限流。
func TestStoreIssueRateLimited(t *testing.T) {
	store := newTestStore(nil)
	success := 0
	for i := 0; i < issueBurst+3; i++ {
		if _, _, ok := store.Issue("192.0.2.9"); ok {
			success++
		}
	}
	if success < 1 {
		t.Fatal("限流不应把首次签发也挡掉")
	}
	if success > issueBurst {
		t.Fatalf("限流未生效：突发额度 %d，实际成功 %d 次", issueBurst, success)
	}
	// 另一个来源不受影响。
	if _, _, ok := store.Issue("192.0.2.10"); !ok {
		t.Fatal("限流应按来源隔离，另一个来源应能签发")
	}
}

// TestStoreCapacityLimit 断言未消费验证码数量达到上限后拒绝签发。
func TestStoreCapacityLimit(t *testing.T) {
	store := newTestStore(nil)
	store.max = 2
	for i := 0; i < 2; i++ {
		if _, _, ok := store.Issue("192.0.2.1"); !ok {
			t.Fatalf("第 %d 次签发不应被容量挡下", i+1)
		}
	}
	if _, _, ok := store.Issue("192.0.2.1"); ok {
		t.Fatal("达到全局容量上限后应拒绝签发")
	}
}

// TestStoreSweepsExpired 断言过期挑战会被回收，不占用容量。
func TestStoreSweepsExpired(t *testing.T) {
	now := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	store := newTestStore(func() time.Time { return now })
	store.ttl = time.Minute
	store.max = 2
	store.Issue("192.0.2.1")
	store.Issue("192.0.2.1")
	if store.Len() != 2 {
		t.Fatalf("未消费验证码数 = %d，期望 2", store.Len())
	}
	now = now.Add(5 * time.Minute)
	if _, _, ok := store.Issue("192.0.2.2"); !ok {
		t.Fatal("过期挑战应被回收后允许继续签发")
	}
	if store.Len() != 1 {
		t.Fatalf("回收后未消费验证码数 = %d，期望 1", store.Len())
	}
}

// TestStoreNilIsSafe 断言零值存储不会 panic。
func TestStoreNilIsSafe(t *testing.T) {
	var store *Store
	if _, _, ok := store.Issue("x"); ok {
		t.Fatal("nil 存储不应签发成功")
	}
	if store.Verify("id", "code") {
		t.Fatal("nil 存储不应校验通过")
	}
	if store.Len() != 0 {
		t.Fatal("nil 存储长度应为 0")
	}
}

// TestNewCodeShape 断言批量生成的答案都满足字符集与混合要求。
func TestNewCodeShape(t *testing.T) {
	allowed := map[byte]bool{}
	for i := 0; i < len(codeAlphabet); i++ {
		allowed[codeAlphabet[i]] = true
	}
	for i := 0; i < 200; i++ {
		code, err := newCode()
		if err != nil {
			t.Fatalf("生成答案失败：%v", err)
		}
		if len(code) != CodeLength {
			t.Fatalf("答案 %q 长度 = %d", code, len(code))
		}
		for j := 0; j < len(code); j++ {
			if !allowed[code[j]] {
				t.Fatalf("答案 %q 含字符集之外的字符 %q", code, code[j])
			}
		}
		if !hasLetter(code) || !hasDigit(code) {
			t.Fatalf("答案 %q 未同时包含字母与数字", code)
		}
	}
}
