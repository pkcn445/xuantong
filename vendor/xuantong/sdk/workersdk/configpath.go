package workersdk

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

// ConfigFileName 是所有节点共用的配置文件名。
//
// 六个进程各自持有一份配置，同名是刻意的：运维只需要记住「config.json」
// 这一个名字，配合 -c 参数就能启动任意节点；进程目录彼此独立，名字不会撞。
const ConfigFileName = "config.json"

// DefaultConfigPath 是缺省配置路径（相对工作目录）。
const DefaultConfigPath = "./" + ConfigFileName

// RegisterConfigFlags 在 fs 上注册配置路径参数。
//
// "c" 与 "config" 两个名字指向同一个变量：Go 的 flag 包同时接受 -x 与 --x，
// 因此 -c / --c / -config / --config 四种写法落到同一个配置路径上。
// 保留 --config 是为了让存量脚本（启动脚本、安装脚本、systemd 单元、
// 第三方 worker 安装包）不必在同一批升级里全部改写。
func RegisterConfigFlags(fs *flag.FlagSet, target *string) {
	fs.StringVar(target, "c", DefaultConfigPath, "配置文件路径（缺省 ./"+ConfigFileName+"）")
	fs.StringVar(target, "config", DefaultConfigPath, "配置文件路径（-c 的别名）")
}

// LegacyConfigPath 是旧配置文件的相对路径（相对工作目录）。
//
// master 的旧配置在 Config/ 子目录里、目标配置在目录根部；其余节点的旧配置
// 与目标配置同目录。认领时两个位置都会找。
const LegacyConfigPath = "Config/master.json"

// SetList 是可重复传入的字符串参数（--set）。
type SetList []string

// String 实现 flag.Value。
func (s *SetList) String() string { return strings.Join(*s, ",") }

// Set 实现 flag.Value：每次传入追加一条。
func (s *SetList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

// RegisterSetFlag 注册通用字段覆盖参数。
func RegisterSetFlag(fs *flag.FlagSet, target *SetList) {
	fs.Var(target, "set", "覆盖配置里的单个字段，格式 <JSON路径>=<值>，可重复")
}

// RemovedFlags 描述已移除的单项覆盖参数：参数名 → 配置文件里的字段路径。
type RemovedFlags map[string]string

// RegisterRemovedFlags 注册这些已移除的参数。
//
// 注册它们只是为了给出可读的迁移提示：Go 的 flag 包默认只会报
// "flag provided but not defined"，运维看不出该改成配置里的哪个字段。
func RegisterRemovedFlags(fs *flag.FlagSet, removed RemovedFlags) {
	for name := range removed {
		fs.String(name, "", "已移除：改在配置文件里设置对应字段")
	}
}

// CheckRemovedFlags 报告被传入的已移除参数（须在 flag.Parse 之后调用）。
func CheckRemovedFlags(removed RemovedFlags) error {
	names := make([]string, 0, len(removed))
	for name := range removed {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if FlagPassed(name) {
			return fmt.Errorf("--%s 已移除：改在配置文件里设置 %s 字段（用 -c 指定配置文件）",
				name, removed[name])
		}
	}
	return nil
}

// AdoptLegacyConfig 在目标配置缺失时认领旧配置文件。
//
// 认领 = 把旧文件的内容复制成目标配置，旧文件原地保留。绝不能改成
// 「目标缺失就新建一份空配置」：配置里的路由与接入密钥一旦重生成，
// 已编译的后门会集体失联、节点身份变更（前端要重新录入密钥）。
//
// 旧文件原地保留是回滚的前提：换回旧版本二进制时它读的还是旧文件名，
// 节点身份与路由原样可用。
//
// 旧文件按 legacyNames 的顺序查找；每个名字先在目标文件所在目录找，
// 再在当前工作目录找。
//
// 返回认领来源路径（空串表示没有认领）、是否发生认领、错误。
func AdoptLegacyConfig(target string, legacyNames ...string) (string, bool, error) {
	if _, err := os.Stat(target); err == nil {
		return "", false, nil
	} else if !os.IsNotExist(err) {
		return "", false, fmt.Errorf("检查配置文件失败：%w", err)
	}
	seen := make(map[string]bool)
	for _, name := range legacyNames {
		if strings.TrimSpace(name) == "" {
			continue
		}
		for _, cand := range legacyCandidates(target, name) {
			if seen[cand] {
				continue
			}
			seen[cand] = true
			st, err := os.Stat(cand)
			if err != nil || !st.Mode().IsRegular() {
				continue
			}
			if err := copyConfigFile(cand, target); err != nil {
				return "", false, fmt.Errorf("认领旧配置 %s → %s 失败：%w", cand, target, err)
			}
			return cand, true, nil
		}
	}
	return "", false, nil
}

// legacyCandidates 列出旧配置名的候选位置：目标文件所在目录优先，其次工作目录。
func legacyCandidates(target, name string) []string {
	out := []string{filepath.Join(filepath.Dir(target), name)}
	if cwd, err := os.Getwd(); err == nil {
		out = append(out, filepath.Join(cwd, name))
	}
	return out
}

// copyConfigFile 把源配置文件复制到目标路径（0600：配置里含密钥）。
func copyConfigFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if dir := filepath.Dir(dst); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	return os.WriteFile(dst, data, 0600)
}

