package pluginsdk

import (
	"encoding/json"
	"fmt"
	"strings"
)

// ConfigFileName 是插件包内配置文件的固定名。
const ConfigFileName = "config.json"

// 文件类型的字面量。取值与插件包 config.json 的 filetype 字段一致。
const (
	// FileTypeBOF 是 Windows x64 的 COFF 对象插件。
	FileTypeBOF = "bof"
	// FileTypeELF 是 Linux 的 ELF 可执行文件插件。
	FileTypeELF = "elf"
	// FileTypePE 是 Windows x64 的整 PE 映像插件（bof-pe），在后门进程内
	// 内存加载执行；必须导出入口函数（缺省 go）。
	FileTypePE = "pe"
	// FileTypeEXE 是历史遗留的普通可执行文件插件（落盘执行）。
	FileTypeEXE = "exe"
)

// Kind 是插件文件类型的分类，决定载荷的校验方式与执行语义。
type Kind int

const (
	// KindGeneric 是既有的非 BOF、非 ELF、非 PE 插件类型，按普通插件处理：
	// 落盘后由后门直接执行。
	KindGeneric Kind = iota
	// KindBOF 是 Windows x64 的 COFF 对象插件，在后门进程内加载执行。
	KindBOF
	// KindELF 是 Linux 的 ELF 插件，在目标机上以子进程执行。
	KindELF
	// KindPE 是 Windows x64 的整 PE 映像插件（bof-pe），在后门进程内
	// 内存加载执行，Beacon API 经导出覆写注入。
	KindPE
)

// String 返回文件类型的字面量。
func (k Kind) String() string {
	switch k {
	case KindBOF:
		return FileTypeBOF
	case KindELF:
		return FileTypeELF
	case KindPE:
		return FileTypePE
	default:
		return "generic"
	}
}

// Config 是插件包内 config.json 的结构，各插件形态（BOF / PE / ELF）共用一份。
//
// 平台侧（文件节点加工、master 下发）与插件作者（出包前校验）使用同一个模型，
// 避免「平台认一种格式、作者以为另一种」。
type Config struct {
	// Pluginname 是插件名，用于文件节点里的插件列表展示。
	Pluginname string `json:"pluginname"`
	// Filetype 是文件类型：bof / pe / elf / 其它既有类型。
	Filetype string `json:"filetype"`
	// Category 是插件分类（插件开发标准声明）：privilege_escalation /
	// lateral_movement / credential_access / persistence / proxy / other。
	// 平台对存量包宽松（缺省或未知按 other），作者出包时由 Validate 强制要求。
	Category string `json:"category,omitempty"`
	// Executor 是执行方式：BOF 时固定为 bof（承载入口符号）；PE 固定为 pe；
	// ELF 时为空表示直接 exec，sh / bash 表示交给对应解释器执行。
	Executor string `json:"executor"`
	// Version / Author / Descript 仅用于展示。
	Version  string `json:"version"`
	Author   string `json:"author"`
	Descript string `json:"descript"`

	// Arch 是插件声明的架构别名（x64 / amd64 / arm64 ...）。
	// 声明了才校验，不声明时由后端按载荷真实字节兜底。
	Arch string `json:"arch"`

	// Entry / Binary / Args 仅对 BOF 有意义：
	// Entry 是入口符号（缺省 go），Binary 指定包内的 COFF 对象文件名，
	// Args 是按顺序打包的参数声明。
	Entry  string `json:"entry"`
	Binary string `json:"binary"`
	Args   []Arg  `json:"args"`
}

// ParseConfig 解析插件包的 config.json。
//
// 解析是宽松的：未知文件类型与空插件名都不拒绝——平台的接受口径必须与既有
// 实现逐字一致，存量插件包不受影响。归一化只做「不改变语义」的补齐：
// 文件类型转小写、执行方式与各标识字段去空白、BOF 补上缺省入口符号。
//
// 严格的作者侧校验在 Validate 里。
func ParseConfig(raw []byte) (*Config, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("插件配置为空")
	}
	var c Config
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("插件配置不是合法 JSON: %w", err)
	}
	c.normalize()
	return &c, nil
}

// normalize 归一化不影响语义的字段。
func (c *Config) normalize() {
	c.Filetype = strings.ToLower(strings.TrimSpace(c.Filetype))
	c.Executor = strings.TrimSpace(c.Executor)
	c.Category = strings.TrimSpace(c.Category)
	// 已知别名归一为规范 ID；未知值保留原样，交给 Validate 报错、平台侧兜底 other。
	if id := NormalizeCategory(c.Category); id != "" {
		c.Category = id
	}
	c.Arch = strings.TrimSpace(c.Arch)
	c.Entry = strings.TrimSpace(c.Entry)
	c.Binary = strings.TrimSpace(c.Binary)
	if (c.Kind() == KindBOF || c.Kind() == KindPE) && c.Entry == "" {
		c.Entry = DefaultBOFEntry
	}
}

// Kind 返回插件的文件类型分类。比较不区分大小写。
func (c *Config) Kind() Kind {
	switch strings.ToLower(strings.TrimSpace(c.Filetype)) {
	case FileTypeBOF:
		return KindBOF
	case FileTypeELF:
		return KindELF
	case FileTypePE:
		return KindPE
	default:
		return KindGeneric
	}
}

// CategoryID 返回插件分类的规范 ID；未声明或无法识别时按 other 兜底。
func (c *Config) CategoryID() string {
	return CategoryID(c.Category)
}

// Marshal 把配置序列化回 JSON。
//
// 序列化不做隐式校验：需要规范化输出时先调 Validate，再调 Marshal。
func (c *Config) Marshal() ([]byte, error) {
	return json.Marshal(c)
}

// Manifest 返回 BOF 插件的清单（按配置声明构造并规范化）。
//
// 清单的规范化会补上缺省入口符号、校验参数类型与长度上限；arch 必须为 x64。
func (c *Config) Manifest() (*Manifest, error) {
	m := &Manifest{Arch: c.Arch, Entry: c.Entry, Args: c.Args}
	if err := m.Normalize(); err != nil {
		return nil, err
	}
	return m, nil
}
