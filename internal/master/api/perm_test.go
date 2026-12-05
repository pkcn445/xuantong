package api

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/internal/testutil"
	"xuantong/pkg/auth"
	"xuantong/pkg/config"
	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
	"xuantong/pkg/perm"
)

// seedPermFixture 落库内置角色与两个测试账号：
//
//   - admin：内置管理员角色，持有全部权限点；
//   - operator1：内置操作员角色，只有查看档与操作档，没有危险操作档。
//
// 权限判定要读真实数据（账号 → 角色 → 权限集），所以凡是调用带权限判定的
// handler 的测试都要先过这道fixture。
func seedPermFixture(t *testing.T) {
	t.Helper()
	if model.Init_db() {
		t.Fatalf("初始化内置角色失败")
	}
	if _, err := model.EnsureAdminUser(apiSecureKey, "Vb7kQ2mZr9xW"); err != nil {
		t.Fatalf("造管理员账号失败：%v", err)
	}
	for name, id := range map[string]string{"operator1": "uid-operator1", "tester": "uid-tester"} {
		if user, _ := model.FindUser(name); user != nil {
			continue
		}
		op := model.UserInfoDb{
			Id: id, Username: name, Rolename: perm.RoleOperator,
			Password: crypto.AESEncrypt("Operator12345", apiSecureKey),
		}
		if err := model.DB.Create(&op).Error; err != nil {
			t.Fatalf("造操作员账号 %s 失败：%v", name, err)
		}
	}
	// observer 账号：只有各模块的 view 档，不含任何 op 档。
	// 用于验证「缺权限的调用方被拒且不触发下游调用」。
	if user, _ := model.FindUser("observer1"); user == nil {
		obs := model.UserInfoDb{
			Id: "uid-observer1", Username: "observer1", Rolename: perm.RoleObserver,
			Password: crypto.AESEncrypt("Observer12345", apiSecureKey),
		}
		if err := model.DB.Create(&obs).Error; err != nil {
			t.Fatalf("造观察员账号失败：%v", err)
		}
	}
}

// testUserOfRole 把测试里的角色名映射到 fixture 里落库的账号：
// admin → admin（全部权限点），其余 → operator1（只有查看档与操作档）。
//
// 权限判定读的是账号当前角色的权限集，不再看令牌里的角色字符串，因此测试里
// 必须同时给出对应的账号。
func testUserOfRole(role string) string {
	if role == "admin" {
		return "admin"
	}
	return "operator1"
}

// setupPermTest 准备权限测试环境（独立库 + 会话存储）。
func setupPermTest(t *testing.T) *Handler {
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
	return &Handler{
		Cfg:    cfg,
		Tokens: auth.New(apiSecureKey, auth.NewSessionStore()),
		Logf:   func(path, msg string) { model.SystemLog(path, msg) },
	}
}

// TestPermCatalog 校验权限点目录的数量、唯一性与完整性。
func TestPermCatalog(t *testing.T) {
	catalog := PermCatalog()
	if len(catalog) == 0 {
		t.Fatal("权限点目录为空")
	}
	seen := map[string]bool{}
	total := 0
	for _, m := range catalog {
		if m.Key == "" || m.Name == "" {
			t.Fatalf("模块元数据不完整：%+v", m)
		}
		if len(m.Points) == 0 {
			t.Fatalf("模块 %s 没有权限点", m.Key)
		}
		for _, p := range m.Points {
			if seen[p.Key] {
				t.Fatalf("权限点重复：%s", p.Key)
			}
			seen[p.Key] = true
			if p.Name == "" || p.Tier == "" || p.Module != m.Key {
				t.Fatalf("权限点元数据不完整：%+v", p)
			}
			if p.Key != m.Key+":"+p.Tier {
				t.Fatalf("权限点标识与模块/档位不符：%s", p.Key)
			}
			total++
		}
	}
	if total != len(perm.PointKeys()) {
		t.Fatalf("目录权限点数 %d 与 PointKeys 长度 %d 不一致", total, len(perm.PointKeys()))
	}
	// 关键权限点必须存在：路由声明与直传矩阵都依赖它们。
	for _, key := range []string{
		perm.KeyDashboardView, perm.KeyWorkerView, perm.KeyWorkerOp, perm.KeyWorkerDanger,
		perm.KeyHostView, perm.KeyHostOp, perm.KeyHostDanger,
		perm.KeyImplantView, perm.KeyImplantOp, perm.KeyImplantDanger,
		perm.KeyFileView, perm.KeyFileOp, perm.KeyFileDanger,
		perm.KeyProxyView, perm.KeyProxyOp, perm.KeyProxyDanger,
		perm.KeyLogView, perm.KeyLogDanger, perm.KeyUserManage, perm.KeyRoleManage,
	} {
		if !perm.Has(key) {
			t.Fatalf("权限点目录缺少 %s", key)
		}
	}
}

