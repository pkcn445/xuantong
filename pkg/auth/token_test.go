package auth

import (
	"errors"
	"testing"
	"time"
)

func newTestTokenService(t *testing.T) *TokenService {
	t.Helper()
	return New("1234567890abcdef", NewSessionStore())
}

// failingStore 是一个总是失败的会话存储，用来验证存储出错时的失败语义。
type failingStore struct{}

func (failingStore) Set(string, string, time.Duration) error { return errors.New("存储不可用") }
func (failingStore) Get(string) (string, bool, error) {
	return "", false, errors.New("存储不可用")
}
func (failingStore) Del(string) error { return errors.New("存储不可用") }

func TestTokenLifecycle(t *testing.T) {
	service := newTestTokenService(t)

	token := service.Create("alice", "admin")
	if token == "" {
		t.Fatal("签发令牌失败")
	}
	username, role, ok := service.Verify(token)
	if !ok || username != "alice" || role != "admin" {
		t.Fatalf("校验结果 = %q, %q, %v", username, role, ok)
	}

	for _, invalid := range []string{"", "not-a-token"} {
		if _, _, ok := service.Verify(invalid); ok {
			t.Fatalf("无效令牌 %q 不应通过校验", invalid)
		}
	}

	if !service.Delete("alice") {
		t.Fatal("注销会话失败")
	}
	if _, _, ok := service.Verify(token); ok {
		t.Fatal("注销后旧令牌仍然通过校验")
	}
	if service.Delete("") {
		t.Fatal("空用户名不应注销成功")
	}
}

// TestTokenRegistrationFailureIssuesNothing 断言会话登记失败时不签发任何令牌。
func TestTokenRegistrationFailureIssuesNothing(t *testing.T) {
	service := New("1234567890abcdef", failingStore{})

	if token := service.Create("alice", "admin"); token != "" {
		t.Fatalf("会话登记失败时不应签发令牌，实际拿到 %q", token)
	}
	if _, _, ok := service.Verify("whatever"); ok {
		t.Fatal("会话登记失败后不应有可用令牌")
	}
	if service.Delete("alice") {
		t.Fatal("存储出错时注销不应返回成功")
	}
}

func TestTokenReloginInvalidatesPrevious(t *testing.T) {
	service := newTestTokenService(t)

	first := service.Create("bob", "operator")
	if first == "" {
		t.Fatal("第一次签发令牌失败")
	}
	second := service.Create("bob", "operator")
	if second == "" {
		t.Fatal("第二次签发令牌失败")
	}
	if first == second {
		t.Fatal("两次登录不应签发出相同令牌")
	}
	if _, _, ok := service.Verify(first); ok {
		t.Fatal("同一用户再次登录后旧令牌仍然有效")
	}
	if username, role, ok := service.Verify(second); !ok || username != "bob" || role != "operator" {
		t.Fatalf("新令牌校验结果 = %q, %q, %v", username, role, ok)
	}
}
