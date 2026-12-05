package master

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/api"
	"xuantong/internal/master/registry"
	"xuantong/internal/testutil"
	"xuantong/pkg/auth"
	"xuantong/pkg/config"
	"xuantong/pkg/model"
)

// consoleAuthSecKey 是测试用的接入密钥加密密钥。
const consoleAuthSecKey = "0123456789abcdef"

// consoleAuthSessionKey 是测试用的登录令牌加密密钥，必须恰好 16 位
// （crypto.AESEncrypt 对非 16 位密钥直接返回空串，令牌会被签发为空）。
const consoleAuthSessionKey = "sessionkey123456"

// TestConsoleRoutesCarrySessionMiddleware 回归测试：挂在 v1 分组下的受保护路由
// 必须带上会话中间件。
//
// v1 分组只挂了审计中间件，若某条 permPost 路由直接挂在 v1 上（而不是带
// tokens.Middleware 的子分组），PermGuard 就取不到登录身份，任何账号——包括
// admin——都会被判成「权限不足」。
func TestConsoleRoutesCarrySessionMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)

	testutil.OpenDB(t, filepath.Join(t.TempDir(), "master.db"))
	if err := model.AutoMigrate(model.DB, model.CenterModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	if model.Init_db() {
		t.Fatalf("初始化内置角色失败")
	}
	if _, err := model.EnsureAdminUser(consoleAuthSecKey, "Vb7kQ2mZr9xW"); err != nil {
		t.Fatalf("造管理员账号失败：%v", err)
	}

	tokens := auth.New(consoleAuthSessionKey, auth.NewSessionStore())
	h := api.NewHandler(&config.Config{}, registry.New(consoleAuthSecKey), tokens,
		func(path, msg string) { model.SystemLog(path, msg) })

	app := gin.New()
	registerConsole(app, h, tokens)

	adminToken := tokens.Create("admin", "admin")

	// 这些路由历史上被直接挂在 v1 上（无会话中间件），导致任何账号都收不到。
	paths := []string{"/api/v1/getsyslog", "/api/v1/c2/filegrant"}

	for _, path := range paths {
		// 1) 带合法令牌：admin 必须能进（不是「未认证」也不是「权限不足」）
		req := httptest.NewRequest("POST", path, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", adminToken)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		var resp struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("%s 响应不是 JSON：%s", path, w.Body.String())
		}
		if resp.Code == 401 {
			t.Fatalf("%s 挂着合法 admin 令牌却报「未认证」——该路由缺少会话中间件", path)
		}
		if resp.Code == 403 {
			t.Fatalf("%s 挂着 admin 令牌却报「权限不足」——该路由缺少会话中间件或权限声明有误：%s", path, resp.Message)
		}

		// 2) 不带令牌：必须是 401（未认证），而不是 403
		req2 := httptest.NewRequest("POST", path, strings.NewReader("{}"))
		req2.Header.Set("Content-Type", "application/json")
		w2 := httptest.NewRecorder()
		app.ServeHTTP(w2, req2)

		var resp2 struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(w2.Body.Bytes(), &resp2); err != nil {
			t.Fatalf("%s 未认证响应不是 JSON：%s", path, w2.Body.String())
		}
		if resp2.Code != 401 {
			t.Fatalf("%s 未认证时应返回 401，实际 code=%d message=%q", path, resp2.Code, resp2.Message)
		}
	}
}
