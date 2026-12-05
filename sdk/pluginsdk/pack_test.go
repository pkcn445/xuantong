package pluginsdk

import (
	"bytes"
	"strings"
	"testing"
)

func mustManifest(t *testing.T, raw string) *Manifest {
	t.Helper()
	m, err := ParseManifest([]byte(raw))
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	return m
}

func TestPackExactBytes(t *testing.T) {
	m := mustManifest(t, `{"arch":"x64","entry":"go","args":[
		{"name":"i","type":"i"},
		{"name":"s","type":"s"},
		{"name":"z","type":"z"},
		{"name":"Z","type":"Z"},
		{"name":"b","type":"b"}
	]}`)
	got, err := Pack(m, map[string]any{
		"i": float64(1),
		"s": float64(2),
		"z": "hi",
		"Z": "yo",
		"b": "0x01 02",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{
		0x01, 0x00, 0x00, 0x00,
		0x02, 0x00,
		'h', 'i', 0x00,
		0x02, 0x00, 0x00, 0x00, 'y', 'o',
		0x02, 0x00, 0x00, 0x00, 0x01, 0x02,
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("got %x want %x", got, want)
	}
}

func TestPackDefaults(t *testing.T) {
	m := mustManifest(t, `{"arch":"x64","args":[
		{"name":"i","type":"i","default":5},
		{"name":"z","type":"z","default":"x"}
	]}`)
	got, err := Pack(m, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{5, 0, 0, 0, 'x', 0}
	if !bytes.Equal(got, want) {
		t.Fatalf("got %x want %x", got, want)
	}
}

func TestPackErrors(t *testing.T) {
	m := mustManifest(t, `{"arch":"x64","args":[
		{"name":"req","type":"i","required":true},
		{"name":"z","type":"z","max_len":2},
		{"name":"b","type":"b","max_len":2}
	]}`)
	cases := []struct {
		name   string
		values map[string]any
		want   string
	}{
		{"missing", map[string]any{}, "缺少必填"},
		{"unknown", map[string]any{"req": 1, "nope": 1}, "未知"},
		{"range", map[string]any{"req": 1 << 40}, "int32"},
		{"z-nul", map[string]any{"req": 1, "z": "a\x00b"}, "NUL"},
		{"z-len", map[string]any{"req": 1, "z": "abc"}, "max_len"},
		{"bad-hex", map[string]any{"req": 1, "b": "zz"}, "十六进制"},
		{"b-len", map[string]any{"req": 1, "b": "010203"}, "max_len"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Pack(m, tc.values)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v want contains %q", err, tc.want)
			}
		})
	}
}

func TestPackTotalLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"arch":"x64","args":[`)
	hex := strings.Repeat("41", 300000)
	for i := 0; i < 5; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`{"name":"b`)
		b.WriteByte(byte('0' + i))
		b.WriteString(`","type":"b","max_len":1048576}`)
	}
	b.WriteString(`]}`)
	m := mustManifest(t, b.String())
	values := map[string]any{}
	for i := 0; i < 5; i++ {
		values["b"+string(rune('0'+i))] = hex
	}
	if _, err := Pack(m, values); err == nil || !strings.Contains(err.Error(), "1 MiB") {
		t.Fatalf("expected total limit error, got %v", err)
	}
}
