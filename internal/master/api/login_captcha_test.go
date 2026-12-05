package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/registry"
	"xuantong/internal/testutil"
	"xuantong/pkg/auth"
	"xuantong/pkg/config"
	"xuantong/pkg/model"
)

// loginCaptchaAdminPassword 是 seedPermFixture 给内置 admin 落的口令。
const loginCaptchaAdminPassword = "Vb7kQ2mZr9xW"

// loginCaptchaResp 是登录接口响应（只解析本组用例关心的字段）。
type loginCaptchaResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Token           string `json:"token"`
		CaptchaRequired bool   `json:"captcha_required"`
	} `json:"data"`
}

// captchaIssueResp 是验证码签发接口响应。
type captchaIssueResp struct {
	Code int `json:"code"`
	Data struct {
		CaptchaID string `json:"captcha_id"`
		Image     string `json:"image"`
		ExpiresIn int    `json:"expires_in"`
	} `json:"data"`
}

// setupLoginCaptchaTest 准备带真实用户库的登录测试环境（生产同款 Handler 装配）。
func setupLoginCaptchaTest(t *testing.T) (*Handler, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	testutil.OpenDB(t, filepath.Join(t.TempDir(), "master.db"))
	if err := model.AutoMigrate(model.DB, model.CenterModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	seedPermFixture(t)

	cfg := &config.Config{}
	cfg.Keys.SecureKey = apiSecureKey
	cfg.Keys.SessionKey = apiSecureKey
	h := NewHandler(cfg, registry.New(apiSecureKey),
		auth.New(apiSecureKey, auth.NewSessionStore()),
		func(path, msg string) { model.SystemLog(path, msg) })

	router := gin.New()
	router.POST("/api/v1/login", h.Login)
	router.POST("/api/v1/login/captcha", h.LoginCaptcha)
	return h, router
}

// postLoginCaptchaJSON 向路由发一次 JSON POST，返回响应记录器。
func postLoginCaptchaJSON(t *testing.T, router *gin.Engine, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatalf("序列化请求体失败：%v", err)
		}
	}
	req := httptest.NewRequest("POST", path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

// doLoginCaptcha 发一次登录请求并解析业务响应。
func doLogin(t *testing.T, router *gin.Engine, body map[string]any) loginCaptchaResp {
	t.Helper()
	rec := postLoginCaptchaJSON(t, router, "/api/v1/login", body)
	var resp loginCaptchaResp
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("登录响应不是 JSON：%s", rec.Body.String())
	}
	if rec.Code != 200 {
		t.Fatalf("登录接口 HTTP 状态 = %d，期望 200（业务码在响应体里）", rec.Code)
	}
	return resp
}

// TestLoginCaptchaIssue 断言签发接口返回可解码的 PNG data URI、固定尺寸与不可缓存头。
func TestLoginCaptchaIssue(t *testing.T) {
	_, router := setupLoginCaptchaTest(t)

	rec := postLoginCaptchaJSON(t, router, "/api/v1/login/captcha", nil)
	if ct := rec.Header().Get("Cache-Control"); !strings.Contains(ct, "no-store") {
		t.Fatalf("Cache-Control = %q，期望包含 no-store", ct)
	}
	var resp captchaIssueResp
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("签发响应不是 JSON：%s", rec.Body.String())
	}
	if resp.Code != 200 {
		t.Fatalf("签发业务码 = %d，期望 200", resp.Code)
	}
	if len(resp.Data.CaptchaID) != 32 {
		t.Fatalf("验证码标识长度 = %d，期望 32 位十六进制", len(resp.Data.CaptchaID))
	}
	const prefix = "data:image/png;base64,"
	if !strings.HasPrefix(resp.Data.Image, prefix) {
		t.Fatalf("图片字段不是 PNG data URI：%.40s", resp.Data.Image)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(resp.Data.Image, prefix))
	if err != nil {
		t.Fatalf("图片 base64 解码失败：%v", err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("图片不是合法 PNG：%v", err)
	}
	if img.Bounds().Dx() != 240 || img.Bounds().Dy() != 80 {
		t.Fatalf("图片尺寸 = %dx%d，期望 240x80", img.Bounds().Dx(), img.Bounds().Dy())
	}
	if resp.Data.ExpiresIn != 180 {
		t.Fatalf("有效期 = %d 秒，期望 180", resp.Data.ExpiresIn)
	}
}

