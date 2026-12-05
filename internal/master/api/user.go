package api

import (
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/pkg/auth"
	"xuantong/pkg/model"
	"xuantong/sdk/util"
)

// UserList 列出全部用户（旧 /api/v1/user/list）。
func (h *Handler) UserList(c *gin.Context) {
	if !h.requirePerm(c, PermUserManage) {
		return
	}
	var users []model.UserInfoDb
	if err := model.DB.Order("user_info_time").Find(&users).Error; err != nil {
		h.log(c.FullPath(), "查询用户数据错误！"+err.Error())
		c.JSON(200, gin.H{"code": 500, "message": "查询用户数据错误！", "data": ""})
		return
	}
	c.JSON(200, gin.H{"code": 200, "message": "查询成功!", "data": users})
}

// UserAdd 添加用户（旧 /api/v1/user/add）。
//
// 初始口令不再用公开默认值：调用方不指定时随机生成，并在响应里一次性
// 返回给管理员（管理员要把它交给被创建的用户）；指定时按指定值生效，
// 但必须通过口令强度校验。
func (h *Handler) UserAdd(c *gin.Context) {
	if !h.requirePerm(c, PermUserManage) {
		return
	}
	var params struct {
		Username string `json:"username"`
		Role     string `json:"role"`
		Password string `json:"password"`
	}
	c.ShouldBindJSON(&params)
	if params.Username == "" || params.Role == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	var existing model.UserInfoDb
	if err := model.DB.Where("username=?", params.Username).Find(&existing).Error; err != nil {
		h.log(c.FullPath(), "查询用户错误"+err.Error())
		failJSON(c, 500, "系统错误！")
		return
	}
	if existing.Username != "" {
		failJSON(c, 400, "用户名重复！")
		return
	}
	// 角色必须是已存在的角色记录（内置或自定义）。旧的固定字符串白名单已经
	// 去掉：自定义角色是本特性的一部分，管理员可以创建并指派。
	role, err := model.FindRole(params.Role)
	if err != nil {
		h.log(c.FullPath(), "查询角色错误"+err.Error())
		failJSON(c, 500, "系统错误！")
		return
	}
	if role == nil {
		h.audit(c, model.AuditActionUserAdd, "user", params.Username, params.Username,
			"创建用户："+params.Username, false, "参数错误！")
		failJSON(c, 400, "角色不存在！")
		return
	}
	password := strings.TrimSpace(params.Password)
	if password == "" {
		password = auth.GeneratePassword(auth.GeneratedPasswordLength)
	} else if err := auth.ValidatePassword(password, params.Username); err != nil {
		// 口令不合规：失败语义不回显口令内容。
		h.audit(c, model.AuditActionUserAdd, "user", params.Username, params.Username,
			"创建用户："+params.Username, false, "口令不合规")
		failJSON(c, 400, "口令不合规："+err.Error())
		return
	}
	passwordHash, err := auth.HashPassword(password)
	if err != nil {
		h.log(c.FullPath(), "计算口令哈希失败："+err.Error())
		failJSON(c, 400, "口令不合规："+err.Error())
		return
	}
	user := model.UserInfoDb{
		Id:           util.CreateUUID(),
		Username:     params.Username,
		Password:     passwordHash,
		Rolename:     role.Rolename,
		UserInfoTime: time.Now().Unix(),
	}
	if err := model.DB.Create(&user).Error; err != nil {
		h.log(c.FullPath(), "创建用户错误"+err.Error())
		failJSON(c, 500, "创建用户错误！")
		return
	}
	h.audit(c, model.AuditActionUserAdd, "user", params.Username, params.Username,
		"创建用户："+params.Username, true, "添加用户成功！")
	c.JSON(200, gin.H{"code": 200, "message": "添加用户成功！",
		"data": gin.H{"initial_password": password}})
}

