package api

import (
	"strings"

	"github.com/gin-gonic/gin"

	"xuantong/pkg/auth"
	"xuantong/pkg/model"
	"xuantong/sdk/util"
)

// Userlogin 是登录请求体（与旧版一致，新增可选的验证码字段）。
type Userlogin struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Ip       string `json:"ip"`
	// CaptchaID / CaptchaCode 是图片验证码的标识与答案：仅当同一用户名连续
	// 口令失败达到阈值后（pkg/auth.CaptchaGate）才必须携带，未触发时可为空。
	CaptchaID   string `json:"captcha_id"`
	CaptchaCode string `json:"captcha_code"`
}

// Login 处理控制台登录（旧 /api/v1/login）。
//
// 判定顺序固定为：参数校验 -> 失败冷却 -> 图片验证码（仅在需要时）-> 口令比对。
// 验证码必须排在口令比对之前：需要验证码却没有通过时，口令根本不被比对，
// 因此响应里不存在「口令对不对」的侧信道。
func (h *Handler) Login(c *gin.Context) {
	var req Userlogin
	if err := c.ShouldBindJSON(&req); err != nil {
		failJSON(c, 400, "参数错误！")
		return
	}
	if req.Username == "" || req.Password == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	req.Ip = normalizeIP(req.Ip)

	captchaStore, captchaGate := h.captchas()

	// 登录失败限流：达到上限后该「账号 + 来源」进入冷却，冷却期内一律拒绝
	// （即便口令正确），把在线爆破的收益压到不可接受。限流状态只在进程内存。
	// 冷却优先于验证码：冷却期内不比对口令、也不消耗调用方手里的验证码。
	if !h.Throttle.Allow(req.Username, req.Ip) {
		h.loginRejected(c, req, 403, "失败次数过多，请稍后再试！",
			"登录失败：失败次数过多，暂时锁定", false)
		return
	}

	// 图片验证码：同一用户名连续口令失败达到阈值后，每次重试都必须先过验证码。
	// 校验失败不进入口令比对，也不计入连续口令失败次数——否则攻击者可以靠
	// 乱填验证码把任意账号拖进 5 次冷却。
	if captchaGate.Required(req.Username) {
		if req.CaptchaID == "" || req.CaptchaCode == "" {
			h.loginRejected(c, req, 428, "请输入图片验证码！",
				"登录失败：需要图片验证码", true)
			return
		}
		if !captchaStore.Verify(req.CaptchaID, req.CaptchaCode) {
			h.loginRejected(c, req, 428, "验证码错误或已过期，请重新获取！",
				"登录失败：图片验证码错误", true)
			return
		}
	}

	var userinfo model.UserInfoDb
	err := model.DB.Where("username=?", req.Username).Take(&userinfo).Error
	if err != nil && err.Error() != "record not found" {
		h.log(c.FullPath(), "查询数据错误！"+err.Error())
		h.loginRejected(c, req, 500, "服务器错误！", "登录失败：服务器错误", false)
		return
	}
	if !auth.VerifyPassword(userinfo.Password, req.Password, h.Cfg.Keys.SecureKey) {
		captchaGate.Fail(req.Username)
		h.Throttle.Fail(req.Username, req.Ip)
		h.loginRejected(c, req, 403, "用户名或密码错误！",
			"登录失败：用户名或密码错误", captchaGate.Required(req.Username))
		return
	}
	h.Throttle.Reset(req.Username, req.Ip)
	captchaGate.Reset(req.Username)
	token := h.Tokens.Create(userinfo.Username, userinfo.Rolename)
	if token == "" {
		h.loginRejected(c, req, 500, "设置 token 错误！", "登录失败：设置 token 错误", false)
		return
	}
	model.UserLoginLogs(req.Username, req.Ip, "true")
	h.auditAs(req.Username, c.ClientIP(), model.AuditActionLogin, "user",
		req.Username, req.Username, "登录成功", true, "")
	c.JSON(200, gin.H{"code": 200, "data": gin.H{"token": token}})
}

// loginRejected 统一收口登录失败：写登录日志与失败审计，并按需在响应里带上
// 「下一次需要验证码」的标记。
//
// captchaRequired 为 false 时不输出 data 字段，保证未触发验证码时的响应与
// 旧版逐字段一致（旧前端/旧客户端不受影响）。
func (h *Handler) loginRejected(c *gin.Context, req Userlogin, code int, message, auditContent string, captchaRequired bool) {
	model.UserLoginLogs(req.Username, req.Ip, "false")
	h.auditAs(req.Username, c.ClientIP(), model.AuditActionLoginFailed, "user",
		req.Username, req.Username, auditContent, false, message)
	resp := gin.H{"code": code, "message": message}
	if captchaRequired {
		resp["data"] = gin.H{"captcha_required": true}
	}
	c.JSON(200, resp)
}

// normalizeIP 校验登录请求里上报的 IP，非法时记为"未知"。
func normalizeIP(ip string) string {
	parts := strings.Split(ip, ".")
	if len(parts) != 4 {
		return "未知"
	}
	for _, p := range parts {
		if !util.CheckIsNumber(p) {
			return "未知"
		}
	}
	return strings.Join(parts, ".")
}

// Logout 注销当前令牌（旧 /api/v1/user/logout）。
func (h *Handler) Logout(c *gin.Context) {
	username := h.currentUser(c)
	if !h.Tokens.Delete(username) {
		h.log(c.FullPath(), "清除 token 失败！")
		failJSON(c, 500, "无法删除值")
		return
	}
	h.audit(c, model.AuditActionLogout, "user", username, username,
		"退出登录", true, "退出成功！")
	okJSON(c, "退出成功！")
}

// UserInfo 返回当前登录用户信息（旧 /api/v1/user/info）。
//
// roles 展示的是账号当前的角色（实时查库，不是令牌里的签发快照）；permissions
// 是当前账号的权限点清单，前端据此渲染导航与操作入口。
func (h *Handler) UserInfo(c *gin.Context) {
	username := h.currentUser(c)
	role, ok := h.roleOf(username)
	if !ok {
		role = h.currentRole(c)
	}
	c.JSON(200, model.UserInfoModel{
		Code: 200,
		Data: model.UserInfoData{
			Roles:        []string{role},
			Introduction: "I'am " + username,
			Avatar:       "https://wpimg.wallstcn.com/f778738c-e4f8-4870-b634-56703b4acafe.gif",
			Name:         username,
			Permissions:  h.permKeysOfRequest(c),
		},
	})
}
