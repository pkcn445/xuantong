package pluginsdk

import (
	"strings"
	"testing"
)

func TestParseManifest(t *testing.T) {
	raw := []byte(`{
		"arch":"x64","entry":"go",
		"args":[
			{"name":"a","type":"i"},
			{"name":"s","type":"s"},
			{"name":"z","type":"z"},
			{"name":"Z","type":"Z"},
			{"name":"b","type":"b","max_len":16}
		]
	}`)
	m, err := ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	if m.Arch != "x64" || m.Entry != "go" {
		t.Fatalf("manifest=%+v", m)
	}
	if m.Args[2].MaxLen != 4096 {
		t.Fatalf("z max_len=%d", m.Args[2].MaxLen)
	}
	if m.Args[4].MaxLen != 16 {
		t.Fatalf("b max_len=%d", m.Args[4].MaxLen)
	}
}

func TestManifestInvalid(t *testing.T) {
	cases := []string{
		`{"arch":"x86"}`,
		`{"arch":"","entry":"go"}`,
		`{"arch":"x64","entry":"1bad"}`,
		`{"arch":"x64","args":[{"name":"a","type":"i"},{"name":"a","type":"s"}]}`,
		`{"arch":"x64","args":[{"name":"a","type":"q"}]}`,
		`{"arch":"x64","args":[{"name":"b","type":"b","max_len":2097152}]}`,
		`{"arch":"x64","args":[{"name":"i","type":"i","default":"x"}]}`,
	}
	for _, raw := range cases {
		if _, err := ParseManifest([]byte(raw)); err == nil {
			t.Fatalf("expected error for %s", raw)
		}
	}
}

func TestManifestTooManyArgs(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"arch":"x64","args":[`)
	for i := 0; i < 33; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`{"name":"a`)
		b.WriteString(string(rune('a' + i%26)))
		b.WriteString(string(rune('a' + i/26)))
		b.WriteString(`","type":"i"}`)
	}
	b.WriteString(`]}`)
	if _, err := ParseManifest([]byte(b.String())); err == nil {
		t.Fatal("expected too many args error")
	}
}
