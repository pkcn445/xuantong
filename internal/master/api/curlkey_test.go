package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/registry"
	"xuantong/pkg/model"
	"xuantong/pkg/perm"
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
)

// curlKeyFake 是支持临时上传凭证的文件节点假实现。
//
// 凭证本体只在这里出现一次；列举只回元数据。
type curlKeyFake struct {
	pb.UnimplementedFileWorkerServiceServer

	mu sync.Mutex
	// key 是本次签发的凭证本体（16 位）。
	key string
	// keyID 是凭证标识（非秘密）。
	keyID string
	// grants 记录签发请求（用于断言权限点清单随请求下发）。
	grants []*pb.GrantCurlUploadReq
	// revoked 记录被撤销的凭证标识。
	revoked []string
	// items 是列举结果。
	items []*pb.CurlUploadMsg
}

func (f *curlKeyFake) GrantCurlUpload(_ context.Context, req *pb.GrantCurlUploadReq) (*pb.GrantCurlUploadRsp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.grants = append(f.grants, req)
	f.key = "AbCdEf1234567890AbCdEf1234567890"
	f.keyID = "curl-key-id-1"
	f.items = append(f.items, &pb.CurlUploadMsg{
		Id: f.keyID, Username: req.Username, State: "active",
		CreatedAt: 1700000000, Expires: 1700000600,
	})
	return &pb.GrantCurlUploadRsp{
		Ok: true, Message: "授权成功", Credential: f.key, KeyId: f.keyID,
		UploadUrl: "http://1.2.3.4:27003/api/v1/curl/RtOuTe12?key=" + f.key,
		Expires:   1700000600,
	}, nil
}

func (f *curlKeyFake) ListCurlUploads(_ context.Context, _ *pb.ListCurlUploadsReq) (*pb.ListCurlUploadsRsp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return &pb.ListCurlUploadsRsp{Items: f.items}, nil
}

func (f *curlKeyFake) RevokeCurlUpload(_ context.Context, req *pb.RevokeCurlUploadReq) (*pb.Ack, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revoked = append(f.revoked, req.Id)
	return &pb.Ack{Ok: true, Message: "已撤销"}, nil
}

// startCurlKeyServer 起一个明文 gRPC 文件节点服务。
func startCurlKeyServer(t *testing.T, fake *curlKeyFake) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	srv := pbrpc.NewServer(apiTestKey)
	pb.RegisterFileWorkerServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() {
		srv.Stop()
		_ = lis.Close()
	})
	return lis.Addr().String()
}

// setupCurlKeyTest 装好 master handler，并在台账里放入一个文件节点。
//
// capability 为节点自述能力清单（空串表示回落内置缺省），spec 为台账里的规范标识。
func setupCurlKeyTest(t *testing.T, fake *curlKeyFake, capability, spec string) *Handler {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	addr := startCurlKeyServer(t, fake)
	if err := h.Registry.AddNode(registry.KindFile, "file-a", addr, apiTestKey,
		`{"public_addr_beacon":"1.2.3.4:27003"}`, "", "2.0.0", spec, capability, ""); err != nil {
		t.Fatalf("添加文件节点失败：%v", err)
	}
	return h
}

// curlKeyResp 是控制台响应的通用形状。
type curlKeyResp struct {
	Code    int            `json:"code"`
	Message string         `json:"message"`
	Data    map[string]any `json:"data"`
}

// callCurlKeyHandler 发起一次控制台请求（指定 handler），返回解析后的响应与原始报文。
func callCurlKeyHandler(t *testing.T, h *Handler, handler gin.HandlerFunc, username, path, body string) (curlKeyResp, string) {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", path, strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("username", username)
	c.Set("role", "admin")
	handler(c)
	var resp curlKeyResp
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return resp, w.Body.String()
}

