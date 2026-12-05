package builder

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBOFLoaderTemplatesStayInSync guards the "four template trees" rule:
// the pure loader files are copied byte-for-byte into both Windows trees,
// and the Windows trees themselves must not drift.
func TestBOFLoaderTemplatesStayInSync(t *testing.T) {
	windowsDir := filepath.Join("beacons", "http", "Windows", "core", "bof")
	shellDir := filepath.Join("beacons", "http", "ShellCode", "Windows", "core", "bof")
	shared := []string{"coff.go", "layout.go", "format.go", "data.go", "output.go", "qualname.go", "pe.go"}

	for _, name := range shared {
		root := filepath.Join("..", "..", "..", "sdk", "bof", name)
		w := filepath.Join(windowsDir, name)
		s := filepath.Join(shellDir, name)
		if !sameFile(t, root, w) {
			t.Fatalf("%s differs between sdk/bof and Windows template", name)
		}
		if !sameFile(t, w, s) {
			t.Fatalf("%s differs between Windows and ShellCode/Windows templates", name)
		}
	}

	winFiles, err := filepath.Glob(filepath.Join(windowsDir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range winFiles {
		name := filepath.Base(w)
		s := filepath.Join(shellDir, name)
		if !sameFile(t, w, s) {
			t.Fatalf("%s differs between Windows and ShellCode/Windows templates", name)
		}
	}

	for _, p := range []string{
		filepath.Join("beacons", "http", "Linux", "core", "plugin.go"),
		filepath.Join("beacons", "http", "ShellCode", "Linux", "core", "plugin.go"),
	} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		if !strings.Contains(string(b), "当前平台不支持 BOF 插件") {
			t.Fatalf("%s is missing the Linux BOF rejection branch", p)
		}
	}
	for _, p := range []string{
		filepath.Join("beacons", "http", "Windows", "core", "plugin.go"),
		filepath.Join("beacons", "http", "ShellCode", "Windows", "core", "plugin.go"),
	} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		if !strings.Contains(string(b), `filetype == "bof"`) {
			t.Fatalf("%s is missing the BOF branch", p)
		}
	}
}

func sameFile(t *testing.T, a, b string) bool {
	t.Helper()
	ab, err := os.ReadFile(a)
	if err != nil {
		t.Fatalf("read %s: %v", a, err)
	}
	bb, err := os.ReadFile(b)
	if err != nil {
		t.Fatalf("read %s: %v", b, err)
	}
	return bytes.Equal(ab, bb)
}