// TestLoginCaptchaThresholdFlow 断言完整的「3 次口令错误 -> 强制验证码 -> 验证码
// 通过后才能登录」状态机，并验证错误验证码不计入口令失败次数。
func TestLoginCaptchaThresholdFlow(t *testing.T) {
	h, router := setupLoginCaptchaTest(t)

	// 前两次口令错误：只返回口令错误，不要求验证码。
	// 故意每次换一个上报 ip：验证码计数按用户名聚合，不能被来源字段绕开。
	ips := []string{"", "203.0.113.7", "198.51.100.9"}
	for i := 0; i < auth.CaptchaFailThreshold; i++ {
		resp := doLogin(t, router, map[string]any{
			"username": "admin", "password": "wrong-password", "ip": ips[i],
		})
		if resp.Code != 403 {
			t.Fatalf("第 %d 次口令错误业务码 = %d，期望 403（%s）", i+1, resp.Code, resp.Message)
		}
		if i < auth.CaptchaFailThreshold-1 && resp.Data.CaptchaRequired {
			t.Fatalf("第 %d 次口令错误不应要求验证码", i+1)
		}
		if i == auth.CaptchaFailThreshold-1 && !resp.Data.CaptchaRequired {
			t.Fatalf("第 %d 次口令错误后应提示下一次需要验证码", i+1)
		}
	}

	// 第 4 次：即使口令正确，不带验证码也必须被挡下且不签发令牌。
	resp := doLogin(t, router, map[string]any{
		"username": "admin", "password": loginCaptchaAdminPassword,
	})
	if resp.Code != 428 {
		t.Fatalf("缺验证码时业务码 = %d，期望 428（%s）", resp.Code, resp.Message)
	}
	if !resp.Data.CaptchaRequired {
		t.Fatal("缺验证码的响应应标记 captcha_required")
	}
	if resp.Data.Token != "" {
		t.Fatal("缺验证码时不应签发令牌")
	}

	// 错误验证码：被拒，且不进入口令比对（正确口令同样拿不到令牌）。
	id, _, ok := h.CaptchaStore.Issue("test")
	if !ok {
		t.Fatal("直接签发验证码失败")
	}
	resp = doLogin(t, router, map[string]any{
		"username": "admin", "password": loginCaptchaAdminPassword,
		"captcha_id": id, "captcha_code": "000000",
	})
	if resp.Code != 428 {
		t.Fatalf("错误验证码业务码 = %d，期望 428（%s）", resp.Code, resp.Message)
	}
	if resp.Data.Token != "" {
		t.Fatal("错误验证码时不应签发令牌")
	}

	// 有效验证码 + 错误口令：仍是口令错误，并且继续要求验证码。
	id, code, ok := h.CaptchaStore.Issue("test")
	if !ok {
		t.Fatal("签发验证码失败")
	}
	resp = doLogin(t, router, map[string]any{
		"username": "admin", "password": "wrong-password",
		"captcha_id": id, "captcha_code": code,
	})
	if resp.Code != 403 || !strings.Contains(resp.Message, "用户名或密码错误") {
		t.Fatalf("有效验证码 + 错误口令业务码 = %d / %q，期望 403 用户名或密码错误", resp.Code, resp.Message)
	}
	if !resp.Data.CaptchaRequired {
		t.Fatal("口令错误后应继续要求验证码")
	}

	// 再错两次验证码：如果错误验证码被计入口令失败次数，本用例最后一步会被
	// 5 次冷却拦下——这里专门把它当回归断言。
	for i := 0; i < 2; i++ {
		id, _, ok := h.CaptchaStore.Issue("test")
		if !ok {
			t.Fatal("签发验证码失败")
		}
		attempt := doLogin(t, router, map[string]any{
			"username": "admin", "password": loginCaptchaAdminPassword,
			"captcha_id": id, "captcha_code": "000000",
		})
		if attempt.Code != 428 {
			t.Fatalf("错误验证码业务码 = %d，期望 428", attempt.Code)
		}
	}

	// 有效验证码 + 正确口令：登录成功并签发令牌。
	id, code, ok = h.CaptchaStore.Issue("test")
	if !ok {
		t.Fatal("签发验证码失败")
	}
	resp = doLogin(t, router, map[string]any{
		"username": "admin", "password": loginCaptchaAdminPassword,
		"captcha_id": id, "captcha_code": code,
	})
	if resp.Code != 200 || resp.Data.Token == "" {
		t.Fatalf("正确验证码 + 正确口令业务码 = %d，期望 200 且带令牌（%s）", resp.Code, resp.Message)
	}
	if resp.Data.CaptchaRequired {
		t.Fatal("登录成功的响应不应再标记需要验证码")
	}

	// 登录成功清零闸门：紧接着一次口令错误回到「不要求验证码」的初始态。
	resp = doLogin(t, router, map[string]any{
		"username": "admin", "password": "wrong-password",
	})
	if resp.Code != 403 || resp.Data.CaptchaRequired {
		t.Fatalf("成功后首次口令错误业务码 = %d / captcha_required=%v，期望 403 且不要求验证码",
			resp.Code, resp.Data.CaptchaRequired)
	}
}

