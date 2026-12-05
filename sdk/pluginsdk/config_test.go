package pluginsdk

import (
	"encoding/json"
	"testing"
)

func TestParseConfigIsLenient(t *testing.T) {
	// 平台的接受口径必须与既有实现一致：未知文件类型与空插件名都不拒绝。
	cases := []string{
		`{"pluginname":"x","filetype":"elf"}`,
		`{"pluginname":"","filetype":"exe"}`,
		`{"filetype":"unknown-type"}`,
		`{"pluginname":"x"}`,
	}
	for _, raw := range cases {
		if _, err := ParseConfig([]byte(raw)); err != nil {
			t.Fatalf("ParseConfig(%s) 应当被接受，实际报错: %v", raw, err)
		}
	}
}

func TestParseConfigNormalize(t *testing.T) {
	c, err := ParseConfig([]byte(`{"pluginname":" p ","filetype":"BOF","executor":" bof ","arch":" x64 ","entry":" go "}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Filetype != "bof" {
		t.Fatalf("filetype=%q，期望小写", c.Filetype)
	}
	if c.Executor != "bof" {
		t.Fatalf("executor=%q，期望去空白", c.Executor)
	}
	if c.Arch != "x64" {
		t.Fatalf("arch=%q，期望去空白", c.Arch)
	}
	if c.Entry != "go" {
		t.Fatalf("entry=%q，期望去空白", c.Entry)
	}
	if c.Pluginname != " p " {
		t.Fatalf("pluginname=%q，展示字段不应被改写", c.Pluginname)
	}
}

func TestParseConfigDefaultsBOFEntry(t *testing.T) {
	c, err := ParseConfig([]byte(`{"pluginname":"p","filetype":"bof","executor":"bof","arch":"x64"}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Entry != DefaultBOFEntry {
		t.Fatalf("entry=%q，期望缺省 %q", c.Entry, DefaultBOFEntry)
	}
	// 非 BOF 不补入口符号。
	c, err = ParseConfig([]byte(`{"pluginname":"p","filetype":"elf"}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Entry != "" {
		t.Fatalf("entry=%q，elf 不应补入口符号", c.Entry)
	}
}

func TestParseConfigCategory(t *testing.T) {
	// 已知别名归一为规范 ID；未知值保留原样，由 Validate 报错、平台侧兜底 other。
	c, err := ParseConfig([]byte(`{"pluginname":"p","filetype":"elf","category":" PrivEsc "}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Category != CategoryPrivilegeEscalation {
		t.Fatalf("category=%q，期望归一为 %q", c.Category, CategoryPrivilegeEscalation)
	}
	if c.CategoryID() != CategoryPrivilegeEscalation {
		t.Fatalf("CategoryID=%q", c.CategoryID())
	}

	c, err = ParseConfig([]byte(`{"pluginname":"p","filetype":"elf","category":"mystery"}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Category != "mystery" {
		t.Fatalf("未知分类应保留原值，实际 %q", c.Category)
	}
	if c.CategoryID() != CategoryOther {
		t.Fatalf("未知分类的 CategoryID=%q，期望 other", c.CategoryID())
	}

	c, err = ParseConfig([]byte(`{"pluginname":"p","filetype":"elf"}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Category != "" || c.CategoryID() != CategoryOther {
		t.Fatalf("缺省分类应保留空值并按 other 兜底：%+v", c)
	}
}

func TestConfigKind(t *testing.T) {
	cases := map[string]Kind{
		"bof":      KindBOF,
		"BOF":      KindBOF,
		"elf":      KindELF,
		"Elf":      KindELF,
		"exe":      KindGeneric,
		"whatever": KindGeneric,
		"":         KindGeneric,
	}
	for filetype, want := range cases {
		c := &Config{Filetype: filetype}
		if got := c.Kind(); got != want {
			t.Errorf("Kind(%q)=%v，期望 %v", filetype, got, want)
		}
	}
}

func TestConfigMarshalRoundTrip(t *testing.T) {
	raw := []byte(`{"pluginname":"p","filetype":"bof","executor":"bof","arch":"x64","entry":"go","binary":"main.o"}`)
	c, err := ParseConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	var back Config
	if err := json.Unmarshal(out, &back); err != nil {
		t.Fatal(err)
	}
	if back.Pluginname != "p" || back.Binary != "main.o" || back.Kind() != KindBOF {
		t.Fatalf("往返后配置不符: %+v", back)
	}
}

func TestConfigManifest(t *testing.T) {
	c, err := ParseConfig([]byte(`{"pluginname":"p","filetype":"bof","executor":"bof","arch":"x64","args":[{"name":"a","type":"i"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	m, err := c.Manifest()
	if err != nil {
		t.Fatal(err)
	}
	if m.Entry != "go" || len(m.Args) != 1 || m.Args[0].Name != "a" {
		t.Fatalf("清单不符: %+v", m)
	}
	// 非 x64 的 BOF 清单不合法。
	c, _ = ParseConfig([]byte(`{"pluginname":"p","filetype":"bof","executor":"bof","arch":"arm64"}`))
	if _, err := c.Manifest(); err == nil {
		t.Fatal("arch 非 x64 的 BOF 清单应当被拒绝")
	}
}