// UserModName 修改用户名（旧 /api/v1/user/modusername）。
func (h *Handler) UserModName(c *gin.Context) {
	if !h.requirePerm(c, PermUserManage) {
		return
	}
	var params struct {
		Username string `json:"username"`
		Newname  string `json:"newname"`
	}
	c.ShouldBindJSON(&params)
	newName := strings.TrimSpace(params.Newname)
	if params.Username == "" || newName == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	var existing model.UserInfoDb
	if err := model.DB.Where("username=?", newName).Find(&existing).Error; err != nil && err.Error() != "record not found" {
		h.log(c.FullPath(), "查询用户错误"+err.Error())
		failJSON(c, 500, "系统错误！")
		return
	}
	if existing.Username != "" {
		failJSON(c, 400, "用户名重复！")
		return
	}
	err := model.DB.Model(&model.UserInfoDb{}).Where("username=?", params.Username).
		Update("username", newName).Error
	if err != nil {
		h.log(c.FullPath(), "更新用户名错误！"+err.Error())
		h.audit(c, model.AuditActionUserRename, "user", params.Username, newName,
			"修改用户名称为"+newName, false, "系统错误！")
		failJSON(c, 500, "系统错误！")
		return
	}
	h.audit(c, model.AuditActionUserRename, "user", params.Username, newName,
		"修改用户名称为"+newName, true, "修改成功！")
	// 改名后旧的用户名会话立即失效：否则原令牌在有效期内仍可用。
	_ = h.Tokens.Delete(params.Username)
	okJSON(c, "修改成功！")
}

// UserModPwd 修改自己的密码（旧 /api/v1/user/modpwd）。
//
// 必须校验原口令：只拿到会话令牌的人（令牌泄露、XSS 读到 localStorage）
// 不应该能把账号口令改掉——改了口令他就长期占住了这个账号。
func (h *Handler) UserModPwd(c *gin.Context) {
	current := h.currentUser(c)
	var params struct {
		Oldpwd string `json:"oldpwd"`
		Newpwd string `json:"newpwd"`
	}
	c.ShouldBindJSON(&params)
	newPwd := strings.TrimSpace(params.Newpwd)
	oldPwd := strings.TrimSpace(params.Oldpwd)
	if newPwd == "" || oldPwd == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	// 原口令比对：库里存的是 bcrypt 哈希（旧库是可逆 AES 密文，两种格式都支持）。
	var user model.UserInfoDb
	if err := model.DB.Where("username=?", current).Take(&user).Error; err != nil {
		h.log(c.FullPath(), "查询用户错误"+err.Error())
		h.audit(c, model.AuditActionUserPassword, "user", current, current,
			"修改用户密码", false, "原口令错误！")
		failJSON(c, 403, "原口令错误！")
		return
	}
	if !auth.VerifyPassword(user.Password, oldPwd, h.Cfg.Keys.SecureKey) {
		h.audit(c, model.AuditActionUserPassword, "user", current, current,
			"修改用户密码", false, "原口令错误！")
		failJSON(c, 403, "原口令错误！")
		return
	}
	// 口令强度校验：不合规时不碰已存储的口令。
	if err := auth.ValidatePassword(newPwd, current); err != nil {
		h.audit(c, model.AuditActionUserPassword, "user", current, current,
			"修改用户密码", false, "口令不合规")
		failJSON(c, 400, "口令不合规："+err.Error())
		return
	}
	passwordHash, err := auth.HashPassword(newPwd)
	if err != nil {
		h.log(c.FullPath(), "计算口令哈希失败："+err.Error())
		h.audit(c, model.AuditActionUserPassword, "user", current, current,
			"修改用户密码", false, "口令不合规")
		failJSON(c, 400, "口令不合规："+err.Error())
		return
	}
	if err := model.DB.Model(&model.UserInfoDb{}).Where("username=?", current).
		Update("password", passwordHash).Error; err != nil {
		h.log(c.FullPath(), "更新用户密码错误！"+err.Error())
		h.audit(c, model.AuditActionUserPassword, "user", current, current,
			"修改用户密码", false, "系统错误！")
		failJSON(c, 500, "系统错误！")
		return
	}
	h.audit(c, model.AuditActionUserPassword, "user", current, current,
		"修改用户密码", true, "修改成功！")
	// 改密后旧令牌立即失效，需用新密码重新登录。
	_ = h.Tokens.Delete(current)
	// 口令已经换掉，引导文件里留着旧口令就是纯风险。
	if h.BootstrapFile != "" {
		if err := auth.RemoveBootstrapEntry(h.BootstrapFile, current); err != nil {
			h.log(c.FullPath(), "清理引导文件条目失败："+err.Error())
		}
	}
	okJSON(c, "修改成功！")
}

