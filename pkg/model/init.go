package model

import (
	"log"
	"time"

	"xuantong/pkg/perm"
)

// Init_db 初始化角色记录并执行一次性数据迁移。返回 true 表示失败。
//
// 管理员账号不再在这里创建：它的初始口令必须是一次性随机口令，
// 由上层（master 启动流程）准备好后交给 EnsureAdminUser。
// 历史上这里硬编码过公开口令，任何拿到文档的人都能直接登录控制台。
//
// 本函数幂等，重复执行不会产生重复行：
//   - 预置 admin / operator / observer 三个内置角色；内置角色的权限集以
//     代码里的定义为准，启动时校准（内置角色不可经接口修改）。
//   - 把存量 userinfo.rolename='user' 一次性迁移为 'operator'。
func Init_db() bool {
	if err := syncBuiltinRoles(); err != nil {
		log.Println("初始化内置角色失败：", err)
		return true
	}
	if err := migrateLegacyRoles(); err != nil {
		log.Println("迁移存量用户角色失败：", err)
		return true
	}
	return false
}

// syncBuiltinRoles 补齐并校准内置角色记录。
func syncBuiltinRoles() error {
	for _, def := range perm.BuiltinRoles() {
		permissions := perm.EncodePermissions(def.Permissions)
		exist, err := FindRole(def.Name)
		if err != nil {
			return err
		}
		if exist == nil {
			role := UserRoleDb{
				Rolename:     def.Name,
				Route:        "all",
				Permissions:  permissions,
				Builtin:      true,
				Description:  def.Description,
				UserRoleTime: time.Now().UnixMilli(),
			}
			if err := DB.Create(&role).Error; err != nil {
				return err
			}
			continue
		}
		if exist.Permissions == permissions && exist.Builtin == def.Builtin && exist.Description == def.Description {
			continue
		}
		// 内置角色不可经接口修改，这里按代码定义校准（例如新增权限点后
		// operator / observer 自动获得对应档位的权限）。
		if err := DB.Model(&UserRoleDb{}).Where("rolename=?", def.Name).
			Updates(map[string]interface{}{
				"permissions": permissions,
				"builtin":     true,
				"description": def.Description,
			}).Error; err != nil {
			return err
		}
	}
	return nil
}

// migrateLegacyRoles 把旧的 'user' 角色迁移到 'operator'。
//
// 旧实现只有 admin / user 两个角色，user 即今天的操作员。迁移只改角色归属，
// 不改账号、口令与会话，迁移后该账号的权限集与升级前的可调用接口一致。
func migrateLegacyRoles() error {
	if err := DB.Model(&UserInfoDb{}).Where("rolename=?", "user").
		Update("rolename", perm.RoleOperator).Error; err != nil {
		return err
	}
	return nil
}
