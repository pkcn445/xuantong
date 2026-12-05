package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gorilla/websocket"
	"google.golang.org/grpc"

	"xuantong/internal/master/mcp"
	"xuantong/internal/master/registry"
	"xuantong/internal/master/termrelay"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
)

// relayFakeTerminal 起一个伪终端端点：校验操作员凭证，把文本输入回显成二进制帧。
func relayFakeTerminal(t *testing.T, token string) string {
	t.Helper()
	up := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			mt, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if mt != websocket.TextMessage {
				continue
			}
			_ = conn.WriteMessage(websocket.BinaryMessage, []byte("out:"+string(msg)))
		}
	}))
	t.Cleanup(srv.Close)
	return "ws://" + srv.Listener.Addr().String()
}

// relayFakePty 是只实现会话铸发与回收的假终端节点。
type relayFakePty struct {
	pb.UnimplementedPtyWorkerServiceServer

	wsAddr string
	token  string

	mu     sync.Mutex
	closed []string
}

func (f *relayFakePty) GetStatus(context.Context, *pb.Empty) (*pb.WorkerStatus, error) {
	return &pb.WorkerStatus{Name: "pty-a", Kind: "pty", Spec: "pty/v1"}, nil
}

func (f *relayFakePty) CreateSession(context.Context, *pb.CreateSessionReq) (*pb.CreateSessionRsp, error) {
	return &pb.CreateSessionRsp{
		Ok: true, SessionId: "sess-1", WsAddr: f.wsAddr,
		BeaconKey: "beaconkey12345678", OperatorToken: f.token,
	}, nil
}

func (f *relayFakePty) CloseSession(_ context.Context, req *pb.SessionIdReq) (*pb.Ack, error) {
	f.mu.Lock()
	f.closed = append(f.closed, req.SessionId)
	f.mu.Unlock()
	return &pb.Ack{Ok: true}, nil
}

func (f *relayFakePty) closedSessions() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.closed...)
}

// relayFakeNc 是只实现操作员会话铸发的假 NC 节点。
type relayFakeNc struct {
	pb.UnimplementedNcWorkerServiceServer

	wsAddr string
	token  string
}

func (f *relayFakeNc) GetStatus(context.Context, *pb.Empty) (*pb.WorkerStatus, error) {
	return &pb.WorkerStatus{Name: "nc-a", Kind: "nc", Spec: "nc/v1"}, nil
}

func (f *relayFakeNc) CreateOperatorSession(_ context.Context, req *pb.CreateNcSessionReq) (*pb.CreateNcSessionRsp, error) {
	return &pb.CreateNcSessionRsp{
		Ok: true, HostId: req.HostId, WsAddr: f.wsAddr, OperatorToken: f.token,
	}, nil
}

// startRelayFakeServer 启动一个只注册单个 worker 服务的明文 gRPC 服务。
func startRelayFakeServer(t *testing.T, register func(*grpc.Server)) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	srv := pbrpc.NewServer(apiTestKey)
	register(srv)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() {
		srv.Stop()
		_ = lis.Close()
	})
	return lis.Addr().String()
}

// setupRelayMcpTest 装配带监听器、终端与 NC 节点的 master 环境。
func setupRelayMcpTest(t *testing.T) (*Handler, *mcp.Catalog, *relayFakePty) {
	t.Helper()
	h, cat, fake := setupTaskMcpTest(t, false)
	// 终端面是破坏性切换：主机须声明支持会话密钥，否则 master fail-closed 拦截。
	fake.hostInfo = &pb.HostInfoMsg{Id: "host-1", Online: true, Caps: "dp_key_v1"}

	ptyFake := &relayFakePty{wsAddr: relayFakeTerminal(t, "pty-token"), token: "pty-token"}
	ptyAddr := startRelayFakeServer(t, func(srv *grpc.Server) {
		pb.RegisterPtyWorkerServiceServer(srv, ptyFake)
	})
	if err := h.Registry.AddNode(registry.KindPty, "pty-a", ptyAddr, apiTestKey,
		`{"features":["dp_key_v1"]}`, "", "2.0.0", "pty/v1", "", ""); err != nil {
		t.Fatalf("添加终端节点失败：%v", err)
	}

	ncFake := &relayFakeNc{wsAddr: relayFakeTerminal(t, "nc-token"), token: "nc-token"}
	ncAddr := startRelayFakeServer(t, func(srv *grpc.Server) {
		pb.RegisterNcWorkerServiceServer(srv, ncFake)
	})
	if err := h.Registry.AddNode(registry.KindNc, "nc-a", ncAddr, apiTestKey,
		"{}", "", "2.0.0", "nc/v1", "", ""); err != nil {
		t.Fatalf("添加 NC 节点失败：%v", err)
	}
	return h, cat, ptyFake
}

