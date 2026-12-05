package config

import (
	"os"
	"path/filepath"
	"testing"
)

// legacyConfigJSON 是一份没有 ssl 段的存量配置（升级前生成的就是这个形状）。
const legacyConfigJSON = `{
	"master": {
		"listen": ":8080",
		"console_path": "app",
		"rpc_listen": ":7900",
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

// TestNormalizeSSLDefaultsToPlaintextForLegacyConfig 存量配置（无 ssl 段）加载后
// MUST 默认以明文提供控制台，并补齐证书目录之外的字段保持原样。
//
// 缺省翻回明文之后，"没写 ssl 段"与"写了 ssl.enabled=false"已经等价，
// ssl.enabled 因此收敛成普通布尔，不再需要区分"没写"与"写了 false"。
func TestNormalizeSSLDefaultsToPlaintextForLegacyConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "master.json")
	if err := os.WriteFile(path, []byte(legacyConfigJSON), 0600); err != nil {
		t.Fatalf("写入存量配置失败：%v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("存量配置应能加载：%v", err)
	}
	if cfg.SSLEnabled() {
		t.Fatal("无 ssl 段的存量配置应默认以明文提供控制台")
	}
	// 明文模式下证书目录没有意义，不该被补齐。
	if cfg.SSL.CertDir != "" {
		t.Fatalf("明文模式下不应补齐证书目录，实际 %q", cfg.SSL.CertDir)
	}
}

// TestNormalizeKeepsExplicitDisabled 显式写 ssl.enabled=false 时 MUST 保持关闭。
func TestNormalizeKeepsExplicitDisabled(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "master.json")
	disabled := `{
		"master": {"listen": ":8080", "rpc_listen": ":7900", "db": "master.db"},
		"keys": {"session_key": "1234567890abcdef", "secure_key": "abcdef1234567890", "rpc_token": "t"},
		"rpc": {"cert_dir": "./certs"},
		"ssl": {"enabled": false}
	}`
	if err := os.WriteFile(path, []byte(disabled), 0600); err != nil {
		t.Fatalf("写入配置失败：%v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("配置应能加载：%v", err)
	}
	if cfg.SSLEnabled() {
		t.Fatal("显式 ssl.enabled=false 时应保持关闭")
	}
	// 关闭 TLS 时证书目录不再有意义，不该被强行补齐。
	if cfg.SSL.CertDir != "" {
		t.Fatalf("关闭 TLS 时不应补齐证书目录，实际 %q", cfg.SSL.CertDir)
	}
}

// TestNormalizeEnablesSSLWhenExplicitlyRequested 显式写 ssl.enabled=true 时
// MUST 开启加密并补齐缺省证书目录。
func TestNormalizeEnablesSSLWhenExplicitlyRequested(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "master.json")
	enabled := `{
		"master": {"listen": ":8080", "rpc_listen": ":7900", "db": "master.db"},
		"keys": {"session_key": "1234567890abcdef", "secure_key": "abcdef1234567890", "rpc_token": "t"},
		"rpc": {"cert_dir": "./certs"},
		"ssl": {"enabled": true}
	}`
	if err := os.WriteFile(path, []byte(enabled), 0600); err != nil {
		t.Fatalf("写入配置失败：%v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("配置应能加载：%v", err)
	}
	if !cfg.SSLEnabled() {
		t.Fatal("显式 ssl.enabled=true 时应开启控制台 TLS")
	}
	if cfg.SSL.CertDir != DefaultConsoleCertDir {
		t.Fatalf("缺省证书目录 = %q，期望 %q", cfg.SSL.CertDir, DefaultConsoleCertDir)
	}
}

// TestValidateSSLCertPairing 自带证书必须成对出现。
func TestValidateSSLCertPairing(t *testing.T) {
	base := func() *Config {
		return &Config{
			Master: MasterConfig{Listen: ":8080", DB: "master.db"},
			Keys:   Keys{SessionKey: "1234567890abcdef", SecureKey: "abcdef1234567890"},
			SSL:    SSLConfig{Enabled: true},
		}
	}
	cases := []struct {
		name    string
		mutate  func(c *Config)
		wantErr bool
	}{
		{"只给证书", func(c *Config) { c.SSL.CertFile = "server.crt" }, true},
		{"只给私钥", func(c *Config) { c.SSL.KeyFile = "server.key" }, true},
		{"证书私钥成对", func(c *Config) {
			c.SSL.CertFile = "server.crt"
			c.SSL.KeyFile = "server.key"
		}, false},
		{"开启且无证书目录", func(c *Config) { c.SSL.CertDir = "" }, true},
		{"开启且有证书目录", func(c *Config) { c.SSL.CertDir = "./certs" }, false},
	}
	for _, tc := range cases {
		cfg := base()
		tc.mutate(cfg)
		err := cfg.Validate()
		if tc.wantErr && err == nil {
			t.Errorf("%s：应校验失败", tc.name)
		}
		if !tc.wantErr && err != nil {
			t.Errorf("%s：不应校验失败，实际：%v", tc.name, err)
		}
	}
}

// TestDefaultConfigKeepsSSLDisabled 引导生成的缺省配置 MUST 以明文提供控制台。
func TestDefaultConfigKeepsSSLDisabled(t *testing.T) {
	cfg := Default()
	if cfg.SSLEnabled() {
		t.Fatal("缺省配置应以明文提供控制台")
	}
	if cfg.SSL.CertDir != DefaultConsoleCertDir {
		t.Fatalf("缺省证书目录 = %q，期望 %q", cfg.SSL.CertDir, DefaultConsoleCertDir)
	}
}
