package pluginsdk

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"xuantong/sdk/bof"
)

// 载荷文件名约定。BOF 对象按 main.o → main.obj → main 依次查找，
// PE 映像按 main.dll → main.exe（需 MZ 头）查找，普通插件只认 main 与 main.exe。
var (
	bofEntryNames    = []string{"main.o", "main.obj", "main"}
	peEntryNames     = []string{"main.dll", "main.exe"}
	pluginEntryNames = []string{"main", "main.exe"}
)

// ELF 头常量：e_type 与 e_machine 的取值来自 ELF 规范。
const (
	elfMagic  = "\x7fELF"
	etExec    = 2
	etDyn     = 3
	emX86_64  = 62
	emAArch64 = 183
)

// FindPayload 在插件包解包目录里定位插件载荷，返回载荷的完整路径。
//
// 查找顺序与平台侧一致：BOF 先看配置里声明的 binary，再依次找
// main.o / main.obj / main，最后兜底到目录里唯一一个 .o/.obj；
// PE 先看 binary，再依次找 main.dll / main.exe（main.exe 需 MZ 头，
// 避免把落盘 exe 插件误当 PE 插件）；普通插件只认 main 与 main.exe。
func FindPayload(dir string, cfg *Config) (string, error) {
	if cfg == nil {
		return "", fmt.Errorf("插件配置为空")
	}
	switch cfg.Kind() {
	case KindBOF:
		return findBOFObject(dir, cfg.Binary)
	case KindPE:
		return findPEImage(dir, cfg.Binary)
	}
	return findPluginBinary(dir)
}

// ValidatePayload 按插件类型校验载荷字节。
//
// BOF 走 COFF 头校验（x64、16 MiB 上限）；ELF 走 ELF 头校验（magic、
// e_type 属于可执行文件或共享对象、声明架构与 e_machine 一致）；
// PE 走 PE 头校验（MZ、PE32+、x64、32 MiB 上限、导出表含 entry）。
// 普通插件不做头级校验——载荷形态由后门侧决定。
func ValidatePayload(cfg *Config, data []byte) error {
	if cfg == nil {
		return fmt.Errorf("插件配置为空")
	}
	switch cfg.Kind() {
	case KindBOF:
		// 大小上限单独判，给出「MiB」口径的提示；bof.CheckHeader 里也有同一条
		// 上限检查（字节数口径），这里只是为了提示可读。
		if len(data) > bof.MaxObjectSize {
			return fmt.Errorf("BOF 对象超过 %d MiB 上限", bof.MaxObjectSize>>20)
		}
		return bof.CheckHeader(data)
	case KindELF:
		return validateELF(data, cfg.Arch)
	case KindPE:
		if len(data) > bof.MaxPEImageSize {
			return fmt.Errorf("PE 映像超过 %d MiB 上限", bof.MaxPEImageSize>>20)
		}
		return bof.CheckPEHeader(data, cfg.Entry)
	default:
		return nil
	}
}

// validateELF 对 filetype=elf 的插件做头级校验：ELF magic、可执行类型与可选架构。
// arch 为空时只校验头；架构别名（x64/x86_64、aarch64）由 NormalizeArch 统一归一化，
// 与 master 侧比对主机架构时用的是同一张映射表。
func validateELF(data []byte, arch string) error {
	if len(data) < 20 || string(data[:4]) != elfMagic {
		return fmt.Errorf("不是 ELF 文件")
	}
	var order binary.ByteOrder = binary.LittleEndian
	if data[5] == 2 {
		order = binary.BigEndian
	}
	etype := order.Uint16(data[16:18])
	if etype != etExec && etype != etDyn {
		return fmt.Errorf("ELF 类型不受支持（仅接受可执行文件或共享对象，e_type=%d）", etype)
	}
	machine := order.Uint16(data[18:20])
	declared := strings.TrimSpace(arch)
	if declared == "" {
		return nil
	}
	switch NormalizeArch(declared) {
	case AMD64:
		if machine != emX86_64 {
			return fmt.Errorf("ELF 架构与声明的 amd64 不一致（e_machine=%d）", machine)
		}
	case ARM64:
		if machine != emAArch64 {
			return fmt.Errorf("ELF 架构与声明的 arm64 不一致（e_machine=%d）", machine)
		}
	default:
		return fmt.Errorf("不支持的插件架构声明：%s", arch)
	}
	return nil
}

// findPluginBinary 在解包目录里找普通插件可执行文件。
func findPluginBinary(dir string) (string, error) {
	for _, name := range pluginEntryNames {
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", os.ErrNotExist
}

// findBOFObject 查找 BOF COFF 对象。binary 只能指定包内文件名，不接受路径。
func findBOFObject(dir, binary string) (string, error) {
	if binary != "" {
		base := filepath.Base(binary)
		if base != binary {
			return "", os.ErrNotExist
		}
		p := filepath.Join(dir, base)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
		return "", os.ErrNotExist
	}
	for _, name := range bofEntryNames {
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	// main.exe 只有在文件头确实是 COFF 时才接受（避免把普通 PE 当 BOF）。
	if p := filepath.Join(dir, "main.exe"); fileExists(p) {
		if data, err := os.ReadFile(p); err == nil && bof.CheckHeader(data) == nil {
			return p, nil
		}
	}
	// 兜底：目录根部恰好一个 .o/.obj 文件。
	var candidates []string
	for _, pattern := range []string{"*.o", "*.obj"} {
		matches, _ := filepath.Glob(filepath.Join(dir, pattern))
		for _, m := range matches {
			if st, err := os.Stat(m); err == nil && !st.IsDir() {
				candidates = append(candidates, m)
			}
		}
	}
	if len(candidates) == 1 {
		return candidates[0], nil
	}
	return "", os.ErrNotExist
}

// findPEImage 查找 bof-pe 的 PE 映像。binary 只能指定包内文件名。
func findPEImage(dir, binary string) (string, error) {
	if binary != "" {
		base := filepath.Base(binary)
		if base != binary {
			return "", os.ErrNotExist
		}
		p := filepath.Join(dir, base)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
		return "", os.ErrNotExist
	}
	for _, name := range peEntryNames {
		p := filepath.Join(dir, name)
		if !fileExists(p) {
			continue
		}
		// main.exe 只有在文件头确实是 PE 映像时才接受（避免把落盘 exe
		// 插件误当 PE 插件）；main.dll 无此歧义，直接接受。
		if name == "main.exe" {
			if data, err := os.ReadFile(p); err != nil || bof.CheckPEHeader(data, "") != nil {
				continue
			}
		}
		return p, nil
	}
	return "", os.ErrNotExist
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
