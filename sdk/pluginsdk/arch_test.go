package pluginsdk

import "testing"

func TestNormalizeArch(t *testing.T) {
	cases := map[string]string{
		"amd64":   AMD64,
		"x64":     AMD64,
		"x86_64":  AMD64,
		"X86_64":  AMD64,
		" arm64 ": ARM64,
		"aarch64": ARM64,
		"AArch64": ARM64,
		"":        "",
		"   ":     "",
		"mips":    "",
		"unknown": "",
	}
	for in, want := range cases {
		if got := NormalizeArch(in); got != want {
			t.Errorf("NormalizeArch(%q) = %q，期望 %q", in, got, want)
		}
	}
}
