package localcfg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xuantong/sdk/routes"
)

// TestLoadOrCreateDropsDeprecatedMasterRPC 断言旧配置里的 master_rpc 会被忽略：
// 加载成功、有效字段保留、回写文件不再包含该键。
func TestLoadOrCreateDropsDeprecatedMasterRPC(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFile)
	legacy := []byte(`{
  "name": "legacy-file",
  "master_rpc": "127.0.0.1:7900"
}`)
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatalf("写入旧配置失败：%v", err)
	}

	cfg, keyCreated, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("加载旧配置失败：%v", err)
	}
	if !keyCreated {
		t.Fatal("首启应生成接入密钥")
	}
	if cfg.Name != "legacy-file" {
		t.Fatalf("旧配置的有效字段应保留：%q", cfg.Name)
	}
	if len(cfg.Routes) != routes.DataCount {
		t.Fatalf("应补齐 %d 条数据面路由，当前 %d", routes.DataCount, len(cfg.Routes))
	}
	if _, err := os.Stat(KeyPath(path)); err != nil {
		t.Fatalf("key.txt 未生成：%v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取回写配置失败：%v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("回写配置不是合法 JSON：%v", err)
	}
	if _, ok := raw["master_rpc"]; ok {
		t.Fatalf("回写配置不应再包含 master_rpc：%s", data)
	}
}

// TestLoadOrCreateRandomRoutePrefix 断言全新配置生成随机前缀，7 条数据面路由共用该前缀，
// 且重启后原样复用。
func TestLoadOrCreateRandomRoutePrefix(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFile)

	cfg, _, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("首启生成配置失败：%v", err)
	}
	switch cfg.Route {
	case "", "http", "pty", "nc", "c2":
		t.Fatalf("新配置不应使用固定/空前缀：%q", cfg.Route)
	}
	if len(cfg.Route) != 8 {
		t.Fatalf("随机前缀长度 = %d，期望 8：%q", len(cfg.Route), cfg.Route)
	}
	if len(cfg.Routes) != routes.DataCount {
		t.Fatalf("路由条数 = %d，期望 %d", len(cfg.Routes), routes.DataCount)
	}
	for _, route := range cfg.Routes {
		if got := routes.PrefixOf(route); got != cfg.Route {
			t.Fatalf("路由 %q 的前缀 = %q，与 route 字段 %q 不一致", route, got, cfg.Route)
		}
	}

	cfg2, _, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("二次加载失败：%v", err)
	}
	if cfg2.Route != cfg.Route || strings.Join(cfg2.Routes, ",") != strings.Join(cfg.Routes, ",") {
		t.Fatalf("重启后路由应复用：%q -> %q", cfg.Route, cfg2.Route)
	}
}

// TestLoadOrCreateAdoptsLegacyConfig 断言旧版配置文件被认领：数据面路由与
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
	if cfg.Route != legacy.Route {
		t.Fatalf("认领后路由前缀被改写：%q != %q", cfg.Route, legacy.Route)
	}
	if strings.Join(cfg.Routes, ",") != strings.Join(legacy.Routes, ",") {
		t.Fatalf("认领后数据面路由被改写：%v != %v", cfg.Routes, legacy.Routes)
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
	cfg, _, err := LoadOrCreate(path, "name=node-a", "storage.local.root=/srv/data", "rpc_addr=10.0.0.9:7920")
	if err != nil {
		t.Fatalf("应用覆盖失败：%v", err)
	}
	if cfg.Name != "node-a" || cfg.Storage.Local.Root != "/srv/data" || cfg.RPCAddr != "10.0.0.9:7920" {
		t.Fatalf("覆盖未生效：name=%q root=%q rpc_addr=%q", cfg.Name, cfg.Storage.Local.Root, cfg.RPCAddr)
	}
	reloaded, _, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("重载配置失败：%v", err)
	}
	if reloaded.Name != "node-a" || reloaded.Storage.Local.Root != "/srv/data" {
		t.Fatalf("覆盖未写回配置文件：name=%q root=%q", reloaded.Name, reloaded.Storage.Local.Root)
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
