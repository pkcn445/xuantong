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
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
)

// credFakeFile 是支持凭据本的文件节点假实现。
//
// 明文只在 GetCredential 应答里出现一次；列举只回元数据。
type credFakeFile struct {
	pb.UnimplementedFileWorkerServiceServer

	mu sync.Mutex
	// secret 是凭据明文。
	secret string
	// gets 记录明文读取请求（用于断言操作员归属随请求下发）。
	gets []*pb.GetCredentialReq
}

func (f *credFakeFile) GetCredential(_ context.Context, req *pb.GetCredentialReq) (*pb.CredentialSecretRsp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gets = append(f.gets, req)
	if req.GetId() != "c1" {
		return &pb.CredentialSecretRsp{Ok: false, Message: "凭据不存在"}, nil
	}
	return &pb.CredentialSecretRsp{
		Ok: true, Username: "dom\\ops", Kind: "pw", Secret: f.secret,
	}, nil
}

func (f *credFakeFile) ListCredentials(_ context.Context, _ *pb.ListCredentialsReq) (*pb.CredentialList, error) {
	return &pb.CredentialList{Creds: []*pb.CredentialMsg{{
		Id: "c1", Username: "dom\\ops", Kind: "pw", Remark: "域管",
	}}}, nil
}

// startCredServer 起一个明文 gRPC 文件节点服务。
func startCredServer(t *testing.T, fake *credFakeFile) string {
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

// setupCredTest 装好 master handler，并在台账里放入一个声明凭据本能力的文件节点。
func setupCredTest(t *testing.T, fake *credFakeFile) *Handler {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	addr := startCredServer(t, fake)
	if err := h.Registry.AddNode(registry.KindFile, "file-a", addr, apiTestKey,
		`{"public_addr_api":"1.2.3.4:27002","features":["cred_store_v1"]}`,
		"", "2.0.0", "file/v1", "", ""); err != nil {
		t.Fatalf("添加文件节点失败：%v", err)
	}
	return h
}

// callCredHandler 发起一次控制台请求，返回解析后的响应与原始报文。
func callCredHandler(t *testing.T, h *Handler, handler gin.HandlerFunc, username, body string) (curlKeyResp, string) {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/cred/get", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("username", username)
	c.Set("role", "admin")
	handler(c)
	var resp curlKeyResp
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return resp, w.Body.String()
}

// TestCredGetReturnsPlaintextOnDemand 断言明文按需回显：响应里有明文，
// 操作员归属随请求下发到节点，审计只记 id 与用户名（不含明文正文）。
func TestCredGetReturnsPlaintextOnDemand(t *testing.T) {
	fake := &credFakeFile{secret: "S3cret!"}
	h := setupCredTest(t, fake)

	resp, _ := callCredHandler(t, h, h.CredGet, "admin",
		`{"fileworker":"file-a","id":"c1"}`)
	if resp.Code != 200 {
		t.Fatalf("回显失败：%+v", resp)
	}
	if got, _ := resp.Data["secret"].(string); got != "S3cret!" {
		t.Fatalf("响应未回显明文：%+v", resp.Data)
	}
	if got, _ := resp.Data["username"].(string); got != "dom\\ops" {
		t.Fatalf("响应缺少用户名：%+v", resp.Data)
	}

	fake.mu.Lock()
	gets := fake.gets
	fake.mu.Unlock()
	if len(gets) != 1 {
		t.Fatalf("节点应收到一次明文读取，实际 %d 次", len(gets))
	}
	if gets[0].GetOperator() != "admin" {
		t.Fatalf("操作员归属未随请求下发：%q", gets[0].GetOperator())
	}

	// 审计留痕：动作 cred_get，内容只含 id 与用户名，不含明文。
	page, err := model.QueryAuditLogs(model.AuditQuery{Page: 1, PageSize: 20, Action: model.AuditActionCredGet})
	if err != nil {
		t.Fatalf("查询审计失败：%v", err)
	}
	found := false
	for _, l := range page.Items {
		if l.Action != model.AuditActionCredGet {
			continue
		}
		found = true
		if strings.Contains(l.Content, "S3cret!") {
			t.Fatalf("审计内容含明文：%q", l.Content)
		}
		if !strings.Contains(l.Content, "c1") {
			t.Fatalf("审计内容缺少凭据 id：%q", l.Content)
		}
	}
	if !found {
		t.Fatalf("未写入 %s 审计记录", model.AuditActionCredGet)
	}
}

// TestCredGetRequiresDangerPerm 断言缺危险操作档时拒绝回显，且不触达节点。
func TestCredGetRequiresDangerPerm(t *testing.T) {
	fake := &credFakeFile{secret: "S3cret!"}
	h := setupCredTest(t, fake)

	resp, _ := callCredHandler(t, h, h.CredGet, "observer1",
		`{"fileworker":"file-a","id":"c1"}`)
	if resp.Code != 403 {
		t.Fatalf("缺权限时应回 403，实际 %d", resp.Code)
	}
	fake.mu.Lock()
	gets := fake.gets
	fake.mu.Unlock()
	if len(gets) != 0 {
		t.Fatalf("缺权限时不应触达节点，实际调用 %d 次", len(gets))
	}
}

// TestCredGetRejectsMissingArgs 断言缺参数时拒绝，不触达节点。
func TestCredGetRejectsMissingArgs(t *testing.T) {
	fake := &credFakeFile{secret: "S3cret!"}
	h := setupCredTest(t, fake)

	for _, body := range []string{`{"fileworker":"file-a"}`, `{"id":"c1"}`} {
		resp, _ := callCredHandler(t, h, h.CredGet, "admin", body)
		if resp.Code != 400 {
			t.Fatalf("缺参数时应回 400，实际 %d（body=%s）", resp.Code, body)
		}
	}
}

// TestCredGetFailsClosedOnLegacyNode 断言节点未声明 cred_store_v1 时拒绝回显。
func TestCredGetFailsClosedOnLegacyNode(t *testing.T) {
	fake := &credFakeFile{secret: "S3cret!"}
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	addr := startCredServer(t, fake)
	if err := h.Registry.AddNode(registry.KindFile, "file-a", addr, apiTestKey,
		`{"public_addr_api":"1.2.3.4:27002"}`,
		"", "2.0.0", "file/v1", "", ""); err != nil {
		t.Fatalf("添加文件节点失败：%v", err)
	}

	resp, _ := callCredHandler(t, h, h.CredGet, "admin",
		`{"fileworker":"file-a","id":"c1"}`)
	if resp.Code != 400 {
		t.Fatalf("旧节点应被拒（400），实际 %d", resp.Code)
	}
	if !strings.Contains(resp.Message, "未升级") {
		t.Fatalf("应提示节点未升级，实际 %q", resp.Message)
	}
}
