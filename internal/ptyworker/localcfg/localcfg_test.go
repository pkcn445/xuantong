package localcfg

import (
	"os"
	"path/filepath"
	"testing"

	"xuantong/sdk/routes"
)

// TestLoadOrCreateGeneratesAndReuses 断言首启自动生成配置与 key.txt，
// 二次启动 route 与接入密钥保持不变（重启复用路由，已下发的会话地址不失效）。
func TestLoadOrCreateGeneratesAndReuses(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFile)

	cfg, keyCreated, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("首启生成配置失败：%v", err)
	}
	if !keyCreated {
		t.Fatal("首启应新生成了接入密钥")
	}
	if cfg.RoutePath == "" {
		t.Fatal("首启应生成终端端点随机路由")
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
	if cfg.Keys.AccessKey == "" {
		t.Fatal("首启应生成接入密钥")
	}
	if _, err := os.Stat(KeyPath(path)); err != nil {
		t.Fatalf("key.txt 未生成：%v", err)
	}

	// 二次启动：路由与密钥都不变
	cfg2, keyCreated2, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("二次加载失败：%v", err)
	}
	if keyCreated2 {
		t.Fatal("二次启动不应重新生成接入密钥")
	}
	if cfg2.RoutePath != cfg.RoutePath || cfg2.Route != cfg.Route {
		t.Fatalf("终端端点路由应复用：%q/%q != %q/%q", cfg2.RoutePath, cfg2.Route, cfg.RoutePath, cfg.Route)
	}
	if cfg2.Keys.AccessKey != cfg.Keys.AccessKey {
		t.Fatalf("接入密钥应保持不变")
	}
	if cfg2.TerminalWSAddr() != cfg.TerminalWSAddr() {
		t.Fatalf("终端地址应保持不变：%q != %q", cfg2.TerminalWSAddr(), cfg.TerminalWSAddr())
	}
}

// TestRegenKeyRotates 断言 --regen-key 会轮换接入密钥并同步 key.txt。
func TestRegenKeyRotates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFile)

	cfg, _, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("首启生成配置失败：%v", err)
	}
	old := cfg.Keys.AccessKey
	if err := cfg.RegenKey(path); err != nil {
		t.Fatalf("轮换密钥失败：%v", err)
	}
	if cfg.Keys.AccessKey == old {
		t.Fatal("轮换后密钥应变化")
	}
	content, err := os.ReadFile(KeyPath(path))
	if err != nil {
		t.Fatalf("读取 key.txt 失败：%v", err)
	}
	if string(content) != cfg.Keys.AccessKey+"\n" {
		t.Fatalf("key.txt 与配置不一致：%q != %q", string(content), cfg.Keys.AccessKey)
	}
}

// TestTerminalWSAddr 断言终端地址由对外地址与随机路由拼成。
func TestTerminalWSAddr(t *testing.T) {
	cfg := &Config{PublicAddr: "10.0.0.6:27004", RoutePath: "/pty/abc"}
	if got := cfg.TerminalWSAddr(); got != "ws://10.0.0.6:27004/pty/abc" {
		t.Fatalf("终端地址不符：%q", got)
	}
	// 已带 scheme 的原样保留
	cfg2 := &Config{PublicAddr: "wss://example.com:27004", RoutePath: "/pty/abc"}
	if got := cfg2.TerminalWSAddr(); got != "wss://example.com:27004/pty/abc" {
		t.Fatalf("带 scheme 的终端地址不符：%q", got)
	}
}

// TestLoadOrCreateAdoptsLegacyConfig 断言旧版配置文件被认领：路由与接入密钥
// 原样保留（旧文件原地保留，回滚到旧版本二进制时它读的还是旧文件名）。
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
	cfg, _, err := LoadOrCreate(path, "name=node-a", "rpc_addr=10.0.0.9:7930")
	if err != nil {
		t.Fatalf("应用覆盖失败：%v", err)
	}
	if cfg.Name != "node-a" || cfg.RPCAddr != "10.0.0.9:7930" {
		t.Fatalf("覆盖未生效：name=%q rpc_addr=%q", cfg.Name, cfg.RPCAddr)
	}
	reloaded, _, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("重载配置失败：%v", err)
	}
	if reloaded.Name != "node-a" || reloaded.RPCAddr != "10.0.0.9:7930" {
		t.Fatalf("覆盖未写回配置文件：name=%q rpc_addr=%q", reloaded.Name, reloaded.RPCAddr)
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
	if _, _, err := LoadOrCreate(path, "no_such_field=1"); err == nil {
		t.Fatal("未知字段的覆盖应当报错")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取配置失败：%v", err)
	}
	if string(before) != string(after) {
		t.Fatal("覆盖失败时不应改写配置文件")
	}
}
