package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/internal/master/registry"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
	"xuantong/sdk/workersdk"
)

type builderFakeHTTP struct {
	pb.UnimplementedListenerWorkerServiceServer
	menuRsp *pb.BuilderMenuRsp
	menuErr error
	genRsp  *pb.GeneratePayloadRsp
	genErr  error
	menuReq *pb.BuilderMenuReq
	genReq  *pb.GeneratePayloadReq
}

func (f *builderFakeHTTP) GetBuilderMenu(_ context.Context, req *pb.BuilderMenuReq) (*pb.BuilderMenuRsp, error) {
	f.menuReq = req
	if f.menuErr != nil {
		return nil, f.menuErr
	}
	return f.menuRsp, nil
}

func (f *builderFakeHTTP) GeneratePayload(_ context.Context, req *pb.GeneratePayloadReq) (*pb.GeneratePayloadRsp, error) {
	f.genReq = req
	if f.genErr != nil {
		return nil, f.genErr
	}
	return f.genRsp, nil
}

func testMasterMenu() *pb.BuilderMenu {
	return &pb.BuilderMenu{
		MenuVersion: workersdk.BuilderMenuVersion,
		Os:          "windows",
		Arch:        "amd64",
		Available:   true,
		TargetOs: &pb.BuilderSection{Help: "选择目标系统", Enabled: true, Options: []*pb.BuilderOption{
			{Value: "windows", Label: "Windows", Help: "Windows 目标", Enabled: true},
			{Value: "linux", Label: "Linux", Help: "Linux 目标", Enabled: true},
		}},
		TargetArch: &pb.BuilderSection{Help: "选择系统架构", Enabled: true, Options: []*pb.BuilderOption{
			{Value: "amd64", Label: "64 位", Help: "amd64 架构", Enabled: true},
			{Value: "386", Label: "32 位", Help: "386 架构", Enabled: true},
		}},
		CompileOptions: &pb.BuilderSection{Help: "选择编译选项", Enabled: true, Options: []*pb.BuilderOption{
			{Value: "nocgo", Label: "nocgo", Help: "禁用 cgo", Enabled: true, DefaultSelected: true},
			{Value: "upx", Label: "UPX", Help: "UPX 压缩", Enabled: true},
			{Value: "garble", Label: "garble", Help: "garble 混淆", Enabled: false, DisabledReason: "仅 Windows 可用"},
		}},
		PayloadGeneration: &pb.BuilderSection{Help: "选择载荷", Enabled: true, Options: []*pb.BuilderOption{
			{Value: "trojan", Label: "生成后门", Help: "生成可执行后门", Enabled: true},
			{Value: "windows_shellcode", Label: "Windows Shellcode", Help: "生成 shellcode", Enabled: true, AdminOnly: true},
			{Value: "linux_loader", Label: "Linux 加载器", Help: "生成 Linux 加载器", Enabled: false, DisabledReason: "仅支持 Linux 目标"},
		}},
		SpecialParams: &pb.BuilderSection{Help: "特殊参数说明", Enabled: false, DisabledReason: "内置节点不使用"},
	}
}

type builderAPIResp struct {
	Code    int            `json:"code"`
	Message string         `json:"message"`
	Data    map[string]any `json:"data"`
}

func startBuilderHTTPServer(t *testing.T, fake *builderFakeHTTP) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	srv := pbrpc.NewServer(apiTestKey)
	pb.RegisterListenerWorkerServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() {
		srv.Stop()
		_ = lis.Close()
	})
	return lis.Addr().String()
}

func setupBuilderTest(t *testing.T, fake *builderFakeHTTP) *Handler {
	t.Helper()
	h := setupAPITest(t)
	addr := startBuilderHTTPServer(t, fake)
	if err := h.Registry.AddNode(registry.KindListener, "node-a", addr, apiTestKey,
		`{"public_addr":"9.9.9.9:27001","routes":["a","b","c","d","e","f"]}`,
		"", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加监听器节点失败：%v", err)
	}
	// 文件节点：产物推送凭据由它铸造（GrantTransfer），故此处起一个假服务。
	fileAddr := startInjectFileServer(t, &injectFakeFile{})
	if err := h.Registry.AddNode(registry.KindFile, "file-a", fileAddr, apiTestKey,
		injectFileMeta, "", "2.0.0", "file/v1", "", ""); err != nil {
		t.Fatalf("添加文件节点失败：%v", err)
	}
	return h
}

func callBuilderMenu(t *testing.T, h *Handler, body string) (builderAPIResp, string) {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/builder/menu?worker=node-a", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("role", "admin")
	c.Set("username", "admin")
	h.BuilderMenu(c)
	var resp builderAPIResp
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return resp, w.Body.String()
}

