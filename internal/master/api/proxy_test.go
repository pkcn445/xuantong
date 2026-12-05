package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/internal/master/registry"
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
)

type fakeProxyNode struct {
	pb.UnimplementedProxyWorkerServiceServer

	mu        sync.Mutex
	created   []*pb.CreateForwardReq
	removed   []string
	closed    []string
	remarks   []string
	forwards  []*pb.ForwardMsg
	task      string
	taskOK    bool
	createOK  bool
	createMsg string
	// clientKey 是假节点返回的外部客户端凭据；空串表示不返回。
	clientKey string
	// clientKeyOK 为 false 时 GetClientKey 返回失败（模拟存量转发）。
	clientKeyOK bool
	// clientKeyReqs 记录收到的取回请求。
	clientKeyReqs []string

	// 端口探测（ProbePort）。
	probeErr         error
	probePort        int32
	probeUnavailable bool
	probeReason      string
	probeMin         int32
	probeMax         int32
	probeTaken       []int32
	probeReqs        []int32

	// 转发目标探测（ProbeForwardTarget）。
	probeTargetErr  error
	probeTargetRsp  *pb.ProbeForwardRsp
	probeTargetReqs []*pb.ProbeForwardReq

	// 互联通道。
	links          []*pb.UpstreamLinkMsg
	linkCreateErr  error
	linkCreateFail bool
	linkCreated    []*pb.CreateUpstreamLinkReq
	linkRemoved    []string
	linkRemoveErr  error

	// trackCreated 为真时 CreateForward 自动把转发记进列表（TOP 执行用例）。
	trackCreated     bool
	controlConnected bool
}

func (f *fakeProxyNode) GetStatus(context.Context, *pb.Empty) (*pb.WorkerStatus, error) {
	return &pb.WorkerStatus{Name: "proxy-a", Kind: "proxy", Spec: "proxy/v1", Version: "1.0.0"}, nil
}

func (f *fakeProxyNode) CreateForward(_ context.Context, req *pb.CreateForwardReq) (*pb.CreateForwardRsp, error) {
	f.mu.Lock()
	f.created = append(f.created, req)
	if f.trackCreated && f.createOK {
		f.forwards = append(f.forwards, &pb.ForwardMsg{
			Id: req.GetForwardId(), ListenerWorker: req.GetListenerWorker(),
			HostId: req.GetHostId(), HostName: req.GetHostName(), HostIp: req.GetHostIp(),
			HostOs: req.GetHostOs(), Target: req.GetTarget(), ListenPort: req.GetListenPort(),
			PublicAddr: "10.0.0.9:" + strconv.Itoa(int(req.GetListenPort())),
			Status:     "active", ControlConnected: f.controlConnected,
			Mode: req.GetMode(), ExitMode: req.GetExitMode(),
			UpstreamLinkId: req.GetUpstreamLinkId(), RelayTransport: req.GetRelayTransport(),
		})
	}
	f.mu.Unlock()
	return &pb.CreateForwardRsp{
		Ok:            f.createOK,
		Message:       f.createMsg,
		ForwardId:     req.GetForwardId(),
		ControlWsAddr: "ws://10.0.0.9:27006/proxy/uuid",
		AccessKey:     "0123456789abcdef",
		PublicAddr:    "10.0.0.9:" + strconv.Itoa(int(req.GetListenPort())),
		ListenPort:    req.GetListenPort(),
		Target:        req.GetTarget(),
		Status:        "active",
		ClientKey:     f.clientKey,
		Mode:          req.GetMode(),
		ExitMode:      req.GetExitMode(),
	}, nil
}

// GetClientKey 取回外部客户端凭据。
func (f *fakeProxyNode) GetClientKey(_ context.Context, req *pb.ForwardIdReq) (*pb.ClientKeyRsp, error) {
	f.mu.Lock()
	f.clientKeyReqs = append(f.clientKeyReqs, req.GetForwardId())
	f.mu.Unlock()
	if !f.clientKeyOK {
		return &pb.ClientKeyRsp{Ok: false, Message: "该转发没有客户端凭据"}, nil
	}
	return &pb.ClientKeyRsp{
		Ok: true, ForwardId: req.GetForwardId(), ClientKey: f.clientKey,
	}, nil
}

func (f *fakeProxyNode) CloseForward(_ context.Context, req *pb.ForwardIdReq) (*pb.Ack, error) {
	f.mu.Lock()
	f.closed = append(f.closed, req.GetForwardId())
	f.mu.Unlock()
	return &pb.Ack{Ok: true}, nil
}

