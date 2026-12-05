package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/internal/master/registry"
	"xuantong/internal/testutil"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
)

const (
	apiTestKey   = "0123456789abcdef"
	apiSecureKey = "abcdef0123456789"
)

type addFakeHTTP struct {
	pb.UnimplementedListenerWorkerServiceServer
	st       *pb.WorkerStatus
	ack      *pb.Ack
	sendErr  error
	hostInfo *pb.HostInfoMsg

	mu      sync.Mutex
	sent    []string
	remark  string
	cleared bool
	modAddr string
}

func (f *addFakeHTTP) GetStatus(context.Context, *pb.Empty) (*pb.WorkerStatus, error) {
	return f.st, nil
}

func (f *addFakeHTTP) GetHostInfo(context.Context, *pb.HostIdReq) (*pb.HostInfoMsg, error) {
	if f.hostInfo == nil {
		// 与未实现时一致：让 Locate 的主机扫描判定为「不属于本节点」。
		return nil, status.Error(codes.NotFound, "host not found")
	}
	return f.hostInfo, nil
}

func (f *addFakeHTTP) SendCommand(_ context.Context, req *pb.SendCommandReq) (*pb.Ack, error) {
	f.mu.Lock()
	f.sent = append(f.sent, req.Type+"|"+req.Content)
	f.mu.Unlock()
	if f.sendErr != nil {
		return nil, f.sendErr
	}
	if f.ack == nil {
		return &pb.Ack{Ok: true}, nil
	}
	return f.ack, nil
}

// HostExec 模拟监听器的主机指令执行：固定指令转 SendCommand，help 直接回文本。
func (f *addFakeHTTP) HostExec(ctx context.Context, req *pb.HostExecReq) (*pb.HostExecRsp, error) {
	info := f.hostInfo
	if info == nil {
		info = &pb.HostInfoMsg{Id: req.GetHostId(), Online: true}
	}
	return fakeHostExec(ctx, req, f.SendCommand, info)
}

// SetHostRemark 记录主机备注（MCP 主机备注工具用例）。
func (f *addFakeHTTP) SetHostRemark(_ context.Context, req *pb.SetHostRemarkReq) (*pb.Ack, error) {
	f.mu.Lock()
	f.remark = req.GetRemark()
	f.mu.Unlock()
	return &pb.Ack{Ok: true}, nil
}

// ClearTaskResults 记录任务日志清空（MCP 清空任务日志工具用例）。
func (f *addFakeHTTP) ClearTaskResults(_ context.Context, _ *pb.HostIdReq) (*pb.Ack, error) {
	f.mu.Lock()
	f.cleared = true
	f.mu.Unlock()
	return &pb.Ack{Ok: true}, nil
}

// ModConfig 记录回连地址修改（MCP worker.server.set 用例）。
func (f *addFakeHTTP) ModConfig(_ context.Context, req *pb.ModConfigReq) (*pb.Ack, error) {
	f.mu.Lock()
	f.modAddr = req.GetPublicAddr()
	f.mu.Unlock()
	return &pb.Ack{Ok: true}, nil
}

// GeneratePayload 模拟监听器现场生成载荷（注入与克隆链路用）。
func (f *addFakeHTTP) GeneratePayload(context.Context, *pb.GeneratePayloadReq) (*pb.GeneratePayloadRsp, error) {
	return &pb.GeneratePayloadRsp{
		Ok: true, ArtifactRole: "windows", Sha256: "abc123",
		SizeBytes: 123, Filename: "shellcode.hex",
		ShellcodeObjectKey: "vb-inject-test",
	}, nil
}

// sentCommands 返回已下发的任务（类型|内容）。
func (f *addFakeHTTP) sentCommands() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.sent...)
}

func setupAPITest(t *testing.T) *Handler {
	t.Helper()
	testutil.OpenDB(t, filepath.Join(t.TempDir(), "master.db"))
	if err := model.AutoMigrate(model.DB, model.CenterModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	seedPermFixture(t)
	reg := registry.New(apiSecureKey)
	return &Handler{Registry: reg, Logf: func(path, msg string) { model.SystemLog(path, msg) }}
}

// startAddFakeServer 启动只实现 GetStatus 的明文 gRPC 服务。
func startAddFakeServer(t *testing.T, st *pb.WorkerStatus) (string, int) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	srv := pbrpc.NewServer(apiTestKey)
	pb.RegisterListenerWorkerServiceServer(srv, &addFakeHTTP{st: st})
	go func() { _ = srv.Serve(lis) }()
	var once sync.Once
	t.Cleanup(func() {
		once.Do(func() {
			srv.Stop()
			_ = lis.Close()
		})
	})
	return lis.Addr().String(), lis.Addr().(*net.TCPAddr).Port
}

