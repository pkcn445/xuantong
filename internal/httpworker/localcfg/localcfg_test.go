package localcfg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xuantong/sdk/routes"
)

// TestLoadOrCreateDropsDeprecatedFields 断言旧配置里的 master_rpc/standalone
// 会被忽略：加载成功、有效字段保留、回写文件不再包含这两个键。
func TestLoadOrCreateDropsDeprecatedFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFile)
	legacy := []byte(`{
  "name": "legacy-http",
  "master_rpc": "127.0.0.1:7900",
  "standalone": true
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
	if cfg.Name != "legacy-http" {
		t.Fatalf("旧配置的有效字段应保留：%q", cfg.Name)
	}
	if len(cfg.Routes) != routes.ControlCount {
		t.Fatalf("应补齐 %d 条控制面路由，当前 %d", routes.ControlCount, len(cfg.Routes))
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
	for _, key := range []string{"master_rpc", "standalone"} {
		if _, ok := raw[key]; ok {
			t.Fatalf("回写配置不应再包含 %s：%s", key, data)
		}
	}
}

// TestLoadOrCreateRandomRoutePrefix 断言全新配置生成随机前缀，且重启后原样复用。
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

// TestLoadOrCreateBackfillsPrefixFromRoutes 断言缺 route 但有存量路由时，
// 从首条路由回填前缀，而不是生成会与存量路由不匹配的新前缀。
// TestLoadOrCreateBackfillsProfile 断言旧配置首次加载会写入默认 profile，
// 并用旧的 sleep_time 作为初始 sleep。
func TestLoadOrCreateBackfillsProfile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFile)
	legacy := []byte(`{"name":"legacy-http","sleep_time":"37"}`)
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("加载旧配置失败：%v", err)
	}
	if !cfg.Profile.Present() {
		t.Fatal("profile 未被回填")
	}
	if cfg.Profile.Scheduler.SleepSeconds != 37 || cfg.SleepTime != "37" {
		t.Fatalf("sleep 未同步：profile=%d sleep_time=%q", cfg.Profile.Scheduler.SleepSeconds, cfg.SleepTime)
	}
	data, _ := os.ReadFile(path)
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["profile"]; !ok {
		t.Fatal("回写配置缺少 profile")
	}
}

// TestLoadOrCreateRejectsInvalidProfile 断言非法 profile 不会被静默收敛。
func TestLoadOrCreateRejectsInvalidProfile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFile)
	raw := []byte(`{"name":"bad","profile":{"transport":{"method":"GET"}}}`)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadOrCreate(path); err == nil {
		t.Fatal("非法 profile 应导致加载失败")
	}
}

func TestEnsureBeaconSalt(t *testing.T) {
	cfg := &Config{}
	if err := cfg.applyDefaults(); err != nil {
		t.Fatal(err)
	}
	created, err := cfg.EnsureBeaconSalt()
	if err != nil || !created {
		t.Fatalf("首次生成 salt 失败：created=%v err=%v", created, err)
	}
	if len(cfg.Profile.Crypto.BeaconSalt) != 32 {
		t.Fatalf("salt 长度 = %d，期望 32", len(cfg.Profile.Crypto.BeaconSalt))
	}
	created, err = cfg.EnsureBeaconSalt()
	if err != nil || created {
		t.Fatalf("已有 salt 不应重复生成：created=%v err=%v", created, err)
	}
}

// TestEnsurePayloadSecret 断言监听器秘密首次生成后**永不轮换**：
// 第二次调用既不重新生成也不改写已有值——轮换会让全部存量载荷的证明校验失败。
func TestEnsurePayloadSecret(t *testing.T) {
	cfg := &Config{}
	if err := cfg.applyDefaults(); err != nil {
		t.Fatal(err)
	}
	created, err := cfg.EnsurePayloadSecret()
	if err != nil || !created {
		t.Fatalf("首次生成监听器秘密失败：created=%v err=%v", created, err)
	}
	if len(cfg.Keys.PayloadSecret) != 64 {
		t.Fatalf("监听器秘密长度 = %d，期望 64（32 字节 hex）", len(cfg.Keys.PayloadSecret))
	}
	first := cfg.Keys.PayloadSecret
	created, err = cfg.EnsurePayloadSecret()
	if err != nil || created {
		t.Fatalf("已有监听器秘密不应重新生成：created=%v err=%v", created, err)
	}
	if cfg.Keys.PayloadSecret != first {
		t.Fatal("监听器秘密被改写")
	}
}

// TestPayloadSecretBytes 断言监听器秘密的读取：合法 hex 还原成 32 字节，
// 非法 hex 与长度不符都报错（拿不到判据就不放行）。
func TestPayloadSecretBytes(t *testing.T) {
	cfg := &Config{Keys: Keys{PayloadSecret: strings.Repeat("ab", 32)}}
	raw, err := cfg.PayloadSecretBytes()
	if err != nil {
		t.Fatalf("读取监听器秘密失败：%v", err)
	}
	if len(raw) != 32 {
		t.Fatalf("监听器秘密长度 = %d，期望 32", len(raw))
	}

	cfg = &Config{Keys: Keys{PayloadSecret: "zzzz"}}
	if _, err := cfg.PayloadSecretBytes(); err == nil {
		t.Fatal("非法 hex 应报错")
	}
	cfg = &Config{Keys: Keys{PayloadSecret: strings.Repeat("ab", 8)}}
	if _, err := cfg.PayloadSecretBytes(); err == nil {
		t.Fatal("长度不符应报错")
	}
}

// TestLoadOrCreateBackfillsProofMode 断言旧配置加载后补上载荷证明模式与绑定策略的缺省值，
// 且配置里显式写的取值不被覆盖。
func TestLoadOrCreateBackfillsProofMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFile)
	if err := os.WriteFile(path, []byte(`{"name":"legacy-http"}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("加载旧配置失败：%v", err)
	}
	if cfg.Profile.Crypto.PayloadProof != "required" {
		t.Fatalf("payload_proof = %q，期望缺省 required", cfg.Profile.Crypto.PayloadProof)
	}
	if cfg.Profile.Crypto.PayloadBind != "loose" {
		t.Fatalf("payload_bind = %q，期望缺省 loose", cfg.Profile.Crypto.PayloadBind)
	}

	// 显式取值不被缺省值覆盖。
	path2 := filepath.Join(dir, "explicit.json")
	raw := []byte(`{"name":"explicit","profile":{"crypto":{"payload_proof":"optional","payload_bind":"strict"}}}`)
	if err := os.WriteFile(path2, raw, 0600); err != nil {
		t.Fatal(err)
	}
	cfg2, _, err := LoadOrCreate(path2)
	if err != nil {
		t.Fatalf("加载显式配置失败：%v", err)
	}
	if cfg2.Profile.Crypto.PayloadProof != "optional" || cfg2.Profile.Crypto.PayloadBind != "strict" {
		t.Fatalf("显式取值被覆盖：proof=%q bind=%q",
			cfg2.Profile.Crypto.PayloadProof, cfg2.Profile.Crypto.PayloadBind)
	}
}