func callBuilderGenerate(t *testing.T, h *Handler, role, body string) (builderAPIResp, string) {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/builder/generate?worker=node-a&fileworker=file-a", bytes.NewReader([]byte(body)))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("role", role)
	c.Set("username", testUserOfRole(role))
	h.BuilderGenerate(c)
	var resp builderAPIResp
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return resp, w.Body.String()
}

func TestBuilderMenuHandler(t *testing.T) {
	fake := &builderFakeHTTP{menuRsp: &pb.BuilderMenuRsp{Ok: true, Menu: testMasterMenu()}}
	h := setupBuilderTest(t, fake)
	resp, _ := callBuilderMenu(t, h, `{"os":"windows","arch":"amd64"}`)
	if resp.Code != 200 {
		t.Fatalf("菜单接口失败：%+v", resp)
	}
	if legacy, _ := resp.Data["legacy_worker"].(bool); legacy {
		t.Fatalf("新 worker 不应标记 legacy：%+v", resp.Data)
	}
	menu, ok := resp.Data["menu"].(map[string]any)
	if !ok || menu["menu_version"] != workersdk.BuilderMenuVersion {
		t.Fatalf("菜单视图不符：%+v", resp.Data)
	}
	if fake.menuReq.GetOs() != "windows" || fake.menuReq.GetArch() != "amd64" {
		t.Fatalf("菜单请求参数不符：%+v", fake.menuReq)
	}
}

func TestBuilderMenuLegacyWorker(t *testing.T) {
	fake := &builderFakeHTTP{menuErr: status.Error(codes.Unimplemented, "not implemented")}
	h := setupBuilderTest(t, fake)
	resp, _ := callBuilderMenu(t, h, `{"os":"windows","arch":"amd64"}`)
	if resp.Code != 200 {
		t.Fatalf("旧节点菜单请求应返回降级菜单：%+v", resp)
	}
	if legacy, _ := resp.Data["legacy_worker"].(bool); !legacy {
		t.Fatalf("旧节点应标记 legacy_worker：%+v", resp.Data)
	}
	menu, ok := resp.Data["menu"].(map[string]any)
	if !ok {
		t.Fatalf("旧节点菜单缺失：%+v", resp.Data)
	}
	if available, exists := menu["available"]; exists && available != false {
		t.Fatalf("旧节点菜单应不可用：%+v", resp.Data)
	}
	got, err := model.GetWorker(registry.KindListener, "node-a")
	if err != nil {
		t.Fatalf("读取台账失败：%v", err)
	}
	if got.LastError != "" {
		t.Fatalf("UNIMPLEMENTED 不应写入离线原因：%q", got.LastError)
	}
}

func TestBuilderGenerateTrojanPayload(t *testing.T) {
	fake := &builderFakeHTTP{
		menuRsp: &pb.BuilderMenuRsp{Ok: true, Menu: testMasterMenu()},
		genRsp: &pb.GeneratePayloadRsp{
			Ok: true, Payload: "trojan", Filename: "x.exe", ObjectKey: "key-1",
			Size: "1 KB", SizeBytes: 1024, Sha256: "sha-1",
		},
	}
	h := setupBuilderTest(t, fake)
	resp, body := callBuilderGenerate(t, h, "admin",
		`{"payload":"trojan","os":"windows","arch":"amd64","compile_options":["nocgo"]}`)
	if resp.Code != 200 {
		t.Fatalf("生成失败：%+v", resp)
	}
	if resp.Data["object_key"] != "key-1" || resp.Data["artifact_recorded"] != false {
		t.Fatalf("响应数据不符：%+v", resp.Data)
	}
	if fake.genReq.GetFileworker() != "file-a" || fake.genReq.GetFileRpcAddr() == "" {
		t.Fatalf("生成请求未携带文件节点：%+v", fake.genReq)
	}
	if fake.genReq.GetOperator() != "admin" || len(fake.genReq.GetCompileOptions()) != 1 {
		t.Fatalf("生成请求字段不符：%+v", fake.genReq)
	}
	for _, blocked := range []string{"token", "api_addr", "expires"} {
		if strings.Contains(body, blocked) {
			t.Fatalf("生成响应不应包含 %q：%s", blocked, body)
		}
	}
}