// UserResetPwd 管理员重置他人口令（旧 /api/v1/user/reset）。
//
// 不再重置成公开默认值：未指定口令时随机生成，并在响应里一次性返回给
// 管理员；指定时按指定值生效，但必须通过口令强度校验。
func (h *Handler) UserResetPwd(c *gin.Context) {
	if !h.requirePerm(c, PermUserManage) {
		return
	}
	current := h.currentUser(c)
	var params struct {
		Id       string `json:"id"`
		Password string `json:"password"`
	}
	c.ShouldBindJSON(&params)
	var user model.UserInfoDb
	if err := model.DB.Where("id=?", params.Id).Find(&user).Error; err != nil && err.Error() != "record not found" {
		h.log(c.FullPath(), "查询用户错误"+err.Error())
		failJSON(c, 500, "系统错误！")
		return
	}
	if user.Username == "" || user.Username == current {
		failJSON(c, 400, "参数错误！")
		return
	}
	password := strings.TrimSpace(params.Password)
	if password == "" {
		password = auth.GeneratePassword(auth.GeneratedPasswordLength)
	} else if err := auth.ValidatePassword(password, user.Username); err != nil {
		h.audit(c, model.AuditActionUserReset, "user", user.Username, user.Username,
			"重置用户"+user.Username, false, "口令不合规")
		failJSON(c, 400, "口令不合规："+err.Error())
		return
	}
	passwordHash, err := auth.HashPassword(password)
	if err != nil {
		h.log(c.FullPath(), "计算口令哈希失败："+err.Error())
		h.audit(c, model.AuditActionUserReset, "user", user.Username, user.Username,
			"重置用户"+user.Username, false, "口令不合规")
		failJSON(c, 400, "口令不合规："+err.Error())
		return
	}
	if err := model.DB.Model(&model.UserInfoDb{}).Where("id=?", user.Id).
		Update("password", passwordHash).Error; err != nil {
		h.log(c.FullPath(), "重置用户错误！"+err.Error())
		h.audit(c, model.AuditActionUserReset, "user", user.Username, user.Username,
			"重置用户"+user.Username, false, "系统错误！")
		failJSON(c, 500, "系统错误！")
		return
	}
	h.audit(c, model.AuditActionUserReset, "user", user.Username, user.Username,
		"重置用户"+user.Username, true, "修改成功！")
	// 管理员重置密码后，该用户手上已签发的令牌必须立即失效——
	// 否则被盗用的账号在令牌有效期内仍可继续访问。
	_ = h.Tokens.Delete(user.Username)
	c.JSON(200, gin.H{"code": 200, "message": "修改成功！",
		"data": gin.H{"initial_password": password}})
}

// UserModRole 修改用户角色（旧 /api/v1/user/modrole）。
func (h *Handler) UserModRole(c *gin.Context) {
	if !h.requirePerm(c, PermUserManage) {
		return
	}
	current := h.currentUser(c)
	var params struct {
		Newrole  string `json:"newrole"`
		Username string `json:"username"`
	}
	c.ShouldBindJSON(&params)
	var user model.UserInfoDb
	if err := model.DB.Where("username=?", params.Username).Find(&user).Error; err != nil && err.Error() != "record not found" {
		h.log(c.FullPath(), "查询用户错误"+err.Error())
		failJSON(c, 500, "系统错误！")
		return
	}
	if user.Username == "" || user.Username == current {
		failJSON(c, 400, "参数错误！")
		return
	}
	// 目标角色必须存在（内置或自定义）：旧的归一化逻辑会把未知角色悄悄改成
	// 默认角色，管理员以为改成功了，账号却还挂在老角色上。
	target, err := model.FindRole(strings.TrimSpace(params.Newrole))
	if err != nil {
		h.log(c.FullPath(), "查询角色错误！"+err.Error())
		failJSON(c, 500, "系统错误！")
		return
	}
	if target == nil {
		failJSON(c, 400, "角色不存在！")
		return
	}
	role := target.Rolename
	if err := model.DB.Model(&model.UserInfoDb{}).Where("id=?", user.Id).
		Update("rolename", role).Error; err != nil {
		h.log(c.FullPath(), "更新用户角色错误！"+err.Error())
		h.audit(c, model.AuditActionUserRole, "user", params.Username, params.Username,
			"修改用户"+params.Username+"角色为 "+role, false, "系统错误！")
		failJSON(c, 500, "系统错误！")
		return
	}
	h.audit(c, model.AuditActionUserRole, "user", params.Username, params.Username,
		"修改用户"+params.Username+"角色为 "+role, true, "修改成功！")
	// 不吊销该用户的会话：权限是按操作员当前角色实时解析的，改完角色他的
	// 下一次请求就按新权限判定，令牌结构与签名都不用变，也无需重新登录。
	okJSON(c, "修改成功！")
}

