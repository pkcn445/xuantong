package model

import (
	"testing"

	"xuantong/pkg/perm"
)

// TestInitDbSeedsBuiltinRoles 断言空库首次初始化会补齐三个内置角色，
// 且 admin 展开为全量权限点。
func TestInitDbSeedsBuiltinRoles(t *testing.T) {
	setupStatDB(t)

	if Init_db() {
		t.Fatal("初始化内置角色失败")
	}
	for _, name := range []string{perm.RoleAdmin, perm.RoleOperator, perm.RoleObserver} {
		role, err := FindRole(name)
		if err != nil {
			t.Fatalf("查询角色 %s 失败：%v", name, err)
		}
		if role == nil {
			t.Fatalf("内置角色 %s 未落库", name)
		}
		if !role.Builtin {
			t.Fatalf("角色 %s 应标记为内置", name)
		}
	}
	admin, _ := FindRole(perm.RoleAdmin)
	keys, ok := perm.DecodePermissions(admin.Permissions)
	if !ok {
		t.Fatal("管理员权限集不可解析")
	}
	if len(keys) != len(perm.PointKeys()) {
		t.Fatalf("管理员权限点数 = %d，期望 %d", len(keys), len(perm.PointKeys()))
	}
}

// TestInitDbIsIdempotent 断言重复初始化不产生重复行，且内置角色按代码校准。
func TestInitDbIsIdempotent(t *testing.T) {
	setupStatDB(t)

	if Init_db() {
		t.Fatal("初始化内置角色失败")
	}
	// 人为把内置角色的权限集改坏：下一次初始化应按代码定义校准回来。
	if err := DB.Model(&UserRoleDb{}).Where("rolename=?", perm.RoleOperator).
		Update("permissions", "[]").Error; err != nil {
		t.Fatalf("改坏权限集失败：%v", err)
	}
	if Init_db() {
		t.Fatal("初始化内置角色失败")
	}
	var count int64
	if err := DB.Model(&UserRoleDb{}).Where("builtin=?", true).Count(&count).Error; err != nil {
		t.Fatalf("统计内置角色失败：%v", err)
	}
	if count != 3 {
		t.Fatalf("内置角色数 = %d，期望 3（重复初始化不应产生重复行）", count)
	}
	operator, _ := FindRole(perm.RoleOperator)
	keys, ok := perm.DecodePermissions(operator.Permissions)
	if !ok {
		t.Fatal("操作员权限集不可解析")
	}
	if !containsKey(keys, perm.KeyHostOp) || containsKey(keys, perm.KeyHostDanger) {
		t.Fatalf("操作员权限集不符合定义：%v", keys)
	}
}

// TestInitDbMigratesLegacyUserRole 断言存量 'user' 角色账号被迁移为 'operator'，
// 且迁移后该账号的权限集与升级前的可调用接口一致（除收紧的 host:danger）。
func TestInitDbMigratesLegacyUserRole(t *testing.T) {
	setupStatDB(t)

	// 造一个存量库：旧版本只有 admin / user 两个角色，账号挂在 'user' 上。
	legacy := UserInfoDb{Id: "uid-legacy", Username: "legacy", Rolename: "user"}
	if err := DB.Create(&legacy).Error; err != nil {
		t.Fatalf("造存量账号失败：%v", err)
	}
	if Init_db() {
		t.Fatal("初始化内置角色失败")
	}
	user, err := FindUser("legacy")
	if err != nil {
		t.Fatalf("查询存量账号失败：%v", err)
	}
	if user == nil {
		t.Fatal("存量账号丢失")
	}
	if user.Rolename != perm.RoleOperator {
		t.Fatalf("存量账号角色 = %q，期望 %q", user.Rolename, perm.RoleOperator)
	}
	// 迁移后账号挂在 operator 上，权限集即 operator 的权限集。
	role, _ := FindRole(user.Rolename)
	keys, _ := perm.DecodePermissions(role.Permissions)
	for _, want := range []string{perm.KeyHostView, perm.KeyHostOp, perm.KeyFileOp, perm.KeyImplantOp} {
		if !containsKey(keys, want) {
			t.Fatalf("迁移后权限集缺少 %s：%v", want, keys)
		}
	}
	// 收紧项：host:danger（旧版仅登录即可调用）不在 operator 权限集里。
	if containsKey(keys, perm.KeyHostDanger) {
		t.Fatalf("operator 不应持有 host:danger：%v", keys)
	}
}

// containsKey 判断权限点集合里是否含有指定标识。
func containsKey(list []string, key string) bool {
	for _, k := range list {
		if k == key {
			return true
		}
	}
	return false
}