func (f *fakeProxyNode) RemoveForward(_ context.Context, req *pb.ForwardIdReq) (*pb.Ack, error) {
	f.mu.Lock()
	f.removed = append(f.removed, req.GetForwardId())
	f.mu.Unlock()
	return &pb.Ack{Ok: true}, nil
}

func (f *fakeProxyNode) ListForwards(context.Context, *pb.ListForwardsReq) (*pb.ListForwardsRsp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return &pb.ListForwardsRsp{Forwards: append([]*pb.ForwardMsg(nil), f.forwards...)}, nil
}

func (f *fakeProxyNode) SetForwardRemark(_ context.Context, req *pb.SetForwardRemarkReq) (*pb.Ack, error) {
	f.mu.Lock()
	f.remarks = append(f.remarks, req.GetForwardId()+"|"+req.GetRemark())
	f.mu.Unlock()
	return &pb.Ack{Ok: true}, nil
}

func (f *fakeProxyNode) GetForwardTask(_ context.Context, _ *pb.ForwardIdReq) (*pb.ForwardTaskRsp, error) {
	if !f.taskOK {
		return &pb.ForwardTaskRsp{Ok: false, Message: "隧道已建立"}, nil
	}
	return &pb.ForwardTaskRsp{Ok: true, Content: f.task}, nil
}

// ProbePort 模拟端口探测：port=0 推荐，port>0 检查。
func (f *fakeProxyNode) ProbePort(_ context.Context, req *pb.ProbePortReq) (*pb.ProbePortRsp, error) {
	f.mu.Lock()
	f.probeReqs = append(f.probeReqs, req.GetPort())
	f.mu.Unlock()
	if f.probeErr != nil {
		return nil, f.probeErr
	}
	port := req.GetPort()
	available := true
	reason := ""
	if port == 0 {
		port = f.probePort
		if port == 0 {
			port = 30001
		}
	} else {
		available = !f.probeUnavailable
		reason = f.probeReason
		if !available && reason == "" {
			reason = "端口已被占用"
		}
	}
	min, max := f.probeMin, f.probeMax
	if min <= 0 {
		min = 20000
	}
	if max <= 0 {
		max = 60000
	}
	return &pb.ProbePortRsp{
		Ok: true, Port: port, Available: available, Reason: reason,
		PortMin: min, PortMax: max, TakenPorts: f.probeTaken,
	}, nil
}

// ProbeForwardTarget 模拟经 SOCKS5 出口探测目标。
func (f *fakeProxyNode) ProbeForwardTarget(_ context.Context, req *pb.ProbeForwardReq) (*pb.ProbeForwardRsp, error) {
	f.mu.Lock()
	f.probeTargetReqs = append(f.probeTargetReqs, req)
	f.mu.Unlock()
	if f.probeTargetErr != nil {
		return nil, f.probeTargetErr
	}
	if f.probeTargetRsp != nil {
		return f.probeTargetRsp, nil
	}
	return &pb.ProbeForwardRsp{Ok: true, RttMs: 12}, nil
}

// CreateUpstreamLink 模拟下游节点落互联通道。
func (f *fakeProxyNode) CreateUpstreamLink(_ context.Context, req *pb.CreateUpstreamLinkReq) (*pb.UpstreamLinkRsp, error) {
	f.mu.Lock()
	f.linkCreated = append(f.linkCreated, req)
	f.mu.Unlock()
	if f.linkCreateErr != nil {
		return nil, f.linkCreateErr
	}
	if f.linkCreateFail {
		return &pb.UpstreamLinkRsp{Ok: false, Message: "握手校验失败"}, nil
	}
	f.mu.Lock()
	f.links = append(f.links, &pb.UpstreamLinkMsg{
		Id: req.GetLinkId(), Name: req.GetName(), PeerAddr: req.GetPeerAddr(),
		PeerForwardId: req.GetPeerForwardId(), Status: "active",
		CreatedAt: 1700000000, CreatedBy: req.GetCreatedBy(), Remark: req.GetRemark(),
	})
	f.mu.Unlock()
	return &pb.UpstreamLinkRsp{Ok: true}, nil
}

// ListUpstreamLinks 列出互联通道。
func (f *fakeProxyNode) ListUpstreamLinks(context.Context, *pb.Empty) (*pb.ListUpstreamLinksRsp, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return &pb.ListUpstreamLinksRsp{Links: append([]*pb.UpstreamLinkMsg(nil), f.links...)}, nil
}

