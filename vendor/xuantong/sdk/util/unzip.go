package util

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// 解压安全上限。
//
// 插件包由操作员上传到 temp 桶后交给 util.Unzip 加工，属不可信输入：
// 上限用来挡住 zip bomb（压缩比极高的条目把磁盘/内存撑爆）。
const (
	// MaxUnzipEntries 是单个压缩包允许的最大条目数。
	MaxUnzipEntries = 4096
	// MaxUnzipEntrySize 是单个条目解压后的体积上限。
	MaxUnzipEntrySize = 256 << 20
	// MaxUnzipTotalSize 是整个压缩包解压后的累计体积上限。
	MaxUnzipTotalSize = 1 << 30
)

// ErrUnsafeArchivePath 表示压缩包内含越界路径（Zip-Slip），条目被拒绝。
var ErrUnsafeArchivePath = errors.New("压缩包条目路径越界")

// Unzip 把 zip 解压到 dest。
//
// 安全约束（插件包加工走本函数，攻击者可上传任意 zip）：
//   - 空压缩包直接报错——此前会索引越界 panic，把调用方进程直接打挂；
//   - 条目路径必须落在 dest 内，杜绝 Zip-Slip 任意路径写；
//   - 条目数、单文件与累计解压体积都有上限，防 zip bomb；
//   - 文件权限固定 0644、目录 0755，不透传 zip 内的模式位（避免 setuid 等）。
//
// 兼容既有插件包约定（见 spec/plugin-development.md）：zip 只允许一个顶层目录，
// 解压时剥离该顶层目录，config.json 与 main.o 落在 dest 根部。
func Unzip(src, dest string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()

	if len(r.File) == 0 {
		return errors.New("压缩包为空")
	}
	if len(r.File) > MaxUnzipEntries {
		return fmt.Errorf("压缩包条目过多：%d > %d", len(r.File), MaxUnzipEntries)
	}

	if err := os.MkdirAll(dest, 0755); err != nil {
		return err
	}
	destAbs, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	destAbs = filepath.Clean(destAbs)

	prefix := topLevelPrefix(r.File)

	var total int64
	for _, f := range r.File {
		// 先校验原始条目名：前缀剥离必须发生在校验之后，
		// 否则 "../" 会被当成顶层目录剥掉，越界条目反而通过检查。
		if err := checkArchiveName(f.Name); err != nil {
			return err
		}
		// 条目分隔符统一成 "/"：zip 规范用正斜杠，但 Windows 的资源管理器
		// 与 PowerShell Compress-Archive 会把条目名写成 "dir\file"。
		// 不归一化的话，顶层目录前缀（按 "/" 计算）匹配不上，config.json
		// 会被解到子目录里，插件加工报「读取插件配置文件失败」。
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if prefix != "" {
			name = strings.TrimPrefix(name, prefix)
		}
		if name == "" || name == "/" {
			// 顶层目录自身，条目内容由后续条目建立。
			continue
		}
		target, err := safeJoin(destAbs, name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		n, err := extractEntry(f, target)
		if err != nil {
			return err
		}
		total += n
		if total > MaxUnzipTotalSize {
			return fmt.Errorf("压缩包解压总体积超过上限：%d 字节", MaxUnzipTotalSize)
		}
	}
	return nil
}

// topLevelPrefix 返回 zip 的公共顶层目录名（含尾部 "/"），用于剥离。
// 没有顶层目录时返回空串（条目直接落在 dest 根部）。
// 首个条目名本身越界时不剥离——它会在循环里被拒绝。
func topLevelPrefix(files []*zip.File) string {
	if len(files) == 0 {
		return ""
	}
	name := strings.ReplaceAll(files[0].Name, "\\", "/")
	if checkArchiveName(files[0].Name) != nil {
		return ""
	}
	segs := splitSegments(name)
	if len(segs) == 0 {
		return ""
	}
	// 首个条目是目录（名字以 "/" 结尾）或位于某个目录下时，剥离它的第一段。
	if len(segs) >= 2 || strings.HasSuffix(name, "/") {
		return segs[0] + "/"
	}
	return ""
}

// checkArchiveName 校验压缩包条目的原始名字：绝对路径与 ".." 段一律拒绝。
//
// 不做「静默清理」——让越界条目显式失败，便于发现异常压缩包。
func checkArchiveName(name string) error {
	norm := strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(norm, "/") {
		return fmt.Errorf("%w：%s", ErrUnsafeArchivePath, name)
	}
	for _, seg := range splitSegments(norm) {
		if seg == ".." {
			return fmt.Errorf("%w：%s", ErrUnsafeArchivePath, name)
		}
	}
	return nil
}

// safeJoin 把压缩包内的相对路径拼到 dest 下，并确保结果不逃出 dest。
func safeJoin(destAbs, name string) (string, error) {
	if err := checkArchiveName(name); err != nil {
		return "", err
	}
	segs := splitSegments(strings.ReplaceAll(name, "\\", "/"))
	if len(segs) == 0 {
		return "", fmt.Errorf("%w：%s", ErrUnsafeArchivePath, name)
	}
	target := filepath.Join(destAbs, filepath.Join(segs...))
	// 双保险：filepath.Join 已清理 ".."，这里再确认结果确实落在 dest 内。
	rel, err := filepath.Rel(destAbs, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("%w：%s", ErrUnsafeArchivePath, name)
	}
	return target, nil
}

// splitSegments 按 "/" 拆分路径，丢弃空段与 "." 段。
func splitSegments(name string) []string {
	var out []string
	for _, seg := range strings.Split(name, "/") {
		if seg == "" || seg == "." {
			continue
		}
		out = append(out, seg)
	}
	return out
}

// extractEntry 把单个条目写到 target，返回写入字节数。
//
// zip 头里的声明大小可以造假，所以既用它做前置判断，
// 也用 LimitReader 卡住实际写入量，双重兜住 zip bomb。
func extractEntry(f *zip.File, target string) (int64, error) {
	if f.UncompressedSize64 > uint64(MaxUnzipEntrySize) {
		return 0, fmt.Errorf("压缩包条目过大：%s（声明 %d 字节）", f.Name, f.UncompressedSize64)
	}
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0644)
	if err != nil {
		return 0, err
	}
	defer out.Close()

	rc, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer rc.Close()

	n, err := io.Copy(out, io.LimitReader(rc, MaxUnzipEntrySize+1))
	if err != nil {
		return n, err
	}
	if n > MaxUnzipEntrySize {
		return n, fmt.Errorf("压缩包条目解压后超过上限：%s", f.Name)
	}
	return n, nil
}
