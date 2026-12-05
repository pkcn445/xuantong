package auth

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// BootstrapFileName 是初始口令引导文件名。
//
// 初始口令不打到日志里（容器日志常被集中收集转发），而是落到这份
// 仅授权用户可读的文件；文件与 master 配置同目录，与配置、用户库
// 同属一个信任边界。
const BootstrapFileName = "admin_bootstrap.txt"

// BootstrapEntry 是一个账号的初始口令条目。
type BootstrapEntry struct {
	Username string
	Password string
}

// BootstrapPath 返回引导文件路径：与 master 配置文件同目录。
func BootstrapPath(configPath string) string {
	dir := filepath.Dir(configPath)
	if dir == "" {
		dir = "."
	}
	return filepath.Join(dir, BootstrapFileName)
}

// WriteBootstrapEntries 把初始口令写入引导文件（0600），同名账号覆盖旧条目。
//
// 文件不存在时新建，父目录不存在时创建（0700）。口令明文只落在这一份
// 文件里，不进日志、不进审计、不进用户库。
func WriteBootstrapEntries(path string, entries []BootstrapEntry) error {
	if len(entries) == 0 {
		return nil
	}
	merged := map[string]string{}
	old, err := ReadBootstrapEntries(path)
	if err != nil {
		return err
	}
	for _, e := range old {
		merged[e.Username] = e.Password
	}
	for _, e := range entries {
		if e.Username == "" || e.Password == "" {
			continue
		}
		merged[e.Username] = e.Password
	}
	return writeBootstrapFile(path, merged)
}

// writeBootstrapFile 按给定内容重写引导文件（不做合并）。
func writeBootstrapFile(path string, entries map[string]string) error {
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)

	var sb strings.Builder
	sb.WriteString("# 玄同控制台初始口令引导文件（仅授权用户可读）\n")
	sb.WriteString("# 这些账号的初始口令是随机生成的，请登录后立即修改口令并删除本文件\n")
	sb.WriteString(fmt.Sprintf("# 更新时间：%s\n", time.Now().Format(time.RFC3339)))
	for _, name := range names {
		sb.WriteString(name + ": " + entries[name] + "\n")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("创建引导文件目录失败：%w", err)
	}
	// O_TRUNC + 显式 Chmod：文件已存在时 os.WriteFile 不会改权限。
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return fmt.Errorf("写引导文件失败：%w", err)
	}
	defer f.Close()
	if err := f.Chmod(0600); err != nil {
		return fmt.Errorf("设置引导文件权限失败：%w", err)
	}
	if _, err := f.WriteString(sb.String()); err != nil {
		return fmt.Errorf("写引导文件失败：%w", err)
	}
	return f.Sync()
}

// ReadBootstrapEntries 读取引导文件里的全部条目。
// 文件不存在时返回空列表而不是错误——引导文件是可选载体。
func ReadBootstrapEntries(path string) ([]BootstrapEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("读取引导文件失败：%w", err)
	}
	var entries []BootstrapEntry
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, pwd, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		pwd = strings.TrimSpace(pwd)
		if name == "" || pwd == "" {
			continue
		}
		entries = append(entries, BootstrapEntry{Username: name, Password: pwd})
	}
	return entries, nil
}

// RemoveBootstrapEntry 删除引导文件里某账号的条目。
//
// 账号改过口令后调用它：引导文件里留着旧口令就是纯风险。
// 文件里没有该账号时什么都不做。
func RemoveBootstrapEntry(path, username string) error {
	entries, err := ReadBootstrapEntries(path)
	if err != nil {
		return err
	}
	kept := make([]BootstrapEntry, 0, len(entries))
	found := false
	for _, e := range entries {
		if e.Username == username {
			found = true
			continue
		}
		kept = append(kept, e)
	}
	if !found {
		return nil
	}
	if len(kept) == 0 {
		// 条目清空：删掉文件本身，避免留下一个空壳误导运维。
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("删除引导文件失败：%w", err)
		}
		return nil
	}
	keptMap := map[string]string{}
	for _, e := range kept {
		keptMap[e.Username] = e.Password
	}
	return writeBootstrapFile(path, keptMap)
}
