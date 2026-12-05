package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/internal/master/mcp"
	"xuantong/internal/master/registry"
	"xuantong/pkg/config"
	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
)

// fileOpFake 是覆盖「上传 → 登记 → 投递 → 补偿」全链路的文件节点假实现。
type fileOpFake struct {
	pb.UnimplementedFileWorkerServiceServer

	mu sync.Mutex
	// registerFails 为真时登记返回失败（触发上传侧的补偿删除）。
	registerFails bool
	// registerMsg 是登记失败时的原因。
	registerMsg string
	// objectKey 是 PUSH 授权生成的对象 key。
	objectKey string
	// apiAddr 是操作员直传面地址（回带给 master）。
	apiAddr string

	grants     []*pb.GrantOperatorAccessReq
	registered []*pb.RegisterFileMetaReq
	deleted    []*pb.DeleteObjectReq
	transfers  []*pb.GrantTransferReq
	// trojans 是 trojan 桶（后门产物）的元数据列表。
	trojans []*pb.FileMetaMsg
	// plugins 是 plugin 桶（插件）的元数据列表。
	plugins []*pb.FileMetaMsg
	// processed 记录插件包加工请求（对象 key）。
	processed []string
	// metaDeleted 记录元数据删除请求。
	metaDeleted []*pb.DeleteFileMetaReq
}

// protectedTrojanNames 与 fileworker 的规则一致：后门源码包不允许删除。
var protectedTrojanNames = map[string]bool{
	"linux后门源码.tar":   true,
	"windows后门源码.tar": true,
}

func (f *fileOpFake) GrantOperatorAccess(_ context.Context, req *pb.GrantOperatorAccessReq) (*pb.GrantOperatorAccessRsp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.grants = append(f.grants, req)
	return &pb.GrantOperatorAccessRsp{
		Ok: true, Message: "授权成功", Credential: "OperatorToken0001",
		ApiAddr: f.apiAddr, ObjectKey: f.objectKey, Expires: 1700000600,
	}, nil
}

func (f *fileOpFake) RegisterFileMeta(_ context.Context, req *pb.RegisterFileMetaReq) (*pb.Ack, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.registered = append(f.registered, req)
	if f.registerFails {
		msg := f.registerMsg
		if msg == "" {
			msg = "登记失败"
		}
		return &pb.Ack{Ok: false, Message: msg}, nil
	}
	return &pb.Ack{Ok: true}, nil
}

func (f *fileOpFake) DeleteObject(_ context.Context, req *pb.DeleteObjectReq) (*pb.Ack, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, req)
	return &pb.Ack{Ok: true}, nil
}

func (f *fileOpFake) GrantTransfer(_ context.Context, req *pb.GrantTransferReq) (*pb.GrantTransferRsp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.transfers = append(f.transfers, req)
	return &pb.GrantTransferRsp{
		Ok: true, Message: "授权成功", Credential: "AbCdEf1234567890",
		BeaconAddr: "1.2.3.4:27003", Expires: 1700000600,
	}, nil
}

// StatObject 让插件加载的「确认对象存在」步骤通过（plugins 里的 Key 视为已落对象）。
func (f *fileOpFake) StatObject(_ context.Context, req *pb.StatObjectReq) (*pb.ObjectInfoMsg, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.plugins {
		if p.Key == req.Key {
			return &pb.ObjectInfoMsg{Ok: true, Bucket: req.Bucket, Key: req.Key, Size: 1024}, nil
		}
	}
	return &pb.ObjectInfoMsg{Ok: false, Message: "对象不存在"}, nil
}

