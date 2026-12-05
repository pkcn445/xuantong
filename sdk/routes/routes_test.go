package routes

import (
	"regexp"
	"strings"
	"testing"
)

func TestRandomPrefix(t *testing.T) {
	for i := 0; i < 20; i++ {
		prefix := RandomPrefix()
		if len(prefix) != 8 {
			t.Fatalf("随机前缀长度 = %d，期望 8：%q", len(prefix), prefix)
		}
		if !regexp.MustCompile(`^[A-Za-z0-9]{8}$`).MatchString(prefix) {
			t.Fatalf("随机前缀包含非法字符：%q", prefix)
		}
		switch prefix {
		case "http", "pty", "nc", "c2":
			t.Fatalf("随机前缀不应使用固定业务词：%q", prefix)
		}
	}
}

func TestPrefixOf(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{"/k3m9x2qv/8d8f915f-f0df-4e26-a8c0-26e554c7dce9", "k3m9x2qv"},
		{"/c2/abc", "c2"},
		{"", ""},
		{"c2/abc", ""},
		{"/c2", ""},
		{"/c2/", ""},
		{"//abc", ""},
	}
	for _, tc := range cases {
		if got := PrefixOf(tc.path); got != tc.want {
			t.Fatalf("PrefixOf(%q) = %q，期望 %q", tc.path, got, tc.want)
		}
	}
}

func TestGenerateUsesPrefixAndUniqueIDs(t *testing.T) {
	prefix := RandomPrefix()
	list := Generate(prefix, ControlCount)
	if len(list) != ControlCount {
		t.Fatalf("生成条数 = %d，期望 %d", len(list), ControlCount)
	}
	seen := map[string]bool{}
	for _, route := range list {
		if !strings.HasPrefix(route, "/"+prefix+"/") {
			t.Fatalf("路由 %q 未使用前缀 %q", route, prefix)
		}
		if PrefixOf(route) != prefix {
			t.Fatalf("路由 %q 的前缀提取失败", route)
		}
		if seen[route] {
			t.Fatalf("路由重复：%q", route)
		}
		seen[route] = true
	}
}