// TestCurlKeyCreateGrantsAndHidesSecret 断言签发成功、凭证只在响应里出现一次、
// 且权限点清单随请求下发（文件节点据此独立复核）。
func TestCurlKeyCreateGrantsAndHidesSecret(t *testing.T) {
	fake := &curlKeyFake{}
	h := setupCurlKeyTest(t, fake, "", "file/v1")

	resp, _ := callCurlKeyHandler(t, h, h.CurlKeyCreate, "admin",
		"/api/v1/c2/curlkey/create", `{"ttl_seconds":600}`)
	if resp.Code != 200 {
		t.Fatalf("签发失败：%+v", resp)
	}
	key, _ := resp.Data["credential"].(string)
	if len(key) != 32 {
		t.Fatalf("凭证应为 32 位，实际 %q", key)
	}
	if id, _ := resp.Data["key_id"].(string); id == "" {
		t.Fatalf("响应缺少凭证标识：%+v", resp.Data)
	}
	url, _ := resp.Data["upload_url"].(string)
	if !strings.Contains(url, key) {
		t.Fatalf("上传地址应带凭证：%q", url)
	}

	// 权限点清单必须下发（文件节点侧据此独立复核 file:op）。
	fake.mu.Lock()
	grants := fake.grants
	fake.mu.Unlock()
	if len(grants) != 1 {
		t.Fatalf("签发请求数 = %d，期望 1", len(grants))
	}
	if !grants[0].UseCapabilities {
		t.Fatal("签发请求应带 use_capabilities=true")
	}
	found := false
	for _, p := range grants[0].Capabilities {
		if p == PermFileOp {
			found = true
		}
	}
	if !found {
		t.Fatalf("权限点清单缺少 %s：%v", PermFileOp, grants[0].Capabilities)
	}
}

// TestCurlKeyCreateClampsTTL 断言有效期被钳制在 60-3600 秒内。
func TestCurlKeyCreateClampsTTL(t *testing.T) {
	fake := &curlKeyFake{}
	h := setupCurlKeyTest(t, fake, "", "file/v1")

	callCurlKeyHandler(t, h, h.CurlKeyCreate, "admin",
		"/api/v1/c2/curlkey/create", `{"ttl_seconds":5}`)
	callCurlKeyHandler(t, h, h.CurlKeyCreate, "admin",
		"/api/v1/c2/curlkey/create", `{"ttl_seconds":99999}`)

	fake.mu.Lock()
	grants := fake.grants
	fake.mu.Unlock()
	if len(grants) != 2 {
		t.Fatalf("签发请求数 = %d，期望 2", len(grants))
	}
	if grants[0].TtlSeconds != curlTTLMin {
		t.Fatalf("过短的 TTL 未被钳制：%d", grants[0].TtlSeconds)
	}
	if grants[1].TtlSeconds != curlTTLMax {
		t.Fatalf("过长的 TTL 未被钳制：%d", grants[1].TtlSeconds)
	}
}

// TestCurlKeyCreateRejectsNodeWithoutCapability 断言自述清单声明「不支持」时
// master 直接拒绝，不去打扰节点。
func TestCurlKeyCreateRejectsNodeWithoutCapability(t *testing.T) {
	fake := &curlKeyFake{}
	// 自述清单里没有临时上传凭证能力 → 以自述为准，直接判不支持。
	cap := capabilityJSONWith(t, registry.KindFile, "file/v9", "file.sync.list")
	h := setupCurlKeyTest(t, fake, cap, "file/v1")

	resp, _ := callCurlKeyHandler(t, h, h.CurlKeyCreate, "admin",
		"/api/v1/c2/curlkey/create", `{}`)
	if resp.Code != 400 {
		t.Fatalf("自述缺该能力的节点应被拒绝：%+v", resp)
	}
	if !strings.Contains(resp.Message, "未提供临时上传凭证能力") {
		t.Fatalf("提示语应说明节点未提供该能力：%q", resp.Message)
	}
	fake.mu.Lock()
	n := len(fake.grants)
	fake.mu.Unlock()
	if n != 0 {
		t.Fatalf("拒绝时不应调用节点 RPC，实际调用 %d 次", n)
	}
}