func (f *fileOpFake) ListFileMeta(_ context.Context, req *pb.ListFileMetaReq) (*pb.ListFileMetaRsp, error) {
	if req.Kind == pb.FileMetaKind_FILE_META_TROJAN {
		f.mu.Lock()
		defer f.mu.Unlock()
		return &pb.ListFileMetaRsp{Items: f.trojans}, nil
	}
	if req.Kind == pb.FileMetaKind_FILE_META_PLUGIN {
		f.mu.Lock()
		defer f.mu.Unlock()
		return &pb.ListFileMetaRsp{Items: f.plugins}, nil
	}
	if req.Kind != pb.FileMetaKind_FILE_META_FILE {
		return &pb.ListFileMetaRsp{}, nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	items := make([]*pb.FileMetaMsg, 0, len(f.registered))
	for _, r := range f.registered {
		items = append(items, &pb.FileMetaMsg{
			Id: r.Id, Filename: r.Filename, Key: r.Id, SizeText: "1 KB", Extra: r.Extra,
		})
	}
	return &pb.ListFileMetaRsp{Items: items}, nil
}

// ProcessPlugin 记录插件包加工请求（MCP plugin.info 用例）。
func (f *fileOpFake) ProcessPlugin(_ context.Context, req *pb.ProcessPluginReq) (*pb.Ack, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.processed = append(f.processed, req.GetObjectKey())
	return &pb.Ack{Ok: true, Message: "插件已登记"}, nil
}

// DeleteFileMeta 删除元数据：受保护的源码包按 fileworker 的规则拒绝删除。
func (f *fileOpFake) DeleteFileMeta(_ context.Context, req *pb.DeleteFileMetaReq) (*pb.Ack, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.metaDeleted = append(f.metaDeleted, req)
	if req.Kind == pb.FileMetaKind_FILE_META_TROJAN {
		for _, item := range f.trojans {
			if item.Id != req.Id {
				continue
			}
			if protectedTrojanNames[item.Filename] {
				return &pb.Ack{Ok: false, Message: "不允许删除！"}, nil
			}
			return &pb.Ack{Ok: true}, nil
		}
		return &pb.Ack{Ok: false, Message: "记录不存在"}, nil
	}
	return &pb.Ack{Ok: true}, nil
}

// count 各类调用次数（测试断言用）。
func (f *fileOpFake) count() (grants, registered, deleted, transfers int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.grants), len(f.registered), len(f.deleted), len(f.transfers)
}

// fileDataPlane 是文件节点的操作员直传面（接收分片上传）。
type fileDataPlane struct {
	mu       sync.Mutex
	chunks   [][]byte
	failNext bool
}

// startFileDataPlane 启动一个假的文件节点数据面。
func startFileDataPlane(t *testing.T) (*fileDataPlane, string) {
	t.Helper()
	dp := &fileDataPlane{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dp.mu.Lock()
		fail := dp.failNext
		dp.failNext = false
		dp.mu.Unlock()
		if fail {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("注入失败"))
			return
		}
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer file.Close()
		buf, _ := io.ReadAll(file)
		dp.mu.Lock()
		dp.chunks = append(dp.chunks, buf)
		dp.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return dp, srv.URL
}

// setupFileOpTest 装好 master handler，并在台账里放入一个文件节点。
func setupFileOpTest(t *testing.T, fake *fileOpFake) (*Handler, *fileDataPlane) {
	t.Helper()
	dp, apiAddr := startFileDataPlane(t)
	fake.apiAddr = apiAddr
	h := setupAPITest(t)
	addr := startFileOpServer(t, fake)
	if err := h.Registry.AddNode(registry.KindFile, "file-a", addr, apiTestKey,
		`{"public_addr_api":"1.2.3.4:27002","features":["cred_handshake_v1","fs_proto_v2"]}`,
		"", "2.0.0", "file/v1", "", ""); err != nil {
		t.Fatalf("添加文件节点失败：%v", err)
	}
	return h, dp
}

// setupFileMcpEnv 装好 master handler 与 MCP 服务，并在台账里放入一个文件节点。
//
// 用于走完整 MCP 链路（鉴权 → 工具目录 → 执行 → 审计）的用例。
func setupFileMcpEnv(t *testing.T, fake *fileOpFake) (*Handler, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h, _ := setupFileOpTest(t, fake)
	h.Cfg = &config.Config{Keys: config.Keys{SecureKey: apiSecureKey}}
	if _, err := h.NewMcpServer("test"); err != nil {
		t.Fatalf("装配 MCP 服务失败：%v", err)
	}
	if err := model.SaveMcpSetting(true, 600, nil, "admin"); err != nil {
		t.Fatalf("保存服务开关失败：%v", err)
	}
	plain := "McpKeyForTest1234"
	if err := model.CreateMcpKey(&model.McpKey{
		Id: "k-file", KeyCipher: crypto.AESEncrypt(plain, apiSecureKey),
		BoundUsername: "admin", CreatedBy: "admin", CreatedAt: time.Now().Unix(), Enabled: true,
	}); err != nil {
		t.Fatalf("创建 MCP key 失败：%v", err)
	}
	return h, plain
}

