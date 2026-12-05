package storage

import "testing"

// TestIsDispatchKey 断言分发物只按对象 key 前缀识别：注入与克隆的分发副本
// 判为分发物，插件包等其它中转对象不判为分发物。
func TestIsDispatchKey(t *testing.T) {
	cases := []struct {
		key  string
		want bool
	}{
		{DispatchKeyPrefix + "0f1c2d3e4a5b6c7d8e9f0a1b2c3d4e5f", true},
		{DispatchKeyPrefix, true},
		{"plugin-package", false},
		{"vb2-file-sync", false},
		{"", false},
	}
	for _, c := range cases {
		if got := IsDispatchKey(c.key); got != c.want {
			t.Fatalf("IsDispatchKey(%q) = %v，期望 %v", c.key, got, c.want)
		}
	}
}

// TestDispatchKeyPrefixValidKey 断言带分发物前缀的对象 key 仍通过存储层的
// key 白名单校验——前缀本身不能把 key 推出合法字符集。
func TestDispatchKeyPrefixValidKey(t *testing.T) {
	key := DispatchKeyPrefix + "0f1c2d3e4a5b6c7d8e9f0a1b2c3d4e5f"
	if !ValidKey(key) {
		t.Fatalf("分发物对象 key 应通过白名单校验：%s", key)
	}
}
