package localcfg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestParseRelayAllowMatch 覆盖 relay.allow 支持的五种写法与匹配语义。
func TestParseRelayAllowMatch(t *testing.T) {
	cases := []struct {
		name    string
		entries []string
		target  string
		want    bool
	}{
		{"裸 CIDR 任意端口命中", []string{"10.0.0.0/8"}, "10.1.2.3:1", true},
		{"裸 CIDR 任意端口未命中", []string{"10.0.0.0/8"}, "11.1.2.3:1", false},
		{"CIDR 指定端口命中", []string{"10.0.0.0/8:27003"}, "10.1.2.3:27003", true},
		{"CIDR 指定端口未命中", []string{"10.0.0.0/8:27003"}, "10.1.2.3:27004", false},
		{"host:port 命中", []string{"192.168.1.5:445"}, "192.168.1.5:445", true},
		{"host:port 未命中", []string{"192.168.1.5:445"}, "192.168.1.6:445", false},
		{"端口段起点命中", []string{"192.168.1.5:27003-27010"}, "192.168.1.5:27003", true},
		{"端口段终点命中", []string{"192.168.1.5:27003-27010"}, "192.168.1.5:27010", true},
		{"端口段越界未命中", []string{"192.168.1.5:27003-27010"}, "192.168.1.5:27011", false},
		{"通配端口命中任意主机", []string{"*:27003"}, "203.0.113.9:27003", true},
		{"通配端口未命中其它端口", []string{"*:27003"}, "203.0.113.9:27004", false},
		{"域名大小写不敏感", []string{"Proxy.Example.COM:8080"}, "proxy.example.com:8080", true},
		{"IPv6 地址命中", []string{"[2001:db8::1]:80"}, "[2001:db8::1]:80", true},
		{"IPv6 地址未命中", []string{"[2001:db8::1]:80"}, "[2001:db8::2]:80", false},
		{"IPv6 CIDR 命中", []string{"[2001:db8::/64]:443"}, "[2001:db8::5]:443", true},
		{"裸 IPv6 CIDR 任意端口", []string{"2001:db8::/64"}, "[2001:db8::9]:1234", true},
		{"目标缺端口按未命中", []string{"*:27003"}, "203.0.113.9", false},
		{"目标端口越界按未命中", []string{"*:27003"}, "203.0.113.9:70000", false},
		{"多规则任一命中", []string{"10.0.0.0/8:80", "192.168.1.5:445"}, "192.168.1.5:445", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rules, err := ParseRelayAllow(tc.entries)
			if err != nil {
				t.Fatalf("解析 %v 失败：%v", tc.entries, err)
			}
			if got := MatchRelayAllow(rules, tc.target); got != tc.want {
				t.Fatalf("MatchRelayAllow(%q) = %v，期望 %v", tc.target, got, tc.want)
			}
		})
	}
}

// TestParseRelayAllowRejectsInvalid 断言非法条目被拒绝（fail-closed），
// 而不是静默忽略。
func TestParseRelayAllowRejectsInvalid(t *testing.T) {
	bad := []string{
		"",
		"  ",
		"10.0.0.0/8:",
		":80",
		"10.0.0.0/33:80",
		"1.2.3.4:0",
		"1.2.3.4:65536",
		"1.2.3.4:9000-8000",
		"1.2.3.4:abc",
		"1.2.3.4",
		"[2001:db8::1]",
		"2001:db8::1:80",
		"10.0.0.0/8 80",
		"[::1]:80:90",
		"*",
	}
	for _, entry := range bad {
		if _, err := ParseRelayAllow([]string{entry}); err == nil {
			t.Fatalf("非法条目 %q 应被拒绝", entry)
		}
	}
	if _, err := ParseRelayAllow([]string{"10.0.0.0/8:80", "bad"}); err == nil {
		t.Fatal("任一条非法时整体应被拒绝")
	}
}

// TestRelayValidate 断言 relay 段校验：空白名单合法、非法条目报错。
func TestRelayValidate(t *testing.T) {
	if err := (Relay{}).Validate(); err != nil {
		t.Fatalf("空 relay 配置应合法：%v", err)
	}
	if err := (Relay{Enabled: true, Allow: []string{"10.0.0.0/8:27003"}}).Validate(); err != nil {
		t.Fatalf("合法白名单应通过：%v", err)
	}
	if err := (Relay{Enabled: true, Allow: []string{"10.0.0.0/8:99999"}}).Validate(); err == nil {
		t.Fatal("非法白名单应在配置校验期报错")
	}
}

// TestLoadOrCreateRejectsInvalidRelayAllow 断言配置文件里的非法
// lateral.relay.allow 会让节点启动失败，且错误信息指出具体条目。
func TestLoadOrCreateRejectsInvalidRelayAllow(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFile)
	raw := []byte(`{
  "name": "bad-relay",
  "lateral": {"relay": {"enabled": true, "allow": ["10.0.0.0/8:not-a-port"]}}
}`)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	_, _, err := LoadOrCreate(path)
	if err == nil {
		t.Fatal("非法 relay.allow 应导致加载失败")
	}
	if !strings.Contains(err.Error(), "relay") {
		t.Fatalf("错误信息应指出配置段：%v", err)
	}
}

// TestLoadOrCreateKeepsRelayAllow 断言合法的 relay 段原样读回，不被缺省值覆盖。
func TestLoadOrCreateKeepsRelayAllow(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFile)
	raw := []byte(`{
  "name": "relay-node",
  "lateral": {"relay": {"enabled": true, "allow": ["10.0.0.0/8:27003", "*:445"], "max_streams": 4, "max_bytes_per_stream": 1024}}
}`)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("加载合法 relay 配置失败：%v", err)
	}
	if !cfg.Lateral.Relay.Enabled || len(cfg.Lateral.Relay.Allow) != 2 {
		t.Fatalf("relay 配置被改写：%+v", cfg.Lateral.Relay)
	}
	if cfg.Lateral.Relay.MaxStreams != 4 || cfg.Lateral.Relay.MaxBytesPerStream != 1024 {
		t.Fatalf("relay 上限被改写：%+v", cfg.Lateral.Relay)
	}
	rules, err := cfg.Lateral.Relay.AllowRules()
	if err != nil {
		t.Fatalf("白名单解析失败：%v", err)
	}
	if !MatchRelayAllow(rules, "10.1.2.3:27003") || !MatchRelayAllow(rules, "1.2.3.4:445") {
		t.Fatal("读回的白名单未按预期匹配")
	}
}
