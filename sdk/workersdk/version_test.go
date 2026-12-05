package workersdk

import (
	"os"
	"strings"
	"testing"
)

// TestVersionMatchesFile 断言代码里的 SDK 版本与 VERSION 文件一致。
//
// VERSION 是发布/打包时读取的事实来源，workersdk.Version 是节点 GetStatus 的
// 缺省自述版本；两者漂移会让第三方节点上报的版本与 SDK 包版本对不上。
func TestVersionMatchesFile(t *testing.T) {
	raw, err := os.ReadFile("../VERSION")
	if err != nil {
		t.Fatalf("读取 VERSION 失败：%v", err)
	}
	want := strings.TrimSpace(string(raw))
	if Version != want {
		t.Fatalf("workersdk.Version = %q，VERSION = %q", Version, want)
	}
}