// TestPermResolve 覆盖内置角色、自定义角色、角色缺失与缓存失效。
func TestPermResolve(t *testing.T) {
	h := setupPermTest(t)

	// 内置管理员：全量权限点。
	adminPerms := h.permKeysOf("admin")
	if len(adminPerms) != len(perm.PointKeys()) {
		t.Fatalf("管理员应持有全部权限点，实际 %d/%d", len(adminPerms), len(perm.PointKeys()))
	}

	// 内置操作员：查看档 + 操作档，没有危险操作档与两个管理档。
	opPerms := h.permKeysOf("operator1")
	opSet := map[string]bool{}
	for _, k := range opPerms {
		opSet[k] = true
	}
	if !opSet[perm.KeyHostOp] || !opSet[perm.KeyFileOp] {
		t.Fatalf("操作员应持有查看档与操作档权限：%v", opPerms)
	}
	for _, k := range []string{perm.KeyHostDanger, perm.KeyFileDanger, perm.KeyImplantDanger,
		perm.KeyWorkerDanger, perm.KeyProxyDanger, perm.KeyLogDanger,
		perm.KeyUserManage, perm.KeyRoleManage} {
		if opSet[k] {
			t.Fatalf("操作员不应持有危险操作档权限：%s", k)
		}
	}

	// 自定义角色：权限集按记录解析。
	custom := model.UserRoleDb{
		Rolename: "viewer", Description: "只读主机",
		Permissions: perm.EncodePermissions([]string{perm.KeyHostView}),
	}
	if err := model.CreateRole(&custom); err != nil {
		t.Fatalf("造自定义角色失败：%v", err)
	}
	if err := model.DB.Model(&model.UserInfoDb{}).Where("username=?", "viewer1").
		Create(&model.UserInfoDb{Id: "uid-viewer1", Username: "viewer1", Rolename: "viewer"}).Error; err != nil {
		t.Fatalf("造账号失败：%v", err)
	}
	viewerPerms := h.permKeysOf("viewer1")
	if len(viewerPerms) != 1 || viewerPerms[0] != perm.KeyHostView {
		t.Fatalf("自定义角色权限集解析错误：%v", viewerPerms)
	}

	// 角色缺失：按最小权限处理（空集），不回落成高权限。
	if err := model.DB.Model(&model.UserInfoDb{}).Where("username=?", "ghost").
		Create(&model.UserInfoDb{Id: "uid-ghost", Username: "ghost", Rolename: "no-such-role"}).Error; err != nil {
		t.Fatalf("造账号失败：%v", err)
	}
	if got := h.permKeysOf("ghost"); len(got) != 0 {
		t.Fatalf("角色缺失应解析为空权限集：%v", got)
	}

	// 缓存失效：改了角色的权限集后，下一次解析即生效。
	if err := model.UpdateRolePermissions("viewer", perm.EncodePermissions(
		[]string{perm.KeyHostView, perm.KeyHostOp}), ""); err != nil {
		t.Fatalf("改权限失败：%v", err)
	}
	if got := h.permKeysOf("viewer1"); len(got) != 1 {
		t.Fatalf("缓存未失效，仍是旧权限集：%v", got)
	}
	h.perms.invalidate("viewer")
	if got := h.permKeysOf("viewer1"); len(got) != 2 {
		t.Fatalf("缓存失效后应解析到新权限集：%v", got)
	}
}

