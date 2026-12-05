package pluginsdk

import (
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"空插件名", `{"pluginname":"","filetype":"elf","category":"other"}`, "插件名"},
		{"缺分类", `{"pluginname":"p","filetype":"elf"}`, "分类不能为空"},
		{"未知分类", `{"pluginname":"p","filetype":"elf","category":"mystery"}`, "不支持的插件分类"},
		{"未知文件类型", `{"pluginname":"p","filetype":"whatever","category":"other"}`, "文件类型"},
		{"BOF 执行方式", `{"pluginname":"p","filetype":"bof","executor":"sh","arch":"x64","category":"other"}`, "executor"},
		{"BOF 架构", `{"pluginname":"p","filetype":"bof","executor":"bof","arch":"arm64","category":"other"}`, "清单"},
		{"BOF 缺执行方式", `{"pluginname":"p","filetype":"bof","arch":"x64","category":"other"}`, "executor"},
		{"ELF 执行方式", `{"pluginname":"p","filetype":"elf","executor":"python","category":"other"}`, "执行方式"},
		{"ELF 未知架构", `{"pluginname":"p","filetype":"elf","arch":"mips","category":"other"}`, "架构声明"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := ParseConfig([]byte(tc.raw))
			if err != nil {
				t.Fatal(err)
			}
			err = c.Validate()
			if err == nil {
				t.Fatalf("期望被拒绝，实际通过")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v，期望包含 %q", err, tc.want)
			}
		})
	}
}

func TestValidateAccepts(t *testing.T) {
	cases := []string{
		`{"pluginname":"p","filetype":"bof","executor":"bof","arch":"x64","category":"other","args":[{"name":"a","type":"i"}]}`,
		`{"pluginname":"p","filetype":"elf","category":"credential_access"}`,
		`{"pluginname":"p","filetype":"elf","executor":"sh","arch":"amd64","category":"proxy"}`,
		`{"pluginname":"p","filetype":"elf","executor":"bash","arch":"aarch64","category":"persistence"}`,
		`{"pluginname":"p","filetype":"exe","category":"lateral_movement"}`,
		// 别名在 ParseConfig 时已经归一，Validate 看到的是规范 ID。
		`{"pluginname":"p","filetype":"elf","category":"提权"}`,
	}
	for _, raw := range cases {
		c, err := ParseConfig([]byte(raw))
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if err := c.Validate(); err != nil {
			t.Fatalf("%s 应当被接受: %v", raw, err)
		}
	}
}
