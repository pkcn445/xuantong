package localcfg

import (
	"os"
	"path/filepath"
	"testing"

	"xuantong/sdk/routes"
)

func TestLoadOrCreateDefaultsAndReuse(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFile)

	cfg, keyCreated, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	if !keyCreated {
		t.Fatal("首次启动应生成接入密钥")
	}
	if len(cfg.Keys.AccessKey) != 16 {
		t.Fatalf("接入密钥长度 = %d，期望 16", len(cfg.Keys.AccessKey))
	}
	if cfg.Listen != ":27005" || cfg.RPCListen != ":7940" {
		t.Fatalf("默认监听地址错误：listen=%s rpc=%s", cfg.Listen, cfg.RPCListen)
	}
	if len(cfg.ShellPorts) != 1 || cfg.ShellPorts[0] != 4444 {
		t.Fatalf("默认反弹端口 = %v，期望 [4444]", cfg.ShellPorts)
	}
	if cfg.ShellBind != "0.0.0.0" {
		t.Fatalf("默认 shell_bind = %q", cfg.ShellBind)
	}
	switch cfg.Route {
	case "", "http", "pty", "nc", "c2":
		t.Fatalf("新配置不应使用固定/空前缀：%q", cfg.Route)
	}
	if len(cfg.Route) != 8 {
		t.Fatalf("随机前缀长度 = %d，期望 8：%q", len(cfg.Route), cfg.Route)
	}
	if got := routes.PrefixOf(cfg.RoutePath); got != cfg.Route {
		t.Fatalf("route_path %q 的前缀 = %q，与 route 字段 %q 不一致", cfg.RoutePath, got, cfg.Route)
	}
	if _, err := os.Stat(filepath.Join(dir, "key.txt")); err != nil {
		t.Fatalf("key.txt 未生成：%v", err)
	}

	// 修改多端口并保存，二次加载应复用 route_path 与接入密钥。
	cfg.ShellBind = "127.0.0.1"
	cfg.ShellPorts = []int{5000, 5001}
	if err := cfg.Save(path); err != nil {
		t.Fatalf("Save: %v", err)
	}
	cfg2, keyCreated2, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("二次 LoadOrCreate: %v", err)
	}
	if keyCreated2 {
		t.Fatal("二次启动不应重新生成密钥")
	}
	if cfg2.Keys.AccessKey != cfg.Keys.AccessKey {
		t.Fatalf("接入密钥变化：%s -> %s", cfg.Keys.AccessKey, cfg2.Keys.AccessKey)
	}
	if cfg2.RoutePath != cfg.RoutePath {
		t.Fatalf("route_path 变化：%s -> %s", cfg.RoutePath, cfg2.RoutePath)
	}
	if len(cfg2.ShellPorts) != 2 || cfg2.ShellPorts[0] != 5000 || cfg2.ShellPorts[1] != 5001 {
		t.Fatalf("多端口未保留：%v", cfg2.ShellPorts)
	}
	if got := cfg2.ShellListenAddrs(); len(got) != 2 || got[0] != "127.0.0.1:5000" {
		t.Fatalf("ShellListenAddrs = %v", got)
	}
}

func TestValidatePorts(t *testing.T) {
	base := func() *Config {
		return &Config{
			Listen: ":27005", RPCListen: ":7940", RoutePath: "/nc/x",
			ShellPorts: []int{4444},
		}
	}
	if err := base().Validate(); err != nil {
		t.Fatalf("合法配置被拒：%v", err)
	}

	cases := []struct {
		name string
		mod  func(*Config)
	}{
		{"empty", func(c *Config) { c.ShellPorts = nil }},
		{"duplicate", func(c *Config) { c.ShellPorts = []int{4444, 4444} }},
		{"out-of-range", func(c *Config) { c.ShellPorts = []int{70000} }},
		{"operator-collision", func(c *Config) { c.ShellPorts = []int{27005} }},
		{"rpc-collision", func(c *Config) { c.ShellPorts = []int{7940} }},
		{"bad-route", func(c *Config) { c.RoutePath = "nc/x" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := base()
			tc.mod(c)
			if err := c.Validate(); err == nil {
				t.Fatal("期望校验失败，实际通过")
			}
		})
	}
}

