package model

import (
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func setupMcpDB(t *testing.T) {
	t.Helper()
	db, err := Connect(filepath.Join(t.TempDir(), "master.db"), false)
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	if err := AutoMigrate(db, CenterModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
}

func TestMcpSettingDefaultsOff(t *testing.T) {
	setupMcpDB(t)
	s := GetMcpSetting()
	if s.Enabled {
		t.Fatal("缺省配置下 MCP 服务应关闭")
	}
	if s.ApprovalTtlSeconds != DefaultMcpApprovalTTLSeconds {
		t.Fatalf("缺省 TTL 为 %d", s.ApprovalTtlSeconds)
	}
	if err := SaveMcpSetting(true, 120, nil, "admin"); err != nil {
		t.Fatalf("保存配置失败：%v", err)
	}
	s = GetMcpSetting()
	if !s.Enabled || s.ApprovalTtlSeconds != 120 || s.UpdatedBy != "admin" {
		t.Fatalf("配置未生效：%+v", s)
	}
	// 非法 TTL 回落缺省值。
	if err := SaveMcpSetting(true, -1, nil, "admin"); err != nil {
		t.Fatalf("保存配置失败：%v", err)
	}
	if got := GetMcpSetting().ApprovalTtlSeconds; got != DefaultMcpApprovalTTLSeconds {
		t.Fatalf("非法 TTL 未回落：%d", got)
	}
}

func TestMcpKeyDisableByUsername(t *testing.T) {
	setupMcpDB(t)
	if err := CreateMcpKey(&McpKey{Id: "k1", KeyCipher: "cipher", BoundUsername: "alice", CreatedBy: "alice", CreatedAt: 1, Enabled: true}); err != nil {
		t.Fatalf("创建 key 失败：%v", err)
	}
	if err := CreateMcpKey(&McpKey{Id: "k2", KeyCipher: "cipher", BoundUsername: "bob", CreatedBy: "bob", CreatedAt: 2, Enabled: true}); err != nil {
		t.Fatalf("创建 key 失败：%v", err)
	}
	if err := DisableMcpKeysByUsername("alice"); err != nil {
		t.Fatalf("禁用 key 失败：%v", err)
	}
	k1, _ := GetMcpKey("k1")
	k2, _ := GetMcpKey("k2")
	if k1.Enabled {
		t.Fatal("alice 的 key 未禁用")
	}
	if !k2.Enabled {
		t.Fatal("bob 的 key 不应被禁用")
	}
	if err := TouchMcpKey("k2"); err != nil {
		t.Fatalf("刷新使用时间失败：%v", err)
	}
	k2, _ = GetMcpKey("k2")
	if k2.LastUsedAt == 0 {
		t.Fatal("最近使用时间未更新")
	}
}

func TestMcpApprovalCASOnlyOnce(t *testing.T) {
	setupMcpDB(t)
	a := &McpApproval{
		Id: NewMcpApprovalId(), KeyId: "k1", BoundUsername: "alice",
		OpId: "host.file.delete", Status: McpApprovalPending,
		RequestedAt: time.Now().Unix(), ExpiresAt: time.Now().Add(time.Minute).Unix(),
	}
	if err := CreateMcpApproval(a); err != nil {
		t.Fatalf("创建审批失败：%v", err)
	}

	var wins int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := DecideMcpApproval(a.Id, McpApprovalApproved, "admin", `{"ok":true}`, "")
			if err != nil {
				t.Errorf("CAS 失败：%v", err)
				return
			}
			if ok {
				atomic.AddInt32(&wins, 1)
			}
		}()
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("并发批准应只有一次成功，实际 %d", wins)
	}
	got, err := GetMcpApproval(a.Id)
	if err != nil {
		t.Fatalf("读取审批失败：%v", err)
	}
	if got.Status != McpApprovalApproved || got.DecidedBy != "admin" {
		t.Fatalf("审批终态不正确：%+v", got)
	}
	// 已处理的记录不能再被拒绝。
	if ok, _ := DecideMcpApproval(a.Id, McpApprovalRejected, "admin", "", ""); ok {
		t.Fatal("已处理记录被二次处理")
	}
}

func TestMcpApprovalExpire(t *testing.T) {
	setupMcpDB(t)
	now := time.Now().Unix()
	expired := &McpApproval{Id: NewMcpApprovalId(), KeyId: "k", BoundUsername: "a", OpId: "host.remove", Status: McpApprovalPending, RequestedAt: now - 100, ExpiresAt: now - 1}
	fresh := &McpApproval{Id: NewMcpApprovalId(), KeyId: "k", BoundUsername: "a", OpId: "host.remove", Status: McpApprovalPending, RequestedAt: now, ExpiresAt: now + 600}
	for _, a := range []*McpApproval{expired, fresh} {
		if err := CreateMcpApproval(a); err != nil {
			t.Fatalf("创建审批失败：%v", err)
		}
	}
	n, err := ExpireMcpApprovals(now)
	if err != nil {
		t.Fatalf("过期清理失败：%v", err)
	}
	if n != 1 {
		t.Fatalf("过期清理应影响 1 条，实际 %d", n)
	}
	if got, _ := GetMcpApproval(expired.Id); got.Status != McpApprovalExpired {
		t.Fatalf("过期状态为 %s", got.Status)
	}
	if got, _ := GetMcpApproval(fresh.Id); got.Status != McpApprovalPending {
		t.Fatalf("未过期记录被误改：%s", got.Status)
	}
	if ok, _ := DecideMcpApproval(expired.Id, McpApprovalApproved, "admin", "", ""); ok {
		t.Fatal("过期记录仍可批准")
	}

	list, total, err := ListMcpApprovals(McpApprovalPending, "host.remove", 1, 20)
	if err != nil || total != 1 || len(list) != 1 {
		t.Fatalf("分页查询不正确：total=%d len=%d err=%v", total, len(list), err)
	}
}
