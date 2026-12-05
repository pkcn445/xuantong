package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xuantong/sdk/bof"
)

func TestAnalyzeSampleBOF(t *testing.T) {
	path := filepath.Join("..", "..", "bof", "testdata", "sample_bof.o")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取样例失败: %v", err)
	}
	rep := analyze(path, data, "go", false)
	if !rep.OK {
		t.Fatalf("样例应通过，问题: %+v", rep.Issues)
	}
	if !rep.EntryFound {
		t.Fatal("入口 go 应被找到")
	}
	if !contains(rep.BeaconImports, "BeaconPrintf") {
		t.Fatalf("BeaconPrintf 应出现在导入里: %v", rep.BeaconImports)
	}
}

func TestAnalyzeRejectsMissingEntry(t *testing.T) {
	path := filepath.Join("..", "..", "bof", "testdata", "sample_bof.o")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rep := analyze(path, data, "nope", false)
	if rep.OK {
		t.Fatal("缺失入口不应通过")
	}
	if !hasCode(rep.Issues, "entry") {
		t.Fatalf("应报告 entry 问题: %+v", rep.Issues)
	}
}

func TestAnalyzeRejectsUnknownBeaconAPI(t *testing.T) {
	path := filepath.Join("..", "..", "bof", "testdata", "sample_bof.o")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// 样例字符串表里的 "BeaconPrintf" 换成等长的未知 API 名。
	data = bytes.ReplaceAll(data, []byte("BeaconPrintf"), []byte("BeaconNopeXX"))
	rep := analyze("mutated.o", data, "go", false)
	if rep.OK {
		t.Fatal("未知 Beacon API 不应通过")
	}
	if !hasCode(rep.Issues, "beacon-api") {
		t.Fatalf("应报告 beacon-api 问题: %+v", rep.Issues)
	}
}

// TestAnalyzeClassifiesQualifiedImport 断言 DLL$ 限定导入单独列报，
// 不进未限定的系统导入清单。
func TestAnalyzeClassifiesQualifiedImport(t *testing.T) {
	path := filepath.Join("..", "..", "bof", "testdata", "sample_bof.o")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// "BeaconPrintf"（12 字节）换成等长的限定名，保持字符串表布局不变。
	if len("BeaconPrintf") != len("NTDLL$RtlFoo") {
		t.Fatal("替换名必须等长")
	}
	data = bytes.ReplaceAll(data, []byte("BeaconPrintf"), []byte("NTDLL$RtlFoo"))
	rep := analyze("mutated.o", data, "go", false)
	if !contains(rep.QualifiedImports, "NTDLL$RtlFoo") {
		t.Fatalf("限定导入应出现在 qualified_imports: %+v", rep.QualifiedImports)
	}
	if contains(rep.SystemImports, "NTDLL$RtlFoo") {
		t.Fatal("限定导入不应出现在未限定的 system_imports")
	}
	if contains(rep.BeaconImports, "NTDLL$RtlFoo") {
		t.Fatal("限定导入不应出现在 beacon_imports")
	}
	if !hasCode(rep.Issues, "qualified-imports") {
		t.Fatalf("应有 qualified-imports 信息: %+v", rep.Issues)
	}
}

func TestFindCallbacksDirectAndTailCall(t *testing.T) {
	// mov ecx, 0x20; call qword ptr [rip+__imp_BeaconRegisterCallback]
	code := []byte{
		0xB9, 0x20, 0x00, 0x00, 0x00,
		0xFF, 0x15, 0x00, 0x00, 0x00, 0x00,
		0xB9, 0x04, 0x00, 0x00, 0x00,
		0xFF, 0x25, 0x00, 0x00, 0x00, 0x00,
	}
	f := &bof.File{
		Sections: []*bof.Section{{
			Name:            ".text",
			Characteristics: bof.ScnCntCode | bof.ScnMemExecute,
			Data:            code,
			Relocs: []bof.Reloc{
				{VirtualAddress: 7, SymbolTableIndex: 0},
				{VirtualAddress: 18, SymbolTableIndex: 1},
			},
		}},
		Symbols: []*bof.Symbol{
			{Index: 0, Name: "__imp_BeaconRegisterCallback", SectionNumber: 0},
			{Index: 1, Name: "__imp_BeaconRegisterCallback", SectionNumber: 0},
		},
	}
	uses := findCallbacks(f)
	if len(uses) != 2 {
		t.Fatalf("应找到 2 个调用点，实际 %d: %+v", len(uses), uses)
	}
	if !uses[0].Resolved || uses[0].Type != 0x20 {
		t.Fatalf("第一个调用点类型应为 0x20: %+v", uses[0])
	}
	if !uses[1].Resolved || uses[1].Type != 0x04 {
		t.Fatalf("第二个调用点类型应为 0x04: %+v", uses[1])
	}
}