// relayFakeNcRelease 是支持释放调用的假 NC 节点：记录收到的释放请求。
type relayFakeNcRelease struct {
	relayFakeNc

	mu       sync.Mutex
	released []*pb.ReleaseNcSessionReq
}

func (f *relayFakeNcRelease) ReleaseOperatorSession(_ context.Context, req *pb.ReleaseNcSessionReq) (*pb.Ack, error) {
	f.mu.Lock()
	f.released = append(f.released, req)
	f.mu.Unlock()
	return &pb.Ack{Ok: true, Message: "终端占用已释放"}, nil
}

func (f *relayFakeNcRelease) releasedRequests() []*pb.ReleaseNcSessionReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*pb.ReleaseNcSessionReq(nil), f.released...)
}

// relayRejectTerminal 起一个拒绝一切终端握手的端点：用来模拟挂载失败。
func relayRejectTerminal(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(srv.Close)
	return "ws://" + srv.Listener.Addr().String()
}

// setupRelayNcTest 装配带一个指定 NC 假节点的 master 环境。
func setupRelayNcTest(t *testing.T, ncFake pb.NcWorkerServiceServer) (*Handler, *mcp.Catalog) {
	t.Helper()
	h, cat, _ := setupTaskMcpTest(t, false)
	ncAddr := startRelayFakeServer(t, func(srv *grpc.Server) {
		pb.RegisterNcWorkerServiceServer(srv, ncFake)
	})
	if err := h.Registry.AddNode(registry.KindNc, "nc-a", ncAddr, apiTestKey,
		"{}", "", "2.0.0", "nc/v1", "", ""); err != nil {
		t.Fatalf("添加 NC 节点失败：%v", err)
	}
	return h, cat
}

// TestNcRelayOpenReleasesOccupancyOnMountFailure 断言挂载失败时 master 立即请求
// 节点释放本次预占，失败原因说明占用已解除。
func TestNcRelayOpenReleasesOccupancyOnMountFailure(t *testing.T) {
	ncFake := &relayFakeNcRelease{relayFakeNc: relayFakeNc{
		wsAddr: relayRejectTerminal(t), token: "nc-token",
	}}
	_, cat := setupRelayNcTest(t, ncFake)

	_, err := runMcpOp(t, cat, "nc.relay.open", mcp.Args{
		"host_id": "nc-host-1", "nc_node": "nc-a",
	})
	if err == nil {
		t.Fatal("挂载失败应返回错误")
	}
	msg := err.Error()
	if !strings.Contains(msg, "打开 NC 终端中转失败") {
		t.Fatalf("失败原因应保留原始挂载失败：%s", msg)
	}
	if !strings.Contains(msg, "占用已释放") {
		t.Fatalf("失败原因未说明占用已释放：%s", msg)
	}

	reqs := ncFake.releasedRequests()
	if len(reqs) != 1 {
		t.Fatalf("应发出一次释放调用，实际 %d 次", len(reqs))
	}
	if reqs[0].GetHostId() != "nc-host-1" || reqs[0].GetOperatorToken() != "nc-token" {
		t.Fatalf("释放调用参数不对：%+v", reqs[0])
	}
}