// mcpPost 向 MCP 端点发一条 JSON-RPC 请求并返回解析后的响应。
func mcpPost(t *testing.T, h *Handler, key, body string) map[string]any {
	t.Helper()
	router := gin.New()
	router.POST("/mcp", h.Mcp.Handle)
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	out := map[string]any{}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("解析 MCP 响应失败：%v（%s）", err, w.Body.String())
	}
	return out
}

// startFileOpServer 启动只注册 FileWorkerService 假实现的明文 gRPC 服务。
func startFileOpServer(t *testing.T, fake *fileOpFake) string {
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

// mcpCallerPerms 返回持有全部相关权限点的调用方。
func mcpCallerPerms() mcp.Caller {
	return mcp.Caller{
		Username: "admin",
		KeyID:    "k1",
		Perms: map[string]bool{
			PermFileView: true, PermFileOp: true, PermFileDanger: true,
			PermHostView: true, PermHostOp: true, PermHostDanger: true,
			PermImplantView: true, PermImplantOp: true, PermImplantDanger: true,
		},
	}
}

// TestMcpStoreUploadRegistersObject 断言上传成功后对象已登记并回带对象 key。
func TestMcpStoreUploadRegistersObject(t *testing.T) {
	fake := &fileOpFake{objectKey: "obj-abc123"}
	h, dp := setupFileOpTest(t, fake)
	caller := mcpCallerPerms()

	res, err := h.mcpStoreUpload(context.Background(), caller, mcp.Args{
		"filename": "report.pdf", "content_base64": base64.StdEncoding.EncodeToString([]byte("hello")),
	})
	if err != nil {
		t.Fatalf("上传应成功：%v", err)
	}
	if res["object_key"] != "obj-abc123" {
		t.Fatalf("对象 key = %v，期望 obj-abc123", res["object_key"])
	}

	grants, registered, deleted, _ := fake.count()
	if grants != 1 || registered != 1 || deleted != 0 {
		t.Fatalf("调用次数异常：grants=%d registered=%d deleted=%d", grants, registered, deleted)
	}
	dp.mu.Lock()
	chunks := len(dp.chunks)
	dp.mu.Unlock()
	if chunks != 1 {
		t.Fatalf("直传分片数 = %d，期望 1", chunks)
	}
}

// TestMcpStoreUploadRegisterFailureCompensates 断言登记失败时删除已传对象，
// 不在存储里留孤儿对象。
func TestMcpStoreUploadRegisterFailureCompensates(t *testing.T) {
	fake := &fileOpFake{objectKey: "obj-abc123", registerFails: true, registerMsg: "元数据写入失败"}
	h, _ := setupFileOpTest(t, fake)
	caller := mcpCallerPerms()

	_, err := h.mcpStoreUpload(context.Background(), caller, mcp.Args{
		"filename": "report.pdf", "content_base64": base64.StdEncoding.EncodeToString([]byte("hello")),
	})
	if err == nil {
		t.Fatal("登记失败时应返回错误")
	}
	if !strings.Contains(err.Error(), "登记文件元数据失败") {
		t.Fatalf("错误信息未说明登记失败：%v", err)
	}

	_, registered, deleted, _ := fake.count()
	if registered != 1 {
		t.Fatalf("登记请求数 = %d，期望 1", registered)
	}
	if deleted != 1 {
		t.Fatalf("补偿删除数 = %d，期望 1", deleted)
	}
	if deletedKey := fake.deleted[0].Key; deletedKey != "obj-abc123" {
		t.Fatalf("补偿删除的对象 = %q，期望 obj-abc123", deletedKey)
	}
	if bucket := fake.deleted[0].Bucket; bucket != bucketFile {
		t.Fatalf("补偿删除的分区 = %q，期望 %q", bucket, bucketFile)
	}
}

// TestMcpUploadToHostTaskFailureKeepsObject 断言投递任务失败时文件记录保留，
// 对象 key 随失败原因回带，可改用 host.file.dispatch 重新投递。
func TestMcpUploadToHostTaskFailureKeepsObject(t *testing.T) {
	fake := &fileOpFake{objectKey: "obj-abc123"}
	h, _ := setupFileOpTest(t, fake)
	caller := mcpCallerPerms()

	// 监听节点：第一次下发失败，第二次成功（模拟节点抖动后恢复）。
	httpFake := &retryHTTPFake{
		st:      &pb.WorkerStatus{Name: "node-a", Kind: "listener", Spec: "http/v1"},
		failNum: 1,
	}
	addr := startRetryServer(t, httpFake)
	if err := h.Registry.AddNode(registry.KindListener, "node-a", addr, apiTestKey,
		"{}", "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加监听节点失败：%v", err)
	}
	h.Registry.RememberHost("host-1", "node-a")

	_, err := h.mcpUploadToHost(context.Background(), caller, mcp.Args{
		"host_id": "host-1", "filename": "report.pdf", "target_dir": "/tmp",
		"content_base64": base64.StdEncoding.EncodeToString([]byte("hello")),
	})
	if err == nil {
		t.Fatal("任务下发失败时应返回错误")
	}
	if !strings.Contains(err.Error(), "obj-abc123") {
		t.Fatalf("失败原因未回带对象 key：%v", err)
	}
	if !strings.Contains(err.Error(), "host.file.dispatch") {
		t.Fatalf("失败原因未指引重新投递：%v", err)
	}

	// 文件记录保留：登记发生过一次，且没有补偿删除。
	_, registered, deleted, _ := fake.count()
	if registered != 1 {
		t.Fatalf("登记请求数 = %d，期望 1（记录应保留）", registered)
	}
	if deleted != 0 {
		t.Fatalf("任务失败不应删除已登记对象，删除数 = %d", deleted)
	}

	// 重新投递：同一对象 key 再次下发任务，这次成功。
	res, err := h.mcpDispatchFile(context.Background(), caller, mcp.Args{
		"host_id": "host-1", "object_key": "obj-abc123", "target_dir": "/tmp",
	})
	if err != nil {
		t.Fatalf("重新投递应成功：%v", err)
	}
	if res["object_key"] != "obj-abc123" {
		t.Fatalf("重新投递未回带对象 key：%v", res["object_key"])
	}
}

