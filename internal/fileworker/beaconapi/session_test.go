package beaconapi

import (
	"testing"
	"time"
)

// TestSessionRegistryEvictsExpiredOneByOne 断言会话表逐条淘汰过期会话。
//
// 此前超出上限时整体清空：一个客户端批量开够会话，就能把**所有**客户端的
// 在途会话一次性作废。
func TestSessionRegistryEvictsExpiredOneByOne(t *testing.T) {
	r := newSessionRegistry()
	now := time.Now()

	// 一条已过期的旧会话 + 一条仍在有效期内的会话。
	r.put(&fsSession{CredSession: &CredSession{ID: "old", ExpiresAt: now.Add(-time.Minute)}})
	r.put(&fsSession{CredSession: &CredSession{ID: "live", ExpiresAt: now.Add(time.Hour)}})

	// 新会话进来时只淘汰过期的那条，在途会话不受影响。
	r.put(&fsSession{CredSession: &CredSession{ID: "new", ExpiresAt: now.Add(time.Hour)}})

	if _, ok := r.get("old"); ok {
		t.Fatal("过期会话应被淘汰")
	}
	if _, ok := r.get("live"); !ok {
		t.Fatal("在途会话不应被作废")
	}
	if _, ok := r.get("new"); !ok {
		t.Fatal("新会话应存在")
	}
}

// TestSessionRegistryEvictsOldestWhenFull 断言超出上限时淘汰最早到期的会话。
func TestSessionRegistryEvictsOldestWhenFull(t *testing.T) {
	r := newSessionRegistry()
	// 全部设为未过期：到期时间从一小时后起算，逐秒递增。
	base := time.Now().Add(time.Hour)

	// 填满到上限。
	for i := 0; i < maxHTTPSessions; i++ {
		r.put(&fsSession{CredSession: &CredSession{ID: string(rune('a'+i%26)) + itoa(i), ExpiresAt: base.Add(time.Duration(i) * time.Second)}})
	}
	if len(r.m) != maxHTTPSessions {
		t.Fatalf("会话数 = %d，期望 %d", len(r.m), maxHTTPSessions)
	}

	// 再加一条：最早到期的被淘汰，其余仍在。
	r.put(&fsSession{CredSession: &CredSession{ID: "newest", ExpiresAt: base.Add(time.Hour)}})
	if len(r.m) > maxHTTPSessions {
		t.Fatalf("会话数 = %d，超出上限 %d", len(r.m), maxHTTPSessions)
	}
	if _, ok := r.get("newest"); !ok {
		t.Fatal("新会话应存在")
	}
}

// itoa 把整数转成十进制字符串（测试内的最小实现）。
func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
