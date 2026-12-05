package api

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/internal/testutil"
	"xuantong/pkg/config"
	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
)

// doJSON 发起一次 JSON 请求并返回 HTTP 状态码与响应体。
func doJSON(r *gin.Engine, method, path, body string) (int, string) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code, w.Body.String()
}

// setupAuditTest 初始化测试库与 Handler。
func setupAuditTest(t *testing.T) *Handler {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db := testutil.OpenDB(t, filepath.Join(t.TempDir(), "master.db"))
	if err := model.AutoMigrate(db, model.CenterModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	seedPermFixture(t)
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return &Handler{}
}

// auditEngine 构造带鉴权用户名与审计中间件的测试引擎。
// 返回根引擎与 /api/v1 组：测试路由必须注册在组上，才会带上组中间件。
func auditEngine(h *Handler) (*gin.Engine, *gin.RouterGroup) {
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("username", "tester")
		c.Set("role", "admin")
	})
	v1 := r.Group("/api/v1")
	v1.Use(h.AuditMiddleware())
	return r, v1
}

// TestAuditKillProcessRule 断言 killproc 命中 proc_kill 规则，getproc 为只读不审计。
func TestAuditKillProcessRule(t *testing.T) {
	rule, ok := auditRules["/api/v1/c2/killproc"]
	if !ok {
		t.Fatal("缺少 /api/v1/c2/killproc 审计规则")
	}
	if action := rule.Action(map[string]any{"pid": "4321"}, nil); action != model.AuditActionProcKill {
		t.Fatalf("killproc action = %q", action)
	}
	if _, _, content := rule.Describe(map[string]any{"id": "host-1", "pid": "4321"}, nil); content != "PID 4321" {
		t.Fatalf("killproc content = %q", content)
	}
	if _, ok := auditRules["/api/v1/c2/getproc"]; ok {
		t.Fatal("getproc 是只读查询，不应配置审计规则")
	}
}

// TestAuditCloneProcessRule 断言克隆命中 clone_process 规则，且只记 PID、
// 不回显数据面路由、一次性 token 与载荷摘要。
func TestAuditCloneProcessRule(t *testing.T) {
	for _, path := range []string{"/api/v1/c2/clone", "/api/v1/c2/fakeproc"} {
		rule, ok := auditRules[path]
		if !ok {
			t.Fatalf("缺少 %s 审计规则", path)
		}
		if action := rule.Action(map[string]any{"pid": "4321"}, nil); action != model.AuditActionCloneProcess {
			t.Fatalf("%s action = %q", path, action)
		}
		_, _, content := rule.Describe(map[string]any{"id": "host-1", "pid": "4321"}, nil)
		if content != "PID 4321" {
			t.Fatalf("%s content = %q", path, content)
		}
		for _, secret := range []string{"/c2/route", "TOKEN_0XA3", "deadbeef"} {
			if strings.Contains(content, secret) {
				t.Fatalf("%s 审计泄露 %q: %q", path, secret, content)
			}
		}
	}
}

// TestAuditMiddlewareLogsCommandAndKeepsBody 断言命令审计落库、请求体可绑定、响应不被吞。
func TestAuditMiddlewareLogsCommandAndKeepsBody(t *testing.T) {
	h := setupAuditTest(t)
	r, v1 := auditEngine(h)
	v1.POST("/c2/cmd", func(c *gin.Context) {
		var p struct {
			Id  string `json:"id"`
			CMD string `json:"cmd"`
		}
		if err := c.ShouldBindJSON(&p); err != nil || p.Id != "host-1" || p.CMD != "whoami" {
			c.JSON(200, gin.H{"code": 400, "message": "bind failed"})
			return
		}
		c.JSON(200, gin.H{"code": 200, "message": "下达任务成功"})
	})

	code, body := doJSON(r, "POST", "/api/v1/c2/cmd", `{"id":"host-1","cmd":"whoami"}`)
	if code != 200 || !strings.Contains(body, "下达任务成功") {
		t.Fatalf("响应异常：code=%d body=%s", code, body)
	}

	page, err := model.QueryAuditLogs(model.AuditQuery{})
	if err != nil || page.Total != 1 {
		t.Fatalf("审计落库异常：total=%d err=%v", page.Total, err)
	}
	row := page.Items[0]
	if row.Username != "tester" || row.Action != model.AuditActionCmd ||
		row.TargetType != "host" || row.TargetId != "host-1" ||
		row.Content != "whoami" || row.Result != "true" || row.Message != "下达任务成功" {
		t.Fatalf("审计字段不符：%+v", row)
	}
	if row.UserOptLogTime <= 0 {
		t.Fatalf("审计时间未记录：%+v", row)
	}
}

// TestAuditMiddlewareSkipsReadOnlyAndAnonymous 断言只读路由与无用户名请求不落库。
func TestAuditMiddlewareSkipsReadOnlyAndAnonymous(t *testing.T) {
	h := setupAuditTest(t)
	r, v1 := auditEngine(h)
	v1.POST("/c2/gethostinfo", func(c *gin.Context) {
		c.JSON(200, gin.H{"code": 200, "message": "ok"})
	})
	doJSON(r, "POST", "/api/v1/c2/gethostinfo", `{}`)

	r2 := gin.New()
	v2 := r2.Group("/api/v1")
	v2.Use(h.AuditMiddleware())
	v2.POST("/c2/cmd", func(c *gin.Context) { c.JSON(200, gin.H{"code": 200}) })
	doJSON(r2, "POST", "/api/v1/c2/cmd", `{"id":"host-1","cmd":"whoami"}`)

	page, err := model.QueryAuditLogs(model.AuditQuery{})
	if err != nil {
		t.Fatalf("查询失败：%v", err)
	}
	if page.Total != 0 {
		t.Fatalf("只读/匿名请求不应落库，实际 %d 条：%+v", page.Total, page.Items)
	}
}

