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
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
)

// fakePtyNode 是 PtyWorkerService 的假实现，记录会话铸发与回收，便于断言编排行为。
type fakePtyNode struct {
	pb.UnimplementedPtyWorkerServiceServer

	mu          sync.Mutex
	created     []string // 已铸发的会话 ID
	closed      []string // 已回收的会话 ID
	createErr   error
	rspOK       bool
	wsAddr      string
	beaconKey   string
	operatorTok string
}

func (f *fakePtyNode) GetStatus(context.Context, *pb.Empty) (*pb.WorkerStatus, error) {
	return &pb.WorkerStatus{Name: "pty-a", Kind: "pty", Spec: "pty/v1", Version: "1.0.0"}, nil
}

func (f *fakePtyNode) CreateSession(_ context.Context, req *pb.CreateSessionReq) (*pb.CreateSessionRsp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return nil, f.createErr
	}
	id := "sess-" + req.HostId
	f.created = append(f.created, id)
	return &pb.CreateSessionRsp{
		Ok:            f.rspOK,
		SessionId:     id,
		WsAddr:        f.wsAddr,
		BeaconKey:     f.beaconKey,
		OperatorToken: f.operatorTok,
	}, nil
}

func (f *fakePtyNode) CloseSession(_ context.Context, req *pb.SessionIdReq) (*pb.Ack, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = append(f.closed, req.SessionId)
	return &pb.Ack{Ok: true}, nil
}

func (f *fakePtyNode) closedSessions() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.closed...)
}

// startPtyFakeServer 启动只注册 PtyWorkerService 假实现的明文 gRPC 服务。
func startPtyFakeServer(t *testing.T, fake *fakePtyNode) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	srv := pbrpc.NewServer(apiTestKey)
	pb.RegisterPtyWorkerServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	var once sync.Once
	t.Cleanup(func() {
		once.Do(func() {
			srv.Stop()
			_ = lis.Close()
		})
	})
	return lis.Addr().String()
}

