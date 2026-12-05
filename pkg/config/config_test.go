package config

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestBootstrapCreatesConfig(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 不保留 POSIX 文件权限位")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	cfg, written, err := Bootstrap(path, false, nil)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	if !written {
		t.Fatal("首次引导应写入配置")
	}
	if len(cfg.Keys.SessionKey) != 16 || len(cfg.Keys.SecureKey) != 16 {
		t.Fatalf("密钥长度错误：session=%d secure=%d", len(cfg.Keys.SessionKey), len(cfg.Keys.SecureKey))
	}
	if cfg.Master.Listen != ":8080" || cfg.Master.ConsolePath != "app" {
		t.Fatalf("缺省配置不符合约定：%+v", cfg.Master)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("配置文件未生成：%v", err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("配置文件权限 = %o，期望 600", perm)
	}
	if _, err := Load(path); err != nil {
		t.Fatalf("生成后的配置应能正常加载：%v", err)
	}
}

func TestBootstrapKeepsExistingConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	original := &Config{
		Master: MasterConfig{Listen: ":18080", DB: "master.db"},
		Keys:   Keys{SessionKey: "1234567890abcdef", SecureKey: "abcdef1234567890"},
	}
	if err := original.Save(path); err != nil {
		t.Fatalf("准备配置失败：%v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取配置失败：%v", err)
	}

	cfg, written, err := Bootstrap(path, false, nil)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	if written {
		t.Fatal("已有配置默认不应被重写")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取配置失败：%v", err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("已有配置内容被修改")
	}
	if cfg.Master.Listen != ":18080" {
		t.Fatalf("应返回既有配置：%+v", cfg)
	}
}

func TestBootstrapForceBacksUpAndRotates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	original := &Config{
		Master: MasterConfig{Listen: ":18080", DB: "master.db"},
		Keys:   Keys{SessionKey: "1234567890abcdef", SecureKey: "abcdef1234567890"},
	}
	if err := original.Save(path); err != nil {
		t.Fatalf("准备配置失败：%v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取配置失败：%v", err)
	}

	cfg, written, err := Bootstrap(path, true, nil)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	if !written {
		t.Fatal("--force 应重写配置")
	}
	backup, err := os.ReadFile(path + ".bak")
	if err != nil {
		t.Fatalf("未生成备份：%v", err)
	}
	if !bytes.Equal(before, backup) {
		t.Fatal("备份内容与原配置不一致")
	}
	if cfg.Keys.SecureKey == original.Keys.SecureKey {
		t.Fatal("--force 应生成新的随机密钥")
	}
	if _, err := Load(path); err != nil {
		t.Fatalf("重写后的配置应能正常加载：%v", err)
	}
}

func TestLoadIgnoresLegacyRedisField(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	legacy := `{
		"master": {
			"listen": ":8080",
			"console_path": "app",
			"rpc_listen": ":7900",
			"redis": "127.0.0.1:6379",
			"db": "master.db",
			"static_dir": "./dist"
		},
		"keys": {
			"session_key": "1234567890abcdef",
			"secure_key": "abcdef1234567890",
			"rpc_token": "fixed-token"
		},
		"rpc": {"cert_dir": "./certs"}
	}`
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatalf("写入旧版配置失败：%v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("旧版配置应能加载：%v", err)
	}
	if cfg.Master.Listen != ":8080" || cfg.Master.DB != "master.db" {
		t.Fatalf("旧版配置字段解析错误：%+v", cfg.Master)
	}

	rewritten := filepath.Join(dir, "rewritten.json")
	if err := cfg.Save(rewritten); err != nil {
		t.Fatalf("保存配置失败：%v", err)
	}
	data, err := os.ReadFile(rewritten)
	if err != nil {
		t.Fatalf("读取重写配置失败：%v", err)
	}
	if bytes.Contains(data, []byte(`"redis"`)) {
		t.Fatal("重写后的配置不应再包含 redis 字段")
	}
}

