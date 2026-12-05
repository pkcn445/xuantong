package builder

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 模板树按协议分目录，路径解析必须落在自己那一棵上。
func TestTemplateDirByProtocol(t *testing.T) {
	b := &Builder{BeaconsDir: "./beacons", Protocol: "http"}

	linux, err := b.templateDir("Linux")
	if err != nil {
		t.Fatalf("解析 http/Linux 模板失败：%v", err)
	}
	if want := filepath.Join("beacons", "http", "Linux"); linux != want {
		t.Fatalf("模板路径 = %s，期望 %s", linux, want)
	}
	if _, err := os.Stat(filepath.Join(linux, "config", "conf.go")); err != nil {
		t.Fatalf("http/Linux 模板缺少 config/conf.go：%v", err)
	}

	if _, err := b.templateDir("ShellCode", "C", "shellcode.c"); err != nil {
		t.Fatalf("解析 http/ShellCode/C 失败：%v", err)
	}

	// 协议为空时按 http 处理
	empty := &Builder{BeaconsDir: "./beacons"}
	if empty.ProtocolOrDefault() != "http" {
		t.Fatalf("空协议应回落到 http，得到 %s", empty.ProtocolOrDefault())
	}
}

// 尚未提供模板树的协议（websocket/tcp）要报明确错误，而不是"文件不存在"。
func TestTemplateDirMissingProtocol(t *testing.T) {
	b := &Builder{BeaconsDir: "./beacons", Protocol: "websocket"}
	_, err := b.templateDir("Linux")
	if err == nil {
		t.Fatal("websocket 模板树不存在，应当报错")
	}
	if !strings.Contains(err.Error(), "尚未提供") {
		t.Fatalf("错误信息应说明模板树尚未提供，实际：%v", err)
	}
	if !strings.Contains(err.Error(), "http") {
		t.Fatalf("错误信息应列出已提供的协议，实际：%v", err)
	}
}

// 控制面地址按次覆盖：编译期间用请求地址，还原后回到原值；空地址保持原值。
func TestWithControlPlane(t *testing.T) {
	b := &Builder{Server: "1.1.1.1", Port: "27001"}

	restore := b.WithControlPlane("2.2.2.2:28001")
	if b.Server != "2.2.2.2" || b.Port != "28001" {
		t.Fatalf("覆盖后 = %s:%s，期望 2.2.2.2:28001", b.Server, b.Port)
	}
	restore()
	if b.Server != "1.1.1.1" || b.Port != "27001" {
		t.Fatalf("还原后 = %s:%s，期望 1.1.1.1:27001", b.Server, b.Port)
	}

	restore = b.WithControlPlane("")
	restore()
	if b.Server != "1.1.1.1" || b.Port != "27001" {
		t.Fatalf("空地址不应改写，得到 %s:%s", b.Server, b.Port)
	}
}

// 数据面配置缺失时不能产出植入物：后门编译期写死 RAPI，条数不足会让后门崩掉
// 或让 stager 取不到 RAPI[5] 分段路由。
func TestCheckDataPlane(t *testing.T) {
	full := &Builder{
		Control:        []string{"/c2/a"},
		Data:           []string{"/c2/r0", "/c2/r1", "/c2/r2", "/c2/r3", "/c2/r4", "/c2/r5", "/c2/r6"},
		ResourceServer: "1.2.3.4", ResourcePort: "27003",
	}
	if err := full.checkDataPlane(); err != nil {
		t.Fatalf("配置完整时不应报错：%v", err)
	}

	for name, b := range map[string]*Builder{
		"无数据面路由":        {Control: []string{"/c2/a"}, ResourceServer: "1.2.3.4", ResourcePort: "27003"},
		"数据面路由不足":       {Control: []string{"/c2/a"}, Data: []string{"/c2/b"}, ResourceServer: "1.2.3.4", ResourcePort: "27003"},
		"无文件 worker 地址": {Control: []string{"/c2/a"}, Data: []string{"/c2/r0", "/c2/r1", "/c2/r2", "/c2/r3", "/c2/r4", "/c2/r5", "/c2/r6"}},
		"无控制面路由":        {Data: []string{"/c2/r0", "/c2/r1", "/c2/r2", "/c2/r3", "/c2/r4", "/c2/r5", "/c2/r6"}, ResourceServer: "1.2.3.4", ResourcePort: "27003"},
	} {
		if err := b.checkDataPlane(); err == nil {
			t.Fatalf("%s 时应当报错", name)
		}
	}
}