// callPTY 调 PTYTask 并解析响应。
func callPTY(t *testing.T, h *Handler, id, worker, exec string) (int, string, map[string]any) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"id": id, "worker": worker, "exec": exec})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/pty", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("username", "tester")
	c.Set("role", "admin")
	h.PTYTask(c)

	var resp struct {
		Code    int            `json:"code"`
		Message string         `json:"message"`
		Data    map[string]any `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return resp.Code, resp.Message, resp.Data
}

// setupPtyTest 准备一个含 http 节点与 pty 节点的台账环境。
func setupPtyTest(t *testing.T) (*Handler, *fakePtyNode, *addFakeHTTP) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)

	ptyFake := &fakePtyNode{
		rspOK:       true,
		wsAddr:      "ws://10.0.0.6:27004/pty/uuid",
		beaconKey:   "0123456789abcdef",
		operatorTok: "operator-token-value",
	}
	ptyAddr := startPtyFakeServer(t, ptyFake)
	if err := h.Registry.AddNode(registry.KindPty, "pty-a", ptyAddr, apiTestKey,
		`{"public_addr":"10.0.0.6:27004","route_path":"/pty/uuid","features":["dp_key_v1"]}`, "", "1.0.0", "pty/v1", "", ""); err != nil {
		t.Fatalf("添加 pty 节点失败：%v", err)
	}

	httpFake := &addFakeHTTP{
		st:  &pb.WorkerStatus{Name: "node-a", Kind: "listener", Spec: "http/v1", Version: "2.0.0"},
		ack: &pb.Ack{Ok: true},
	}
	httpAddr, _ := startServerWithFake(t, httpFake)
	if err := h.Registry.AddNode(registry.KindListener, "node-a", httpAddr, apiTestKey,
		`{}`, "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加 http 节点失败：%v", err)
	}
	h.Registry.RememberHost("host-1", "node-a")
	return h, ptyFake, httpFake
}

// TestPTYTaskSuccess 断言成功路径：铸发会话、下发 0xB3、回带操作员凭证。
func TestPTYTaskSuccess(t *testing.T) {
	h, ptyFake, httpFake := setupPtyTest(t)

	code, msg, data := callPTY(t, h, "host-1", "pty-a", "")
	if code != 200 {
		t.Fatalf("超级终端申请应成功：code=%d msg=%s", code, msg)
	}
	if data["ws_addr"] != "ws://10.0.0.6:27004/pty/uuid" {
		t.Fatalf("未回带终端地址：%v", data)
	}
	if data["operator_token"] != "operator-token-value" {
		t.Fatalf("未回带操作员凭证：%v", data)
	}
	if data["session_id"] != "sess-host-1" {
		t.Fatalf("未回带会话标识：%v", data)
	}
	want := "0xB3|ws://10.0.0.6:27004/pty/uuid|0123456789abcdef|/bin/bash"
	sent := httpFake.sentCommands()
	if len(sent) != 1 || sent[0] != want {
		t.Fatalf("下发的任务内容不符：%v", sent)
	}
	if len(ptyFake.created) != 1 {
		t.Fatalf("应铸发 1 个会话，实际 %d", len(ptyFake.created))
	}
	if len(ptyFake.closedSessions()) != 0 {
		t.Fatalf("成功路径不应回收会话：%v", ptyFake.closedSessions())
	}
}

// TestPTYTaskUsesGivenExec 断言指定的可执行路径被拼进任务内容。
func TestPTYTaskUsesGivenExec(t *testing.T) {
	h, _, httpFake := setupPtyTest(t)

	if code, _, _ := callPTY(t, h, "host-1", "pty-a", "cmd.exe"); code != 200 {
		t.Fatalf("超级终端申请应成功：%d", code)
	}
	want := "0xB3|ws://10.0.0.6:27004/pty/uuid|0123456789abcdef|cmd.exe"
	sent := httpFake.sentCommands()
	if len(sent) != 1 || sent[0] != want {
		t.Fatalf("下发的任务内容不符：%v", sent)
	}
}

// TestPTYTaskDefaultExecByPlatform 断言未指定可执行路径时按主机平台选择缺省终端程序。
func TestPTYTaskDefaultExecByPlatform(t *testing.T) {
	h, _, httpFake := setupPtyTest(t)
	httpFake.hostInfo = &pb.HostInfoMsg{Id: "host-1", OsType: "Windows", Caps: "dp_key_v1"}

	if code, _, _ := callPTY(t, h, "host-1", "pty-a", ""); code != 200 {
		t.Fatalf("超级终端申请应成功：%d", code)
	}
	want := "0xB3|ws://10.0.0.6:27004/pty/uuid|0123456789abcdef|cmd.exe"
	sent := httpFake.sentCommands()
	if len(sent) != 1 || sent[0] != want {
		t.Fatalf("Windows 主机缺省终端应为 cmd.exe：%v", sent)
	}
}

// TestPTYTaskNoPtyNode 断言没有可用终端节点时被拒。
func TestPTYTaskNoPtyNode(t *testing.T) {
	h, _, _ := setupPtyTest(t)

	code, msg, _ := callPTY(t, h, "host-1", "not-exist", "")
	if code == 200 || msg != "请选择一个可用的终端节点" {
		t.Fatalf("缺终端节点应被拒：code=%d msg=%s", code, msg)
	}
}

// TestPTYTaskWrongNodeKind 断言选了非终端节点时被拒（不铸发会话、不下发任务）。
func TestPTYTaskWrongNodeKind(t *testing.T) {
	h, ptyFake, httpFake := setupPtyTest(t)

	code, msg, _ := callPTY(t, h, "host-1", "node-a", "")
	if code == 200 || msg != ptyUnsupportedMsg {
		t.Fatalf("非终端节点应被拒：code=%d msg=%s", code, msg)
	}
	if len(ptyFake.created) != 0 {
		t.Fatalf("类型不匹配不应铸发会话：%v", ptyFake.created)
	}
	if len(httpFake.sentCommands()) != 0 {
		t.Fatalf("类型不匹配不应下发任务：%v", httpFake.sentCommands())
	}
}

// TestPTYTaskSendFailedRecoversSession 断言下发失败时回收已铸发的会话。
func TestPTYTaskSendFailedRecoversSession(t *testing.T) {
	h, ptyFake, httpFake := setupPtyTest(t)
	// 让归属节点拒绝任务下发
	httpFake.ack = &pb.Ack{Ok: false, Message: "主机非存活"}

	code, msg, _ := callPTY(t, h, "host-1", "pty-a", "")
	if code == 200 || msg != "主机非存活" {
		t.Fatalf("下发失败应透出错误：code=%d msg=%s", code, msg)
	}
	closed := ptyFake.closedSessions()
	if len(closed) != 1 || closed[0] != "sess-host-1" {
		t.Fatalf("下发失败应回收会话：%v", closed)
	}
}

// TestPTYTaskHostNotBelongRecoversSession 断言主机无归属节点时也回收会话。
func TestPTYTaskHostNotBelongRecoversSession(t *testing.T) {
	h, ptyFake, _ := setupPtyTest(t)

	code, _, _ := callPTY(t, h, "host-unknown", "pty-a", "")
	if code == 200 {
		t.Fatal("主机无归属节点时应失败")
	}
	closed := ptyFake.closedSessions()
	if len(closed) != 1 || closed[0] != "sess-host-unknown" {
		t.Fatalf("主机离线应回收会话：%v", closed)
	}
}

// TestPTYTaskAuditLogs 断言编排成功与失败都落用户操作日志与系统日志。
func TestPTYTaskAuditLogs(t *testing.T) {
	h, _, _ := setupPtyTest(t)

	if code, _, _ := callPTY(t, h, "host-1", "pty-a", ""); code != 200 {
		t.Fatalf("超级终端申请应成功：%d", code)
	}
	if code, _, _ := callPTY(t, h, "host-1", "not-exist", ""); code == 200 {
		t.Fatal("缺终端节点时应失败")
	}

	var optLogs []model.UserOptLog
	if err := model.DB.Find(&optLogs).Error; err != nil {
		t.Fatalf("读取用户操作日志失败：%v", err)
	}
	if len(optLogs) != 2 {
		t.Fatalf("应有 2 条用户操作日志，实际 %d", len(optLogs))
	}
	var okCount, failCount int
	for _, l := range optLogs {
		if l.Username != "tester" {
			t.Fatalf("操作日志未绑定操作员：%+v", l)
		}
		switch l.Result {
		case "true":
			okCount++
		case "false":
			failCount++
		}
	}
	if okCount != 1 || failCount != 1 {
		t.Fatalf("操作日志结果分布不符：成功 %d 失败 %d", okCount, failCount)
	}

	var sysLogs []model.SystemLogModel
	if err := model.DB.Find(&sysLogs).Error; err != nil {
		t.Fatalf("读取系统日志失败：%v", err)
	}
	if len(sysLogs) < 2 {
		t.Fatalf("应有系统日志记录编排细节，实际 %d", len(sysLogs))
	}
}