// TestNcRelayOpenDegradesWhenNodeLacksRelease 断言节点未实现释放调用（UNIMPLEMENTED）
// 时降级：失败原因保留原始原因并说明占用保留到凭证有效期，且台账离线原因不被污染。
func TestNcRelayOpenDegradesWhenNodeLacksRelease(t *testing.T) {
	// relayFakeNc 没有实现 ReleaseOperatorSession：内嵌的 Unimplemented 会回
	// UNIMPLEMENTED，等价于未升级的旧节点。
	ncFake := &relayFakeNc{wsAddr: relayRejectTerminal(t), token: "nc-token"}
	_, cat := setupRelayNcTest(t, ncFake)

	_, err := runMcpOp(t, cat, "nc.relay.open", mcp.Args{
		"host_id": "nc-host-1", "nc_node": "nc-a",
	})
	if err == nil {
		t.Fatal("挂载失败应返回错误")
	}
	msg := err.Error()
	if !strings.Contains(msg, "打开 NC 终端中转失败") {
		t.Fatalf("失败原因应保留原始挂载失败：%s", msg)
	}
	if !strings.Contains(msg, "占用保留到节点侧凭证有效期结束") {
		t.Fatalf("失败原因未说明降级提示：%s", msg)
	}
	if strings.Contains(msg, "占用已释放") {
		t.Fatalf("降级路径不应声称占用已释放：%s", msg)
	}

	var w model.Worker
	if err := model.DB.Where("kind = ? AND name = ?", registry.KindNc, "nc-a").First(&w).Error; err != nil {
		t.Fatalf("读取节点台账失败：%v", err)
	}
	if strings.Contains(strings.ToLower(w.LastError), "unimplemented") {
		t.Fatalf("可选能力探测污染了节点离线原因：%s", w.LastError)
	}
}

// TestRelayOpenDoesNotLeakCredential 断言中转打开后只回 relay_id，不回显终端
// 地址与操作员凭证。
func TestRelayOpenDoesNotLeakCredential(t *testing.T) {
	_, cat, _ := setupRelayMcpTest(t)

	res, err := runMcpOp(t, cat, "host.terminal.relay.open", mcp.Args{
		"host_id": "host-1", "terminal_node": "pty-a",
	})
	if err != nil {
		t.Fatalf("打开中转失败：%v", err)
	}
	relayID, _ := res["relay_id"].(string)
	if relayID == "" {
		t.Fatalf("响应缺少 relay_id：%+v", res)
	}
	raw, _ := json.Marshal(res)
	text := string(raw)
	for _, secret := range []string{"pty-token", "ws://", "operator_token", "ws_addr"} {
		if strings.Contains(text, secret) {
			t.Fatalf("中转结果泄露了凭证内容 %q：%s", secret, text)
		}
	}
}

// TestRelayExecAndClose 覆盖中转的执行、输出采集与关闭后失效。
func TestRelayExecAndClose(t *testing.T) {
	_, cat, _ := setupRelayMcpTest(t)

	res, err := runMcpOp(t, cat, "host.terminal.relay.open", mcp.Args{
		"host_id": "host-1", "terminal_node": "pty-a",
	})
	if err != nil {
		t.Fatalf("打开中转失败：%v", err)
	}
	relayID := res["relay_id"].(string)

	out, err := runMcpOp(t, cat, "host.terminal.relay.exec", mcp.Args{
		"relay_id": relayID, "command": "echo hi", "wait_ms": 2000,
	})
	if err != nil {
		t.Fatalf("执行命令失败：%v", err)
	}
	if got, _ := out["output"].(string); !strings.Contains(got, "echo hi") {
		t.Fatalf("未采集到命令输出：%+v", out)
	}

	// 列表里能看到本 key 的中转。
	list, err := runMcpOp(t, cat, "host.terminal.relay.list", mcp.Args{})
	if err != nil {
		t.Fatalf("列出中转失败：%v", err)
	}
	relays, _ := list["relays"].([]termrelay.Info)
	if len(relays) != 1 || relays[0].RelayID != relayID {
		t.Fatalf("列表内容不对：%+v", list)
	}

	// 关闭后中转失效。
	if _, err := runMcpOp(t, cat, "host.terminal.relay.close", mcp.Args{"relay_id": relayID}); err != nil {
		t.Fatalf("关闭中转失败：%v", err)
	}
	if _, err := runMcpOp(t, cat, "host.terminal.relay.exec", mcp.Args{
		"relay_id": relayID, "command": "echo hi",
	}); err == nil {
		t.Fatal("关闭后不应再能执行")
	}
}

