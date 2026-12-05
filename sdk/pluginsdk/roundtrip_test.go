package pluginsdk

import (
	"os"
	"path/filepath"
	"testing"

	"xuantong/sdk/util"
)

// TestBuildRoundTrip 验证 SDK 产出的插件包能被平台的解包约定正确还原：
// Build → util.Unzip（剥离顶层目录）→ FindPayload → ValidatePayload。
func TestBuildRoundTrip(t *testing.T) {
	src := bofSourceDir(t)
	out := filepath.Join(t.TempDir(), "p.zip")
	if _, err := Build(src, out); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	if err := util.Unzip(out, dest); err != nil {
		t.Fatalf("解包失败: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dest, ConfigFileName))
	if err != nil {
		t.Fatalf("顶层目录没有被剥离: %v", err)
	}
	cfg, err := ParseConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := FindPayload(dest, cfg)
	if err != nil {
		t.Fatalf("解包后找不到载荷: %v", err)
	}
	data, err := os.ReadFile(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidatePayload(cfg, data); err != nil {
		t.Fatalf("解包后的载荷应当通过校验: %v", err)
	}
}
