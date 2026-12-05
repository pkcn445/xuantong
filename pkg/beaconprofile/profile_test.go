package beaconprofile

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDefaultIsValid(t *testing.T) {
	p := Default()
	p.Normalize()
	if err := p.Validate(); err != nil {
		t.Fatalf("默认 profile 应合法：%v", err)
	}
	if p.Scheme() != "http" {
		t.Fatalf("默认 scheme = %s，期望 http", p.Scheme())
	}
	if p.Scheduler.SleepSeconds != 10 || p.Scheduler.JitterPercent != 20 {
		t.Fatalf("默认调度参数不匹配：%+v", p.Scheduler)
	}
}

func TestUnmarshalKeepsExplicitZeroJitter(t *testing.T) {
	var p Profile
	raw := []byte(`{"name":"custom","scheduler":{"jitter_percent":0}}`)
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	p.Normalize()
	if p.Scheduler.JitterPercent != 0 {
		t.Fatalf("显式 jitter=0 被覆盖为 %d", p.Scheduler.JitterPercent)
	}
	if p.Scheduler.SleepSeconds != 10 {
		t.Fatalf("缺省 sleep 未回填：%d", p.Scheduler.SleepSeconds)
	}
	if err := p.Validate(); err != nil {
		t.Fatalf("显式 jitter=0 应合法：%v", err)
	}
}

func TestUnmarshalKeepsExplicitPersistFalse(t *testing.T) {
	var p Profile
	if err := json.Unmarshal([]byte(`{"crypto":{"persist_session":false}}`), &p); err != nil {
		t.Fatal(err)
	}
	if p.Crypto.PersistSession {
		t.Fatal("显式 persist_session=false 被覆盖")
	}
}

func TestApplyDefaultsWhenProfileAbsent(t *testing.T) {
	var p Profile
	p.ApplyDefaults()
	if !p.Present() || p.Name != "default" || p.Transport.Method != "POST" {
		t.Fatalf("未配置 profile 时未铺默认值：%+v", p)
	}
}

func TestNormalizeMountPrefix(t *testing.T) {
	cases := map[string]string{
		"api/v2":   "/api/v2",
		"/api/v2/": "/api/v2",
		"/":        "/",
	}
	for in, want := range cases {
		p := Default()
		p.MountPrefix = in
		p.Normalize()
		if p.MountPrefix != want {
			t.Fatalf("Normalize(%q) = %q，期望 %q", in, p.MountPrefix, want)
		}
	}
}

func TestValidateRejectsBadProfiles(t *testing.T) {
	tests := []struct {
		name string
		mut  func(*Profile)
	}{
		{"method", func(p *Profile) { p.Transport.Method = "GET" }},
		{"encoding", func(p *Profile) { p.Encoding = "rot13" }},
		{"envelope-same", func(p *Profile) { p.Envelope.RequestDataField = p.Envelope.RequestUserField }},
		{"padding", func(p *Profile) { p.Padding.MaxBytes = 4097 }},
		{"status", func(p *Profile) { p.Response.StatusOK = 42 }},
		{"status-no-body", func(p *Profile) { p.Response.StatusOK = 204 }},
		{"tls-pair", func(p *Profile) { p.TLS.CertFile = "a.crt" }},
		{"pin", func(p *Profile) { p.TLS.PinSHA256 = "zz" }},
		{"salt", func(p *Profile) { p.Crypto.BeaconSalt = "xyz" }},
		{"rsa", func(p *Profile) { p.Crypto.RSABits = 1024 }},
		{"header", func(p *Profile) { p.Crypto.IDHeader = "bad header" }},
		{"same-header", func(p *Profile) { p.Crypto.HandshakeHeader = p.Crypto.IDHeader }},
		{"skew", func(p *Profile) { p.Crypto.TimestampSkewSeconds = 10 }},
		{"replay", func(p *Profile) { p.Crypto.ReplayTTLSeconds = 100 }},
		{"sleep", func(p *Profile) { p.Scheduler.SleepSeconds = 0 }},
		{"jitter", func(p *Profile) { p.Scheduler.JitterPercent = 91 }},
		{"backoff", func(p *Profile) { p.Scheduler.RetryBackoffMaxSeconds = 1 }},
		{"kill-date", func(p *Profile) { p.Scheduler.KillDate = "2026-13-01" }},
		{"working-hours", func(p *Profile) { p.Scheduler.WorkingHours.Enabled = true; p.Scheduler.WorkingHours.Start = "25:00" }},
		{"proxy", func(p *Profile) { p.Transport.Proxy.Mode = "manual"; p.Transport.Proxy.URL = "not a url" }},
		{"header-value", func(p *Profile) { p.Transport.Headers = map[string]string{"X-Test": "a\r\nb"} }},
	}
	for _, tt := range tests {
		p := Default()
		tt.mut(&p)
		if err := p.Validate(); err == nil {
			t.Fatalf("%s: 非法 profile 未被拒绝", tt.name)
		}
	}
}

func TestParseKillDate(t *testing.T) {
	if _, err := ParseKillDate("2026-12-31"); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseKillDate("2026-12-31T10:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseKillDate("tomorrow"); err == nil {
		t.Fatal("非法日期未被拒绝")
	}
}

func TestParsePin(t *testing.T) {
	if _, err := ParsePin(strings.Repeat("ab", 32)); err != nil {
		t.Fatal(err)
	}
	if _, err := ParsePin("abc"); err == nil {
		t.Fatal("短 pin 未被拒绝")
	}
}
