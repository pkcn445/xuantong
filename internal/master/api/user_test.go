package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/internal/testutil"
	"xuantong/pkg/auth"
	"xuantong/pkg/config"
	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
)

// setupUserAPITest 准备带会话存储与配置的用户接口测试环境。
func setupUserAPITest(t *testing.T) (*Handler, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	testutil.OpenDB(t, filepath.Join(t.TempDir(), "master.db"))
	if err := model.AutoMigrate(model.DB, model.CenterModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	seedPermFixture(t)
	bootstrapPath := filepath.Join(t.TempDir(), auth.BootstrapFileName)
	cfg := &config.Config{}
	cfg.Keys.SecureKey = apiSecureKey
	cfg.Keys.SessionKey = apiSecureKey
	return &Handler{
		Cfg:           cfg,
		Tokens:        auth.New(apiSecureKey, auth.NewSessionStore()),
		Logf:          func(path, msg string) { model.SystemLog(path, msg) },
		BootstrapFile: bootstrapPath,
	}, bootstrapPath
}

// userResp 是用户接口的通用响应。
type userResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		InitialPassword string `json:"initial_password"`
	} `json:"data"`
}

// callUser 调一次用户接口，返回解析后的响应。
func callUser(t *testing.T, h *Handler, method, path string, body any, role, username string) userResp {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, path, reader)
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("role", role)
	c.Set("username", username)
	switch {
	case strings.HasSuffix(path, "/user/add"):
		h.UserAdd(c)
	case strings.HasSuffix(path, "/user/modpwd"):
		h.UserModPwd(c)
	case strings.HasSuffix(path, "/user/reset"):
		h.UserResetPwd(c)
	default:
		t.Fatalf("未预期的接口路径：%s", path)
	}
	var resp userResp
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return resp
}

// TestUserAddReturnsInitialPassword 断言新增用户返回一次性初始口令。
func TestUserAddReturnsInitialPassword(t *testing.T) {
	h, _ := setupUserAPITest(t)

	resp := callUser(t, h, "POST", "/api/v1/user/add", map[string]string{
		"username": "newuser1", "role": "operator",
	}, "admin", "admin")
	if resp.Code != 200 {
		t.Fatalf("添加用户应成功：code=%d msg=%s", resp.Code, resp.Message)
	}
	if resp.Data.InitialPassword == "" {
		t.Fatal("响应里没有初始口令")
	}
	if auth.ValidatePassword(resp.Data.InitialPassword, "newuser1") != nil {
		t.Fatalf("初始口令不合规：%q", resp.Data.InitialPassword)
	}
	// 该口令能用于登录比对。
	user, err := model.FindUser("newuser1")
	if err != nil || user == nil {
		t.Fatalf("账号未落库：%v", err)
	}
	if !auth.VerifyPassword(user.Password, resp.Data.InitialPassword, apiSecureKey) {
		t.Fatal("落库口令与返回的初始口令不一致")
	}
}

// TestUserAddRejectsWeakPassword 断言弱口令被拒且不落库。
func TestUserAddRejectsWeakPassword(t *testing.T) {
	h, _ := setupUserAPITest(t)

	for _, weak := range []string{"12306.com", "short"} {
		resp := callUser(t, h, "POST", "/api/v1/user/add", map[string]string{
			"username": "newuser1", "role": "operator", "password": weak,
		}, "admin", "admin")
		if resp.Code == 200 {
			t.Fatalf("弱口令 %q 应被拒绝", weak)
		}
		if !strings.Contains(resp.Message, "不合规") {
			t.Fatalf("错误信息 = %q，期望包含“不合规”", resp.Message)
		}
		if user, _ := model.FindUser("newuser1"); user != nil {
			t.Fatalf("弱口令 %q 不应留下账号", weak)
		}
	}
}

// TestUserResetPwdReturnsNewPassword 断言重置口令返回新口令且旧口令失效。
func TestUserResetPwdReturnsNewPassword(t *testing.T) {
	h, _ := setupUserAPITest(t)

	if _, err := model.EnsureAdminUser(apiSecureKey, "Vb7kQ2mZr9xW"); err != nil {
		t.Fatalf("造账号失败：%v", err)
	}
	target := model.UserInfoDb{
		Id: "uid-reset1", Username: "resetuser1", Rolename: "operator",
		Password: crypto.AESEncrypt("OldPass12345", apiSecureKey),
	}
	if err := model.DB.Create(&target).Error; err != nil {
		t.Fatalf("造账号失败：%v", err)
	}
	// 给目标账号签发一个会话，重置后必须一起作废。
	token := h.Tokens.Create("resetuser1", "operator")
	if token == "" {
		t.Fatal("签发令牌失败")
	}

	resp := callUser(t, h, "POST", "/api/v1/user/reset", map[string]string{
		"id": "uid-reset1",
	}, "admin", "admin")
	if resp.Code != 200 {
		t.Fatalf("重置口令应成功：code=%d msg=%s", resp.Code, resp.Message)
	}
	if resp.Data.InitialPassword == "" {
		t.Fatal("响应里没有新口令")
	}
	if resp.Data.InitialPassword == "OldPass12345" {
		t.Fatal("新口令不应与旧口令相同")
	}
	user, _ := model.FindUser("resetuser1")
	if !auth.VerifyPassword(user.Password, resp.Data.InitialPassword, apiSecureKey) {
		t.Fatal("落库口令与返回的新口令不一致")
	}
	if _, _, ok := h.Tokens.Verify(token); ok {
		t.Fatal("重置口令后旧会话仍然有效")
	}

	// 审计日志里不能出现口令明文。
	var logs []model.UserOptLog
	if err := model.DB.Where("action=?", model.AuditActionUserReset).Find(&logs).Error; err != nil {
		t.Fatalf("读审计日志失败：%v", err)
	}
	if len(logs) == 0 {
		t.Fatal("重置口令没有写审计")
	}
	for _, l := range logs {
		if strings.Contains(l.Content, resp.Data.InitialPassword) ||
			strings.Contains(l.Message, resp.Data.InitialPassword) {
			t.Fatal("审计日志里出现了口令明文")
		}
	}
}

