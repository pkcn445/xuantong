package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/registry"
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
)

// fakeFile 是只实现元数据三条路径的文件节点假实现。
type fakeFile struct {
	pb.UnimplementedFileWorkerServiceServer

	items []*pb.FileMetaMsg

	mu         sync.Mutex
	registered []*pb.RegisterFileMetaReq
	deleted    []string
	granted    []*pb.GrantTransferReq
	operator   []*pb.GrantOperatorAccessReq
}

func (f *fakeFile) GrantOperatorAccess(_ context.Context, req *pb.GrantOperatorAccessReq) (*pb.GrantOperatorAccessRsp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.operator = append(f.operator, req)
	return &pb.GrantOperatorAccessRsp{
		Ok: true, Message: "授权成功", Credential: "AbCdEf1234567890",
		ApiAddr: "http://1.2.3.4:27002", ObjectKey: "srv-generated-key", Expires: 1700000600,
	}, nil
}

func (f *fakeFile) ListFileMeta(_ context.Context, req *pb.ListFileMetaReq) (*pb.ListFileMetaRsp, error) {
	if req.Kind != pb.FileMetaKind_FILE_META_FILE && req.Kind != pb.FileMetaKind_FILE_META_PLUGIN {
		return &pb.ListFileMetaRsp{}, nil
	}
	return &pb.ListFileMetaRsp{Items: f.items}, nil
}

func (f *fakeFile) RegisterFileMeta(_ context.Context, req *pb.RegisterFileMetaReq) (*pb.Ack, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.registered = append(f.registered, req)
	return &pb.Ack{Ok: true}, nil
}

func (f *fakeFile) DeleteFileMeta(_ context.Context, req *pb.DeleteFileMetaReq) (*pb.Ack, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, req.Id)
	return &pb.Ack{Ok: true}, nil
}

func (f *fakeFile) GrantTransfer(_ context.Context, req *pb.GrantTransferReq) (*pb.GrantTransferRsp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.granted = append(f.granted, req)
	return &pb.GrantTransferRsp{
		Ok: true, Message: "授权成功", Credential: "AbCdEf1234567890",
		BeaconAddr: "1.2.3.4:27003", Expires: 1700000600,
	}, nil
}

