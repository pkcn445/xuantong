package auth

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestGeneratePassword 断言随机口令的长度与字符集。
func TestGeneratePassword(t *testing.T) {
	pwd := GeneratePassword(GeneratedPasswordLength)
	if len(pwd) != GeneratedPasswordLength {
		t.Fatalf("口令长度 = %d，期望 %d", len(pwd), GeneratedPasswordLength)
	}
	// 两次生成必须不同。
	if pwd == GeneratePassword(GeneratedPasswordLength) {
		t.Fatal("两次生成的口令不应相同")
	}
	// 缺省长度兜底。
	if len(GeneratePassword(0)) != GeneratedPasswordLength {
		t.Fatal("非正长度应回落到缺省长度")
	}
}

// TestValidatePassword 覆盖口令强度的三条规则。
func TestValidatePassword(t *testing.T) {
	cases := []struct {
		name     string
		password string
		username string
		wantErr  bool
	}{
		{"合规口令", "Vb7kQ2mZr9xW", "operator", false},
		{"空口令", "   ", "operator", true},
		{"过短", "Ab1", "operator", true},
		{"公开默认口令", "12306.com", "operator", true},
		{"公开默认口令忽略大小写", "PASSWORD", "operator", true},
		{"与用户名相同", "operator", "operator", true},
	}
	for _, c := range cases {
		err := ValidatePassword(c.password, c.username)
		if c.wantErr && err == nil {
			t.Fatalf("%s：期望报错，实际通过", c.name)
		}
		if !c.wantErr && err != nil {
			t.Fatalf("%s：期望通过，实际报错 %v", c.name, err)
		}
	}
}

// TestIsPublicDefaultPassword 断言公开默认口令的判定。
func TestTestIsPublicDefaultPassword(t *testing.T) {
	for _, p := range []string{"12306.com", "admin", "123456", "password"} {
		if !IsPublicDefaultPassword(p) {
			t.Fatalf("%q 应判定为公开默认口令", p)
		}
	}
	if IsPublicDefaultPassword("Vb7kQ2mZr9xW") {
		t.Fatal("随机口令不应被判定为公开默认口令")
	}
}

// TestBootstrapFileRoundTrip 覆盖引导文件的写入、读取与条目删除。
func TestBootstrapFileRoundTrip(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 不保留 POSIX 文件权限位")
	}
	dir := t.TempDir()
	path := BootstrapPath(filepath.Join(dir, "master.json"))
	if filepath.Base(path) != BootstrapFileName {
		t.Fatalf("引导文件名 = %s，期望 %s", filepath.Base(path), BootstrapFileName)
	}

	// 文件不存在时读取返回空列表而不是错误。
	entries, err := ReadBootstrapEntries(path)
	if err != nil {
		t.Fatalf("读取不存在的引导文件应返回空列表：%v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("条目数 = %d，期望 0", len(entries))
	}

	if err := WriteBootstrapEntries(path, []BootstrapEntry{
		{Username: "admin", Password: "aaaa1111"},
	}); err != nil {
		t.Fatalf("写引导文件失败：%v", err)
	}
	// 权限必须是 0600。
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("读取引导文件属性失败：%v", err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("引导文件权限 = %o，期望 600", perm)
	}

	// 追加另一个账号。
	if err := WriteBootstrapEntries(path, []BootstrapEntry{
		{Username: "operator1", Password: "bbbb2222"},
	}); err != nil {
		t.Fatalf("追加引导条目失败：%v", err)
	}
	entries, err = ReadBootstrapEntries(path)
	if err != nil {
		t.Fatalf("读取引导文件失败：%v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("条目数 = %d，期望 2", len(entries))
	}
	found := map[string]string{}
	for _, e := range entries {
		found[e.Username] = e.Password
	}
	if found["admin"] != "aaaa1111" || found["operator1"] != "bbbb2222" {
		t.Fatalf("引导条目内容不正确：%+v", found)
	}

	// 改密后删除条目：另一个账号的条目要留下。
	if err := RemoveBootstrapEntry(path, "admin"); err != nil {
		t.Fatalf("删除引导条目失败：%v", err)
	}
	entries, err = ReadBootstrapEntries(path)
	if err != nil {
		t.Fatalf("读取引导文件失败：%v", err)
	}
	if len(entries) != 1 || entries[0].Username != "operator1" {
		t.Fatalf("删除后条目不正确：%+v", entries)
	}
	// 被删的账号不能被合并回来。
	if strings.Contains(mustRead(t, path), "admin") {
		t.Fatal("被删除的条目仍在引导文件里")
	}

	// 删掉最后一个条目时文件本身消失，不留空壳。
	if err := RemoveBootstrapEntry(path, "operator1"); err != nil {
		t.Fatalf("删除引导条目失败：%v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("条目清空后引导文件应被删除")
	}
}

// mustRead 读取引导文件内容。
func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取引导文件失败：%v", err)
	}
	return string(data)
}
