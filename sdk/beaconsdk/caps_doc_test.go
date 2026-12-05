package beaconsdk

import (
	"os"
	"strings"
	"testing"
)

// TestCapsRegistryMatchesDoc 守护「文档注册表 ↔ Go 常量」的一致性：
// sdk/spec/beacon-development.md 第 2 章表格里的每个 caps 都必须有同名常量，
// 常量表里的每个 caps 也必须出现在注册表里。少一个（例如 lateral_relay_v1、
// lateral_smb_reverse_v1）都说明规范已定义但 SDK 没有可用的 Go 标识。
func TestCapsRegistryMatchesDoc(t *testing.T) {
	raw, err := os.ReadFile("../spec/beacon-development.md")
	if err != nil {
		t.Fatalf("读取规范文档失败：%v", err)
	}
	doc := string(raw)
	start := strings.Index(doc, "## 2. 能力模型与 caps 注册表")
	end := strings.Index(doc, "## 3. 任务契约")
	if start < 0 || end <= start {
		t.Fatal("规范文档缺少第 2 章 caps 注册表或第 3 章边界")
	}

	inDoc := map[string]bool{}
	for _, line := range strings.Split(doc[start:end], "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cols := strings.Split(line, "|")
		if len(cols) < 3 {
			continue
		}
		for _, token := range backticked(cols[1]) {
			if token != "caps" { // 表头「| caps | ...」
				inDoc[token] = true
			}
		}
	}

	for token := range inDoc {
		if !allCaps[token] {
			t.Errorf("注册表收录了 %q，但 sdk/beaconsdk 没有同名常量", token)
		}
	}
	for token := range allCaps {
		if !inDoc[token] {
			t.Errorf("常量 %q 未收录进规范文档的 caps 注册表", token)
		}
	}
	if len(inDoc) != len(allCaps) {
		t.Fatalf("注册表 %d 项，常量表 %d 项", len(inDoc), len(allCaps))
	}
}

// backticked 取出字符串里所有反引号包裹的片段。
func backticked(s string) []string {
	var out []string
	for {
		i := strings.IndexByte(s, '`')
		if i < 0 {
			return out
		}
		s = s[i+1:]
		j := strings.IndexByte(s, '`')
		if j < 0 {
			return out
		}
		out = append(out, s[:j])
		s = s[j+1:]
	}
}
