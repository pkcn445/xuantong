package core

import (
	"encoding/json"
	"strings"
	"testing"

	"trojan_for_windows/config"
	"trojan_for_windows/profile"
)

// withProfile 临时替换编译期 profile，测试结束后还原。
func withProfile(t *testing.T, p profile.Profile) {
	t.Helper()
	orig := config.PROFILE
	t.Cleanup(func() { config.PROFILE = orig })
	config.PROFILE = p
}

func testProfile() profile.Profile {
	return profile.Profile{
		Method:              "POST",
		MountPrefix:         "/api/v1",
		RequestUserField:    "username",
		RequestDataField:    "image",
		Encoding:            "base64",
		HeartbeatQueryField: "q",
	}
}

// 心跳 GET 形态：上行数据进 query，请求体为空，URL 带路由后缀。
func TestControlRequestHeartbeatGET(t *testing.T) {
	p := testProfile()
	p.HeartbeatMethodGET = true
	p.HeartbeatSuffixes = []string{"beat.js"}
	withProfile(t, p)

	method, url, body := controlRequest("heartbeat", "/r/uuid", []byte("hello"))
	if method != "GET" {
		t.Fatalf("method = %q，期望 GET", method)
	}
	if body != nil {
		t.Fatalf("GET 形态不应带请求体：%s", body)
	}
	if !strings.Contains(url, "/r/uuid/beat.js?q=") {
		t.Fatalf("URL 未带后缀与 query：%s", url)
	}
}

// 上行数据超长时回落 POST。
func TestControlRequestHeartbeatGETFallback(t *testing.T) {
	p := testProfile()
	p.HeartbeatMethodGET = true
	withProfile(t, p)

	// base64 后 1336 字节，未超上限 → GET
	small := make([]byte, 1000)
	method, _, body := controlRequest("heartbeat", "/r/uuid", small)
	if method != "GET" {
		t.Fatalf("未超限时 method = %q，期望 GET", method)
	}
	if body != nil {
		t.Fatal("GET 形态不应带请求体")
	}

	// base64 后 2668 字节，超上限 → 回落 POST
	oversize := make([]byte, 2000)
	method, _, body = controlRequest("heartbeat", "/r/uuid", oversize)
	if method != "POST" {
		t.Fatalf("超限时 method = %q，期望回落 POST", method)
	}
	if body == nil {
		t.Fatal("回落 POST 时必须带请求体")
	}
}

// 非心跳操作即便开着 GET 形态也走 POST。
func TestControlRequestNonHeartbeatStaysPOST(t *testing.T) {
	p := testProfile()
	p.HeartbeatMethodGET = true
	withProfile(t, p)

	method, _, body := controlRequest("result", "/r/uuid", []byte("x"))
	if method != "POST" {
		t.Fatalf("method = %q，期望 POST", method)
	}
	if body == nil {
		t.Fatal("POST 必须带请求体")
	}
}

// 路由后缀按操作取对应池；未配置池时不追加。
func TestControlRequestSuffixPool(t *testing.T) {
	p := testProfile()
	p.ResultSuffixes = []string{"res.css"}
	withProfile(t, p)

	_, url, _ := controlRequest("result", "/r/uuid", []byte("x"))
	if !strings.Contains(url, "/r/uuid/res.css") {
		t.Fatalf("结果回报 URL 未带后缀：%s", url)
	}
	_, url, _ = controlRequest("alive", "/r/uuid", []byte("x"))
	if strings.Contains(url, "/r/uuid/res.css") {
		t.Fatalf("上线请求不应带结果池后缀：%s", url)
	}
}

// 请求体合成伪装字段；与信封字段同名的伪装字段不得覆盖信封。
func TestEnvelopeIncludesExtraFields(t *testing.T) {
	p := testProfile()
	p.RequestExtraFields = map[string]string{"_": "static/app.js", "image": "clobber"}
	withProfile(t, p)

	body := envelope("username", "image", "DATA")
	var fields map[string]string
	if err := json.Unmarshal(body, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["_"] != "static/app.js" {
		t.Fatalf("伪装字段未合成：%v", fields)
	}
	if fields["image"] != "DATA" {
		t.Fatalf("伪装字段覆盖了信封数据字段：%v", fields)
	}
	if fields["username"] != "test" {
		t.Fatalf("信封用户字段被改写：%v", fields)
	}
}
