package builder

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestLoaderNamespaceErrorReadable 守护符号解析错误的可读化：加载器命名空间
// （Beacon*/toWideChar）未命中时必须提示重新编译部署后门，而不是误导性的
// 「未在系统 DLL 中找到符号」。该逻辑在模板树（windows-only、独立 module）
// 里，Linux 上无法运行，只能做源码级断言——与 beacon_api_header_test 同一种
// 手法。
func TestLoaderNamespaceErrorReadable(t *testing.T) {
	for _, tree := range []string{"Windows", filepath.Join("ShellCode", "Windows")} {
		path := filepath.Join("beacons", "http", tree, "core", "bof", "symbols_windows.go")
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		src := string(b)
		if !strings.Contains(src, "isLoaderAPIName") {
			t.Errorf("%s 缺少加载器命名空间判定 isLoaderAPIName", tree)
		}
		if !strings.Contains(src, "需重新编译部署") {
			t.Errorf("%s 缺少「需重新编译部署」可读错误文案", tree)
		}
	}
}
