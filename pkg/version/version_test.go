package version

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestVersionSourcesAligned 断言主仓、SDK 与控制台的发布版本一致。
//
// 版本有三个交付面：pkg/version（master/worker）、sdk/VERSION（SDK 包）、
// web-client/package.json（控制台构建）。任一处漂移都会让发布包里的
// “当前版本”对不上，因此用测试守住。
func TestVersionSourcesAligned(t *testing.T) {
	root := filepath.Join("..", "..")

	raw, err := os.ReadFile(filepath.Join(root, "sdk", "VERSION"))
	if err != nil {
		t.Fatalf("读取 sdk/VERSION 失败：%v", err)
	}
	if got := strings.TrimSpace(string(raw)); got != Version {
		t.Fatalf("sdk/VERSION = %q，pkg/version.Version = %q", got, Version)
	}

	raw, err = os.ReadFile(filepath.Join(root, "web-client", "package.json"))
	if err != nil {
		t.Fatalf("读取 web-client/package.json 失败：%v", err)
	}
	var pkg struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &pkg); err != nil {
		t.Fatalf("解析 web-client/package.json 失败：%v", err)
	}
	if pkg.Version != Version {
		t.Fatalf("web-client/package.json version = %q，pkg/version.Version = %q", pkg.Version, Version)
	}
}