// TestCurlKeyCreateOldNodeUnimplemented 断言节点不实现新 RPC 时，
// 返回的是中文提示而不是原始 gRPC 错误。
func TestCurlKeyCreateOldNodeUnimplemented(t *testing.T) {
	// fileOpFake 内嵌 UnimplementedFileWorkerServiceServer → 新方法自动 UNIMPLEMENTED。
	h := setupAPITest(t)
	addr := startFileOpServer(t, &fileOpFake{})
	if err := h.Registry.AddNode(registry.KindFile, "file-a", addr, apiTestKey,
		`{"public_addr_beacon":"1.2.3.4:27003"}`, "", "2.0.0", "file/v1", "", ""); err != nil {
		t.Fatalf("添加文件节点失败：%v", err)
	}

	resp, body := callCurlKeyHandler(t, h, h.CurlKeyCreate, "admin",
		"/api/v1/c2/curlkey/create", `{}`)
	if resp.Code == 200 {
		t.Fatalf("老节点不应签发成功：%+v", resp)
	}
	if !strings.Contains(resp.Message, "版本过低") {
		t.Fatalf("提示语应说明版本过低：%q", resp.Message)
	}
	if strings.Contains(body, "Unimplemented") || strings.Contains(body, "unknown method") {
		t.Fatalf("不应透出原始 gRPC 错误：%s", body)
	}

	// 列举与撤销也必须是可选调用：老节点回 UNIMPLEMENTED 不算节点故障。
	callCurlKeyHandler(t, h, h.CurlKeyList, "admin", "/api/v1/c2/curlkey/list", `{}`)
	callCurlKeyHandler(t, h, h.CurlKeyRevoke, "admin", "/api/v1/c2/curlkey/revoke",
		`{"key_id":"id-1"}`)

	// 关键回归：UNIMPLEMENTED 只是「该版本没有这个可选能力」，MUST NOT 写台账
	// 离线原因（前端以 last_error 是否为空判在线）。
	w, err := h.Registry.Get(registry.KindFile, "file-a")
	if err != nil {
		t.Fatalf("读取台账失败：%v", err)
	}
	if w.LastError != "" {
		t.Fatalf("可选能力回 UNIMPLEMENTED 不应把节点标成离线：%q", w.LastError)
	}
}

// TestCurlKeyListOmitsSecret 断言列举只回元数据，响应里没有凭证本体。
func TestCurlKeyListOmitsSecret(t *testing.T) {
	fake := &curlKeyFake{}
	h := setupCurlKeyTest(t, fake, "", "file/v1")

	// 先签发一把，让节点侧真的有凭证可列举。
	if resp, _ := callCurlKeyHandler(t, h, h.CurlKeyCreate, "admin",
		"/api/v1/c2/curlkey/create", `{}`); resp.Code != 200 {
		t.Fatalf("签发失败：%+v", resp)
	}

	resp, body := callCurlKeyHandler(t, h, h.CurlKeyList, "admin", "/api/v1/c2/curlkey/list", `{}`)
	if resp.Code != 200 {
		t.Fatalf("列举失败：%+v", resp)
	}
	if strings.Contains(body, fake.key) {
		t.Fatalf("列举响应不得出现凭证本体：%s", body)
	}
	if !strings.Contains(body, "curl-key-id-1") {
		t.Fatalf("列举响应应含凭证标识：%s", body)
	}
}

