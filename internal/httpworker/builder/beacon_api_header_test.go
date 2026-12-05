package builder

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"xuantong/sdk/pluginsdk"
)

// headerDeclRe 匹配头文件里的 API 声明：__declspec(dllimport) <类型> <名字>(。
var headerDeclRe = regexp.MustCompile(`__declspec\(dllimport\)\s+\w+\s*\*?\s*(\w+)\s*\(`)

// headerDefineRe 匹配头文件里的 CALLBACK_* 常量定义。
var headerDefineRe = regexp.MustCompile(`(?m)^#define\s+(CALLBACK_\w+)\s+0x([0-9a-fA-F]+)`)

// callbackTypedefRe 匹配输出回调原型 typedef；头文件必须给出回调原型，
// 否则移植 CS BOF 时只能靠隐式声明或自己补。
var callbackTypedefRe = regexp.MustCompile(
	`typedef\s+void\s*\(\s*\*\s*BEACON_CALLBACK\s*\)\s*\(\s*int\s+type\s*,\s*char\s*\*\s*data\s*,\s*int\s+length\s*,\s*void\s*\*\s*context\s*\)`)

// quotedSymRe 匹配加载器源码里的字符串字面量（API 名字都是字面量）。
var quotedSymRe = regexp.MustCompile(`"(\w+)"`)

// loaderProvidedNames 是加载器提供、但不以 Beacon 开头的 API 名。
var loaderProvidedNames = map[string]bool{"toWideChar": true}

// TestBeaconAPIHeaderMatchesLoader 守护「头文件声明的 API 集合 == 加载器实际提供的
// 集合」。加载器与头文件分处两个 Go module（模板树自带 vendor，无法导入 SDK），
// 只能做源码级比对——与既有的模板副本一致性测试同一种手法。
func TestBeaconAPIHeaderMatchesLoader(t *testing.T) {
	headerPath := filepath.Join("..", "..", "..", "sdk", "pluginsdk", "include", "xuantong_beacon.h")
	header, err := os.ReadFile(headerPath)
	if err != nil {
		t.Fatalf("读取头文件失败: %v", err)
	}
	declared := map[string]bool{}
	for _, m := range headerDeclRe.FindAllStringSubmatch(string(header), -1) {
		declared[m[1]] = true
	}
	if len(declared) == 0 {
		t.Fatal("头文件里没有解析到任何 API 声明")
	}
	if len(declared) != 36 {
		t.Errorf("头文件声明了 %d 个 Beacon API，期望 36 个（与 pluginsdk.BeaconAPIFunctions 同步）", len(declared))
	}
	if !callbackTypedefRe.MatchString(string(header)) {
		t.Error("头文件缺少 BEACON_CALLBACK 回调原型 typedef（void (*)(int, char*, int, void*)）")
	}
	// 头文件声明的函数必须在 SDK 的名单里，反之亦然。
	known := pluginsdk.BeaconAPIFunctionSet()
	if len(known) != 36 {
		t.Errorf("SDK 的 Beacon API 名单有 %d 项，期望 36 项", len(known))
	}
	for name := range declared {
		if !known[name] {
			t.Errorf("头文件声明的 %s 不在 SDK 的 Beacon API 名单里", name)
		}
	}
	for name := range known {
		if !declared[name] {
			t.Errorf("SDK 名单里的 %s 没有在头文件里声明", name)
		}
	}
	// 回调类型常量也要与 pluginsdk 同值，否则头文件与 SDK 的常量会漂移。
	wantCallbacks := map[string]int{
		"CALLBACK_OUTPUT":      pluginsdk.CallbackOutput,
		"CALLBACK_ERROR":       pluginsdk.CallbackError,
		"CALLBACK_OUTPUT_OEM":  pluginsdk.CallbackOutputOEM,
		"CALLBACK_OUTPUT_UTF8": pluginsdk.CallbackOutputUTF8,
		"CALLBACK_SCREENSHOT":  pluginsdk.CallbackScreenshot,
		"CALLBACK_KEYSTROKES":  pluginsdk.CallbackKeystrokes,
	}
	gotCallbacks := map[string]int{}
	for _, m := range headerDefineRe.FindAllStringSubmatch(string(header), -1) {
		var v int
		if _, err := fmt.Sscanf(m[2], "%x", &v); err != nil {
			t.Errorf("解析 %s 的值 %q 失败: %v", m[1], m[2], err)
			continue
		}
		gotCallbacks[m[1]] = v
	}
	for name, want := range wantCallbacks {
		got, ok := gotCallbacks[name]
		if !ok {
			t.Errorf("头文件缺少回调常量 %s", name)
			continue
		}
		if got != want {
			t.Errorf("头文件 %s=0x%x，pluginsdk 是 0x%x", name, got, want)
		}
	}

	for _, tree := range []string{"Windows", filepath.Join("ShellCode", "Windows")} {
		path := filepath.Join("beacons", "http", tree, "core", "bof", "api_windows.go")
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("读取 %s 失败: %v", path, err)
		}
		provided := map[string]bool{}
		for _, m := range quotedSymRe.FindAllStringSubmatch(string(src), -1) {
			if strings.HasPrefix(m[1], "Beacon") || loaderProvidedNames[m[1]] {
				provided[m[1]] = true
			}
		}
		if len(provided) == 0 {
			t.Fatalf("%s 模板树里没有解析到 Beacon API 名单", tree)
		}
		for name := range provided {
			if !declared[name] {
				t.Errorf("%s 模板树提供了 %s，头文件没有声明", tree, name)
			}
		}
		for name := range declared {
			if !provided[name] {
				t.Errorf("头文件声明了 %s，%s 模板树没有提供", name, tree)
			}
		}
	}
}
