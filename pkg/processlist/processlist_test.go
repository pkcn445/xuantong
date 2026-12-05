package processlist

import (
	"strings"
	"testing"
)

func TestParseV2(t *testing.T) {
	raw := `{"version":2,"generated_at":1760000000,"total":2,"entries":[` +
		`{"pid":4,"ppid":0,"name":"System","user":"NT AUTHORITY\\SYSTEM","arch":"x64","session":0,"path":"C:\\Windows\\System32\\ntoskrnl.exe"},` +
		`{"pid":100,"ppid":4,"name":"svchost.exe","user":"","arch":"x86","session":1,"path":""}]}`
	snap, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if snap.Version != 2 || snap.Total != 2 || len(snap.Entries) != 2 {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if snap.Entries[0].Pid != 4 || snap.Entries[0].Name != "System" || snap.Entries[0].Arch != "x64" {
		t.Fatalf("unexpected entry[0]: %+v", snap.Entries[0])
	}
	if snap.Entries[1].Session != 1 || snap.Entries[1].User != "" {
		t.Fatalf("unexpected entry[1]: %+v", snap.Entries[1])
	}
}

func TestParseRejects(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"bad json", `{`},
		{"wrong version", `{"version":3,"entries":[]}`},
		{"too many entries", `{"version":2,"entries":[` + strings.Repeat(`{"pid":1},`, MaxEntries) + `{"pid":2}]}`},
		{"oversized", `{"version":2,"entries":[],"error":"` + strings.Repeat("x", MaxRawBytes) + `"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse(tc.raw); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestParseEmptyEntries(t *testing.T) {
	snap, err := Parse(`{"version":2}`)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if snap.Entries == nil || len(snap.Entries) != 0 {
		t.Fatalf("entries should be empty slice, got %#v", snap.Entries)
	}
}

func TestLegacyString(t *testing.T) {
	snap := &Snapshot{
		Version: 2,
		Entries: []Entry{
			{Pid: 123, Name: "Program Manager"},
			{Pid: 456, Name: ""},
			{Pid: 789, Name: "svchost.exe"},
		},
	}
	got := LegacyString(snap)
	want := "123,Program 456,未知 789,svchost.exe "
	if got != want {
		t.Fatalf("LegacyString = %q, want %q", got, want)
	}
	if LegacyString(nil) != "" {
		t.Fatal("nil snapshot should render empty string")
	}
}

func TestPIDs(t *testing.T) {
	v2 := `{"version":2,"entries":[{"pid":4},{"pid":100}]}`
	got := PIDs(v2)
	if !got[4] || !got[100] || len(got) != 2 {
		t.Fatalf("v2 PIDs = %+v", got)
	}
	legacy := "123,foo 456,bar "
	got = PIDs(legacy)
	if !got[123] || !got[456] || len(got) != 2 {
		t.Fatalf("legacy PIDs = %+v", got)
	}
	if len(PIDs("")) != 0 {
		t.Fatal("empty input should yield empty set")
	}
	if len(PIDs("not-a-json")) != 0 {
		t.Fatal("invalid legacy input should yield empty set")
	}
}

func TestIsJSON(t *testing.T) {
	if !IsJSON("  {\"version\":2}") {
		t.Fatal("leading whitespace JSON should be detected")
	}
	if IsJSON("123,foo ") {
		t.Fatal("legacy string should not be treated as JSON")
	}
}
