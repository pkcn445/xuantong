package pluginsdk

import (
	"encoding/json"
	"strings"
	"testing"
)

func peConfig(mutate func(*Config)) *Config {
	c := &Config{
		Pluginname: "pe-demo",
		Filetype:   FileTypePE,
		Category:   CategoryOther,
		Executor:   "pe",
		Arch:       "x64",
		Entry:      "go",
	}
	if mutate != nil {
		mutate(c)
	}
	raw, err := json.Marshal(c)
	if err != nil {
		panic(err)
	}
	cfg, err := ParseConfig(raw)
	if err != nil {
		panic(err)
	}
	return cfg
}

func TestPEConfigKindAndDefaults(t *testing.T) {
	cfg := peConfig(func(c *Config) { c.Entry = "" })
	if cfg.Kind() != KindPE {
		t.Fatalf("Kind 应为 KindPE, got %v", cfg.Kind())
	}
	if cfg.Entry != DefaultBOFEntry {
		t.Fatalf("PE 缺省入口应补 %q, got %q", DefaultBOFEntry, cfg.Entry)
	}
	if cfg.Kind().String() != "pe" {
		t.Fatalf("Kind.String 应为 pe, got %q", cfg.Kind().String())
	}
}

func TestPEValidateRules(t *testing.T) {
	if err := peConfig(nil).Validate(); err != nil {
		t.Fatalf("合法 PE 配置应通过: %v", err)
	}
	if err := peConfig(func(c *Config) { c.Executor = "bof" }).Validate(); err == nil || !strings.Contains(err.Error(), "executor") {
		t.Fatalf("executor 非法应报错, got %v", err)
	}
	// Manifest 归一化强制 arch=x64（空或非 x64 都拒绝）。
	if err := peConfig(func(c *Config) { c.Arch = "" }).Validate(); err == nil || !strings.Contains(err.Error(), "清单") {
		t.Fatalf("缺 arch 应经清单校验拒绝, got %v", err)
	}
}

func TestValidatePayloadPE(t *testing.T) {
	cfg := peConfig(nil)
	if err := ValidatePayload(cfg, []byte("garbage")); err == nil || !strings.Contains(err.Error(), "PE") {
		t.Fatalf("垃圾字节应报 PE 相关错误, got %v", err)
	}
}
