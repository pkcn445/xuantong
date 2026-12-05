package model

import (
	"errors"
	"time"

	"gorm.io/gorm"

	"xuantong/pkg/auth"
	"xuantong/sdk/util"
)

type UserInfoDb struct {
	Id           string `json:"id" gorm:"index"`
	Username     string `json:"username" gorm:"index"`
	Password     string `json:"password"`
	Rolename     string `json:"rolename"`
	UserInfoTime int64  `json:"user_info_time"`
}

func (userinfodb UserInfoDb) TableName() string {
	return "userinfo"
}

// UserRoleDb 是角色记录，一行即一个角色。
//
// Permissions 存权限点标识的 JSON 字符串数组（"[\"host:view\",\"host:op\"]"）；
// 内置 admin 角色存 "[\"*\"]"，解析时展开为完整权限点目录。
// Builtin 标记内置角色：内置角色的权限集不可经接口修改，也不可删除。
// Route 字段是历史遗留（旧实现里存 "all"），保留列以兼容存量库，但不再参与授权判定。
type UserRoleDb struct {
	Rolename     string `json:"rolename" gorm:"index"`
	Route        string `json:"route"`
	Permissions  string `json:"permissions"`
	Builtin      bool   `json:"builtin"`
	Description  string `json:"description"`
	UserRoleTime int64  `json:"user_role_time"`
}

func (userroledb UserRoleDb) TableName() string {
	return "userrole"
}

type UserInfoData struct {
	Roles        []string `json:"roles"`
	Introduction string   `json:"introduction"`
	Avatar       string   `json:"avatar"`
	Name         string   `json:"name"`
	// Permissions 是当前操作员的权限点清单，前端据此渲染导航与操作入口。
	Permissions []string `json:"permissions"`
}
type UserInfoModel struct {
	Code int          `json:"code"`
	Data UserInfoData `json:"data"`
}

// ErrUserNotFound 表示用户不存在。
var ErrUserNotFound = errors.New("用户不存在")

// FindUser 按用户名查账号，不存在时返回 (nil, nil)。
func FindUser(username string) (*UserInfoDb, error) {
	var user UserInfoDb
	err := DB.Where("username=?", username).Take(&user).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &user, nil
}

// ListUsers 返回全部用户账号。
func ListUsers() ([]UserInfoDb, error) {
	var users []UserInfoDb
	if err := DB.Order("user_info_time").Find(&users).Error; err != nil {
		return nil, err
	}
	return users, nil
}

// FindRole 按角色名查角色记录，不存在时返回 (nil, nil)。
func FindRole(rolename string) (*UserRoleDb, error) {
	var role UserRoleDb
	err := DB.Where("rolename=?", rolename).Take(&role).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &role, nil
}

// ListRoles 返回全部角色记录。
func ListRoles() ([]UserRoleDb, error) {
	var roles []UserRoleDb
	if err := DB.Order("rolename").Find(&roles).Error; err != nil {
		return nil, err
	}
	return roles, nil
}

// RoleUserCount 统计仍引用该角色的用户数。
func RoleUserCount(rolename string) (int64, error) {
	var count int64
	if err := DB.Model(&UserInfoDb{}).Where("rolename=?", rolename).Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// CreateRole 新建角色记录。
func CreateRole(role *UserRoleDb) error {
	return DB.Create(role).Error
}

// UpdateRolePermissions 更新角色的权限集与描述。
func UpdateRolePermissions(rolename, permissions, description string) error {
	return DB.Model(&UserRoleDb{}).Where("rolename=?", rolename).
		Updates(map[string]interface{}{"permissions": permissions, "description": description}).Error
}

// DeleteRole 删除角色记录。
func DeleteRole(rolename string) error {
	return DB.Where("rolename=?", rolename).Delete(&UserRoleDb{}).Error
}

// EnsureAdminUser 在管理员账号不存在时用给定口令创建它，返回是否新建。
//
// 口令由调用方给出（正常是一次性随机口令），这里负责哈希后落库。
func EnsureAdminUser(secureKey, password string) (bool, error) {
	admin, err := FindUser("admin")
	if err != nil {
		return false, err
	}
	if admin != nil {
		return false, nil
	}
	hashed, err := auth.HashPassword(password)
	if err != nil {
		return false, err
	}
	admin = &UserInfoDb{
		Id:           util.CreateUUID(),
		Username:     "admin",
		Password:     hashed,
		Rolename:     "admin",
		UserInfoTime: time.Now().Unix(),
	}
	if err := DB.Create(admin).Error; err != nil {
		return false, err
	}
	return true, nil
}

// UpdatePassword 更新指定账号的口令存储值。
func UpdatePassword(username, stored string) error {
	return DB.Model(&UserInfoDb{}).Where("username=?", username).
		Update("password", stored).Error
}

// PlainPassword 解出账号保存的口令明文。
//
// 只有旧格式（可逆 AES 密文）解得开；新格式是 bcrypt 哈希，不可逆，
// 返回空串——调用方据此判断"这条记录不可用"，不当作正常口令处理。
func PlainPassword(user *UserInfoDb, secureKey string) string {
	if user == nil {
		return ""
	}
	return auth.LegacyPlaintext(user.Password, secureKey)
}
