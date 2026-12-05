package rpcserver

import (
	"encoding/binary"
	"testing"

	"xuantong/sdk/pluginsdk"
)

// ELF 头的取值（ELF 规范）：e_type 与 e_machine。
const (
	testElfMagic  = "\x7fELF"
	testEtExec    = 2
	testEtDyn     = 3
	testEmX86_64  = 62
	testEmAArch64 = 183
)

func testELFHeader(etype, machine uint16) []byte {
	b := make([]byte, 64)
	copy(b, testElfMagic)
	b[4] = 2 // ELFCLASS64
	b[5] = 1 // 小端
	binary.LittleEndian.PutUint16(b[16:18], etype)
	binary.LittleEndian.PutUint16(b[18:20], machine)
	return b
}

// TestValidateELF 断言节点侧的 ELF 校验口径：校验逻辑住在插件 SDK 里，
// 节点只调用它——这里的用例守住「节点不会放宽 SDK 的校验」。
func TestValidateELF(t *testing.T) {
	cases := []struct {
		name    string
		data    []byte
		arch    string
		wantErr bool
	}{
		{"amd64 可执行文件", testELFHeader(testEtExec, testEmX86_64), "amd64", false},
		{"arm64 共享对象", testELFHeader(testEtDyn, testEmAArch64), "arm64", false},
		{"未声明架构只校验头", testELFHeader(testEtDyn, testEmX86_64), "", false},
		{"架构别名 x64", testELFHeader(testEtExec, testEmX86_64), "x64", false},
		{"坏 magic", append([]byte("MZ"), make([]byte, 62)...), "", true},
		{"可重定位对象", testELFHeader(1, testEmX86_64), "", true},
		{"核心文件", testELFHeader(4, testEmX86_64), "", true},
		{"声明 amd64 实为 arm64", testELFHeader(testEtExec, testEmAArch64), "amd64", true},
		{"声明 arm64 实为 amd64", testELFHeader(testEtExec, testEmX86_64), "arm64", true},
		{"不支持的架构声明", testELFHeader(testEtExec, testEmX86_64), "mips", true},
		{"数据过短", []byte("\x7fELF"), "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &pluginsdk.Config{Filetype: pluginsdk.FileTypeELF, Arch: tc.arch}
			err := pluginsdk.ValidatePayload(cfg, tc.data)
			if tc.wantErr && err == nil {
				t.Fatalf("期望校验失败，实际通过")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("期望校验通过，实际失败：%v", err)
			}
		})
	}
}

func TestValidateELFBigEndian(t *testing.T) {
	b := make([]byte, 64)
	copy(b, testElfMagic)
	b[4] = 2
	b[5] = 2 // 大端
	binary.BigEndian.PutUint16(b[16:18], testEtDyn)
	binary.BigEndian.PutUint16(b[18:20], testEmX86_64)
	cfg := &pluginsdk.Config{Filetype: pluginsdk.FileTypeELF, Arch: "amd64"}
	if err := pluginsdk.ValidatePayload(cfg, b); err != nil {
		t.Fatalf("大端 ELF 校验失败：%v", err)
	}
}
