package workersdk

import (
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

type setProbe struct {
	Name    string            `json:"name"`
	Count   int               `json:"count"`
	Ratio   float64           `json:"ratio"`
	Enabled bool              `json:"enabled"`
	Ports   []int             `json:"ports"`
	Keys    setProbeKeys      `json:"keys"`
	Storage setProbeStorage   `json:"storage"`
	Extra   map[string]string `json:"extra"`
}

type setProbeKeys struct {
	AccessKey string `json:"access_key"`
}

type setProbeStorage struct {
	Root string `json:"root"`
}

// TestRegisterConfigFlagsEquivalence 断言四种写法落到同一个配置路径。
func TestRegisterConfigFlagsEquivalence(t *testing.T) {
	for _, spelling := range []string{"-c", "--c", "-config", "--config"} {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		var path string
		RegisterConfigFlags(fs, &path)
		if err := fs.Parse([]string{spelling, "./somewhere.json"}); err != nil {
			t.Fatalf("%s 解析失败：%v", spelling, err)
		}
		if path != "./somewhere.json" {
			t.Fatalf("%s 解析到 %q，期望 ./somewhere.json", spelling, path)
		}
	}
}

// TestRegisterConfigFlagsDefault 断言不传参时落到缺省路径。
func TestRegisterConfigFlagsDefault(t *testing.T) {
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	var path string
	RegisterConfigFlags(fs, &path)
	if err := fs.Parse(nil); err != nil {
		t.Fatalf("解析失败：%v", err)
	}
	if path != DefaultConfigPath {
		t.Fatalf("缺省路径为 %q，期望 %q", path, DefaultConfigPath)
	}
	if DefaultConfigPath != "./"+ConfigFileName {
		t.Fatalf("缺省路径 %q 与配置文件名不一致", DefaultConfigPath)
	}
}

// TestAdoptLegacyConfigCopies 断言认领是复制：旧文件保留、内容一致、权限 0600。
func TestAdoptLegacyConfigCopies(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "http_bind_worker.json")
	content := []byte("{\n  \"name\": \"old-node\"\n}\n")
	if err := os.WriteFile(legacy, content, 0600); err != nil {
		t.Fatalf("写旧配置失败：%v", err)
	}
	target := filepath.Join(dir, ConfigFileName)

	src, adopted, err := AdoptLegacyConfig(target, "http_bind_worker.json")
	if err != nil {
		t.Fatalf("认领失败：%v", err)
	}
	if !adopted || src != legacy {
		t.Fatalf("认领结果为 (%q, %v)，期望 (%q, true)", src, adopted, legacy)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("读新配置失败：%v", err)
	}
	if string(got) != string(content) {
		t.Fatalf("新配置内容为 %q，期望 %q", got, content)
	}
	// 旧文件必须留着：回滚到旧版本二进制时它读的还是旧文件名。
	if _, err := os.Stat(legacy); err != nil {
		t.Fatalf("旧配置应保留：%v", err)
	}
	// Windows 的 os.Chmod 只切换只读属性，不实现 POSIX 权限位；这里只在
	// Unix 上断言 0600。Windows 的文件访问控制由 ACL 承担，见 README。
	if runtime.GOOS != "windows" {
		st, err := os.Stat(target)
		if err != nil {
			t.Fatalf("取新配置属性失败：%v", err)
		}
		if perm := st.Mode().Perm(); perm != 0600 {
			t.Fatalf("新配置权限为 %o，期望 600", perm)
		}
	}
}

// TestAdoptLegacyConfigSkipsWhenTargetExists 断言目标已存在时不认领。
func TestAdoptLegacyConfigSkipsWhenTargetExists(t *testing.T) {
	dir := t.TempDir()
	legacy := filepath.Join(dir, "http_bind_worker.json")
	target := filepath.Join(dir, ConfigFileName)
	if err := os.WriteFile(legacy, []byte(`{"name":"old"}`), 0600); err != nil {
		t.Fatalf("写旧配置失败：%v", err)
	}
	if err := os.WriteFile(target, []byte(`{"name":"new"}`), 0600); err != nil {
		t.Fatalf("写新配置失败：%v", err)
	}
	src, adopted, err := AdoptLegacyConfig(target, "http_bind_worker.json")
	if err != nil {
		t.Fatalf("认领失败：%v", err)
	}
	if adopted || src != "" {
		t.Fatalf("目标已存在时不应认领，得到 (%q, %v)", src, adopted)
	}
	got, _ := os.ReadFile(target)
	if string(got) != `{"name":"new"}` {
		t.Fatalf("目标配置被改写为 %q", got)
	}
}

