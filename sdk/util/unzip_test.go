package util

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// writeZip 生成一个测试用 zip。entries 的键是包内路径，值为内容；
// 以 "/" 结尾的键视为目录条目。
func writeZip(t *testing.T, path string, entries map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("创建 zip 失败：%v", err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, content := range entries {
		if strings.HasSuffix(name, "/") {
			if _, err := zw.Create(name); err != nil {
				t.Fatalf("创建目录条目失败：%v", err)
			}
			continue
		}
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("创建条目失败：%v", err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("写条目失败：%v", err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("关闭 zip 失败：%v", err)
	}
}

// TestUnzipEmptyZip 空压缩包必须返回错误，而不是索引越界 panic。
// 旧实现直接取 r.File[0].Name，gRPC handler 里 panic 会打挂整个进程。
func TestUnzipEmptyZip(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "empty.zip")
	writeZip(t, zipPath, map[string]string{})

	if err := Unzip(zipPath, filepath.Join(dir, "out")); err == nil {
		t.Fatal("空压缩包应当返回错误")
	}
}

// TestUnzipRejectsTraversal 条目路径不得逃出目标目录（Zip-Slip）。
func TestUnzipRejectsTraversal(t *testing.T) {
	cases := []string{
		"../escape.txt",
		"../../escape.txt",
		"a/../../escape.txt",
		"pkg/../../../escape.txt",
		"/abs/escape.txt",
		"..\\escape.txt",
	}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			zipPath := filepath.Join(dir, "evil.zip")
			writeZip(t, zipPath, map[string]string{name: "pwn"})

			out := filepath.Join(dir, "out")
			err := Unzip(zipPath, out)
			if err == nil {
				t.Fatal("越界条目应当被拒绝")
			}
			if !errors.Is(err, ErrUnsafeArchivePath) {
				t.Fatalf("应当返回 ErrUnsafeArchivePath，实际：%v", err)
			}
			// 目标目录外不得出现任何文件。
			parent := filepath.Dir(out)
			entries, readErr := os.ReadDir(parent)
			if readErr != nil {
				t.Fatalf("读取父目录失败：%v", readErr)
			}
			for _, e := range entries {
				if e.Name() == "out" || e.Name() == "evil.zip" {
					continue
				}
				t.Fatalf("越界文件被写出：%s", e.Name())
			}
		})
	}
}

// TestUnzipStripsTopLevelDir 插件包约定：单顶层目录，解压后落在 dest 根部。
func TestUnzipStripsTopLevelDir(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "whoami.zip")
	writeZip(t, zipPath, map[string]string{
		"whoami/":            "",
		"whoami/config.json": `{"pluginname":"whoami"}`,
		"whoami/main.o":      "COFF",
	})

	out := filepath.Join(dir, "out")
	if err := Unzip(zipPath, out); err != nil {
		t.Fatalf("解压失败：%v", err)
	}
	for _, name := range []string{"config.json", "main.o"} {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Fatalf("顶层目录未被剥离，缺少 %s：%v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "whoami")); err == nil {
		t.Fatal("顶层目录应被剥离")
	}
}

// TestUnzipStripsTopLevelDirNoDirEntry zip 未带目录条目时也应剥离顶层目录。
func TestUnzipStripsTopLevelDirNoDirEntry(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "whoami.zip")
	writeZip(t, zipPath, map[string]string{
		"whoami/config.json": "{}",
		"whoami/main":        "ELF",
	})

	out := filepath.Join(dir, "out")
	if err := Unzip(zipPath, out); err != nil {
		t.Fatalf("解压失败：%v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "config.json")); err != nil {
		t.Fatalf("顶层目录未被剥离：%v", err)
	}
}

// TestUnzipBackslashSeparators 兼容 Windows 压缩工具的反斜杠条目名。
//
// zip 规范用 "/"，但 Windows 资源管理器与 PowerShell Compress-Archive 会把
// 条目名写成 "dir\file"。修复前顶层目录前缀（按 "/" 计算）匹配不上，
// config.json 会被解到子目录，插件加工报「读取插件配置文件失败」。
func TestUnzipBackslashSeparators(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "win.zip")
	writeZip(t, zipPath, map[string]string{
		`whoami\config.json`: `{"pluginname":"whoami"}`,
		`whoami\main.o`:      "COFF",
	})

	out := filepath.Join(dir, "out")
	if err := Unzip(zipPath, out); err != nil {
		t.Fatalf("解压失败：%v", err)
	}
	for _, name := range []string{"config.json", "main.o"} {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Fatalf("反斜杠顶层目录未被剥离，缺少 %s：%v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "whoami")); err == nil {
		t.Fatal("反斜杠顶层目录应被剥离")
	}
}

// TestUnzipMixedSeparators 混合分隔符与多级子目录同样归一化。
func TestUnzipMixedSeparators(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "mixed.zip")
	writeZip(t, zipPath, map[string]string{
		"pkg/config.json":    "{}",
		`pkg\main`:           "ELF",
		`pkg\sub\readme.txt`: "hi",
	})

	out := filepath.Join(dir, "out")
	if err := Unzip(zipPath, out); err != nil {
		t.Fatalf("解压失败：%v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "config.json")); err != nil {
		t.Fatalf("config.json 未落在根目录：%v", err)
	}
	data, err := os.ReadFile(filepath.Join(out, "sub", "readme.txt"))
	if err != nil || string(data) != "hi" {
		t.Fatalf("子目录内容不对：%q %v", data, err)
	}
}

// TestUnzipNormalPackage 普通包正常解压。
func TestUnzipNormalPackage(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "pkg.zip")
	writeZip(t, zipPath, map[string]string{
		"pkg/":          "",
		"pkg/a.txt":     "hello",
		"pkg/sub/b.txt": "world",
	})

	out := filepath.Join(dir, "out")
	if err := Unzip(zipPath, out); err != nil {
		t.Fatalf("解压失败：%v", err)
	}
	data, err := os.ReadFile(filepath.Join(out, "a.txt"))
	if err != nil || string(data) != "hello" {
		t.Fatalf("a.txt 内容不对：%q %v", data, err)
	}
	data, err = os.ReadFile(filepath.Join(out, "sub", "b.txt"))
	if err != nil || string(data) != "world" {
		t.Fatalf("sub/b.txt 内容不对：%q %v", data, err)
	}
}

// TestUnzipFixedFileMode 文件权限固定为 0644，不透传 zip 内的模式位。
func TestUnzipFixedFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 不保留 POSIX 文件权限位")
	}
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "pkg.zip")
	writeZip(t, zipPath, map[string]string{
		"pkg/":       "",
		"pkg/run.sh": "#!/bin/sh\n",
	})

	out := filepath.Join(dir, "out")
	if err := Unzip(zipPath, out); err != nil {
		t.Fatalf("解压失败：%v", err)
	}
	info, err := os.Stat(filepath.Join(out, "run.sh"))
	if err != nil {
		t.Fatalf("读取文件信息失败：%v", err)
	}
	if info.Mode().Perm() != 0644 {
		t.Fatalf("文件权限应为 0644，实际 %v", info.Mode().Perm())
	}
}