func TestLoadOrCreateBackfillsPrefixFromRoutes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFile)
	existing := []string{
		"/keepme/a", "/keepme/b", "/keepme/c",
		"/keepme/d", "/keepme/e", "/keepme/f",
	}
	raw, err := json.Marshal(map[string]any{"name": "legacy", "routes": existing})
	if err != nil {
		t.Fatalf("构造测试配置失败：%v", err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatalf("写入测试配置失败：%v", err)
	}

	cfg, _, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("加载配置失败：%v", err)
	}
	if cfg.Route != "keepme" {
		t.Fatalf("route = %q，期望从存量路由回填 keepme", cfg.Route)
	}
	if strings.Join(cfg.Routes, ",") != strings.Join(existing, ",") {
		t.Fatalf("存量路由被改写：%v", cfg.Routes)
	}
}

// TestLoadOrCreateBackfillsLimits 断言不含 limits 段的旧配置能读出缺省上限，
// 且既有的显式取值不被改写。
func TestLoadOrCreateBackfillsLimits(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFile)
	legacy := []byte(`{
  "name": "legacy-http",
  "keys": {"access_key": "0123456789abcdef"}
}`)
	if err := os.WriteFile(path, legacy, 0600); err != nil {
		t.Fatalf("写入旧配置失败：%v", err)
	}
	cfg, _, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("加载旧配置失败：%v", err)
	}
	if cfg.Limits.MaxSessions != DefaultMaxSessions {
		t.Fatalf("max_sessions = %d，期望缺省 %d", cfg.Limits.MaxSessions, DefaultMaxSessions)
	}
	if cfg.Limits.MaxHosts != DefaultMaxHosts {
		t.Fatalf("max_hosts = %d，期望缺省 %d", cfg.Limits.MaxHosts, DefaultMaxHosts)
	}
}

