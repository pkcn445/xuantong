// BOF 插件清单：config.json 里的 arch / entry / args 声明，以及与之配套的
// CS 兼容 bof_pack 编码器。清单的字段与规则由平台与插件作者共用同一份实现。
package pluginsdk

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// MaxPackedSize is the total packed argument cap (1 MiB).
const MaxPackedSize = 1 << 20

// DefaultBOFEntry 是 BOF 的缺省入口符号。
const DefaultBOFEntry = "go"

// Arg describes one BOF argument.
type Arg struct {
	Name     string `json:"name"`
	Type     string `json:"type"` // i, s, z, Z, b
	Desc     string `json:"desc,omitempty"`
	Required bool   `json:"required,omitempty"`
	Default  any    `json:"default,omitempty"`
	MaxLen   int    `json:"max_len,omitempty"`
}

// Manifest is the normalized BOF metadata persisted with a plugin.
type Manifest struct {
	Arch  string `json:"arch"`
	Entry string `json:"entry"`
	Args  []Arg  `json:"args"`
}

var (
	nameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	// types accepted by the encoder; Z and z differ in NUL prefixing.
	argTypes = map[string]bool{"i": true, "s": true, "z": true, "Z": true, "b": true}
)

// ParseManifest unmarshals and validates a manifest.
func ParseManifest(raw []byte) (*Manifest, error) {
	var m Manifest
	if len(raw) == 0 {
		return nil, fmt.Errorf("BOF manifest 为空")
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("BOF manifest 不是合法 JSON: %w", err)
	}
	if err := m.Normalize(); err != nil {
		return nil, err
	}
	return &m, nil
}

// Normalize fills defaults and validates the manifest in place.
func (m *Manifest) Normalize() error {
	if m == nil {
		return fmt.Errorf("BOF manifest 为空")
	}
	if !strings.EqualFold(m.Arch, "x64") {
		return fmt.Errorf("仅支持 x64 BOF（arch=%q）", m.Arch)
	}
	m.Arch = "x64"
	if m.Entry == "" {
		m.Entry = DefaultBOFEntry
	}
	if !nameRe.MatchString(m.Entry) {
		return fmt.Errorf("入口符号 %q 非法", m.Entry)
	}
	if len(m.Args) > 32 {
		return fmt.Errorf("BOF 参数最多 32 项")
	}
	seen := make(map[string]bool, len(m.Args))
	for i := range m.Args {
		a := &m.Args[i]
		if !nameRe.MatchString(a.Name) {
			return fmt.Errorf("第 %d 个参数名 %q 非法", i+1, a.Name)
		}
		if seen[a.Name] {
			return fmt.Errorf("参数名 %q 重复", a.Name)
		}
		seen[a.Name] = true
		if !argTypes[a.Type] {
			return fmt.Errorf("参数 %q 的类型 %q 非法（仅支持 i/s/z/Z/b）", a.Name, a.Type)
		}
		if len(a.Desc) > 512 {
			return fmt.Errorf("参数 %q 的描述过长", a.Name)
		}
		switch a.Type {
		case "z", "Z":
			if a.MaxLen <= 0 {
				a.MaxLen = 4096
			}
		case "b":
			if a.MaxLen <= 0 {
				a.MaxLen = 262144
			}
		default:
			a.MaxLen = 0
		}
		if a.MaxLen > MaxPackedSize {
			return fmt.Errorf("参数 %q 的 max_len 超过 1 MiB", a.Name)
		}
		if a.Default != nil {
			if _, err := encodeArg(*a, a.Default); err != nil {
				return fmt.Errorf("参数 %q 的默认值非法: %w", a.Name, err)
			}
		}
	}
	return nil
}

// Marshal returns the normalized manifest JSON.
func (m *Manifest) Marshal() ([]byte, error) {
	if err := m.Normalize(); err != nil {
		return nil, err
	}
	return json.Marshal(m)
}

// Validate is provided for callers that already hold a Manifest.
func (m *Manifest) Validate() error { return m.Normalize() }