// ApplySets 把 --set 覆盖应用到配置对象上。
//
// 路径是相对配置根的 JSON 路径，段之间用点分隔（storage.local.root）。
// 值按目标字段的类型解析：字符串字段原样取用，数值字段要数字，布尔字段要
// true/false，数组字段接受 JSON 数组或逗号分隔的列表。
//
// 类型解析不了时返回错误——调用方 MUST NOT 在出错时落盘。
func ApplySets(cfg any, sets []string) error {
	if len(sets) == 0 {
		return nil
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("序列化配置失败：%w", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("解析配置失败：%w", err)
	}
	base := reflect.TypeOf(cfg)
	for _, s := range sets {
		path, value, ok := strings.Cut(s, "=")
		path = strings.TrimSpace(path)
		if !ok || path == "" {
			return fmt.Errorf("--set 覆盖格式非法：%q（应为 <路径>=<值>）", s)
		}
		segs := strings.Split(path, ".")
		ft, found := fieldType(base, segs)
		if !found {
			return fmt.Errorf("--set %s 失败：配置里没有字段 %q", path, path)
		}
		parsed, err := coerceValue(ft, value)
		if err != nil {
			return fmt.Errorf("--set %s 失败：%w", path, err)
		}
		if err := setPath(doc, segs, parsed); err != nil {
			return fmt.Errorf("--set %s 失败：%w", path, err)
		}
	}
	out, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("序列化配置失败：%w", err)
	}
	if err := json.Unmarshal(out, cfg); err != nil {
		return fmt.Errorf("覆盖值与配置字段类型不符：%w", err)
	}
	return nil
}

// fieldType 按 JSON 路径解析出目标字段的 Go 类型。
//
// 走结构体字段而不是已序列化的内容：带 omitempty 的字段在值为零时不会
// 出现在序列化结果里，按序列化内容判定会把「字段存在但当前为空」误报成
// 「字段不存在」。
func fieldType(t reflect.Type, segs []string) (reflect.Type, bool) {
	if len(segs) == 0 {
		return nil, false
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() == reflect.Map {
		// map 的键任意合法，值类型固定
		return t.Elem(), true
	}
	if t.Kind() != reflect.Struct {
		return nil, false
	}
	sf, ok := structFieldByJSONName(t, segs[0])
	if !ok {
		return nil, false
	}
	ft := derefType(sf.Type)
	if len(segs) == 1 {
		return ft, true
	}
	switch ft.Kind() {
	case reflect.Struct:
		return fieldType(ft, segs[1:])
	case reflect.Map:
		return ft.Elem(), true
	default:
		return nil, false
	}
}

// structFieldByJSONName 按 JSON 标签名找结构体字段。
func structFieldByJSONName(t reflect.Type, name string) (reflect.StructField, bool) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := strings.Split(f.Tag.Get("json"), ",")[0]
		if tag == "-" {
			continue
		}
		if tag == "" {
			// 未标注的匿名字段按内嵌处理
			if f.Anonymous {
				if got, ok := structFieldByJSONName(derefType(f.Type), name); ok {
					return got, true
				}
			}
			continue
		}
		if tag == name {
			return f, true
		}
	}
	return reflect.StructField{}, false
}

// derefType 剥掉指针类型。
func derefType(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

// coerceValue 按目标类型解析 --set 的值。
func coerceValue(ft reflect.Type, raw string) (any, error) {
	switch ft.Kind() {
	case reflect.String:
		return raw, nil
	case reflect.Bool:
		b, err := strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("该字段应为布尔值（true/false）")
		}
		return b, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("该字段应为整数")
		}
		return n, nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("该字段应为非负整数")
		}
		return n, nil
	case reflect.Float32, reflect.Float64:
		f, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil {
			return nil, fmt.Errorf("该字段应为数值")
		}
		return f, nil
	case reflect.Slice:
		return coerceSlice(ft, raw)
	default:
		var v any
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			return nil, fmt.Errorf("该字段应为合法 JSON 值")
		}
		return v, nil
	}
}

// coerceSlice 解析数组字段：接受 JSON 数组，也接受逗号分隔的列表。
func coerceSlice(ft reflect.Type, raw string) (any, error) {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "[") {
		var v any
		if err := json.Unmarshal([]byte(trimmed), &v); err != nil {
			return nil, fmt.Errorf("该字段应为合法 JSON 数组")
		}
		return v, nil
	}
	parts := strings.Split(trimmed, ",")
	out := make([]any, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		v, err := coerceValue(ft.Elem(), p)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("该字段至少要有一个元素")
	}
	return out, nil
}

// setPath 把值写入 JSON 文档的指定路径。
func setPath(doc map[string]any, segs []string, value any) error {
	cur := doc
	for i, seg := range segs {
		if i == len(segs)-1 {
			cur[seg] = value
			return nil
		}
		next, ok := cur[seg].(map[string]any)
		if !ok {
			return fmt.Errorf("字段 %q 不是可展开的段", strings.Join(segs[:i+1], "."))
		}
		cur = next
	}
	return nil
}
