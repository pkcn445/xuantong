package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// testRoot 返回 SDK 根目录（本文件位于 <root>/cmd/sdkguide/main_test.go）。
func testRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("无法定位测试文件路径")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func TestResolveRoot(t *testing.T) {
	root := testRoot(t)
	got, err := resolveRoot(filepath.Join(root, "cmd", "sdkguide"))
	if err != nil {
		t.Fatalf("resolveRoot 失败：%v", err)
	}
	if got != root {
		t.Fatalf("resolveRoot=%q，期望 %q", got, root)
	}
	if _, err := resolveRoot(t.TempDir()); err == nil {
		t.Fatal("在空目录中应返回错误")
	}
}

func TestCatalogCheck(t *testing.T) {
	root := testRoot(t)
	cat, err := loadCatalog(root)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := loadManifest(root)
	if err != nil {
		t.Fatal(err)
	}
	version := readTrimmed(filepath.Join(root, "VERSION"))
	problems := checkAll(root, cat, manifest, version)
	if len(problems) > 0 {
		t.Fatalf("菜单校验失败（%d 项）：\n%s", len(problems), strings.Join(problems, "\n"))
	}
}

func TestMenuUpToDate(t *testing.T) {
	root := testRoot(t)
	cat, err := loadCatalog(root)
	if err != nil {
		t.Fatal(err)
	}
	version := readTrimmed(filepath.Join(root, "VERSION"))
	want := renderMarkdown(cat, version)
	got, err := os.ReadFile(filepath.Join(root, cat.GeneratedMenu))
	if err != nil {
		t.Fatalf("读取 %s 失败：%v（先运行 go run ./cmd/sdkguide -write-menu）", cat.GeneratedMenu, err)
	}
	if string(got) != want {
		t.Fatalf("%s 与 catalog 不一致，请运行 go run ./cmd/sdkguide -write-menu", cat.GeneratedMenu)
	}
}

func TestPromptFrontMatter(t *testing.T) {
	root := testRoot(t)
	cat, err := loadCatalog(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range cat.Projects {
		if err := checkFrontMatter(filepath.Join(root, p.Prompt), p.ID, "project"); err != nil {
			t.Errorf("项目 %s：%v", p.ID, err)
		}
	}
	for _, pk := range cat.Packs {
		if err := checkFrontMatter(filepath.Join(root, pk.Prompt), pk.ID, "pack"); err != nil {
			t.Errorf("功能包 %s：%v", pk.ID, err)
		}
	}
}

func TestOptionalMethodCoverage(t *testing.T) {
	root := testRoot(t)
	cat, err := loadCatalog(root)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := loadManifest(root)
	if err != nil {
		t.Fatal(err)
	}
	covered := map[string]bool{}
	for _, p := range cat.Projects {
		for _, m := range p.RPCMethods {
			covered[m] = true
		}
	}
	for _, pk := range cat.Packs {
		for _, m := range pk.RPCMethods {
			covered[m] = true
		}
	}
	for _, svc := range manifest.Services {
		for _, m := range svc.Methods {
			if m.Optional && !covered[m.Name] {
				t.Errorf("可选方法 %s（%s）未被菜单覆盖", m.Name, svc.Kind)
			}
		}
	}
}