// RemoveUpstreamLink 删除互联通道。
func (f *fakeProxyNode) RemoveUpstreamLink(_ context.Context, req *pb.UpstreamLinkIdReq) (*pb.Ack, error) {
	f.mu.Lock()
	f.linkRemoved = append(f.linkRemoved, req.GetLinkId())
	f.mu.Unlock()
	if f.linkRemoveErr != nil {
		return nil, f.linkRemoveErr
	}
	return &pb.Ack{Ok: true}, nil
}

func startProxyFakeServer(t *testing.T, fake *fakeProxyNode) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	srv := pbrpc.NewServer(apiTestKey)
	pb.RegisterProxyWorkerServiceServer(srv, fake)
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

func setupProxyTest(t *testing.T) (*Handler, *fakeProxyNode, *addFakeHTTP) {
	t.Helper()
	h := setupAPITest(t)
	proxyFake := &fakeProxyNode{createOK: true, taskOK: true}
	proxyAddr := startProxyFakeServer(t, proxyFake)
	if err := h.Registry.AddNode(registry.KindProxy, "proxy-a", proxyAddr, apiTestKey,
		`{"public_addr":"10.0.0.9:27006","route_path":"/proxy/uuid","forward_bind":"0.0.0.0","forward_public_host":"10.0.0.9","port_min":20000,"port_max":20100,"features":["proxy_stream_key_v1"]}`,
		"", "1.0.0", "proxy/v1", "", ""); err != nil {
		t.Fatalf("添加代理节点失败：%v", err)
	}

	httpFake := &addFakeHTTP{
		st:  &pb.WorkerStatus{Name: "node-a", Kind: "listener", Spec: "http/v1", Version: "2.0.0"},
		ack: &pb.Ack{Ok: true},
		hostInfo: &pb.HostInfoMsg{
			Id: "host-1", Hostname: "victim", LocalIp: "10.0.0.2",
			OsType: "windows", Online: true, Caps: "proxy_stream_key_v1",
		},
	}
	httpAddr, _ := startServerWithFake(t, httpFake)
	if err := h.Registry.AddNode(registry.KindListener, "node-a", httpAddr, apiTestKey,
		`{}`, "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加 http 节点失败：%v", err)
	}
	h.Registry.RememberHost("host-1", "node-a")
	return h, proxyFake, httpFake
}

type proxyResp struct {
	Code    int            `json:"code"`
	Message string         `json:"message"`
	Data    map[string]any `json:"data"`
}

func callProxyCreate(t *testing.T, h *Handler, params map[string]any, role string) (int, string, string) {
	t.Helper()
	body, _ := json.Marshal(params)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/proxy/create", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("username", testUserOfRole(role))
	c.Set("role", role)
	h.ProxyForwardCreate(c)

	var resp proxyResp
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	return resp.Code, resp.Message, w.Body.String()
}

func defaultCreateParams() map[string]any {
	return map[string]any{
		"worker":          "proxy-a",
		"listener_worker": "node-a",
		"host_id":         "host-1",
		"listen_port":     20080,
		"target":          "127.0.0.1:3389",
		"remark":          "rdp",
	}
}

func TestProxyForwardCreateSuccess(t *testing.T) {
	h, proxyFake, httpFake := setupProxyTest(t)
	code, msg, body := callProxyCreate(t, h, defaultCreateParams(), "admin")
	if code != 200 {
		t.Fatalf("创建失败：code=%d msg=%s body=%s", code, msg, body)
	}
	// 响应含外部客户端凭据（操作员要拿它分发给外部客户端），
	// 但不含后端侧 access key 与控制 ws 地址。
	if strings.Contains(body, "0123456789abcdef") || strings.Contains(body, "ws://") {
		t.Fatalf("响应泄露后端 key/ws：%s", body)
	}
	if len(proxyFake.created) != 1 {
		t.Fatalf("CreateForward 调用次数 = %d", len(proxyFake.created))
	}
	req := proxyFake.created[0]
	if req.GetListenerWorker() != "node-a" || req.GetHostId() != "host-1" ||
		req.GetListenPort() != 20080 || req.GetTarget() != "127.0.0.1:3389" {
		t.Fatalf("CreateForward 入参异常：%+v", req)
	}
	if req.GetForwardId() == "" {
		t.Fatal("forward_id 为空")
	}

	sent := httpFake.sentCommands()
	if len(sent) != 1 || !strings.HasPrefix(sent[0], "0xB5|") {
		t.Fatalf("未下发 0xB5：%v", sent)
	}
	want := "0xB5|ws://10.0.0.9:27006/proxy/uuid|0123456789abcdef|127.0.0.1:3389|" +
		req.GetForwardId() + "|port|direct"
	if sent[0] != want {
		t.Fatalf("0xB5 内容 = %q，期望 %q", sent[0], want)
	}
	// 外部客户端凭据不进 0xB5：后端侧只需要控制隧道 key。
	if strings.Contains(sent[0], "clientkey0123456789abcdef0123456789abcd") {
		t.Fatalf("0xB5 内容泄露了外部客户端凭据：%q", sent[0])
	}
	if len(proxyFake.removed) != 0 {
		t.Fatalf("成功路径不应回收转发：%v", proxyFake.removed)
	}
}