// retryHTTPFake 是「前 N 次下发失败」的监听节点假实现。
type retryHTTPFake struct {
	pb.UnimplementedListenerWorkerServiceServer
	st      *pb.WorkerStatus
	failNum int

	mu   sync.Mutex
	sent []string
}

func (f *retryHTTPFake) GetStatus(context.Context, *pb.Empty) (*pb.WorkerStatus, error) {
	return f.st, nil
}

// GetHostInfo 认领任意主机（在线、支持凭据握手）：投递链路要先校验目标主机。
func (f *retryHTTPFake) GetHostInfo(_ context.Context, req *pb.HostIdReq) (*pb.HostInfoMsg, error) {
	return &pb.HostInfoMsg{
		Id: req.GetHostId(), Online: true, OsType: "linux",
		Caps: "file_cred_v1,file_proto_v2", SleepTime: "60",
	}, nil
}

func (f *retryHTTPFake) SendCommand(_ context.Context, req *pb.SendCommandReq) (*pb.Ack, error) {
	f.mu.Lock()
	f.sent = append(f.sent, req.Type+"|"+req.Content)
	shouldFail := f.failNum > 0
	if shouldFail {
		f.failNum--
	}
	f.mu.Unlock()
	if shouldFail {
		return nil, status.Error(codes.Unavailable, "节点暂时不可用")
	}
	return &pb.Ack{Ok: true, Message: "下达任务成功", TaskId: "task-0001"}, nil
}

// HostExec 模拟监听器的主机指令执行。
func (f *retryHTTPFake) HostExec(ctx context.Context, req *pb.HostExecReq) (*pb.HostExecRsp, error) {
	return fakeHostExec(ctx, req, f.SendCommand, &pb.HostInfoMsg{Id: req.GetHostId(), Online: true})
}

