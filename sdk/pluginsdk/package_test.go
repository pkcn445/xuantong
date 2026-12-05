package pluginsdk

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// bofSourceDir 造一个含 COFF 对象与 config.json 的源码目录。
func bofSourceDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	obj, err := os.ReadFile(filepath.Join("..", "bof", "testdata", "sample_bof.o"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.o"), obj, 0644); err != nil {
		t.Fatal(err)
	}
	cfg := `{"pluginname":"p","filetype":"bof","executor":"bof","arch":"x64","entry":"go","binary":"main.o","category":"other"}`
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestBuildArchiveLayout(t *testing.T) {
	src := bofSourceDir(t)
	out := filepath.Join(t.TempDir(), "p.zip")
	res, err := Build(src, out)
	if err != nil {
		t.Fatal(err)
	}
	if res.TopDir != filepath.Base(src) {
		t.Fatalf("顶层目录=%q，期望 %q", res.TopDir, filepath.Base(src))
	}
	if res.PayloadName != "main.o" {
		t.Fatalf("载荷名=%q，期望 main.o", res.PayloadName)
	}
	if res.PayloadSize <= 0 || len(res.SHA256) != 64 {
		t.Fatalf("结果元信息不符: %+v", res)
	}

	r, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var names []string
	for _, f := range r.File {
		names = append(names, f.Name)
	}
	if len(names) != 3 {
		t.Fatalf("条目数=%d（%v），期望 3", len(names), names)
	}
	// 顶层目录条目必须在首位：平台的解包按首个条目剥离顶层目录。
	if names[0] != res.TopDir+"/" {
		t.Fatalf("首个条目=%q，期望 %q", names[0], res.TopDir+"/")
	}
	if !strings.Contains(names[1], ConfigFileName) || !strings.Contains(names[2], "main.o") {
		t.Fatalf("条目不符: %v", names)
	}
}

func TestBuildRejectsInvalid(t *testing.T) {
	// 缺载荷。
	dir := t.TempDir()
	cfg := `{"pluginname":"p","filetype":"bof","executor":"bof","arch":"x64","category":"other"}`
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(dir, filepath.Join(t.TempDir(), "p.zip")); err == nil {
		t.Fatal("缺少载荷应当拒绝出包")
	}

	// 配置非法（未知文件类型）。
	dir = t.TempDir()
	cfg = `{"pluginname":"p","filetype":"whatever","category":"other"}`
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(dir, filepath.Join(t.TempDir(), "p.zip")); err == nil {
		t.Fatal("未知文件类型应当拒绝出包")
	}

	// 载荷不是合法 COFF。
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.o"), []byte("not a coff"), 0644); err != nil {
		t.Fatal(err)
	}
	cfg = `{"pluginname":"p","filetype":"bof","executor":"bof","arch":"x64"}`
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(dir, filepath.Join(t.TempDir(), "p.zip")); err == nil {
		t.Fatal("非法 COFF 载荷应当拒绝出包")
	}
}

func TestBuildELF(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "main"), sampleELF(emX86_64), 0755); err != nil {
		t.Fatal(err)
	}
	cfg := `{"pluginname":"p","filetype":"elf","arch":"amd64","category":"other"}`
	if err := os.WriteFile(filepath.Join(src, ConfigFileName), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "p.zip")
	if _, err := Build(src, out); err != nil {
		t.Fatalf("合法的 ELF 插件应当能出包: %v", err)
	}
}

func TestTopDirName(t *testing.T) {
	cases := map[string]string{
		"/tmp/recon":  "recon",
		"/tmp/recon/": "recon",
		"/tmp/my pkg": "my_pkg",
		".":           "plugin",
		"/":           "plugin",
	}
	for in, want := range cases {
		if got := topDirName(in); got != want {
			t.Errorf("topDirName(%q)=%q，期望 %q", in, got, want)
		}
	}
}