// TestCurlKeyRevoke 断言撤销按标识下发到节点。
func TestCurlKeyRevoke(t *testing.T) {
	fake := &curlKeyFake{}
	h := setupCurlKeyTest(t, fake, "", "file/v1")

	resp, _ := callCurlKeyHandler(t, h, h.CurlKeyRevoke, "admin",
		"/api/v1/c2/curlkey/revoke", `{"key_id":"curl-key-id-1"}`)
	if resp.Code != 200 {
		t.Fatalf("撤销失败：%+v", resp)
	}
	fake.mu.Lock()
	revoked := fake.revoked
	fake.mu.Unlock()
	if len(revoked) != 1 || revoked[0] != "curl-key-id-1" {
		t.Fatalf("撤销请求不符：%v", revoked)
	}
}

// TestCurlKeyRejectsMissingKeyID 断言缺标识的撤销请求被拒。
func TestCurlKeyRejectsMissingKeyID(t *testing.T) {
	fake := &curlKeyFake{}
	h := setupCurlKeyTest(t, fake, "", "file/v1")

	resp, _ := callCurlKeyHandler(t, h, h.CurlKeyRevoke, "admin", "/api/v1/c2/curlkey/revoke", `{}`)
	if resp.Code != 400 {
		t.Fatalf("缺标识应被拒：%+v", resp)
	}
	fake.mu.Lock()
	n := len(fake.revoked)
	fake.mu.Unlock()
	if n != 0 {
		t.Fatalf("参数非法时不应调用节点 RPC，实际调用 %d 次", n)
	}
}

// TestCurlKeyRequiresFileOp 断言缺少文件管理操作权限点时拒绝签发。
func TestCurlKeyRequiresFileOp(t *testing.T) {
	fake := &curlKeyFake{}
	h := setupCurlKeyTest(t, fake, "", "file/v1")

	// observer 只有查看档，没有 file:op。
	if err := model.DB.Create(&model.UserInfoDb{
		Id: "uid-observer", Username: "observer1", Rolename: perm.RoleObserver,
		Password: "x",
	}).Error; err != nil {
		t.Fatalf("造观察员账号失败：%v", err)
	}

	resp, _ := callCurlKeyHandler(t, h, h.CurlKeyCreate, "observer1",
		"/api/v1/c2/curlkey/create", `{}`)
	if resp.Code != 403 {
		t.Fatalf("无操作权限应返回 403：%+v", resp)
	}
	fake.mu.Lock()
	n := len(fake.grants)
	fake.mu.Unlock()
	if n != 0 {
		t.Fatalf("拒绝时不应调用节点 RPC，实际调用 %d 次", n)
	}
}

// TestCurlKeyAuditKeepsSecretOut 断言执行日志里没有凭证明文。
func TestCurlKeyAuditKeepsSecretOut(t *testing.T) {
	fake := &curlKeyFake{}
	h := setupCurlKeyTest(t, fake, "", "file/v1")

	// 走带审计中间件的路由：与控制台真实链路一致。
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("username", "admin")
		c.Set("role", "admin")
	})
	v1 := r.Group("/api/v1")
	v1.Use(h.AuditMiddleware())
	v1.POST("/c2/curlkey/create", h.CurlKeyCreate)

	code, body := doJSON(r, "POST", "/api/v1/c2/curlkey/create", `{}`)
	if code != 200 {
		t.Fatalf("签发失败：code=%d body=%s", code, body)
	}
	if !strings.Contains(body, fake.key) {
		t.Fatalf("响应应含凭证本体：%s", body)
	}

	page, err := model.QueryAuditLogs(model.AuditQuery{})
	if err != nil {
		t.Fatalf("查询审计日志失败：%v", err)
	}
	hit := 0
	for _, row := range page.Items {
		blob, _ := json.Marshal(row)
		if strings.Contains(string(blob), fake.key) {
			t.Fatalf("执行日志出现凭证明文：%s", blob)
		}
		if row.Action == model.AuditActionCurlKeyCreate {
			hit++
		}
	}
	if hit != 1 {
		t.Fatalf("签发应写且只写一条执行日志，实际命中 %d 条", hit)
	}
}