// TestAdoptLegacyConfigFromWorkingDir 断言旧配置在工作目录子目录时也能被认领。
func TestAdoptLegacyConfigFromWorkingDir(t *testing.T) {
	dir := t.TempDir()
	oldwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("取工作目录失败：%v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("切工作目录失败：%v", err)
	}
	defer func() { _ = os.Chdir(oldwd) }()

	legacyDir := filepath.Join(dir, "Config")
	if err := os.MkdirAll(legacyDir, 0700); err != nil {
		t.Fatalf("建目录失败：%v", err)
	}
	legacy := filepath.Join(legacyDir, "master.json")
	if err := os.WriteFile(legacy, []byte(`{"master":{"listen":":8080"}}`), 0600); err != nil {
		t.Fatalf("写旧配置失败：%v", err)
	}
	target := filepath.Join(dir, ConfigFileName)
	if _, adopted, err := AdoptLegacyConfig(target, LegacyConfigPath); err != nil {
		t.Fatalf("认领失败：%v", err)
	} else if !adopted {
		t.Fatal("应从 Config/master.json 认领")
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("新配置未生成：%v", err)
	}
}

// TestApplySetsTypes 断言各类字段按目标类型解析。
func TestApplySetsTypes(t *testing.T) {
	cfg := &setProbe{
		Name:    "old",
		Count:   1,
		Ratio:   0.5,
		Enabled: false,
		Ports:   []int{4444},
		Keys:    setProbeKeys{AccessKey: "k"},
		Storage: setProbeStorage{Root: "./data"},
	}
	sets := []string{
		"name=node-a",
		"count=30000",
		"ratio=1.5",
		"enabled=true",
		"ports=4444,5555",
		"keys.access_key=abcdefghijklmnop",
		"storage.root=/srv/data",
	}
	if err := ApplySets(cfg, sets); err != nil {
		t.Fatalf("应用覆盖失败：%v", err)
	}
	if cfg.Name != "node-a" {
		t.Fatalf("name 为 %q", cfg.Name)
	}
	if cfg.Count != 30000 {
		t.Fatalf("count 为 %d", cfg.Count)
	}
	if cfg.Ratio != 1.5 {
		t.Fatalf("ratio 为 %v", cfg.Ratio)
	}
	if !cfg.Enabled {
		t.Fatal("enabled 未被覆盖")
	}
	if !reflect.DeepEqual(cfg.Ports, []int{4444, 5555}) {
		t.Fatalf("ports 为 %v", cfg.Ports)
	}
	if cfg.Keys.AccessKey != "abcdefghijklmnop" {
		t.Fatalf("keys.access_key 为 %q", cfg.Keys.AccessKey)
	}
	if cfg.Storage.Root != "/srv/data" {
		t.Fatalf("storage.root 为 %q", cfg.Storage.Root)
	}
}

// TestApplySetsStringKeepsLiteral 断言字符串字段原样取值（"true" 不是布尔）。
func TestApplySetsStringKeepsLiteral(t *testing.T) {
	cfg := &setProbe{Name: "old"}
	if err := ApplySets(cfg, []string{"name=true"}); err != nil {
		t.Fatalf("应用覆盖失败：%v", err)
	}
	if cfg.Name != "true" {
		t.Fatalf("name 为 %q，期望 true", cfg.Name)
	}
}

// TestApplySetsRejectsUnknownField 断言未知字段报错。
func TestApplySetsRejectsUnknownField(t *testing.T) {
	cfg := &setProbe{}
	err := ApplySets(cfg, []string{"no_such_field=1"})
	if err == nil {
		t.Fatal("未知字段应当报错")
	}
}

// TestApplySetsRejectsBadType 断言类型不符报错。
func TestApplySetsRejectsBadType(t *testing.T) {
	cfg := &setProbe{}
	if err := ApplySets(cfg, []string{"count=abc"}); err == nil {
		t.Fatal("数值字段收到非数值应当报错")
	}
	if err := ApplySets(cfg, []string{"enabled=maybe"}); err == nil {
		t.Fatal("布尔字段收到非布尔应当报错")
	}
	if err := ApplySets(cfg, []string{"ports=1,abc"}); err == nil {
		t.Fatal("整型数组收到非数值应当报错")
	}
}

// TestApplySetsRejectsMalformed 断言格式非法报错。
func TestApplySetsRejectsMalformed(t *testing.T) {
	cfg := &setProbe{}
	if err := ApplySets(cfg, []string{"name"}); err == nil {
		t.Fatal("缺少 = 应当报错")
	}
	if err := ApplySets(cfg, []string{"=x"}); err == nil {
		t.Fatal("缺少路径应当报错")
	}
}

// TestApplySetsEmptyIsNoop 断言没有覆盖时不做任何事。
func TestApplySetsEmptyIsNoop(t *testing.T) {
	cfg := &setProbe{Name: "keep"}
	if err := ApplySets(cfg, nil); err != nil {
		t.Fatalf("空覆盖不应报错：%v", err)
	}
	if cfg.Name != "keep" {
		t.Fatalf("name 被改成了 %q", cfg.Name)
	}
}
