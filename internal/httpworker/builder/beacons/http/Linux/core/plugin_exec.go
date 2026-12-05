package core

import (
	"encoding/binary"
	"fmt"
	"runtime"
)

// ELF 头的机器架构取值（e_machine，见 ELF 规范）。
const (
	elfMachineI386    = 3
	elfMachineX8664   = 62
	elfMachineAArch64 = 183
)

// elfHeaderSize 是解析机器架构所需的最小字节数：e_ident(16) + e_type(2) + e_machine(2)。
const elfHeaderSize = 20

// checkPluginArch 校验插件 ELF 头的机器架构与后门自身架构一致。
//
// 判定依据是插件的真实字节与本机 GOARCH，不依赖插件包里声明的架构——
// 声明可以写错、也可以不写，只有二进制本身说了算。
func checkPluginArch(object []byte) error {
	machine, err := elfMachine(object)
	if err != nil {
		return err
	}
	want := goMachineFor(runtime.GOARCH)
	if want == 0 {
		// 后门所在架构不在映射表内，无从判定：放行，由 exec 自行失败并回报。
		return nil
	}
	if machine != want {
		return fmt.Errorf("插件架构(%s)与目标主机(%s)不符", archName(machine), runtime.GOARCH)
	}
	return nil
}

// elfMachine 解析 ELF 头的 e_machine。
func elfMachine(data []byte) (uint16, error) {
	if len(data) < elfHeaderSize {
		return 0, fmt.Errorf("插件对象过短（%d 字节），不是合法 ELF", len(data))
	}
	if string(data[:4]) != "\x7fELF" {
		return 0, fmt.Errorf("插件对象不是 ELF 文件")
	}
	var order binary.ByteOrder = binary.LittleEndian
	if data[5] == 2 {
		order = binary.BigEndian
	}
	return order.Uint16(data[18:20]), nil
}

// goMachineFor 把 GOARCH 映射到 ELF 的 e_machine 取值；未知架构返回 0。
func goMachineFor(arch string) uint16 {
	switch arch {
	case "amd64":
		return elfMachineX8664
	case "arm64":
		return elfMachineAArch64
	case "386":
		return elfMachineI386
	}
	return 0
}

// archName 把 e_machine 取值映射回可读架构名。
func archName(machine uint16) string {
	switch machine {
	case elfMachineX8664:
		return "amd64"
	case elfMachineAArch64:
		return "arm64"
	case elfMachineI386:
		return "386"
	}
	return fmt.Sprintf("e_machine=%d", machine)
}
