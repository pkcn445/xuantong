package captcha

import (
	"strings"
	"testing"
)

// TestCodeAlphabet 断言字符集规模、无重复且不含易混字符。
func TestCodeAlphabet(t *testing.T) {
	if len(codeAlphabet) != 32 {
		t.Fatalf("字符集应为 32 个字符（256 的约数，取模无偏），实际 %d", len(codeAlphabet))
	}
	seen := map[byte]bool{}
	for i := 0; i < len(codeAlphabet); i++ {
		c := codeAlphabet[i]
		if seen[c] {
			t.Fatalf("字符集存在重复字符 %q", c)
		}
		seen[c] = true
		if !((c >= '2' && c <= '9') || (c >= 'A' && c <= 'Z')) {
			t.Fatalf("字符集含非法字符 %q", c)
		}
	}
	for _, ambiguous := range []byte{'0', '1', 'I', 'O'} {
		if seen[ambiguous] {
			t.Fatalf("字符集不应包含易混字符 %q", ambiguous)
		}
	}
}

// TestGlyphTable 断言每个字形都是 5×7、只含 . 与 #、且至少有一个实心格。
func TestGlyphTable(t *testing.T) {
	if len(glyphTable) != len(codeAlphabet) {
		t.Fatalf("字形表条目数 %d 与字符集长度 %d 不一致", len(glyphTable), len(codeAlphabet))
	}
	for i := 0; i < len(codeAlphabet); i++ {
		ch := rune(codeAlphabet[i])
		rows, ok := glyphRows(ch)
		if !ok {
			t.Fatalf("字形表缺少字符 %q", ch)
		}
		lit := 0
		for row := 0; row < len(rows); row++ {
			if len(rows[row]) != 5 {
				t.Fatalf("字符 %q 第 %d 行宽度为 %d，应为 5：%q", ch, row+1, len(rows[row]), rows[row])
			}
			for _, c := range rows[row] {
				if c != '.' && c != '#' {
					t.Fatalf("字符 %q 第 %d 行含非法点阵字符 %q", ch, row+1, c)
				}
				if c == '#' {
					lit++
				}
			}
		}
		if lit < 6 {
			t.Fatalf("字符 %q 实心格只有 %d 个，字形过弱", ch, lit)
		}
		if strings.TrimSpace(strings.Join(rows[:], "\n")) == "" {
			t.Fatalf("字符 %q 的字形为空", ch)
		}
	}
}

// TestGlyphLookupUnknown 断言不认识的字符不会被误画。
func TestGlyphLookupUnknown(t *testing.T) {
	for _, ch := range []rune{'0', '1', 'I', 'O', 'i', 'o', '中', '?'} {
		if _, ok := glyphRows(ch); ok {
			t.Fatalf("字形表不应包含字符 %q（应在字符集之外）", ch)
		}
	}
}