func TestBuilderGenerateWindowsShellcodeArtifact(t *testing.T) {
	fake := &builderFakeHTTP{
		menuRsp: &pb.BuilderMenuRsp{Ok: true, Menu: testMasterMenu()},
		genRsp: &pb.GeneratePayloadRsp{
			Ok: true, Payload: "windows_shellcode", Filename: "w.hex", ObjectKey: "key-2",
			ShellcodeObjectKey: "windows", Size: "10 B", SizeBytes: 10,
			Sha256: "sha-2", ArtifactRole: "windows",
		},
	}
	h := setupBuilderTest(t, fake)
	resp, _ := callBuilderGenerate(t, h, "admin",
		`{"payload":"windows_shellcode","os":"windows","arch":"amd64"}`)
	if resp.Code != 200 {
		t.Fatalf("生成失败：%+v", resp)
	}
	if resp.Data["artifact_recorded"] != true {
		t.Fatalf("可注入产物应登记台账：%+v", resp.Data)
	}
	artifact, err := model.LatestPayloadArtifact("node-a", "windows")
	if err != nil {
		t.Fatalf("读取产物台账失败：%v", err)
	}
	if artifact.ObjectKey != "windows" || artifact.SHA256 != "sha-2" || artifact.FileworkerName != "file-a" {
		t.Fatalf("产物台账不符：%+v", artifact)
	}
}

func TestBuilderGenerateRejectsNonAdminShellcode(t *testing.T) {
	fake := &builderFakeHTTP{menuRsp: &pb.BuilderMenuRsp{Ok: true, Menu: testMasterMenu()}}
	h := setupBuilderTest(t, fake)
	resp, _ := callBuilderGenerate(t, h, "user",
		`{"payload":"windows_shellcode","os":"windows","arch":"amd64"}`)
	if resp.Code != 403 || !strings.Contains(resp.Message, "权限不足") {
		t.Fatalf("非管理员生成 shellcode 应被拒绝：%+v", resp)
	}
	if fake.genReq != nil {
		t.Fatalf("拒绝时不应调用生成 RPC：%+v", fake.genReq)
	}
}

func TestBuilderGenerateRejectsDisabledPayload(t *testing.T) {
	fake := &builderFakeHTTP{menuRsp: &pb.BuilderMenuRsp{Ok: true, Menu: testMasterMenu()}}
	h := setupBuilderTest(t, fake)
	resp, _ := callBuilderGenerate(t, h, "admin",
		`{"payload":"linux_loader","os":"windows","arch":"amd64"}`)
	if resp.Code != 400 || !strings.Contains(resp.Message, "载荷不可用") {
		t.Fatalf("禁用载荷应被拒绝：%+v", resp)
	}
	if fake.genReq != nil {
		t.Fatalf("拒绝时不应调用生成 RPC：%+v", fake.genReq)
	}
}

func TestBuilderGenerateArtifactMissingKey(t *testing.T) {
	fake := &builderFakeHTTP{
		menuRsp: &pb.BuilderMenuRsp{Ok: true, Menu: testMasterMenu()},
		genRsp: &pb.GeneratePayloadRsp{
			Ok: true, Payload: "windows_shellcode", Filename: "w.hex", ObjectKey: "key-3",
			SizeBytes: 10, Sha256: "sha-3", ArtifactRole: "windows",
		},
	}
	h := setupBuilderTest(t, fake)
	resp, _ := callBuilderGenerate(t, h, "admin",
		`{"payload":"windows_shellcode","os":"windows","arch":"amd64"}`)
	if resp.Code != 200 || resp.Data["artifact_recorded"] != false {
		t.Fatalf("缺常驻 key 不应登记可注入台账：%+v", resp)
	}
	if _, err := model.LatestPayloadArtifact("node-a", "windows"); err == nil {
		t.Fatal("缺常驻 key 时不应产生可注入台账")
	}
}

func TestAuditBuilderGenerateRule(t *testing.T) {
	rule, ok := auditRules["/api/v1/c2/builder/generate"]
	if !ok {
		t.Fatal("缺少 builder/generate 审计规则")
	}
	fields := map[string]any{
		"payload":         "windows_shellcode",
		"os":              "windows",
		"arch":            "amd64",
		"compile_options": []any{"nocgo", "upx"},
		"special_params":  "SECRET=should-not-log",
	}
	if action := rule.Action(fields, nil); action != model.AuditActionPayloadGenerate {
		t.Fatalf("审计 action = %q", action)
	}
	id, _, content := rule.Describe(fields, nil)
	if id != "windows_shellcode windows/amd64" {
		t.Fatalf("审计目标不符：%q", id)
	}
	if !strings.Contains(content, "选项=nocgo,upx") {
		t.Fatalf("审计详情应包含编译选项：%q", content)
	}
	if strings.Contains(content, "SECRET") {
		t.Fatalf("审计详情不应包含特殊参数原文：%q", content)
	}
}
