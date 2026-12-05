package pluginsdk

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// 头文件与 Go 名单/常量的自洽检查。主仓的 beacon_api_header_test 还会比对
// 后门模板树的实际符号表；这里保证只拿 SDK 目录的插件作者也能发现漂移。
var (
	headerDeclRe = regexp.MustCompile(`__declspec\(dllimport\)\s+\w+\s*\*?\s*(\w+)\s*\(`)
	headerDefRe  = regexp.MustCompile(`(?m)^#define\s+(CALLBACK_\w+)\s+0x([0-9a-fA-F]+)`)
	callbackRe   = regexp.MustCompile(
		`typedef\s+void\s*\(\s*\*\s*BEACON_CALLBACK\s*\)\s*\(\s*int\s+type\s*,\s*char\s*\*\s*data\s*,\s*int\s+length\s*,\s*void\s*\*\s*context\s*\)`)
)

func TestBeaconHeaderMatchesAPIList(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("include", "xuantong_beacon.h"))
	if err != nil {
		t.Fatalf("读取头文件失败: %v", err)
	}
	header := string(raw)

	declared := map[string]bool{}
	for _, m := range headerDeclRe.FindAllStringSubmatch(header, -1) {
		declared[m[1]] = true
	}
	if len(declared) != 36 {
		t.Fatalf("头文件声明了 %d 个 API，期望 36 个", len(declared))
	}
	known := BeaconAPIFunctionSet()
	if len(known) != 36 {
		t.Fatalf("BeaconAPIFunctions 有 %d 项，期望 36 项", len(known))
	}
	for name := range declared {
		if !known[name] {
			t.Errorf("头文件声明的 %s 不在 BeaconAPIFunctions 里", name)
		}
	}
	for name := range known {
		if !declared[name] {
			t.Errorf("BeaconAPIFunctions 里的 %s 没有在头文件声明", name)
		}
	}

	if !callbackRe.MatchString(header) {
		t.Error("头文件缺少 BEACON_CALLBACK 回调原型 typedef")
	}

	want := map[string]int{
		"CALLBACK_OUTPUT":      CallbackOutput,
		"CALLBACK_ERROR":       CallbackError,
		"CALLBACK_OUTPUT_OEM":  CallbackOutputOEM,
		"CALLBACK_OUTPUT_UTF8": CallbackOutputUTF8,
		"CALLBACK_SCREENSHOT":  CallbackScreenshot,
		"CALLBACK_KEYSTROKES":  CallbackKeystrokes,
	}
	got := map[string]int{}
	for _, m := range headerDefRe.FindAllStringSubmatch(header, -1) {
		v, err := strconv.ParseInt(m[2], 16, 32)
		if err != nil {
			t.Errorf("解析 %s 的值 %q 失败: %v", m[1], m[2], err)
			continue
		}
		got[m[1]] = int(v)
	}
	for name, wantVal := range want {
		gotVal, ok := got[name]
		if !ok {
			t.Errorf("头文件缺少回调常量 %s", name)
			continue
		}
		if gotVal != wantVal {
			t.Errorf("%s：头文件 0x%x，Go 常量 0x%x", name, gotVal, wantVal)
		}
	}
}