// startFakeFileServer 启动只注册 FileWorkerService 假实现的明文 gRPC 服务。
func startFakeFileServer(t *testing.T, fake *fakeFile) string {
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

// setupFileTest 装好 master handler 并在台账里放入一个文件节点。
func setupFileTest(t *testing.T, fake *fakeFile) *Handler {
	t.Helper()
	h := setupAPITest(t)
	addr := startFakeFileServer(t, fake)
	if err := h.Registry.AddNode(registry.KindFile, "file-a", addr, apiTestKey,
		`{"public_addr_api":"1.2.3.4:27002","features":["cred_handshake_v1","fs_proto_v2"]}`,
		"", "2.0.0", "file/v1", "", ""); err != nil {
		t.Fatalf("添加文件节点失败：%v", err)
	}
	return h
}

// TestKindToBucketSupportsFile 断言存储文件分区的映射。
func TestKindToBucketSupportsFile(t *testing.T) {
	if got := kindToBucket("file"); got != bucketFile {
		t.Fatalf("kindToBucket(file) = %q，期望 %q", got, bucketFile)
	}
	if got := kindToBucket("nonexistent"); got != "" {
		t.Fatalf("未知类型应映射为空，得到 %q", got)
	}
}

// TestOperatorGrantAllowedFileBucket 断言存储文件分区的收发按权限点判定。
func TestOperatorGrantAllowedFileBucket(t *testing.T) {
	operator := map[string]bool{PermFileOp: true}
	admin := map[string]bool{
		PermFileOp: true, PermFileDanger: true, PermImplantDanger: true,
	}
	for _, dir := range []string{"pull", "push"} {
		if !operatorGrantAllowed(bucketFile, dir, operator) {
			t.Fatalf("存储文件分区 %s 应放行持有文件操作权限的账号", dir)
		}
	}
	// trojan 分区的下载要后门生成器的危险操作权限。
	if operatorGrantAllowed(bucketTrojan, "pull", operator) {
		t.Fatal("trojan 分区下载对无危险操作权限的账号不应放行")
	}
	if !operatorGrantAllowed(bucketTrojan, "pull", admin) {
		t.Fatal("trojan 分区下载对持有危险操作权限的账号应放行")
	}
	// 插件上传要文件管理的危险操作权限。
	if operatorGrantAllowed(bucketPlugin, "push", operator) {
		t.Fatal("插件上传对无危险操作权限的账号不应放行")
	}
	if !operatorGrantAllowed(bucketPlugin, "push", admin) {
		t.Fatal("插件上传对持有危险操作权限的账号应放行")
	}
	// 回传分区只开放下载。
	if operatorGrantAllowed(bucketSync, "push", admin) {
		t.Fatal("回传分区不应开放上传")
	}
	// 没有任何权限点的账号一律拒绝。
	if operatorGrantAllowed(bucketFile, "pull", map[string]bool{}) {
		t.Fatal("无权限点的账号不应放行")
	}
}

// TestPluginListIncludesCategory 断言插件列表回带第 8 段分类；缺段旧记录按 other。
func TestPluginListIncludesCategory(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fake := &fakeFile{items: []*pb.FileMetaMsg{
		{
			Id: "p-new", Filename: "dump.zip", Time: 1700000000, Manifest: `{"arch":"x64","entry":"go","args":[]}`,
			Extra: "dump|bof|bof|1.0|me|内存凭据|x64|credential_access",
		},
		{
			Id: "p-old", Filename: "legacy.exe", Time: 1700000001,
			Extra: "legacy|exe|exec|1.0|me|旧插件",
		},
	}}
	h := setupFileTest(t, fake)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/getallplugin?fileworker=file-a", nil)
	h.PluginList(c)

	var resp struct {
		Code int `json:"code"`
		Data []struct {
			ID            string `json:"id"`
			Arch          string `json:"arch"`
			Category      string `json:"category"`
			CategoryLabel string `json:"category_label"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败：%v（%s）", err, w.Body.String())
	}
	if resp.Code != 200 || len(resp.Data) != 2 {
		t.Fatalf("响应异常：code=%d len=%d", resp.Code, len(resp.Data))
	}
	if resp.Data[0].Category != "credential_access" || resp.Data[0].CategoryLabel != "凭据获取" || resp.Data[0].Arch != "x64" {
		t.Fatalf("新记录分类/架构不符：%+v", resp.Data[0])
	}
	if resp.Data[1].Category != "other" || resp.Data[1].CategoryLabel != "其他" || resp.Data[1].Arch != "" {
		t.Fatalf("旧记录应兜底 other：%+v", resp.Data[1])
	}
}

// TestPluginCategoriesCatalog 断言分类目录由 master 透传 SDK 的六个分类。
func TestPluginCategoriesCatalog(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/plugin/categories", nil)
	h.PluginCategories(c)

	var resp struct {
		Code int `json:"code"`
		Data []struct {
			ID          string `json:"id"`
			Label       string `json:"label"`
			English     string `json:"en"`
			MITRE       string `json:"mitre"`
			Description string `json:"description"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败：%v（%s）", err, w.Body.String())
	}
	if resp.Code != 200 || len(resp.Data) != 6 {
		t.Fatalf("分类目录异常：code=%d len=%d", resp.Code, len(resp.Data))
	}
	if resp.Data[0].ID != "privilege_escalation" || resp.Data[0].Label != "权限提升" {
		t.Fatalf("首个分类不符：%+v", resp.Data[0])
	}
	if resp.Data[5].ID != "other" || resp.Data[5].Label != "其他" {
		t.Fatalf("末个分类不符：%+v", resp.Data[5])
	}
	if resp.Data[0].English == "" || resp.Data[0].Description == "" || resp.Data[0].MITRE == "" {
		t.Fatalf("分类展示字段不完整：%+v", resp.Data[0])
	}
}

// TestFileStoreListReturnsObjectKey 断言存储文件列举回带对象 key。
func TestFileStoreListReturnsObjectKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fake := &fakeFile{items: []*pb.FileMetaMsg{{
		Id: "obj-1", Filename: "report.pdf", Key: "obj-1",
		SizeText: "12 KB", Time: 1700000000, Extra: "admin",
	}}}
	h := setupFileTest(t, fake)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/filelist?fileworker=file-a", nil)
	h.FileStoreList(c)

	var resp struct {
		Code int `json:"code"`
		Data []struct {
			ID       string `json:"id"`
			Filename string `json:"filename"`
			Path     string `json:"path"`
			Size     string `json:"size"`
			User     string `json:"user"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败：%v（%s）", err, w.Body.String())
	}
	if resp.Code != 200 || len(resp.Data) != 1 {
		t.Fatalf("响应异常：code=%d len=%d", resp.Code, len(resp.Data))
	}
	if resp.Data[0].Path != "obj-1" {
		t.Fatalf("对象 key = %q，期望 obj-1", resp.Data[0].Path)
	}
	if resp.Data[0].Filename != "report.pdf" || resp.Data[0].User != "admin" {
		t.Fatalf("字段不符：%+v", resp.Data[0])
	}
}

// TestFileGrantRequestsResumeFriendlyTTL 断言操作员直传凭据的有效期按续传需要约定。
//
// 文件节点的缺省有效期是 5 分钟：慢链路上一次完整的大文件收发都未必跑完，
// 实现了断点续传却每次撞上「凭据已过期」等于没做。
func TestFileGrantRequestsResumeFriendlyTTL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fake := &fakeFile{}
	h := setupFileTest(t, fake)

	body, _ := json.Marshal(map[string]any{"kind": "file", "direction": "pull", "id": "obj-1"})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/filegrant?fileworker=file-a", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("username", "operator1")
	h.FileGrant(c)

	var resp struct {
		Code int `json:"code"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Code != 200 {
		t.Fatalf("申请直传凭证应成功：code=%d body=%s", resp.Code, w.Body.String())
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.operator) != 1 {
		t.Fatalf("授权请求数 = %d，期望 1", len(fake.operator))
	}
	if fake.operator[0].TtlSeconds != operatorCredentialTTL {
		t.Fatalf("凭据有效期 = %d，期望 %d", fake.operator[0].TtlSeconds, operatorCredentialTTL)
	}
}

// TestFileRegisterPassesOperator 断言登记请求把操作员身份透传到节点。
func TestFileRegisterPassesOperator(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fake := &fakeFile{}
	h := setupFileTest(t, fake)

	body, _ := json.Marshal(map[string]any{"filetime": "obj-1", "filename": "a.bin"})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/fileinfo?fileworker=file-a", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("username", "bob")
	h.FileRegister(c)

	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Code != 200 {
		t.Fatalf("登记应成功：code=%d msg=%s", resp.Code, resp.Message)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.registered) != 1 {
		t.Fatalf("登记请求数 = %d，期望 1", len(fake.registered))
	}
	if fake.registered[0].Extra != "bob" {
		t.Fatalf("操作员 = %q，期望 bob", fake.registered[0].Extra)
	}
	if fake.registered[0].Kind != pb.FileMetaKind_FILE_META_FILE {
		t.Fatalf("元数据类型 = %v，期望 FILE_META_FILE", fake.registered[0].Kind)
	}
}

// TestFileDeleteRejectsNonAdmin 断言删除限 admin。
func TestFileDeleteRejectsNonAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fake := &fakeFile{}
	h := setupFileTest(t, fake)

	body, _ := json.Marshal(map[string]any{"id": "obj-1"})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/filedel?fileworker=file-a", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("role", "user")
	c.Set("username", "operator1")
	h.FileDelete(c)

	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Code == 200 {
		t.Fatal("非 admin 不应允许删除")
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.deleted) != 0 {
		t.Fatalf("非 admin 不应触发删除请求：%+v", fake.deleted)
	}
}

// TestFileDeleteByAdmin 断言 admin 可以删除存储文件。
func TestFileDeleteByAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fake := &fakeFile{}
	h := setupFileTest(t, fake)

	body, _ := json.Marshal(map[string]any{"id": "obj-1"})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/filedel?fileworker=file-a", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("role", "admin")
	c.Set("username", "admin")
	h.FileDelete(c)

	var resp struct {
		Code int `json:"code"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Code != 200 {
		t.Fatalf("admin 删除应成功：code=%d", resp.Code)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.deleted) != 1 || fake.deleted[0] != "obj-1" {
		t.Fatalf("删除请求异常：%+v", fake.deleted)
	}
}

// TestUpFileToHostBindsFileBucket 断言投递到主机的凭证绑定存储文件分区，
// 任务内容第二段是节点签发的 16 位凭证。
func TestUpFileToHostBindsFileBucket(t *testing.T) {
	gin.SetMode(gin.TestMode)
	fake := &fakeFile{}
	h := setupFileTest(t, fake)

	// 主机所在的监听节点（承接任务中转）
	fakeHTTP := &addFakeHTTP{
		st:       &pb.WorkerStatus{Name: "node-a", Kind: "listener", Spec: "http/v1"},
		hostInfo: &pb.HostInfoMsg{Id: "host-1", Online: true, OsType: "linux", Caps: "file_cred_v1,file_proto_v2"},
	}
	addr, _ := startServerWithFake(t, fakeHTTP)
	if err := h.Registry.AddNode(registry.KindListener, "node-a", addr, apiTestKey,
		"{}", "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加监听节点失败：%v", err)
	}
	h.Registry.RememberHost("host-1", "node-a")

	body, _ := json.Marshal(map[string]any{
		"id": "host-1", "target_path": "/tmp", "filename": "report.pdf", "filetime": "obj-1",
	})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/uploadtohost?fileworker=file-a", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("username", "bob")
	h.UpFileToHost(c)

	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Code != 200 {
		t.Fatalf("投递任务应下达成功：code=%d msg=%s", resp.Code, resp.Message)
	}

	fake.mu.Lock()
	if len(fake.granted) != 1 {
		fake.mu.Unlock()
		t.Fatalf("签发请求数 = %d，期望 1", len(fake.granted))
	}
	req := fake.granted[0]
	fake.mu.Unlock()
	if req.Bucket != bucketFile {
		t.Fatalf("凭证绑定分区 = %q，期望 %q", req.Bucket, bucketFile)
	}
	if req.ObjectKey != "obj-1" {
		t.Fatalf("凭证绑定对象 = %q，期望 obj-1", req.ObjectKey)
	}

	sent := fakeHTTP.sentCommands()
	if len(sent) != 1 {
		t.Fatalf("下发任务数 = %d，期望 1", len(sent))
	}
	// 目标目录补齐尾分隔符：后门按「目录 + 文件名」拼接落地路径
	want := "0xA5|1.2.3.4:27003|AbCdEf1234567890|report.pdf|/tmp/"
	if sent[0] != want {
		t.Fatalf("任务内容 = %q，期望 %q", sent[0], want)
	}
}

// TestWithTrailingSep 断言目标目录的分隔符补齐规则。
func TestWithTrailingSep(t *testing.T) {
	cases := map[string]string{
		"/tmp":    "/tmp/",
		"/tmp/":   "/tmp/",
		"/":       "/",
		"C:\\":    "C:\\",
		"C:\\tmp": "C:\\tmp\\",
		"C:":      "C:\\",
		"":        "",
	}
	for in, want := range cases {
		if got := withTrailingSep(in); got != want {
			t.Fatalf("withTrailingSep(%q) = %q，期望 %q", in, got, want)
		}
	}
}