// TestUserModPwdRejectsWeakPassword 断言弱口令被拒且旧口令仍可用。
func TestUserModPwdRejectsWeakPassword(t *testing.T) {
	h, bootstrapPath := setupUserAPITest(t)

	if _, err := model.EnsureAdminUser(apiSecureKey, "Vb7kQ2mZr9xW"); err != nil {
		t.Fatalf("造账号失败：%v", err)
	}
	resp := callUser(t, h, "POST", "/api/v1/user/modpwd", map[string]string{
		"oldpwd": "Vb7kQ2mZr9xW", "newpwd": "12306.com",
	}, "user", "admin")
	if resp.Code == 200 {
		t.Fatal("弱口令应被拒绝")
	}
	if !strings.Contains(resp.Message, "不合规") {
		t.Fatalf("错误信息 = %q，期望包含“不合规”", resp.Message)
	}
	user, _ := model.FindUser("admin")
	if !auth.VerifyPassword(user.Password, "Vb7kQ2mZr9xW", apiSecureKey) {
		t.Fatal("弱口令被拒时不应改动已存储的口令")
	}
	// 引导文件也不该被动过。
	if _, err := os.Stat(bootstrapPath); !os.IsNotExist(err) {
		t.Fatal("弱口令被拒时不应写引导文件")
	}
}

// TestUserModPwdRejectsWrongOldPassword 断言原口令不对时拒绝改密。
//
// 只拿到会话令牌的人不该能把账号口令改掉——改了就等于长期占住账号。
func TestUserModPwdRejectsWrongOldPassword(t *testing.T) {
	h, _ := setupUserAPITest(t)

	if _, err := model.EnsureAdminUser(apiSecureKey, "Vb7kQ2mZr9xW"); err != nil {
		t.Fatalf("造账号失败：%v", err)
	}
	resp := callUser(t, h, "POST", "/api/v1/user/modpwd", map[string]string{
		"oldpwd": "WrongPass123", "newpwd": "NewPass98765",
	}, "user", "admin")
	if resp.Code == 200 {
		t.Fatal("原口令错误时不应改密成功")
	}
	if !strings.Contains(resp.Message, "原口令") {
		t.Fatalf("错误信息 = %q，期望包含“原口令”", resp.Message)
	}
	user, _ := model.FindUser("admin")
	if !auth.VerifyPassword(user.Password, "Vb7kQ2mZr9xW", apiSecureKey) {
		t.Fatal("原口令错误时不应改动已存储的口令")
	}
}

// TestUserModPwdRemovesBootstrapEntry 断言改密成功后引导文件条目被删。
func TestUserModPwdRemovesBootstrapEntry(t *testing.T) {
	h, bootstrapPath := setupUserAPITest(t)

	if _, err := model.EnsureAdminUser(apiSecureKey, "Vb7kQ2mZr9xW"); err != nil {
		t.Fatalf("造账号失败：%v", err)
	}
	if err := auth.WriteBootstrapEntries(bootstrapPath, []auth.BootstrapEntry{
		{Username: "admin", Password: "Vb7kQ2mZr9xW"},
		{Username: "operator1", Password: "Another9Pass"},
	}); err != nil {
		t.Fatalf("写引导文件失败：%v", err)
	}

	resp := callUser(t, h, "POST", "/api/v1/user/modpwd", map[string]string{
		"oldpwd": "Vb7kQ2mZr9xW", "newpwd": "NewPass98765",
	}, "user", "admin")
	if resp.Code != 200 {
		t.Fatalf("改密应成功：code=%d msg=%s", resp.Code, resp.Message)
	}
	user, _ := model.FindUser("admin")
	if !auth.VerifyPassword(user.Password, "NewPass98765", apiSecureKey) {
		t.Fatal("口令未更新")
	}
	entries, err := auth.ReadBootstrapEntries(bootstrapPath)
	if err != nil {
		t.Fatalf("读引导文件失败：%v", err)
	}
	if len(entries) != 1 || entries[0].Username != "operator1" {
		t.Fatalf("改密后引导文件条目不正确：%+v", entries)
	}
}