// TestLoadTightensWorldReadableConfig 断言存量部署里 0644 的配置在加载时
// 被收紧为 0600：随发版包拷出去的旧配置就是这个世界可读的权限。
func TestLoadTightensWorldReadableConfig(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 不保留 POSIX 文件权限位")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	content := `{
		"master": {"listen": ":8080", "rpc_listen": ":7900", "db": "master.db"},
		"keys": {
			"session_key": "1234567890abcdef",
			"secure_key": "abcdef1234567890",
			"rpc_token": "fixed-token"
		},
		"rpc": {"cert_dir": "./certs"}
	}`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("写入测试配置失败：%v", err)
	}
	// WriteFile 的权限受 umask 影响，显式设成 0644 保证前置条件成立。
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatalf("设置测试权限失败：%v", err)
	}

	if _, err := Load(path); err != nil {
		t.Fatalf("加载配置失败：%v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("读取配置状态失败：%v", err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("加载后配置权限 = %o，期望 600", perm)
	}
}

// TestBootstrapFillsEmptyKeys 断言「无密钥模板」在引导时被补齐成随机密钥：
// 发版包里的 config.json 就是这种形态，目标机首启必须能直接用它跑起来。
func TestBootstrapFillsEmptyKeys(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 不保留 POSIX 文件权限位")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	template := `{
		"master": {"listen": ":18080", "console_path": "app", "db": "master.db"},
		"keys": {"session_key": "", "secure_key": ""}
	}`
	if err := os.WriteFile(path, []byte(template), 0600); err != nil {
		t.Fatalf("写入模板配置失败：%v", err)
	}

	cfg, written, err := Bootstrap(path, false, nil)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	if !written {
		t.Fatal("补齐空密钥应写盘")
	}
	if len(cfg.Keys.SessionKey) != 16 || len(cfg.Keys.SecureKey) != 16 {
		t.Fatalf("补齐后密钥长度错误：session=%d secure=%d",
			len(cfg.Keys.SessionKey), len(cfg.Keys.SecureKey))
	}
	if cfg.Master.Listen != ":18080" {
		t.Fatalf("补齐不应改动模板里的其它字段：%+v", cfg.Master)
	}
	if _, err := Load(path); err != nil {
		t.Fatalf("补齐后的配置应能正常加载：%v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("读取配置状态失败：%v", err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("补齐后配置权限 = %o，期望 600", perm)
	}

	// 幂等：再引导一次不应轮换密钥。
	first := cfg.Keys
	cfg2, written2, err := Bootstrap(path, false, nil)
	if err != nil {
		t.Fatalf("二次 Bootstrap: %v", err)
	}
	if written2 {
		t.Fatal("密钥已完整时不应再写盘")
	}
	if cfg2.Keys != first {
		t.Fatalf("二次引导轮换了密钥：%+v → %+v", first, cfg2.Keys)
	}
}

// TestBootstrapRejectsWrongLengthKey 断言长度非 16 的密钥不被静默替换：
// 那是真实配置损坏，必须报错（换掉会让既有登录态与台账密文全部解不开）。
func TestBootstrapRejectsWrongLengthKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	broken := `{
		"master": {"listen": ":8080", "console_path": "app", "db": "master.db"},
		"keys": {"session_key": "short", "secure_key": ""}
	}`
	if err := os.WriteFile(path, []byte(broken), 0600); err != nil {
		t.Fatalf("写入测试配置失败：%v", err)
	}
	if _, _, err := Bootstrap(path, false, nil); err == nil {
		t.Fatal("长度不对的密钥应报错，而不是被补齐")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取配置失败：%v", err)
	}
	if string(data) != broken {
		t.Fatal("报错时不应改写原配置")
	}
}

func TestBootstrapRejectsInvalidExistingConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte("{not json"), 0600); err != nil {
		t.Fatalf("写入测试配置失败：%v", err)
	}
	if _, _, err := Bootstrap(path, false, nil); err == nil {
		t.Fatal("非法已有配置应返回错误")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取配置失败：%v", err)
	}
	if string(data) != "{not json" {
		t.Fatal("失败时不应改写原配置")
	}
}

// TestLoadAdoptsLegacyConfig 断言旧版 Config/master.json 被认领：
// 密钥原样保留，旧文件留着（回滚到旧二进制时它读的还是旧文件名）。
func TestLoadAdoptsLegacyConfig(t *testing.T) {
	dir := t.TempDir()
	legacyDir := filepath.Join(dir, "Config")
	if err := os.MkdirAll(legacyDir, 0700); err != nil {
		t.Fatalf("建目录失败：%v", err)
	}
	legacyPath := filepath.Join(legacyDir, "master.json")
	legacy := `{
		"master": {"listen": ":18080", "console_path": "app", "db": "master.db"},
		"keys": {"session_key": "1234567890abcdef", "secure_key": "abcdef1234567890"}
	}`
	if err := os.WriteFile(legacyPath, []byte(legacy), 0600); err != nil {
		t.Fatalf("写旧配置失败：%v", err)
	}

	path := filepath.Join(dir, "config.json")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("认领旧配置后应能加载：%v", err)
	}
	if cfg.Keys.SessionKey != "1234567890abcdef" || cfg.Keys.SecureKey != "abcdef1234567890" {
		t.Fatalf("认领后密钥被改写：%+v", cfg.Keys)
	}
	if cfg.Master.Listen != ":18080" {
		t.Fatalf("认领后配置内容丢失：%+v", cfg.Master)
	}
	if _, err := os.Stat(legacyPath); err != nil {
		t.Fatalf("旧配置应原地保留：%v", err)
	}
}

// TestBootstrapAdoptsLegacyConfig 断言 --init 也认领旧配置而不是重写密钥。
func TestBootstrapAdoptsLegacyConfig(t *testing.T) {
	dir := t.TempDir()
	legacyDir := filepath.Join(dir, "Config")
	if err := os.MkdirAll(legacyDir, 0700); err != nil {
		t.Fatalf("建目录失败：%v", err)
	}
	legacyPath := filepath.Join(legacyDir, "master.json")
	legacy := `{
		"master": {"listen": ":18080", "console_path": "app", "db": "master.db"},
		"keys": {"session_key": "1234567890abcdef", "secure_key": "abcdef1234567890"}
	}`
	if err := os.WriteFile(legacyPath, []byte(legacy), 0600); err != nil {
		t.Fatalf("写旧配置失败：%v", err)
	}

	path := filepath.Join(dir, "config.json")
	cfg, written, err := Bootstrap(path, false, nil)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	if written {
		t.Fatal("认领旧配置不应重写配置")
	}
	if cfg.Keys.SecureKey != "abcdef1234567890" {
		t.Fatalf("认领后密钥被轮换：%+v", cfg.Keys)
	}
}

// TestBootstrapAppliesSets 断言 --init 引导时的 --set 覆盖生效并写回配置文件。
func TestBootstrapAppliesSets(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	cfg, written, err := Bootstrap(path, false, []string{"master.listen=:18080", "ssl.public_host=203.0.113.5"})
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	if !written {
		t.Fatal("首次引导应写入配置")
	}
	if cfg.Master.Listen != ":18080" || cfg.SSL.PublicHost != "203.0.113.5" {
		t.Fatalf("覆盖未生效：%+v / %+v", cfg.Master, cfg.SSL)
	}
	reloaded, err := Load(path)
	if err != nil {
		t.Fatalf("重载配置失败：%v", err)
	}
	if reloaded.Master.Listen != ":18080" || reloaded.SSL.PublicHost != "203.0.113.5" {
		t.Fatalf("覆盖未写回配置文件：%+v / %+v", reloaded.Master, reloaded.SSL)
	}
}

// TestBootstrapRejectsBadSetWithoutWriting 断言覆盖值非法时报错且不落盘：
// 引导失败不留半成品配置。
func TestBootstrapRejectsBadSetWithoutWriting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	if _, _, err := Bootstrap(path, false, []string{"master.rpc_timeout_seconds=abc"}); err == nil {
		t.Fatal("类型不符的覆盖应当报错")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("引导失败不应留下配置文件（stat err=%v）", err)
	}
}

// TestLoadWithSetsApplies 断言 --set 覆盖生效并写回配置文件。
func TestLoadWithSetsApplies(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	original := &Config{
		Master: MasterConfig{Listen: ":8080", ConsolePath: "app", DB: "master.db"},
		Keys:   Keys{SessionKey: "1234567890abcdef", SecureKey: "abcdef1234567890"},
	}
	if err := original.Save(path); err != nil {
		t.Fatalf("准备配置失败：%v", err)
	}

	cfg, err := LoadWithSets(path, []string{"master.listen=:18080", "master.rpc_timeout_seconds=45"})
	if err != nil {
		t.Fatalf("应用覆盖失败：%v", err)
	}
	if cfg.Master.Listen != ":18080" {
		t.Fatalf("listen 未被覆盖：%+v", cfg.Master)
	}
	if cfg.Master.RPCTimeoutSeconds != 45 {
		t.Fatalf("rpc_timeout_seconds 未被覆盖：%+v", cfg.Master)
	}
	// 覆盖值必须写回配置文件：配置始终是唯一事实来源。
	reloaded, err := Load(path)
	if err != nil {
		t.Fatalf("重载配置失败：%v", err)
	}
	if reloaded.Master.Listen != ":18080" || reloaded.Master.RPCTimeoutSeconds != 45 {
		t.Fatalf("覆盖未写回配置文件：%+v", reloaded.Master)
	}
}

// TestLoadWithSetsRejectsBadValue 断言覆盖值非法时报错且不改写配置。
func TestLoadWithSetsRejectsBadValue(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	original := &Config{
		Master: MasterConfig{Listen: ":8080", ConsolePath: "app", DB: "master.db"},
		Keys:   Keys{SessionKey: "1234567890abcdef", SecureKey: "abcdef1234567890"},
	}
	if err := original.Save(path); err != nil {
		t.Fatalf("准备配置失败：%v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取配置失败：%v", err)
	}

	if _, err := LoadWithSets(path, []string{"master.rpc_timeout_seconds=abc"}); err == nil {
		t.Fatal("类型不符的覆盖应当报错")
	}
	if _, err := LoadWithSets(path, []string{"no_such_field=1"}); err == nil {
		t.Fatal("未知字段的覆盖应当报错")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取配置失败：%v", err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("覆盖失败时不应改写配置文件")
	}
}

// TestDefaultConsoleCertDirIsLocal 断言新装的证书目录落在进程目录里，
// 不再另起 Config/ 子目录。
func TestDefaultConsoleCertDirIsLocal(t *testing.T) {
	if DefaultConsoleCertDir != "./console-certs" {
		t.Fatalf("缺省证书目录为 %q，期望 ./console-certs", DefaultConsoleCertDir)
	}
	cfg := Default()
	if cfg.SSL.CertDir != DefaultConsoleCertDir {
		t.Fatalf("新装配置的证书目录为 %q", cfg.SSL.CertDir)
	}
}
