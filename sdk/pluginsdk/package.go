package pluginsdk

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// BuildResult 是一次插件包构建的结果。
type BuildResult struct {
	// Config 是解析并校验过的插件配置。
	Config *Config
	// TopDir 是 zip 内的顶层目录名。
	TopDir string
	// PayloadName 是 zip 内载荷的条目名。
	PayloadName string
	// PayloadSize 是载荷字节数。
	PayloadSize int64
	// SHA256 是载荷的十六进制摘要。
	SHA256 string
	// Archive 是产出的插件包路径。
	Archive string
}

// Build 把源码目录打成平台可受理的插件包。
//
// 流程：读 config.json → 解析 → 严格校验 → 定位载荷 → 校验载荷 → 写 zip。
// 产出的 zip 只含一个顶层目录，目录内是 config.json 与载荷两个文件——
// 后门只从数据面拉取一个插件对象，额外文件没有取到的通路。
//
// 顶层目录名取源码目录的基名，非法字符替换为下划线。
func Build(srcDir, outPath string) (*BuildResult, error) {
	raw, err := os.ReadFile(filepath.Join(srcDir, ConfigFileName))
	if err != nil {
		return nil, fmt.Errorf("读取插件配置失败: %w", err)
	}
	cfg, err := ParseConfig(raw)
	if err != nil {
		return nil, err
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	payload, err := FindPayload(srcDir, cfg)
	if err != nil {
		return nil, fmt.Errorf("插件包内缺少载荷（BOF 需 main.o/main.obj/main，普通插件需 main）: %w", err)
	}
	data, err := os.ReadFile(payload)
	if err != nil {
		return nil, fmt.Errorf("读取插件载荷失败: %w", err)
	}
	if err := ValidatePayload(cfg, data); err != nil {
		return nil, fmt.Errorf("插件载荷校验失败: %w", err)
	}

	top := topDirName(srcDir)
	name := filepath.Base(payload)
	sum := sha256.Sum256(data)
	if err := writeArchive(outPath, top, raw, name, data); err != nil {
		return nil, err
	}
	return &BuildResult{
		Config:      cfg,
		TopDir:      top,
		PayloadName: name,
		PayloadSize: int64(len(data)),
		SHA256:      hex.EncodeToString(sum[:]),
		Archive:     outPath,
	}, nil
}

// writeArchive 写出插件包。
//
// 顶层目录条目排在首位：平台的解包按首个条目剥离顶层目录，顺序错了
// config.json 会落进子目录，加工时读不到。
func writeArchive(outPath, top string, configRaw []byte, payloadName string, payload []byte) error {
	if dir := filepath.Dir(outPath); dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("创建输出目录失败: %w", err)
		}
	}
	f, err := os.Create(outPath)
	if err != nil {
		return fmt.Errorf("创建插件包失败: %w", err)
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	entries := []struct {
		name string
		data []byte
	}{
		{top + "/", nil},
		{top + "/" + ConfigFileName, configRaw},
		{top + "/" + payloadName, payload},
	}
	for _, e := range entries {
		w, err := zw.Create(e.name)
		if err != nil {
			return fmt.Errorf("写插件包条目失败: %w", err)
		}
		if len(e.data) > 0 {
			if _, err := w.Write(e.data); err != nil {
				return fmt.Errorf("写插件包条目失败: %w", err)
			}
		}
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("写插件包失败: %w", err)
	}
	return f.Close()
}

// topDirName 从源码目录名推出 zip 的顶层目录名。
func topDirName(srcDir string) string {
	name := filepath.Base(filepath.Clean(srcDir))
	if name == "." || name == ".." || name == string(filepath.Separator) {
		return "plugin"
	}
	name = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		case r == '-', r == '_':
			return r
		default:
			return '_'
		}
	}, name)
	if name == "" {
		return "plugin"
	}
	return name
}
