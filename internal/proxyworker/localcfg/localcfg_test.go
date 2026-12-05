package localcfg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadOrCreateDefaultsAndStableRoute(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFile)

	cfg, _, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("首次加载失败：%v", err)
	}
	if cfg.Listen != ":27006" {
		t.Fatalf("默认 listen = %q", cfg.Listen)
	}
	if cfg.RPCListen != ":7950" {
		t.Fatalf("默认 rpc_listen = %q", cfg.RPCListen)
	}
	if cfg.DB != "proxy_worker.db" {
		t.Fatalf("默认 db = %q", cfg.DB)
	}
	if cfg.PortMin != 20000 || cfg.PortMax != 60000 {
		t.Fatalf("默认端口区间 = %d-%d", cfg.PortMin, cfg.PortMax)
	}
	if len(cfg.Keys.LocalKey) != 16 {
		t.Fatalf("keys.local_key 长度 = %d", len(cfg.Keys.LocalKey))
	}
	if !strings.HasPrefix(cfg.RoutePath, "/") {
		t.Fatalf("route_path = %q", cfg.RoutePath)
	}
	if _, err := os.Stat(filepath.Join(dir, "key.txt")); err != nil {
		t.Fatalf("key.txt 未生成：%v", err)
	}
	if !strings.Contains(cfg.ControlWSAddr(), cfg.RoutePath) {
		t.Fatalf("ControlWSAddr = %q", cfg.ControlWSAddr())
	}

	route, routePath, accessKey := cfg.Route, cfg.RoutePath, cfg.Keys.AccessKey
	cfg2, _, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("二次加载失败：%v", err)
	}
	if cfg2.Route != route || cfg2.RoutePath != routePath {
		t.Fatalf("路由未复用：%s/%s -> %s/%s", route, routePath, cfg2.Route, cfg2.RoutePath)
	}
	if cfg2.Keys.AccessKey != accessKey {
		t.Fatalf("接入密钥未复用")
	}
}

func TestValidateRejectsBadConfig(t *testing.T) {
	base := Config{
		Name: "n", Listen: ":27006", RPCListen: ":7950", RoutePath: "/x/y",
		PortMin: 20000, PortMax: 20100, ForwardBind: "0.0.0.0",
		Keys: Keys{LocalKey: "0123456789abcdef"},
	}
	if err := base.Validate(); err != nil {
		t.Fatalf("合法配置被拒：%v", err)
	}

	badKey := base
	badKey.Keys.LocalKey = "short"
	if err := badKey.Validate(); err == nil {
		t.Fatal("非法 keys.local_key 未被拒绝")
	}

	badRange := base
	badRange.PortMin, badRange.PortMax = 20100, 20000
	if err := badRange.Validate(); err == nil {
		t.Fatal("非法端口区间未被拒绝")
	}

	badRoute := base
	badRoute.RoutePath = "x/y"
	if err := badRoute.Validate(); err == nil {
		t.Fatal("非法 route_path 未被拒绝")
	}
}

func TestForwardPublicHostFallback(t *testing.T) {
	cfg := Config{PublicAddr: "1.2.3.4:27006"}
	if got := cfg.ForwardPublicHostValue(); got != "1.2.3.4" {
		t.Fatalf("ForwardPublicHostValue = %q", got)
	}
	cfg.ForwardPublicHost = "proxy.example.com"
	if got := cfg.ForwardPublicHostValue(); got != "proxy.example.com" {
		t.Fatalf("显式 ForwardPublicHost = %q", got)
	}
	if got := cfg.AccessAddr(30080); got != "proxy.example.com:30080" {
		t.Fatalf("AccessAddr = %q", got)
	}
}

// TestLoadOrCreateAdoptsLegacyConfig 断言旧版配置文件被认领：隧道端点路由与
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
	cfg, _, err := LoadOrCreate(path, "name=node-a", "port_min=30000", "port_max=30099", "rpc_addr=10.0.0.9:7950")
	if err != nil {
		t.Fatalf("应用覆盖失败：%v", err)
	}
	if cfg.Name != "node-a" || cfg.RPCAddr != "10.0.0.9:7950" {
		t.Fatalf("覆盖未生效：name=%q rpc_addr=%q", cfg.Name, cfg.RPCAddr)
	}
	if cfg.PortMin != 30000 || cfg.PortMax != 30099 {
		t.Fatalf("端口区间未覆盖：%d-%d", cfg.PortMin, cfg.PortMax)
	}
	reloaded, _, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("重载配置失败：%v", err)
	}
	if reloaded.Name != "node-a" || reloaded.PortMin != 30000 {
		t.Fatalf("覆盖未写回配置文件：name=%q port_min=%d", reloaded.Name, reloaded.PortMin)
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
	if _, _, err := LoadOrCreate(path, "port_min=abc"); err == nil {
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