// TestLoadOrCreateKeepsExplicitLimits 断言配置里显式写的上限不被缺省值覆盖。
func TestLoadOrCreateKeepsExplicitLimits(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFile)
	cfgJSON := []byte(`{
  "name": "custom-http",
  "keys": {"access_key": "0123456789abcdef"},
  "limits": {"max_sessions": 128, "max_hosts": 512}
}`)
	if err := os.WriteFile(path, cfgJSON, 0600); err != nil {
		t.Fatalf("写入配置失败：%v", err)
	}
	cfg, _, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("加载配置失败：%v", err)
	}
	if cfg.Limits.MaxSessions != 128 || cfg.Limits.MaxHosts != 512 {
		t.Fatalf("显式上限被改写: %+v", cfg.Limits)
	}
}

// TestLoadOrCreateWritesLimitsOnCreate 断言全新生成的配置里带 limits 段。
func TestLoadOrCreateWritesLimitsOnCreate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFile)
	if _, _, err := LoadOrCreate(path); err != nil {
		t.Fatalf("生成配置失败：%v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Limits Limits `json:"limits"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("配置不是合法 JSON：%v", err)
	}
	if raw.Limits.MaxSessions != DefaultMaxSessions || raw.Limits.MaxHosts != DefaultMaxHosts {
		t.Fatalf("生成的配置缺少 limits 缺省值: %+v", raw.Limits)
	}
}

// TestLoadOrCreateAdoptsLegacyConfig 断言旧版配置文件被认领：控制面路由与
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
		t.Fatalf("认领后控制面路由被改写：%v != %v", cfg.Routes, legacy.Routes)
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
	cfg, _, err := LoadOrCreate(path, "name=node-a", "rpc_addr=10.0.0.9:7910", "public_addr=1.2.3.4:27001")
	if err != nil {
		t.Fatalf("应用覆盖失败：%v", err)
	}
	if cfg.Name != "node-a" || cfg.RPCAddr != "10.0.0.9:7910" || cfg.PublicAddr != "1.2.3.4:27001" {
		t.Fatalf("覆盖未生效：name=%q rpc_addr=%q public_addr=%q", cfg.Name, cfg.RPCAddr, cfg.PublicAddr)
	}
	reloaded, _, err := LoadOrCreate(path)
	if err != nil {
		t.Fatalf("重载配置失败：%v", err)
	}
	if reloaded.Name != "node-a" || reloaded.RPCAddr != "10.0.0.9:7910" || reloaded.PublicAddr != "1.2.3.4:27001" {
		t.Fatalf("覆盖未写回配置文件：name=%q rpc_addr=%q public_addr=%q",
			reloaded.Name, reloaded.RPCAddr, reloaded.PublicAddr)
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
