package builder

import (
	"os"
	"path/filepath"
	"testing"
)

// TestCleanupStaleRemovesLeftovers 断言残留的临时目录与产物被清掉。
//
// 进程被 kill 时 defer 不执行，beacons/temp/<纳秒>/ 下会留下整棵源码树
// （含 payload_key），beacons/out/ 下会留下植入体本体。
func TestCleanupStaleRemovesLeftovers(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "temp")
	out := filepath.Join(root, "out")
	if err := os.MkdirAll(filepath.Join(work, "123", "config"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	// 临时目录里的配置文件（含 payload_key）与产物文件。
	conf := filepath.Join(work, "123", "config", "conf.go")
	if err := os.WriteFile(conf, []byte("var PAYLOAD_KEY = \"deadbeef\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	artifact := filepath.Join(out, "456.elf")
	if err := os.WriteFile(artifact, []byte("ELF"), 0644); err != nil {
		t.Fatal(err)
	}

	b := &Builder{WorkDir: work, OutputDir: out}
	if err := b.CleanupStale(); err != nil {
		t.Fatalf("清理残留失败：%v", err)
	}

	// 目录本身保留（后续编译要用），内容清空。
	if _, err := os.Stat(conf); !os.IsNotExist(err) {
		t.Fatal("残留的配置文件应被删除")
	}
	if _, err := os.Stat(artifact); !os.IsNotExist(err) {
		t.Fatal("残留的产物应被删除")
	}
	for _, dir := range []string{work, out} {
		if _, err := os.Stat(dir); err != nil {
			t.Fatalf("目录 %s 应保留：%v", dir, err)
		}
	}
}

// TestCleanupStaleOnMissingDirs 断言目录不存在时不报错。
func TestCleanupStaleOnMissingDirs(t *testing.T) {
	root := t.TempDir()
	b := &Builder{
		WorkDir:   filepath.Join(root, "no-such-temp"),
		OutputDir: filepath.Join(root, "no-such-out"),
	}
	if err := b.CleanupStale(); err != nil {
		t.Fatalf("目录不存在时不应报错：%v", err)
	}
}