// TestAuditMiddlewareRedactsWorkerKey 断言添加节点日志不包含 16 位接入密钥。
func TestAuditMiddlewareRedactsWorkerKey(t *testing.T) {
	h := setupAuditTest(t)
	r, v1 := auditEngine(h)
	v1.POST("/c2/worker/add", func(c *gin.Context) {
		c.JSON(200, gin.H{"code": 200, "message": "添加成功", "data": gin.H{"name": "node-a"}})
	})
	key := "0123456789abcdef"
	doJSON(r, "POST", "/api/v1/c2/worker/add",
		`{"ip":"10.0.0.5","port":7910,"key":"`+key+`","remark":"主力"}`)

	page, _ := model.QueryAuditLogs(model.AuditQuery{})
	if page.Total != 1 {
		t.Fatalf("应落一条节点审计，实际 %d", page.Total)
	}
	row := page.Items[0]
	if row.Action != model.AuditActionWorkerAdd || row.TargetId != "10.0.0.5:7910" || row.TargetName != "node-a" {
		t.Fatalf("节点审计字段不符：%+v", row)
	}
	all := row.Content + row.TargetId + row.TargetName + row.Message
	if strings.Contains(all, key) {
		t.Fatalf("审计日志泄露接入密钥：%+v", row)
	}
}

// TestAuditMiddlewareFileGrantDirection 断言上下行凭证使用不同动作与脱敏详情。
func TestAuditMiddlewareFileGrantDirection(t *testing.T) {
	h := setupAuditTest(t)
	r, v1 := auditEngine(h)
	v1.POST("/c2/filegrant", func(c *gin.Context) { c.JSON(200, gin.H{"code": 200, "message": "授权成功"}) })

	doJSON(r, "POST", "/api/v1/c2/filegrant", `{"kind":"file","direction":"push","filename":"a.txt"}`)
	doJSON(r, "POST", "/api/v1/c2/filegrant", `{"kind":"file","direction":"pull","id":"obj-1","filename":"b.txt"}`)

	page, _ := model.QueryAuditLogs(model.AuditQuery{})
	if page.Total != 2 {
		t.Fatalf("应落两条文件审计，实际 %d", page.Total)
	}
	byAction := map[string]model.UserOptLog{}
	for _, it := range page.Items {
		byAction[it.Action] = it
	}
	up, ok := byAction[model.AuditActionUploadFile]
	if !ok || up.TargetId != "a.txt" || !strings.Contains(up.Content, "a.txt") {
		t.Fatalf("上传审计异常：%+v", up)
	}
	down, ok := byAction[model.AuditActionDownloadFile]
	if !ok || down.TargetId != "obj-1" || !strings.Contains(down.Content, "b.txt") {
		t.Fatalf("下载审计异常：%+v", down)
	}
}

// TestExplicitAuditDoesNotLogPassword 断言修改口令的显式审计不包含口令原文。
func TestExplicitAuditDoesNotLogPassword(t *testing.T) {
	setupAuditTest(t)
	cfg := &config.Config{}
	cfg.Keys.SecureKey = "abcdef0123456789"
	h := &Handler{Cfg: cfg}
	// 造一个已知原口令的账号：改密要校验原口令。
	oldPwd := "OldSecret123"
	if _, err := model.EnsureAdminUser(cfg.Keys.SecureKey, oldPwd); err != nil {
		t.Fatalf("造账号失败：%v", err)
	}
	if err := model.DB.Model(&model.UserInfoDb{}).Where("username=?", "pwdtester").
		Create(&model.UserInfoDb{
			Id: "u-pwdtester", Username: "pwdtester", Rolename: "operator",
			Password: crypto.AESEncrypt(oldPwd, cfg.Keys.SecureKey),
		}).Error; err != nil {
		t.Fatalf("造账号失败：%v", err)
	}

	password := "SuperSecret123"
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/user/modpwd",
		strings.NewReader(`{"oldpwd":"`+oldPwd+`","newpwd":"`+password+`"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("username", "pwdtester")
	c.Set("role", "operator")
	h.UserModPwd(c)

	page, err := model.QueryAuditLogs(model.AuditQuery{})
	if err != nil || page.Total != 1 {
		t.Fatalf("修改口令应落一条审计：total=%d err=%v", page.Total, err)
	}
	row := page.Items[0]
	if row.Action != model.AuditActionUserPassword || row.Result != "true" {
		t.Fatalf("口令审计字段不符：%+v", row)
	}
	all := row.Content + row.TargetId + row.TargetName + row.Message
	if strings.Contains(all, password) {
		t.Fatalf("执行日志泄露口令：%+v", row)
	}
}

// TestAuditMiddlewareRecordsFailure 断言业务失败也落库并保留消息。
func TestAuditMiddlewareRecordsFailure(t *testing.T) {
	h := setupAuditTest(t)
	r, v1 := auditEngine(h)
	v1.POST("/c2/cmd", func(c *gin.Context) {
		c.JSON(200, gin.H{"code": 400, "message": "主机非存活"})
	})
	doJSON(r, "POST", "/api/v1/c2/cmd", `{"id":"host-1","cmd":"whoami"}`)

	page, _ := model.QueryAuditLogs(model.AuditQuery{})
	if page.Total != 1 {
		t.Fatalf("失败操作应落库，实际 %d", page.Total)
	}
	if page.Items[0].Result != "false" || page.Items[0].Message != "主机非存活" {
		t.Fatalf("失败审计字段不符：%+v", page.Items[0])
	}
}