func callWorkerAdd(t *testing.T, h *Handler, ip string, port int, key, role string) (int, string) {
	t.Helper()
	return callWorkerAddRemark(t, h, ip, port, key, role, "")
}

func callWorkerAddRemark(t *testing.T, h *Handler, ip string, port int, key, role, remark string) (int, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"ip": ip, "port": port, "key": key, "remark": remark})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/worker/add", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("role", role)
	c.Set("username", testUserOfRole(role))
	h.WorkerAdd(c)

	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return resp.Code, resp.Message
}

func TestWorkerAddSuccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	addr, port := startAddFakeServer(t, &pb.WorkerStatus{
		Name: "node-a", Kind: "listener", Spec: "http/v1", Version: "2.0.0",
		MetaJson:   `{"public_addr":"1.2.3.4:27001","routes":["a","b","c","d","e","f"]}`,
		DetailJson: `{"system":{"os":"Ubuntu 22.04","cpu_cores":8}}`,
		// 添加节点时必须保存节点自述的能力清单。
		CapabilityJson: capabilityJSONWith(t, registry.KindListener, "http/v1", "custom.workeradd"),
	})

	code, msg := callWorkerAdd(t, h, "127.0.0.1", port, apiTestKey, "admin")
	if code != 200 {
		t.Fatalf("添加节点应成功，实际 code=%d msg=%s", code, msg)
	}
	w, err := model.GetWorker(registry.KindListener, "node-a")
	if err != nil {
		t.Fatalf("台账未写入：%v", err)
	}
	if w.Addr != addr {
		t.Fatalf("台账地址不符：%q != %q", w.Addr, addr)
	}
	if w.KeyCipher == apiTestKey || w.KeyCipher == "" {
		t.Fatalf("接入密钥未加密落库：%q", w.KeyCipher)
	}
	if w.MetaJSON == "" {
		t.Fatal("台账未保存公开端点信息")
	}
	if w.DetailJSON != `{"system":{"os":"Ubuntu 22.04","cpu_cores":8}}` {
		t.Fatalf("台账未保存状态详情：%q", w.DetailJSON)
	}
	if !strings.Contains(w.CapabilityJSON, "custom.workeradd") {
		t.Fatalf("台账未保存节点自述能力清单：%q", w.CapabilityJSON)
	}
}

func TestWorkerAddSavesAndPreservesRemark(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	_, port := startAddFakeServer(t, &pb.WorkerStatus{
		Name: "node-a", Kind: "listener", Spec: "http/v1", Version: "2.0.0",
	})

	code, msg := callWorkerAddRemark(t, h, "127.0.0.1", port, apiTestKey, "admin", "主力节点")
	if code != 200 {
		t.Fatalf("添加节点应成功：code=%d msg=%s", code, msg)
	}
	w, _ := model.GetWorker(registry.KindListener, "node-a")
	if w.Remark != "主力节点" {
		t.Fatalf("备注未保存：%q", w.Remark)
	}

	code, msg = callWorkerAddRemark(t, h, "127.0.0.1", port, apiTestKey, "admin", "")
	if code != 200 {
		t.Fatalf("重新添加应成功：code=%d msg=%s", code, msg)
	}
	w, _ = model.GetWorker(registry.KindListener, "node-a")
	if w.Remark != "主力节点" {
		t.Fatalf("重新添加不应清空备注：%q", w.Remark)
	}
}

func TestSendTaskRecordsTaskStatOnSuccessOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	fake := &addFakeHTTP{
		st:  &pb.WorkerStatus{Name: "node-a", Kind: "listener", Spec: "http/v1", Version: "2.0.0"},
		ack: &pb.Ack{Ok: true},
	}
	addr, _ := startServerWithFake(t, fake)
	if err := h.Registry.AddNode(registry.KindListener, "node-a", addr, apiTestKey,
		`{}`, "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加节点失败：%v", err)
	}
	h.Registry.RememberHost("host-1", "node-a")

	today := time.Now().Format("2006-01-02")
	if ok, msg := h.sendTask("host-1", "0xA1", "whoami", "tester"); !ok {
		t.Fatalf("任务下发应成功：%s", msg)
	}
	total, day, err := model.TaskStatTotals(today)
	if err != nil {
		t.Fatalf("读取任务统计失败：%v", err)
	}
	if total != 1 || day != 1 {
		t.Fatalf("成功任务应计数：total=%d today=%d", total, day)
	}

	fake.ack = &pb.Ack{Ok: false, Message: "主机非存活"}
	if ok, _ := h.sendTask("host-1", "0xA1", "whoami", "tester"); ok {
		t.Fatal("业务失败的任务不应计入成功")
	}
	total, day, _ = model.TaskStatTotals(today)
	if total != 1 || day != 1 {
		t.Fatalf("失败任务不应计数：total=%d today=%d", total, day)
	}
}