func TestParseShellPorts(t *testing.T) {
	got, err := ParseShellPorts("4444,5555")
	if err != nil || len(got) != 2 || got[0] != 4444 || got[1] != 5555 {
		t.Fatalf("ParseShellPorts = %v, %v", got, err)
	}
	got, err = ParseShellPorts(":4444 5555,0.0.0.0:6666")
	if err != nil || len(got) != 3 || got[2] != 6666 {
		t.Fatalf("带地址写法解析失败：%v, %v", got, err)
	}
	got, err = ParseShellPorts("4444,4444")
	if err != nil || len(got) != 1 {
		t.Fatalf("重复端口未去重：%v, %v", got, err)
	}
	for _, raw := range []string{"", "abc", "0", "70000", "4444,abc"} {
		if _, err := ParseShellPorts(raw); err == nil {
			t.Fatalf("ParseShellPorts(%q) 期望失败", raw)
		}
	}
}

func TestTTLAndScrollbackClamp(t *testing.T) {
	c := &Config{OperatorTTLSeconds: 1, ScrollbackBytes: 1}
	if got := c.OperatorTTL().Seconds(); got != 10 {
		t.Fatalf("TTL 下限 = %v，期望 10s", got)
	}
	c.OperatorTTLSeconds = 3600
	if got := c.OperatorTTL().Seconds(); got != 600 {
		t.Fatalf("TTL 上限 = %v，期望 600s", got)
	}
	if got := c.Scrollback(); got != defaultScrollback {
		t.Fatalf("滚动缓存下限 = %d，期望 %d", got, defaultScrollback)
	}
}

// TestLoadOrCreateAdoptsLegacyConfig 断言旧版配置文件被认领：终端端点路由与
// 接入密钥原样保留（旧文件原地保留，回滚到旧版本二进制时它读的还是旧文件名）。
func TestLoadOrCreateAdoptsLegacyConfig(t *testing.T) {
	dir := t.TempDir()
	legacyPath := filepath.Join(dir, LegacyConfigFile)
	legacy, _, err := LoadOrCreate(legacyPath)
	if err != nil {
		t.Fatalf("准备旧配置失败：%v", err)
	}

	path := filepath.Join(dir, ConfigFile)
	cfg, _, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("认领旧配置失败：%v", err)
	}
	if cfg.Route != legacy.Route || cfg.RoutePath != legacy.RoutePath {
		t.Fatalf("认领后路由被改写：%q/%q != %q/%q", cfg.Route, cfg.RoutePath, legacy.Route, legacy.RoutePath)
	}
	if cfg.Keys.AccessKey != legacy.Keys.AccessKey {
		t.Fatal("认领后接入密钥被改写")
	}
	if _, err := os.Stat(legacyPath); err != nil {
		t.Fatalf("旧配置应原地保留：%v", err)
	}
}

// TestLoadOrCreateAppliesSets 断言 --set 覆盖生效并写回配置文件。
func TestLoadOrCreateAppliesSets(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFile)
	cfg, _, err := LoadOrCreate(path, "name=node-a", "shell_ports=4444,5555", "rpc_addr=10.0.0.9:7940")
	if err != nil {
		t.Fatalf("应用覆盖失败：%v", err)
	}
	if cfg.Name != "node-a" || cfg.RPCAddr != "10.0.0.9:7940" {
		t.Fatalf("覆盖未生效：name=%q rpc_addr=%q", cfg.Name, cfg.RPCAddr)
	}
	if len(cfg.ShellPorts) != 2 || cfg.ShellPorts[0] != 4444 || cfg.ShellPorts[1] != 5555 {
		t.Fatalf("反弹端口未按数组覆盖：%v", cfg.ShellPorts)
	}
	reloaded, _, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("重载配置失败：%v", err)
	}
	if reloaded.Name != "node-a" || len(reloaded.ShellPorts) != 2 {
		t.Fatalf("覆盖未写回配置文件：name=%q ports=%v", reloaded.Name, reloaded.ShellPorts)
	}
}

// TestLoadOrCreateRejectsBadSet 断言覆盖值非法时报错且不改写配置文件。
func TestLoadOrCreateRejectsBadSet(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFile)
	if _, _, err := LoadOrCreate(path); err != nil {
		t.Fatalf("首启生成配置失败：%v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取配置失败：%v", err)
	}
	if _, _, err := LoadOrCreate(path, "shell_ports=4444,abc"); err == nil {
		t.Fatal("类型不符的覆盖应当报错")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取配置失败：%v", err)
	}
	if string(before) != string(after) {
		t.Fatal("覆盖失败时不应改写配置文件")
	}
}