// TestLoginCaptchaAnonymousUser 断言不存在的用户名触发同样的验证码要求，不暴露
// 账号是否存在。
func TestLoginCaptchaAnonymousUser(t *testing.T) {
	_, router := setupLoginCaptchaTest(t)

	for i := 0; i < auth.CaptchaFailThreshold; i++ {
		resp := doLogin(t, router, map[string]any{
			"username": "ghost-user", "password": "some-password",
		})
		if resp.Code != 403 {
			t.Fatalf("不存在的用户名第 %d 次口令失败业务码 = %d，期望 403", i+1, resp.Code)
		}
		if i == auth.CaptchaFailThreshold-1 && !resp.Data.CaptchaRequired {
			t.Fatal("不存在的用户名同样应进入验证码要求")
		}
	}
	resp := doLogin(t, router, map[string]any{
		"username": "ghost-user", "password": "some-password",
	})
	if resp.Code != 428 || !resp.Data.CaptchaRequired {
		t.Fatalf("不存在的用户名缺验证码业务码 = %d，期望 428", resp.Code)
	}
}

// TestLoginCaptchaIssueRateLimit 断言签发接口按来源限流且拒绝时不生成图片。
func TestLoginCaptchaIssueRateLimit(t *testing.T) {
	_, router := setupLoginCaptchaTest(t)

	success := 0
	for i := 0; i < 10; i++ {
		rec := postLoginCaptchaJSON(t, router, "/api/v1/login/captcha", nil)
		var resp captchaIssueResp
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("签发响应不是 JSON：%s", rec.Body.String())
		}
		if resp.Code == 200 {
			success++
			continue
		}
		if resp.Code != 429 {
			t.Fatalf("被限流的签发应返回 429，实际 %d（第 %d 次）", resp.Code, i+1)
		}
		break
	}
	if success < 1 {
		t.Fatal("首次签发不应被限流")
	}
	if success > 6 {
		t.Fatalf("签发限流未生效：成功 %d 次，突发额度应为 6", success)
	}
}

// TestLoginCaptchaUnknownCharacterRejected 断言字形表之外的答案无法渲染（防御性）。
func TestLoginCaptchaUnknownCharacterRejected(t *testing.T) {
	h, _ := setupLoginCaptchaTest(t)
	if _, _, ok := h.CaptchaStore.Issue("test"); !ok {
		t.Fatal("签发验证码失败")
	}
	// 直接用错误答案校验：命令行在字符集之外，不应误判通过。
	id, _, _ := h.CaptchaStore.Issue("test")
	if h.CaptchaStore.Verify(id, "IIIIII") {
		t.Fatal("字符集之外的答案不应校验通过")
	}
}
