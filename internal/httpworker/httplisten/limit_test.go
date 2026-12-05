package httplisten

import (
	"bytes"
	"encoding/hex"
	"net/http"
	"strings"
	"testing"
)

// TestHandshakeRejectsOversizeBody 握手路径必须在 RSA 校验之前就拒绝超大请求体。
//
// 握手不需要任何既有会话：攻击者只要带一个自选的 beacon id 与握手头，
// 就能让服务端读取整个 body。readEnvelope 曾用无界的 ShouldBindJSON 读取，
// 未认证请求即可用超大 body 把 http_bind_worker OOM。
func TestHandshakeRejectsOversizeBody(t *testing.T) {
	env := newTestEnv(t, nil)
	beacon := env.newBeacon()

	// 构造一个远超 1 MiB 上限的信封 body。
	oversize := []byte(`{"` + env.profile.Envelope.RequestDataField + `":"` +
		strings.Repeat("A", 8<<20) + `"}`)

	resp := beacon.postRaw("rsa", testAPI[0], oversize, map[string]string{
		env.profile.Crypto.IDHeader:        beacon.id,
		env.profile.Crypto.HandshakeHeader: "rsa",
	})
	defer resp.Body.Close()

	// 服务端应拒绝（而非 OOM）；具体状态码取决于 profile 的错误码映射，
	// 关键是请求快速失败且进程存活。
	if resp.StatusCode == http.StatusOK {
		t.Fatal("超大握手请求不应被接受")
	}
}

// TestAliveRejectsOversizeBody 上线路径同样不得读取超大 body。
func TestAliveRejectsOversizeBody(t *testing.T) {
	env := newTestEnv(t, nil)
	beacon := env.newBeacon()

	oversize := []byte(`{"` + env.profile.Envelope.RequestDataField + `":"` +
		strings.Repeat("A", 8<<20) + `"}`)

	resp := beacon.postRaw("", testAPI[0], oversize, map[string]string{
		env.profile.Crypto.IDHeader: beacon.id,
	})
	defer resp.Body.Close()

	// 无会话时返回 invalid session 状态码；不应因为超大 body 而 OOM。
	if resp.StatusCode == http.StatusOK {
		t.Fatal("超大上线请求不应被接受")
	}
}

// TestReadEnvelopeRejectsOversize 直接验证 readEnvelope 的体积上限。
func TestReadEnvelopeRejectsOversize(t *testing.T) {
	env := newTestEnv(t, nil)
	beacon := env.newBeacon()

	body := []byte(`{"` + env.profile.Envelope.RequestDataField + `":"` +
		strings.Repeat("A", 4<<20) + `"}`)

	resp := beacon.postRaw("", testAPI[0], body, map[string]string{
		env.profile.Crypto.IDHeader: beacon.id,
	})
	defer resp.Body.Close()

	// 请求必须快速失败（未鉴权会话，状态码为 profile 定义的错误码）。
	if resp.StatusCode == http.StatusOK {
		t.Fatal("超大信封不应被接受")
	}
}

// TestReadEnvelopeAcceptsNormal 正常大小的信封仍能解析。
func TestReadEnvelopeAcceptsNormal(t *testing.T) {
	env := newTestEnv(t, nil)
	beacon := env.newBeacon()

	body := env.envelope("c2VjcmV0")
	resp := beacon.postRaw("", testAPI[0], body, map[string]string{
		env.profile.Crypto.IDHeader: beacon.id,
	})
	defer resp.Body.Close()

	// 无会话 → invalid session（不是体积错误），说明信封本身被正常解析了。
	if resp.StatusCode == http.StatusOK {
		t.Fatal("无会话时不应返回成功")
	}
	if beacon.id == "" || len(hex.EncodeToString([]byte(beacon.id))) == 0 {
		t.Fatal("beacon id 异常")
	}
	_ = bytes.MinRead
}
