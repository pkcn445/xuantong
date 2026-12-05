package pluginsdk

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// sampleELF 造一个最小的合法 ELF 头。
func sampleELF(machine uint16) []byte {
	b := make([]byte, 64)
	copy(b, elfMagic)
	b[4] = 2 // 64 位
	b[5] = 1 // 小端
	binary.LittleEndian.PutUint16(b[16:18], etExec)
	binary.LittleEndian.PutUint16(b[18:20], machine)
	return b
}

func TestValidatePayloadBOF(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "bof", "testdata", "sample_bof.o"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &Config{Filetype: FileTypeBOF}
	if err := ValidatePayload(cfg, data); err != nil {
		t.Fatalf("合法的 COFF 对象应当通过: %v", err)
	}
	// 非 COFF 字节被拒。
	if err := ValidatePayload(cfg, []byte("not a coff object")); err == nil {
		t.Fatal("非 COFF 字节应当被拒绝")
	}
}

func TestValidatePayloadELF(t *testing.T) {
	cfg := &Config{Filetype: FileTypeELF}
	if err := ValidatePayload(cfg, sampleELF(emX86_64)); err != nil {
		t.Fatalf("合法的 ELF 应当通过: %v", err)
	}
	// 非 ELF 字节被拒。
	if err := ValidatePayload(cfg, []byte("not an elf file at all")); err == nil {
		t.Fatal("非 ELF 字节应当被拒绝")
	}
	// e_type 不对被拒（ET_REL 可重定位对象）。
	rel := sampleELF(emX86_64)
	binary.LittleEndian.PutUint16(rel[16:18], 1)
	if err := ValidatePayload(cfg, rel); err == nil {
		t.Fatal("可重定位对象应当被拒绝")
	}
}

func TestValidatePayloadELFArch(t *testing.T) {
	// 声明 amd64 而载荷是 AArch64：拒绝。
	cfg := &Config{Filetype: FileTypeELF, Arch: "amd64"}
	if err := ValidatePayload(cfg, sampleELF(emAArch64)); err == nil {
		t.Fatal("架构不符应当被拒绝")
	}
	// 别名写法视为同一架构。
	cfg = &Config{Filetype: FileTypeELF, Arch: "x86_64"}
	if err := ValidatePayload(cfg, sampleELF(emX86_64)); err != nil {
		t.Fatalf("别名写法应当视为一致: %v", err)
	}
	// 未声明架构时只校验文件头。
	cfg = &Config{Filetype: FileTypeELF}
	if err := ValidatePayload(cfg, sampleELF(emAArch64)); err != nil {
		t.Fatalf("未声明架构时应当只校验文件头: %v", err)
	}
	// 未知架构声明被拒。
	cfg = &Config{Filetype: FileTypeELF, Arch: "mips"}
	if err := ValidatePayload(cfg, sampleELF(emX86_64)); err == nil {
		t.Fatal("未知架构声明应当被拒绝")
	}
}

func TestFindPayload(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	obj := []byte("coff")
	write("main.o", obj)

	// BOF：命中 main.o。
	cfg := &Config{Filetype: FileTypeBOF}
	got, err := FindPayload(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(got) != "main.o" {
		t.Fatalf("命中 %q，期望 main.o", got)
	}

	// BOF：配置里指定了 binary 时优先。
	write("other.obj", obj)
	cfg = &Config{Filetype: FileTypeBOF, Binary: "other.obj"}
	got, err = FindPayload(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(got) != "other.obj" {
		t.Fatalf("命中 %q，期望 other.obj", got)
	}

	// BOF：binary 不接受路径。
	cfg = &Config{Filetype: FileTypeBOF, Binary: "sub/main.o"}
	if _, err := FindPayload(dir, cfg); err == nil {
		t.Fatal("binary 指定路径应当被拒绝")
	}

	// 普通插件：命中 main。
	write("main", []byte("elf"))
	cfg = &Config{Filetype: FileTypeELF}
	got, err = FindPayload(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(got) != "main" {
		t.Fatalf("命中 %q，期望 main", got)
	}
}

func TestFindPayloadMissing(t *testing.T) {
	dir := t.TempDir()
	cfg := &Config{Filetype: FileTypeBOF}
	if _, err := FindPayload(dir, cfg); err == nil {
		t.Fatal("缺少载荷应当报错")
	}
	cfg = &Config{Filetype: FileTypeELF}
	if _, err := FindPayload(dir, cfg); err == nil {
		t.Fatal("缺少载荷应当报错")
	}
}