// TestPermMiddleware 覆盖权限中间件的通过、403 与 401 三条路径。
func TestPermMiddleware(t *testing.T) {
	h := setupPermTest(t)

	// 用一个替身中间件模拟鉴权：把用户名写进上下文。
	engine := gin.New()
	engine.POST("/api/v1/c2/cmd", func(c *gin.Context) {
		c.Set("username", c.GetHeader("X-Test-User"))
		c.Next()
	}, h.PermGuard(PermHostDanger), func(c *gin.Context) {
		c.JSON(200, gin.H{"code": 200, "message": "ok"})
	})

	call := func(user string) (int, string) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/v1/c2/cmd", nil)
		if user != "" {
			req.Header.Set("X-Test-User", user)
		}
		engine.ServeHTTP(w, req)
		var resp struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &resp)
		return resp.Code, resp.Message
	}

	if code, msg := call("admin"); code != 200 {
		t.Fatalf("有权限时应放行：code=%d msg=%s", code, msg)
	}
	if code, msg := call("operator1"); code != 403 {
		t.Fatalf("无权限时应返回 403：code=%d msg=%s", code, msg)
	}
	if code, _ := call(""); code != 403 {
		t.Fatalf("未认证不应通过权限判定：code=%d", code)
	}

	// 未认证请求由鉴权中间件返回 401，权限中间件不介入。
	authEngine := gin.New()
	authEngine.POST("/api/v1/c2/cmd", h.Tokens.Middleware, h.PermGuard(PermHostDanger),
		func(c *gin.Context) { c.JSON(200, gin.H{"code": 200}) })
	w := httptest.NewRecorder()
	authEngine.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/c2/cmd", nil))
	var resp struct {
		Code int `json:"code"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Code != 401 {
		t.Fatalf("未认证请求应返回 401：code=%d", resp.Code)
	}
}

// TestPermRouteAudit 覆盖启动期自检的两种失败情形。
func TestPermRouteAudit(t *testing.T) {
	saved := permRules
	defer func() { permRules = saved }()

	// 1) 受保护路由没有声明权限点。
	permRules = map[string]string{"/api/v1/c2/cmd": PermHostOp}
	engine := gin.New()
	engine.POST("/api/v1/c2/cmd", func(c *gin.Context) {})
	engine.POST("/api/v1/c2/pty", func(c *gin.Context) {})
	err := AuditPermRoutes(engine.Routes())
	if err == nil {
		t.Fatal("缺少权限声明时应报错")
	}

	// 2) 声明了目录中不存在的权限点。
	permRules = map[string]string{"/api/v1/c2/cmd": "host:super", "/api/v1/c2/pty": PermHostOp}
	if err := AuditPermRoutes(engine.Routes()); err == nil {
		t.Fatal("未知权限点应报错")
	}

	// 3) 全部声明齐备时自检通过；豁免路由不要求声明。
	permRules = map[string]string{"/api/v1/c2/cmd": PermHostOp, "/api/v1/c2/pty": PermHostOp}
	engine2 := gin.New()
	engine2.POST("/api/v1/login", func(c *gin.Context) {})
	engine2.POST("/api/v1/c2/cmd", func(c *gin.Context) {})
	engine2.POST("/api/v1/c2/pty", func(c *gin.Context) {})
	if err := AuditPermRoutes(engine2.Routes()); err != nil {
		t.Fatalf("声明齐备时应通过自检：%v", err)
	}
}