func TestProxyForwardCreateRollbackOnSendFailure(t *testing.T) {
	h, proxyFake, httpFake := setupProxyTest(t)
	httpFake.sendErr = status.Error(codes.Unavailable, "listener down")
	code, _, body := callProxyCreate(t, h, defaultCreateParams(), "admin")
	if code != 400 {
		t.Fatalf("失败路径 code = %d body=%s", code, body)
	}
	if len(proxyFake.created) != 1 {
		t.Fatalf("CreateForward 调用次数 = %d", len(proxyFake.created))
	}
	id := proxyFake.created[0].GetForwardId()
	if len(proxyFake.removed) != 1 || proxyFake.removed[0] != id {
		t.Fatalf("未按 forward_id 回滚：removed=%v id=%s", proxyFake.removed, id)
	}
}

func TestProxyForwardCreateRejects(t *testing.T) {
	h, proxyFake, httpFake := setupProxyTest(t)

	// 不具备代理危险操作权限的账号
	if code, _, _ := callProxyCreate(t, h, defaultCreateParams(), "operator"); code != 403 {
		t.Fatalf("无危险操作权限的账号未被拒绝：code=%d", code)
	}

	// 主机离线
	httpFake.hostInfo.Online = false
	if code, _, _ := callProxyCreate(t, h, defaultCreateParams(), "admin"); code != 400 {
		t.Fatalf("离线主机未被拒绝：code=%d", code)
	}
	httpFake.hostInfo.Online = true

	// 监听器节点不一致
	params := defaultCreateParams()
	params["listener_worker"] = "other-node"
	if code, _, _ := callProxyCreate(t, h, params, "admin"); code != 400 {
		t.Fatalf("监听器不一致未被拒绝：code=%d", code)
	}

	// 目标非法
	params = defaultCreateParams()
	params["target"] = "bad-target"
	if code, _, _ := callProxyCreate(t, h, params, "admin"); code != 400 {
		t.Fatalf("非法 target 未被拒绝：code=%d", code)
	}

	if len(proxyFake.created) != 0 {
		t.Fatalf("拒绝路径不应调用 CreateForward：%d", len(proxyFake.created))
	}
}

func TestProxyForwardListAndRedispatch(t *testing.T) {
	h, proxyFake, httpFake := setupProxyTest(t)
	proxyFake.forwards = []*pb.ForwardMsg{{
		Id: "f1", ListenerWorker: "node-a", HostId: "host-1", HostName: "victim",
		HostIp: "10.0.0.2", Target: "127.0.0.1:3389", ListenPort: 20080,
		PublicAddr: "10.0.0.9:20080", Status: "waiting",
	}}
	proxyFake.task = "ws://10.0.0.9:27006/proxy/uuid|0123456789abcdef|127.0.0.1:3389|f1"

	// 列表
	body, _ := json.Marshal(map[string]any{"worker": "proxy-a"})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/proxy/list", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	h.ProxyForwardList(c)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"f1"`) {
		t.Fatalf("列表响应异常：%s", w.Body.String())
	}
	if strings.Contains(w.Body.String(), "0123456789abcdef") || strings.Contains(w.Body.String(), "ws://") {
		t.Fatalf("列表泄露 key/ws：%s", w.Body.String())
	}

	// 重新下发
	body, _ = json.Marshal(map[string]any{"worker": "proxy-a", "forward_id": "f1"})
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/proxy/redispatch", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("username", "admin")
	c.Set("role", "admin")
	h.ProxyForwardRedispatch(c)
	if !strings.Contains(w.Body.String(), `"code":200`) {
		t.Fatalf("重新下发失败：%s", w.Body.String())
	}
	sent := httpFake.sentCommands()
	if len(sent) != 1 || sent[0] != "0xB5|"+proxyFake.task {
		t.Fatalf("重新下发内容异常：%v", sent)
	}
	if strings.Contains(w.Body.String(), "0123456789abcdef") || strings.Contains(w.Body.String(), "ws://") {
		t.Fatalf("重新下发响应泄露 key/ws：%s", w.Body.String())
	}
}