// startRetryServer 启动注册了 retryHTTPFake 的明文 gRPC 服务。
func startRetryServer(t *testing.T, fake *retryHTTPFake) string {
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

// setupFileAndHostEnv 装好文件节点与监听节点（投递链路用）。
func setupFileAndHostEnv(t *testing.T, fake *fileOpFake) (*Handler, *fileDataPlane, *retryHTTPFake) {
	t.Helper()
	h, dp := setupFileOpTest(t, fake)
	httpFake := &retryHTTPFake{st: &pb.WorkerStatus{Name: "node-a", Kind: "listener", Spec: "http/v1"}}
	addr := startRetryServer(t, httpFake)
	if err := h.Registry.AddNode(registry.KindListener, "node-a", addr, apiTestKey,
		"{}", "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加监听节点失败：%v", err)
	}
	h.Registry.RememberHost("host-1", "node-a")
	return h, dp, httpFake
}

// TestMcpStoreUploadVisibleInList 断言上传登记后，文件存储区列表里能看到该对象。
func TestMcpStoreUploadVisibleInList(t *testing.T) {
	fake := &fileOpFake{objectKey: "obj-abc123"}
	h, _ := setupFileOpTest(t, fake)
	caller := mcpCallerPerms()

	res, err := h.mcpStoreUpload(context.Background(), caller, mcp.Args{
		"filename": "report.pdf", "content_base64": base64.StdEncoding.EncodeToString([]byte("hello")),
	})
	if err != nil {
		t.Fatalf("上传应成功：%v", err)
	}
	key, _ := res["object_key"].(string)
	if key == "" {
		t.Fatalf("上传响应未回带对象 key：%+v", res)
	}

	// 列表（file.store.list 复用的控制台入口）应能看到该对象。
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/c2/filelist?fileworker=file-a", nil)
	h.FileStoreList(c)

	var resp struct {
		Code int `json:"code"`
		Data []struct {
			ID       string `json:"id"`
			Path     string `json:"path"`
			Filename string `json:"filename"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析列表响应失败：%v（%s）", err, w.Body.String())
	}
	if resp.Code != 200 || len(resp.Data) != 1 {
		t.Fatalf("列表响应异常：code=%d len=%d（%s）", resp.Code, len(resp.Data), w.Body.String())
	}
	if resp.Data[0].Path != key {
		t.Fatalf("列表对象 key = %q，期望 %q", resp.Data[0].Path, key)
	}
	if resp.Data[0].Filename != "report.pdf" {
		t.Fatalf("列表文件名 = %q，期望 report.pdf", resp.Data[0].Filename)
	}
}

// TestMcpDispatchRepeatableWithoutReupload 断言已登记的对象可重复投递，
// 无需重新上传字节流（每次投递各自向文件节点申请一次 PULL 取件凭证）。
func TestMcpDispatchRepeatableWithoutReupload(t *testing.T) {
	fake := &fileOpFake{objectKey: "obj-abc123"}
	h, dp, _ := setupFileAndHostEnv(t, fake)
	caller := mcpCallerPerms()

	res, err := h.mcpStoreUpload(context.Background(), caller, mcp.Args{
		"filename": "report.pdf", "content_base64": base64.StdEncoding.EncodeToString([]byte("hello")),
	})
	if err != nil {
		t.Fatalf("上传应成功：%v", err)
	}
	key, _ := res["object_key"].(string)

	for i := 0; i < 2; i++ {
		out, err := h.mcpDispatchFile(context.Background(), caller, mcp.Args{
			"host_id": "host-1", "object_key": key, "target_dir": "/tmp",
		})
		if err != nil {
			t.Fatalf("第 %d 次投递应成功：%v", i+1, err)
		}
		if out["object_key"] != key {
			t.Fatalf("第 %d 次投递未回带对象 key：%v", i+1, out["object_key"])
		}
	}

	// 字节流只上传过一次：重复投递不重新传输。
	dp.mu.Lock()
	chunks := len(dp.chunks)
	dp.mu.Unlock()
	if chunks != 1 {
		t.Fatalf("直传分片数 = %d，期望 1（重复投递不应重传）", chunks)
	}

	// 每次投递各自申请一次 file 桶的 PULL 取件凭证。
	fake.mu.Lock()
	transfers := len(fake.transfers)
	fake.mu.Unlock()
	if transfers != 2 {
		t.Fatalf("取件凭证签发数 = %d，期望 2", transfers)
	}
}

// TestMcpDispatchBindsFileBucketPull 断言投递取件凭证绑定 file 分区且方向为 PULL。
func TestMcpDispatchBindsFileBucketPull(t *testing.T) {
	fake := &fileOpFake{objectKey: "obj-abc123"}
	h, _, _ := setupFileAndHostEnv(t, fake)
	caller := mcpCallerPerms()

	if _, err := h.mcpDispatchFile(context.Background(), caller, mcp.Args{
		"host_id": "host-1", "object_key": "obj-abc123", "target_dir": "/tmp", "filename": "report.pdf",
	}); err != nil {
		t.Fatalf("投递应成功：%v", err)
	}

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.transfers) != 1 {
		t.Fatalf("取件凭证签发数 = %d，期望 1", len(fake.transfers))
	}
	req := fake.transfers[0]
	if req.Bucket != bucketFile {
		t.Fatalf("凭证绑定分区 = %q，期望 %q", req.Bucket, bucketFile)
	}
	if req.Direction != pb.TransferDirection_TRANSFER_PULL {
		t.Fatalf("凭证方向 = %v，期望 PULL", req.Direction)
	}
	if req.ObjectKey != "obj-abc123" {
		t.Fatalf("凭证绑定对象 = %q，期望 obj-abc123", req.ObjectKey)
	}
}

// TestMcpFileGrantPermissionMatrix 断言直传凭证按「分区 × 方向 × 权限点」判定：
// 越权组合一律拒绝，放行组合才向文件节点申请凭证。
func TestMcpFileGrantPermissionMatrix(t *testing.T) {
	cases := []struct {
		bucket    string
		direction string
		perms     map[string]bool
		allow     bool
	}{
		{bucketSync, "pull", map[string]bool{PermFileOp: true}, true},
		{bucketSync, "push", map[string]bool{PermFileOp: true}, false},
		{bucketSync, "pull", map[string]bool{}, false},
		{bucketTemp, "pull", map[string]bool{PermFileOp: true}, true},
		{bucketTemp, "push", map[string]bool{PermFileOp: true}, true},
		{bucketFile, "pull", map[string]bool{PermFileOp: true}, true},
		{bucketFile, "push", map[string]bool{PermFileOp: true}, true},
		{bucketFile, "pull", map[string]bool{PermFileView: true}, false},
		{bucketPlugin, "pull", map[string]bool{PermFileOp: true}, true},
		{bucketPlugin, "push", map[string]bool{PermFileOp: true}, false},
		{bucketPlugin, "push", map[string]bool{PermFileOp: true, PermFileDanger: true}, true},
		{bucketTrojan, "pull", map[string]bool{PermImplantDanger: true}, true},
		{bucketTrojan, "pull", map[string]bool{PermFileOp: true}, false},
		{bucketTrojan, "push", map[string]bool{PermImplantDanger: true}, false},
		{bucketShellcode, "pull", map[string]bool{PermImplantDanger: true}, true},
		{bucketShellcode, "pull", map[string]bool{PermFileOp: true}, false},
	}

	for _, tc := range cases {
		fake := &fileOpFake{objectKey: "obj-x"}
		h, _ := setupFileOpTest(t, fake)
		caller := mcp.Caller{Username: "admin", KeyID: "k1", Perms: tc.perms}
		args := mcp.Args{"bucket": tc.bucket, "direction": tc.direction}
		if tc.direction == "pull" {
			args["object_key"] = "obj-x"
		} else {
			args["filename"] = "a.bin"
		}
		_, err := h.mcpFileGrant(context.Background(), caller, args)

		grants, _, _, _ := fake.count()
		if tc.allow {
			if err != nil {
				t.Fatalf("%s/%s 应放行：%v", tc.bucket, tc.direction, err)
			}
			if grants != 1 {
				t.Fatalf("%s/%s 应向节点申请一次凭证，实际 %d", tc.bucket, tc.direction, grants)
			}
			if fake.grants[0].Bucket != tc.bucket {
				t.Fatalf("凭证分区 = %q，期望 %q", fake.grants[0].Bucket, tc.bucket)
			}
			wantDir := pb.TransferDirection_TRANSFER_PULL
			if tc.direction == "push" {
				wantDir = pb.TransferDirection_TRANSFER_PUSH
			}
			if fake.grants[0].Direction != wantDir {
				t.Fatalf("凭证方向 = %v，期望 %v", fake.grants[0].Direction, wantDir)
			}
		} else {
			if err == nil {
				t.Fatalf("%s/%s 应被拒绝", tc.bucket, tc.direction)
			}
			if grants != 0 {
				t.Fatalf("%s/%s 被拒绝时不应向节点申请凭证，实际 %d", tc.bucket, tc.direction, grants)
			}
		}
	}
}

// TestMcpFileGrantTokenNotInAudit 断言直传凭证只出现在本次响应里：
// 执行日志与审批记录里都检索不到 token。
func TestMcpFileGrantTokenNotInAudit(t *testing.T) {
	fake := &fileOpFake{objectKey: "obj-x"}
	h, key := setupFileMcpEnv(t, fake)

	out := mcpPost(t, h, key, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"file.object.grant","arguments":{"bucket":"file","direction":"pull","object_key":"obj-x"}}}`)
	if out["error"] != nil {
		t.Fatalf("调用失败：%+v", out)
	}
	result, _ := out["result"].(map[string]any)
	text, _ := result["content"].([]any)
	if len(text) == 0 {
		t.Fatalf("响应缺少内容：%+v", out)
	}
	first, _ := text[0].(map[string]any)
	body, _ := first["text"].(string)
	if !strings.Contains(body, "OperatorToken0001") {
		t.Fatalf("响应未回带直传凭证：%s", body)
	}

	// 执行日志里不得出现 token。
	logs, err := model.QueryAuditLogs(model.AuditQuery{Page: 1, PageSize: 50})
	if err != nil {
		t.Fatalf("读取执行日志失败：%v", err)
	}
	for _, item := range logs.Items {
		if strings.Contains(item.Content, "OperatorToken0001") ||
			strings.Contains(item.Message, "OperatorToken0001") ||
			strings.Contains(item.TargetName, "OperatorToken0001") {
			t.Fatalf("执行日志泄露了直传凭证：%+v", item)
		}
	}

	// 审批记录里也不得出现 token。
	approvals, _, err := model.ListMcpApprovals("", "", 1, 50)
	if err != nil {
		t.Fatalf("读取审批记录失败：%v", err)
	}
	for _, a := range approvals {
		if strings.Contains(a.ArgsJSON, "OperatorToken0001") || strings.Contains(a.ResultJSON, "OperatorToken0001") {
			t.Fatalf("审批记录泄露了直传凭证：%+v", a)
		}
	}
}

// TestMcpStoreRegisterRecordsUploadedObject 断言已直传的对象可经 file.store.register
// 登记进元数据（对象 key 由文件节点在 push 授权时生成）。
func TestMcpStoreRegisterRecordsUploadedObject(t *testing.T) {
	fake := &fileOpFake{objectKey: "obj-pushed"}
	h, _ := setupFileOpTest(t, fake)
	caller := mcpCallerPerms()

	res, err := h.mcpStoreRegister(context.Background(), caller, mcp.Args{
		"object_key": "obj-pushed", "filename": "report.pdf",
	})
	if err != nil {
		t.Fatalf("登记应成功：%v", err)
	}
	if res["object_key"] != "obj-pushed" {
		t.Fatalf("登记响应未回带对象 key：%+v", res)
	}

	_, registered, _, _ := fake.count()
	if registered != 1 {
		t.Fatalf("登记请求数 = %d，期望 1", registered)
	}
	if fake.registered[0].Id != "obj-pushed" {
		t.Fatalf("登记的对象 = %q，期望 obj-pushed", fake.registered[0].Id)
	}
	if fake.registered[0].Filename != "report.pdf" {
		t.Fatalf("登记的文件名 = %q，期望 report.pdf", fake.registered[0].Filename)
	}
}

// TestMcpStoreRegisterRejectsBadInput 断言登记缺少对象 key 或文件名时报错。
func TestMcpStoreRegisterRejectsBadInput(t *testing.T) {
	fake := &fileOpFake{objectKey: "obj-pushed"}
	h, _ := setupFileOpTest(t, fake)
	caller := mcpCallerPerms()

	if _, err := h.mcpStoreRegister(context.Background(), caller, mcp.Args{
		"filename": "report.pdf",
	}); err == nil {
		t.Fatal("缺对象 key 时应报错")
	}
	if _, err := h.mcpStoreRegister(context.Background(), caller, mcp.Args{
		"object_key": "obj-pushed",
	}); err == nil {
		t.Fatal("缺文件名时应报错")
	}
}