// UserDel 删除用户（旧 /api/v1/user/deluser）。
func (h *Handler) UserDel(c *gin.Context) {
	if !h.requirePerm(c, PermUserManage) {
		return
	}
	current := h.currentUser(c)
	var params struct {
		Id string `json:"id"`
	}
	c.ShouldBindJSON(&params)
	var user model.UserInfoDb
	if err := model.DB.Where("id=?", params.Id).Find(&user).Error; err != nil && err.Error() != "record not found" {
		h.log(c.FullPath(), "查询用户错误"+err.Error())
		failJSON(c, 500, "系统错误！")
		return
	}
	if user.Username == "" || user.Username == current {
		failJSON(c, 400, "参数错误！")
		return
	}
	if err := model.DB.Where("id=?", user.Id).Delete(&model.UserInfoDb{}).Error; err != nil {
		h.log(c.FullPath(), "删除用户 "+user.Username+" 错误！"+err.Error())
		h.audit(c, model.AuditActionUserDelete, "user", user.Username, user.Username,
			"删除用户"+user.Username, false, "系统错误！")
		failJSON(c, 500, "系统错误！")
		return
	}
	_ = h.Tokens.Delete(user.Username)
	// MCP key 绑定账号：账号删除后其名下 key 立即禁用，不留悬空授权。
	if err := model.DisableMcpKeysByUsername(user.Username); err != nil {
		h.log(c.FullPath(), "禁用被删账号的 MCP key 失败："+err.Error())
	}
	h.audit(c, model.AuditActionUserDelete, "user", user.Username, user.Username,
		"删除用户"+user.Username, true, "删除成功！")
	okJSON(c, "删除成功！")
}

// LoginLog 列出登录日志（旧 /api/v1/user/loginlog）。
func (h *Handler) LoginLog(c *gin.Context) {
	if !h.requirePerm(c, PermUserManage) {
		return
	}
	var logs []model.UserLoginLog
	if err := model.DB.Order("user_login_log_time desc").Find(&logs).Error; err != nil {
		failJSON(c, 500, "查询系统日志错误")
		return
	}
	c.JSON(200, gin.H{"code": 200, "message": "查询数据成功!", "data": logs})
}

// UserRoles 返回角色名与描述的轻量清单，供用户管理页的角色下拉使用。
//
// 只暴露名称、描述与是否内置，不含权限集细节——权限集属于角色管理页。
func (h *Handler) UserRoles(c *gin.Context) {
	if !h.requirePerm(c, PermUserManage) {
		return
	}
	roles, err := model.ListRoles()
	if err != nil {
		h.log(c.FullPath(), "查询角色错误！"+err.Error())
		failJSON(c, 500, "系统错误！")
		return
	}
	type roleBrief struct {
		Rolename    string `json:"rolename"`
		Description string `json:"description"`
		Builtin     bool   `json:"builtin"`
	}
	out := make([]roleBrief, 0, len(roles))
	for _, r := range roles {
		out = append(out, roleBrief{Rolename: r.Rolename, Description: r.Description, Builtin: r.Builtin})
	}
	c.JSON(200, gin.H{"code": 200, "message": "查询成功!", "data": out})
}

// SysLog 列出系统日志（旧 /api/v1/getsyslog，旧版挂了中间件却漏挂 handler）。
func (h *Handler) SysLog(c *gin.Context) {
	var logs []model.SystemLogModel
	if err := model.DB.Order("sys_log_time desc").Find(&logs).Error; err != nil {
		failJSON(c, 500, "查询系统日志错误")
		return
	}
	c.JSON(200, gin.H{"code": 200, "message": "查询数据成功!", "data": logs})
}
