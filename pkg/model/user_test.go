package model

import (
	"testing"

	"xuantong/pkg/auth"
)

const testSecureKey = "0123456789abcdef"

// TestEnsureAdminUser 断言管理员账号的创建与幂等。
func TestEnsureAdminUser(t *testing.T) {
	setupStatDB(t)

	// 账号不存在：创建。
	created, err := EnsureAdminUser(testSecureKey, "Vb7kQ2mZr9xW")
	if err != nil {
		t.Fatalf("创建管理员失败：%v", err)
	}
	if !created {
		t.Fatal("管理员账号不存在时应新建")
	}
	admin, err := FindUser("admin")
	if err != nil {
		t.Fatalf("查询管理员失败：%v", err)
	}
	if admin == nil {
		t.Fatal("管理员账号未落库")
	}
	if admin.Rolename != "admin" {
		t.Fatalf("管理员角色 = %q，期望 admin", admin.Rolename)
	}
	// 落库的是单向哈希：明文取不回来，但口令本身必须能校验通过。
	if !auth.VerifyPassword(admin.Password, "Vb7kQ2mZr9xW", testSecureKey) {
		t.Fatal("落库口令应能校验通过原口令")
	}
	if PlainPassword(admin, testSecureKey) != "" {
		t.Fatal("新格式口令不可逆，不应能解出明文")
	}

	// 账号已存在：不覆盖口令。
	created, err = EnsureAdminUser(testSecureKey, "Another9Pass")
	if err != nil {
		t.Fatalf("二次创建管理员失败：%v", err)
	}
	if created {
		t.Fatal("管理员账号已存在时不应新建")
	}
	admin, _ = FindUser("admin")
	if !auth.VerifyPassword(admin.Password, "Vb7kQ2mZr9xW", testSecureKey) {
		t.Fatal("账号已存在时口令被覆盖了")
	}
}

// TestFindUserMissing 断言查不到账号时返回 (nil, nil) 而不是错误。
func TestFindUserMissing(t *testing.T) {
	setupStatDB(t)
	user, err := FindUser("nobody")
	if err != nil {
		t.Fatalf("查不存在的账号应返回 nil 错误：%v", err)
	}
	if user != nil {
		t.Fatal("查不存在的账号应返回 nil")
	}
}

// TestUpdatePassword 断言口令存储值可被替换。
func TestUpdatePassword(t *testing.T) {
	setupStatDB(t)
	if _, err := EnsureAdminUser(testSecureKey, "Vb7kQ2mZr9xW"); err != nil {
		t.Fatalf("创建管理员失败：%v", err)
	}
	hashed, err := auth.HashPassword("NewPass12345")
	if err != nil {
		t.Fatalf("计算口令哈希失败：%v", err)
	}
	if err := UpdatePassword("admin", hashed); err != nil {
		t.Fatalf("更新口令失败：%v", err)
	}
	admin, _ := FindUser("admin")
	if !auth.VerifyPassword(admin.Password, "NewPass12345", testSecureKey) {
		t.Fatal("更新后的口令应能校验通过新口令")
	}
	// 口令不等于用户名时，密文里也不应出现明文。
	if admin.Password == "NewPass12345" {
		t.Fatal("口令必须以哈希存储")
	}
}

// TestListUsers 断言账号列表可读。
func TestListUsers(t *testing.T) {
	setupStatDB(t)
	if _, err := EnsureAdminUser(testSecureKey, "Vb7kQ2mZr9xW"); err != nil {
		t.Fatalf("创建管理员失败：%v", err)
	}
	users, err := ListUsers()
	if err != nil {
		t.Fatalf("列用户失败：%v", err)
	}
	if len(users) != 1 || users[0].Username != "admin" {
		t.Fatalf("用户列表不正确：%+v", users)
	}
}
