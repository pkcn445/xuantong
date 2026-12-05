package auth

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestSessionStoreTTL(t *testing.T) {
	store := NewSessionStore()

	if err := store.Set("alice", "100", 30*time.Millisecond); err != nil {
		t.Fatalf("写入失败：%v", err)
	}
	value, found, err := store.Get("alice")
	if err != nil || !found || value != "100" {
		t.Fatalf("读取 = %q, %v, %v；期望 100", value, found, err)
	}

	time.Sleep(80 * time.Millisecond)
	value, found, err = store.Get("alice")
	if err != nil {
		t.Fatalf("读取过期键不该报错：%v", err)
	}
	if found {
		t.Fatalf("过期键仍可读：%q", value)
	}
}

func TestSessionStoreOverwriteAndDelete(t *testing.T) {
	store := NewSessionStore()

	if err := store.Set("alice", "100", 0); err != nil {
		t.Fatalf("写入失败：%v", err)
	}
	if err := store.Set("alice", "200", 0); err != nil {
		t.Fatalf("覆盖写入失败：%v", err)
	}
	value, found, err := store.Get("alice")
	if err != nil || !found || value != "200" {
		t.Fatalf("覆盖后读取 = %q, %v, %v；期望 200", value, found, err)
	}

	// 删除不存在的键不算错误：注销一个已过期会话仍应返回成功。
	if err := store.Del("missing"); err != nil {
		t.Fatalf("删除不存在的键不应报错：%v", err)
	}
	if err := store.Del("alice"); err != nil {
		t.Fatalf("删除失败：%v", err)
	}
	if _, found, _ := store.Get("alice"); found {
		t.Fatal("删除后仍可读")
	}
}

// TestSessionStoreNoRenewal 断言读取不延长有效期：会话的截止时刻是签发时刻
// 起算的固定时长，不因后续请求而顺延。
func TestSessionStoreNoRenewal(t *testing.T) {
	store := NewSessionStore()

	if err := store.Set("alice", "100", 150*time.Millisecond); err != nil {
		t.Fatalf("写入失败：%v", err)
	}
	// 反复读取不应把过期时刻往后推。
	for i := 0; i < 5; i++ {
		time.Sleep(40 * time.Millisecond)
		if _, _, err := store.Get("alice"); err != nil {
			t.Fatalf("读取失败：%v", err)
		}
	}
	time.Sleep(30 * time.Millisecond)
	if _, found, _ := store.Get("alice"); found {
		t.Fatal("读取延长了有效期")
	}
}

func TestSessionStoreRejectsEmptyKey(t *testing.T) {
	store := NewSessionStore()

	if err := store.Set("", "100", 0); err == nil {
		t.Fatal("空键写入应报错")
	}
	if _, _, err := store.Get(""); err == nil {
		t.Fatal("空键读取应报错")
	}
	if err := store.Del(""); err == nil {
		t.Fatal("空键删除应报错")
	}
}

// TestSessionStoreSweep 断言过期条目会在后续写入时被回收。
func TestSessionStoreSweep(t *testing.T) {
	store := &memSessionStore{data: make(map[string]sessionEntry)}

	if err := store.Set("alice", "100", time.Millisecond); err != nil {
		t.Fatalf("写入失败：%v", err)
	}
	time.Sleep(10 * time.Millisecond)
	// 推进上次清扫时刻，让下一次写入触发清扫。
	store.mu.Lock()
	store.lastSweep = time.Now().Add(-2 * sessionSweepInterval)
	store.mu.Unlock()

	if err := store.Set("bob", "200", time.Minute); err != nil {
		t.Fatalf("写入失败：%v", err)
	}
	store.mu.Lock()
	_, still := store.data["alice"]
	store.mu.Unlock()
	if still {
		t.Fatal("过期条目未被回收")
	}
}

func TestSessionStoreConcurrentAccess(t *testing.T) {
	store := NewSessionStore()
	var wg sync.WaitGroup

	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			key := fmt.Sprintf("user-%d", n%4)
			for j := 0; j < 50; j++ {
				if err := store.Set(key, "ts", time.Minute); err != nil {
					t.Errorf("写入失败：%v", err)
					return
				}
				if _, _, err := store.Get(key); err != nil {
					t.Errorf("读取失败：%v", err)
					return
				}
				if err := store.Del(key); err != nil {
					t.Errorf("删除失败：%v", err)
					return
				}
			}
		}(i)
	}
	wg.Wait()
}
