package core

import (
	"runtime"
	"strings"
	"testing"
)

// 造一个最小 ELF 头：magic + 机器架构。
func fakeELF(machine uint16) []byte {
	data := make([]byte, elfHeaderSize)
	copy(data[:4], "\x7fELF")
	data[4] = 2  // 64 位
	data[5] = 1  // 小端
	data[16] = 2 // e_type = ET_EXEC
	data[18] = byte(machine)
	data[19] = byte(machine >> 8)
	return data
}

func TestElfMachine(t *testing.T) {
	machine, err := elfMachine(fakeELF(elfMachineX8664))
	if err != nil {
		t.Fatalf("elfMachine: %v", err)
	}
	if machine != elfMachineX8664 {
		t.Fatalf("机器架构解析不符：%d", machine)
	}
}

func TestElfMachineInvalid(t *testing.T) {
	if _, err := elfMachine([]byte("not an elf")); err == nil {
		t.Fatal("非法 ELF 未被拒绝")
	}
	if _, err := elfMachine(nil); err == nil {
		t.Fatal("空对象未被拒绝")
	}
}

// 大端 ELF 头也要能解析出机器架构。
func TestElfMachineBigEndian(t *testing.T) {
	data := fakeELF(elfMachineAArch64)
	data[5] = 2
	data[18] = 0
	data[19] = byte(elfMachineAArch64)
	machine, err := elfMachine(data)
	if err != nil {
		t.Fatalf("elfMachine: %v", err)
	}
	if machine != elfMachineAArch64 {
		t.Fatalf("大端机器架构解析不符：%d", machine)
	}
}

// 架构一致时 MUST 放行。
func TestCheckPluginArchMatch(t *testing.T) {
	want := goMachineFor(runtime.GOARCH)
	if want == 0 {
		t.Skip("本机架构不在映射表内")
	}
	if err := checkPluginArch(fakeELF(want)); err != nil {
		t.Fatalf("架构一致被拒：%v", err)
	}
}

// 架构不一致时 MUST 拒绝并说明插件架构与目标主机架构。
func TestCheckPluginArchMismatch(t *testing.T) {
	want := goMachineFor(runtime.GOARCH)
	if want == 0 {
		t.Skip("本机架构不在映射表内")
	}
	var other uint16 = elfMachineAArch64
	if want == elfMachineAArch64 {
		other = elfMachineX8664
	}
	err := checkPluginArch(fakeELF(other))
	if err == nil {
		t.Fatal("架构不一致未被拒绝")
	}
	if !strings.Contains(err.Error(), "不符") {
		t.Fatalf("错误未说明架构不符：%v", err)
	}
	if !strings.Contains(err.Error(), runtime.GOARCH) {
		t.Fatalf("错误未说明目标主机架构：%v", err)
	}
}

// 非 ELF 对象 MUST 被拒绝，不进入执行路径。
func TestCheckPluginArchNotELF(t *testing.T) {
	if err := checkPluginArch([]byte("MZ\x90\x00")); err == nil {
		t.Fatal("非 ELF 对象未被拒绝")
	}
}