// TestNcRelayOpenExec 覆盖 NC 中转：打开后可直接执行并读到输出。
func TestNcRelayOpenExec(t *testing.T) {
	_, cat, _ := setupRelayMcpTest(t)

	res, err := runMcpOp(t, cat, "nc.relay.open", mcp.Args{
		"host_id": "nc-host-1", "nc_node": "nc-a",
	})
	if err != nil {
		t.Fatalf("打开 NC 中转失败：%v", err)
	}
	relayID, _ := res["relay_id"].(string)
	if relayID == "" {
		t.Fatalf("响应缺少 relay_id：%+v", res)
	}

	out, err := runMcpOp(t, cat, "nc.relay.exec", mcp.Args{
		"relay_id": relayID, "command": "id", "wait_ms": 2000,
	})
	if err != nil {
		t.Fatalf("执行命令失败：%v", err)
	}
	if got, _ := out["output"].(string); !strings.Contains(got, "id") {
		t.Fatalf("未采集到命令输出：%+v", out)
	}
}

// TestRelayKindMismatchRejected 断言两族中转工具不串：超级终端的中转不能用
// nc.relay.* 驱动，反之亦然；各自的 list 也只回自己那一族。
func TestRelayKindMismatchRejected(t *testing.T) {
	_, cat, _ := setupRelayMcpTest(t)

	res, err := runMcpOp(t, cat, "host.terminal.relay.open", mcp.Args{
		"host_id": "host-1", "terminal_node": "pty-a",
	})
	if err != nil {
		t.Fatalf("打开中转失败：%v", err)
	}
	relayID := res["relay_id"].(string)

	if _, err := runMcpOp(t, cat, "nc.relay.exec", mcp.Args{
		"relay_id": relayID, "command": "id",
	}); err == nil {
		t.Fatal("用 NC 工具驱动超级终端中转应被拒绝")
	}
	if _, err := runMcpOp(t, cat, "nc.relay.close", mcp.Args{
		"relay_id": relayID,
	}); err == nil {
		t.Fatal("用 NC 工具关闭超级终端中转应被拒绝")
	}

	list, err := runMcpOp(t, cat, "nc.relay.list", mcp.Args{})
	if err != nil {
		t.Fatalf("列出 NC 中转失败：%v", err)
	}
	relays, _ := list["relays"].([]termrelay.Info)
	if len(relays) != 0 {
		t.Fatalf("NC 列表混入了超级终端中转：%+v", relays)
	}

	// 同族工具照常可用。
	if _, err := runMcpOp(t, cat, "host.terminal.relay.exec", mcp.Args{
		"relay_id": relayID, "command": "echo hi", "wait_ms": 2000,
	}); err != nil {
		t.Fatalf("同族工具执行失败：%v", err)
	}
}

// TestRelayExecDangerousCommandHit 断言中转执行的危险命令会被按次判定命中。
func TestRelayExecDangerousCommandHit(t *testing.T) {
	_, cat, _ := setupRelayMcpTest(t)

	op, _ := cat.Get("host.terminal.relay.exec")
	dangerous, hit, err := op.RiskCheck(mcp.Args{"command": "rm -rf /var/data"})
	if err != nil {
		t.Fatalf("判定报错：%v", err)
	}
	if !dangerous || hit == "" {
		t.Fatalf("中转执行未命中危险规则（命中：%q）", hit)
	}
}