func TestCallbackTypeBefore(t *testing.T) {
	cases := []struct {
		name string
		code []byte
		call int
		want int32
		ok   bool
	}{
		{"mov ecx imm32", []byte{0xB9, 0x20, 0, 0, 0, 0x90, 0xFF}, 6, 0x20, true},
		{"xor ecx ecx", []byte{0x31, 0xC9, 0x90, 0xFF}, 3, 0, true},
		{"mov rcx imm32", []byte{0x48, 0xC7, 0xC1, 0x0d, 0, 0, 0, 0x90, 0xFF}, 8, 0x0d, true},
		{"xor then mov cl", []byte{0x31, 0xC9, 0xB1, 0x04, 0x90, 0xFF}, 5, 0x04, true},
		{"unreachable after ret", []byte{0xB9, 0x20, 0, 0, 0, 0xC3, 0x90, 0xFF}, 7, 0, false},
		{"unknown source", []byte{0x90, 0x90, 0xFF}, 2, 0, false},
	}
	for _, tc := range cases {
		got, ok := callbackTypeBefore(tc.code, tc.call)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("%s: got (%#x,%v)，期望 (%#x,%v)", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}

func TestCallSitesTailCallWithRegisterCopy(t *testing.T) {
	code := []byte{
		0x48, 0x8B, 0x1D, 0x00, 0x00, 0x00, 0x00, // mov rbx, [rip+disp]
		0x48, 0x89, 0xD8, // mov rax, rbx
		0xFF, 0xE0, // jmp rax
	}
	sites := callSites(code, 3)
	if len(sites) != 1 || sites[0] != 10 {
		t.Fatalf("应找到 jmp rax@10，实际 %v", sites)
	}
}

func TestRunJSON(t *testing.T) {
	path := filepath.Join("..", "..", "bof", "testdata", "sample_bof.o")
	var stdout, stderr bytes.Buffer
	code := run([]string{"-file", path, "-json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("退出码=%d, stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), `"ok": true`) {
		t.Fatalf("JSON 报告缺少 ok=true: %s", stdout.String())
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func hasCode(list []issue, code string) bool {
	for _, it := range list {
		if it.Code == code {
			return true
		}
	}
	return false
}

// buildTestPE 构造最小 x64 PE32+ 映像（导出 go/Run、导入 kernel32.dll 的
// CreateFileW 与序数 42），布局与 sdk/bof 的 pe_test.go 一致。
func buildTestPE() []byte {
	data := make([]byte, 0x800)
	copy(data, "MZ")
	binary.LittleEndian.PutUint32(data[0x3c:], 0x80)
	copy(data[0x80:], "PE\x00\x00")
	binary.LittleEndian.PutUint16(data[0x84:], 0x8664)
	binary.LittleEndian.PutUint16(data[0x86:], 2)
	binary.LittleEndian.PutUint16(data[0x94:], 240)
	binary.LittleEndian.PutUint16(data[0x98:], 0x20b)
	binary.LittleEndian.PutUint64(data[0xb0:], 0x140000000)
	binary.LittleEndian.PutUint32(data[0xd0:], 0x1600)
	binary.LittleEndian.PutUint32(data[0x104:], 16)
	dir := func(idx int, rva, size uint32) {
		off := 0x108 + idx*8
		binary.LittleEndian.PutUint32(data[off:], rva)
		binary.LittleEndian.PutUint32(data[off+4:], size)
	}
	dir(0, 0x1200, 40)
	dir(1, 0x1260, 40)
	dir(5, 0x12e0, 0xa)
	sec := func(off int, name string, vsize, vaddr, rsize, rptr, chars uint32) {
		copy(data[off:], name)
		binary.LittleEndian.PutUint32(data[off+8:], vsize)
		binary.LittleEndian.PutUint32(data[off+12:], vaddr)
		binary.LittleEndian.PutUint32(data[off+16:], rsize)
		binary.LittleEndian.PutUint32(data[off+20:], rptr)
		binary.LittleEndian.PutUint32(data[off+36:], chars)
	}
	sec(0x188, ".text", 0x200, 0x1000, 0x200, 0x200, 0x60000020)
	sec(0x1b0, ".rdata", 0x400, 0x1200, 0x400, 0x400, 0x40000040)
	u32 := func(off int, v uint32) { binary.LittleEndian.PutUint32(data[off:], v) }
	u16 := func(off int, v uint16) { binary.LittleEndian.PutUint16(data[off:], v) }
	u32(0x400+16, 1)
	u32(0x400+20, 2)
	u32(0x400+24, 2)
	u32(0x400+28, 0x1228)
	u32(0x400+32, 0x1230)
	u32(0x400+36, 0x1238)
	u32(0x428, 0x1000)
	u32(0x42c, 0x1010)
	u32(0x430, 0x123c)
	u32(0x434, 0x123f)
	u16(0x438, 0)
	u16(0x43a, 1)
	copy(data[0x43c:], "go\x00")
	copy(data[0x43f:], "Run\x00")
	copy(data[0x443:], "kernel32.dll\x00")
	u32(0x460, 0x1290)
	u32(0x460+12, 0x1243)
	u32(0x460+16, 0x12c0)
	binary.LittleEndian.PutUint64(data[0x490:], 0x12b0)
	binary.LittleEndian.PutUint64(data[0x498:], 0x8000000000000000|42)
	binary.LittleEndian.PutUint64(data[0x4a0:], 0)
	u16(0x4b0, 0)
	copy(data[0x4b2:], "CreateFileW\x00")
	u32(0x4e0, 0x1000)
	u32(0x4e4, 0xa)
	u16(0x4e8, uint16(1<<12|0x50))
	return data
}

func TestAnalyzePE(t *testing.T) {
	rep := analyze("t.dll", buildTestPE(), "go", false)
	if !rep.OK {
		t.Fatalf("合法 PE 应通过, 问题: %+v", rep.Issues)
	}
	if !rep.EntryFound {
		t.Fatal("入口导出 go 应被找到")
	}
	if !contains(rep.SystemImports, "kernel32.dll!CreateFileW") {
		t.Fatalf("系统导入应列出 kernel32.dll!CreateFileW: %v", rep.SystemImports)
	}

	rep2 := analyze("t.dll", buildTestPE(), "nope", false)
	if rep2.OK {
		t.Fatal("入口缺失不应通过")
	}
	if !hasCode(rep2.Issues, "pe-header") {
		t.Fatalf("应报 pe-header 问题: %+v", rep2.Issues)
	}
}