// startServerWithFake 启动只注册给定 ListenerWorkerService 假实现的明文 gRPC 服务。
func startServerWithFake(t *testing.T, fake *addFakeHTTP) (string, int) {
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
	return lis.Addr().String(), lis.Addr().(*net.TCPAddr).Port
}

func TestWorkerListReturnsDetailJSONWithoutKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	detail := `{"system":{"os":"Ubuntu 22.04"}}`
	meta := `{"public_addr":"1.2.3.4:27001","routes":["a","b","c","d","e","f"],` +
		`"profile":{"name":"default","scheme":"https","mount_prefix":"/api/v1",` +
		`"encoding":"base64","sleep_seconds":10,"jitter_percent":20,"max_retry":5,` +
		`"tls_enabled":true,"pin_sha256":"` + strings.Repeat("ab", 32) + `","user_agent":"UA"}}`
	_, port := startAddFakeServer(t, &pb.WorkerStatus{
		Name: "node-a", Kind: "listener", Spec: "http/v1", Version: "2.0.0",
		MetaJson: meta, DetailJson: detail,
	})
	if code, msg := callWorkerAdd(t, h, "127.0.0.1", port, apiTestKey, "admin"); code != 200 {
		t.Fatalf("添加节点失败：code=%d msg=%s", code, msg)
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/worker/list", nil)
	h.WorkerList(c)

	var resp struct {
		Code int              `json:"code"`
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败：%v", err)
	}
	if resp.Code != 200 || len(resp.Data) != 1 {
		t.Fatalf("节点列表响应异常：code=%d len=%d", resp.Code, len(resp.Data))
	}
	item := resp.Data[0]
	if item["detail_json"] != detail {
		t.Fatalf("detail_json 未透出：%v", item["detail_json"])
	}
	for _, forbidden := range []string{"key", "access_key", "key_cipher"} {
		if _, ok := item[forbidden]; ok {
			t.Fatalf("节点列表不应包含字段 %q：%+v", forbidden, item)
		}
	}
	// 塑形配置是监听器自己的本地配置：master 不感知，也不透出摘要。
	if _, ok := item["profile"]; ok {
		t.Fatalf("节点列表不应透出 profile：%+v", item)
	}
}

func TestWorkerAddWrongKeyWritesNothing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	_, port := startAddFakeServer(t, &pb.WorkerStatus{Name: "node-a", Kind: "listener"})

	code, msg := callWorkerAdd(t, h, "127.0.0.1", port, "wrongkeywrongkey", "admin")
	if code == 200 || !strings.Contains(msg, "密钥校验失败") {
		t.Fatalf("错误密钥应被拒绝，实际 code=%d msg=%s", code, msg)
	}
	if list, _ := model.ListWorkers(""); len(list) != 0 {
		t.Fatalf("失败添加不应写台账，实际 %d 条", len(list))
	}
}

func TestWorkerAddUnreachableWritesNothing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	port := lis.Addr().(*net.TCPAddr).Port
	_ = lis.Close()

	code, msg := callWorkerAdd(t, h, "127.0.0.1", port, apiTestKey, "admin")
	if code == 200 || !strings.Contains(msg, "不可达") {
		t.Fatalf("不可达节点应被拒绝，实际 code=%d msg=%s", code, msg)
	}
	if list, _ := model.ListWorkers(""); len(list) != 0 {
		t.Fatalf("失败添加不应写台账，实际 %d 条", len(list))
	}
}

func TestWorkerAddRejectsNonAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	code, msg := callWorkerAdd(t, h, "127.0.0.1", 7910, apiTestKey, "user")
	if code != 403 || msg != "权限不足" {
		t.Fatalf("非管理员应被拒绝，实际 code=%d msg=%s", code, msg)
	}
}

func TestWorkerAddRejectsBadPort(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	code, _ := callWorkerAdd(t, h, "127.0.0.1", 0, apiTestKey, "admin")
	if code != 400 {
		t.Fatalf("非法端口应返回 400，实际 %d", code)
	}
}
