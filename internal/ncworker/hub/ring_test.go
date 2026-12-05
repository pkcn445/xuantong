package hub

import "testing"

func TestRingBufferWrap(t *testing.T) {
	r := newRing(5)
	r.Write([]byte("abc"))
	if got := string(r.Snapshot()); got != "abc" {
		t.Fatalf("snapshot = %q", got)
	}
	r.Write([]byte("def"))
	if got := string(r.Snapshot()); got != "bcdef" {
		t.Fatalf("snapshot = %q，期望 bcdef", got)
	}
	r.Write([]byte("123456"))
	if got := string(r.Snapshot()); got != "23456" {
		t.Fatalf("超长写入 snapshot = %q，期望 23456", got)
	}
	if r.Len() != 5 {
		t.Fatalf("Len = %d，期望 5", r.Len())
	}
}

func TestRingBufferEmptyAndZero(t *testing.T) {
	r := newRing(0)
	r.Write([]byte("abc"))
	if got := r.Snapshot(); got != nil {
		t.Fatalf("零容量 snapshot = %q", got)
	}
	r = newRing(4)
	if got := r.Snapshot(); got != nil {
		t.Fatalf("空 snapshot = %q", got)
	}
	// 快照必须是副本：修改原文不影响缓存。
	src := []byte("ab")
	r.Write(src)
	src[0] = 'z'
	if got := string(r.Snapshot()); got != "ab" {
		t.Fatalf("snapshot 不是副本：%q", got)
	}
}
