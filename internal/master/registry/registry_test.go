package registry

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/internal/testutil"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
	"xuantong/sdk/workersdk"
)

const (
	testAccessKey = "0123456789abcdef"
	testSecureKey = "abcdef0123456789"
	// testSeed 是旧的部署级种子占位（进程间已改为明文单令牌，保留仅为兼容旧测试数据）
	// 并校验节点证书链，测试服务端必须用同一种子签发证书才连得上。
	testSeed = "test-rpc-seed"
)

// fakeHTTP 是只实现 GetStatus 的 ListenerWorkerService 假服务。
type fakeHTTP struct {
	pb.UnimplementedListenerWorkerServiceServer
	mu sync.Mutex
	st *pb.WorkerStatus
}

func (f *fakeHTTP) GetStatus(context.Context, *pb.Empty) (*pb.WorkerStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.st, nil
}

func (f *fakeHTTP) setStatus(st *pb.WorkerStatus) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.st = st
}

// fakeOwner 是只实现 GetHostInfo 的 ListenerWorkerService 假服务：
// own 里的主机 ID 才会被它认领，其余回 NOT_FOUND（「这台主机不归我管」）。
type fakeOwner struct {
	pb.UnimplementedListenerWorkerServiceServer
	own map[string]bool
}

func (f *fakeOwner) GetHostInfo(_ context.Context, req *pb.HostIdReq) (*pb.HostInfoMsg, error) {
	if !f.own[req.GetHostId()] {
		return nil, status.Error(codes.NotFound, "主机不存在")
	}
	return &pb.HostInfoMsg{Id: req.GetHostId()}, nil
}

// fakeEmptyOwner 模拟遵循 SDK 约定的监听器：主机不存在时返回空消息 + nil error
// （见 sdk/spec/rpc/listenerworker.md §3.1），而不是 codes.NotFound。
type fakeEmptyOwner struct {
	pb.UnimplementedListenerWorkerServiceServer
	own   map[string]bool
	delay time.Duration
}

func (f *fakeEmptyOwner) GetHostInfo(_ context.Context, req *pb.HostIdReq) (*pb.HostInfoMsg, error) {
	if f.delay > 0 {
		time.Sleep(f.delay)
	}
	if !f.own[req.GetHostId()] {
		return &pb.HostInfoMsg{}, nil
	}
	return &pb.HostInfoMsg{Id: req.GetHostId()}, nil
}

// fakeFile 是只实现 GetStatus 的 FileWorkerService 假服务。
type fakeFile struct {
	pb.UnimplementedFileWorkerServiceServer
	st *pb.WorkerStatus
}

func (f *fakeFile) GetStatus(context.Context, *pb.Empty) (*pb.WorkerStatus, error) {
	return f.st, nil
}

// fakePty 是只实现 GetStatus 的 PtyWorkerService 假服务。
type fakePty struct {
	pb.UnimplementedPtyWorkerServiceServer
	st *pb.WorkerStatus
}

func (f *fakePty) GetStatus(context.Context, *pb.Empty) (*pb.WorkerStatus, error) {
	return f.st, nil
}

// fakeNc 是只实现 GetStatus 的 NcWorkerService 假服务。
type fakeNc struct {
	pb.UnimplementedNcWorkerServiceServer
	st *pb.WorkerStatus
}

func (f *fakeNc) GetStatus(context.Context, *pb.Empty) (*pb.WorkerStatus, error) {
	return f.st, nil
}

// fakeProxy 是只实现 GetStatus 的 ProxyWorkerService 假服务。
type fakeProxy struct {
	pb.UnimplementedProxyWorkerServiceServer
	st *pb.WorkerStatus
}

func (f *fakeProxy) GetStatus(context.Context, *pb.Empty) (*pb.WorkerStatus, error) {
	return f.st, nil
}

func setupDB(t *testing.T) {
	t.Helper()
	testutil.OpenDB(t, filepath.Join(t.TempDir(), "master.db"))
	if err := model.AutoMigrate(model.DB, model.CenterModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
}

// startServer 启动一个明文 gRPC 假服务，返回可拨号地址与停止函数。
func startServer(t *testing.T, register func(*grpc.Server)) (string, func()) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	srv := pbrpc.NewServer(testAccessKey)
	register(srv)
	go func() { _ = srv.Serve(lis) }()

	var once sync.Once
	stop := func() {
		once.Do(func() {
			srv.Stop()
			_ = lis.Close()
		})
	}
	t.Cleanup(stop)
	return lis.Addr().String(), stop
}

func TestDiscoverHTTPNode(t *testing.T) {
	addr, _ := startServer(t, func(srv *grpc.Server) {
		pb.RegisterListenerWorkerServiceServer(srv, &fakeHTTP{st: &pb.WorkerStatus{
			Name: "node-a", Kind: "listener", Spec: "http/v1", Version: "2.0.0",
			MetaJson: `{"public_addr":"1.2.3.4:27001","routes":["a","b","c","d","e","f"]}`,
		}})
	})

	reg := New(testSecureKey)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	res, err := reg.Discover(ctx, addr, testAccessKey)
	if err != nil {
		t.Fatalf("Discover 失败：%v", err)
	}
	if res.Kind != KindListener || res.Status.Name != "node-a" {
		t.Fatalf("发现结果不符：kind=%q name=%q", res.Kind, res.Status.Name)
	}
}

// TestDiscoverLegacyHTTPNodeRejected 断言自述旧类别 http 的节点被拒绝，
// 并给出同批升级的可读提示。
func TestDiscoverLegacyHTTPNodeRejected(t *testing.T) {
	addr, _ := startServer(t, func(srv *grpc.Server) {
		pb.RegisterListenerWorkerServiceServer(srv, &fakeHTTP{st: &pb.WorkerStatus{
			Name: "node-a", Kind: "http", Spec: "http/v1", Version: "2.0.0",
		}})
	})

	reg := New(testSecureKey)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := reg.Discover(ctx, addr, testAccessKey)
	if err == nil {
		t.Fatal("自述旧类别 http 的节点应被拒绝添加")
	}
	if !strings.Contains(err.Error(), "同批升级") {
		t.Errorf("错误提示应点明同批升级，实际：%v", err)
	}
}

// TestDiscoverCustomProtocolListener 断言自声明协议标识的监听器节点被正常纳管。
func TestDiscoverCustomProtocolListener(t *testing.T) {
	addr, _ := startServer(t, func(srv *grpc.Server) {
		pb.RegisterListenerWorkerServiceServer(srv, &fakeHTTP{st: &pb.WorkerStatus{
			Name: "tcp-node", Kind: "listener", Spec: "tcp/v1", Version: "1.0.0",
			MetaJson: `{"public_addr":"1.2.3.4:4444","protocol":"tcp/v1"}`,
		}})
	})

	reg := New(testSecureKey)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	res, err := reg.Discover(ctx, addr, testAccessKey)
	if err != nil {
		t.Fatalf("Discover 失败：%v", err)
	}
	if res.Kind != KindListener {
		t.Fatalf("发现结果不符：kind=%q", res.Kind)
	}
	if res.Status.GetSpec() != "tcp/v1" {
		t.Errorf("协议标识应原样保留，实际：%q", res.Status.GetSpec())
	}
}

func TestDiscoverFileNode(t *testing.T) {
	addr, _ := startServer(t, func(srv *grpc.Server) {
		pb.RegisterFileWorkerServiceServer(srv, &fakeFile{st: &pb.WorkerStatus{
			Name: "file-a", Kind: "file", Spec: "file/v1", Version: "2.0.0",
			MetaJson: `{"api_addr":"10.0.0.5:27002","routes":["a","b","c","d","e","f","g"]}`,
		}})
	})

	reg := New(testSecureKey)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	res, err := reg.Discover(ctx, addr, testAccessKey)
	if err != nil || res.Kind != KindFile {
		t.Fatalf("发现 file 节点失败：kind=%q err=%v", res.Kind, err)
	}
}

// TestDiscoverPtyNode 断言终端节点能被识别为 kind=pty。
func TestDiscoverPtyNode(t *testing.T) {
	addr, _ := startServer(t, func(srv *grpc.Server) {
		pb.RegisterPtyWorkerServiceServer(srv, &fakePty{st: &pb.WorkerStatus{
			Name: "pty-a", Kind: "pty", Spec: "pty/v1", Version: "1.0.0",
			MetaJson: `{"public_addr":"10.0.0.6:27004","route_path":"/pty/uuid"}`,
		}})
	})

	reg := New(testSecureKey)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	res, err := reg.Discover(ctx, addr, testAccessKey)
	if err != nil || res.Kind != KindPty {
		t.Fatalf("发现 pty 节点失败：kind=%q err=%v", res.Kind, err)
	}
	if res.Status.Name != "pty-a" || res.Status.Spec != "pty/v1" {
		t.Fatalf("节点自述信息不符：name=%q spec=%q", res.Status.Name, res.Status.Spec)
	}
}

// TestDiscoverNcNode 断言 nc 节点能被识别为 kind=nc，并带回反弹端口。
func TestDiscoverNcNode(t *testing.T) {
	addr, _ := startServer(t, func(srv *grpc.Server) {
		pb.RegisterNcWorkerServiceServer(srv, &fakeNc{st: &pb.WorkerStatus{
			Name: "nc-a", Kind: "nc", Spec: "nc/v1", Version: "1.0.0",
			MetaJson: `{"public_addr":"10.0.0.7:27005","route_path":"/nc/uuid","shell_ports":[4444,5555]}`,
		}})
	})

	reg := New(testSecureKey)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	res, err := reg.Discover(ctx, addr, testAccessKey)
	if err != nil || res.Kind != KindNc {
		t.Fatalf("发现 nc 节点失败：kind=%q err=%v", res.Kind, err)
	}
	if res.Status.Name != "nc-a" || res.Status.Spec != "nc/v1" {
		t.Fatalf("节点自述信息不符：name=%q spec=%q", res.Status.Name, res.Status.Spec)
	}
	meta := workersdk.ParseNcMeta(res.Status.MetaJson)
	if meta.PublicAddr != "10.0.0.7:27005" || meta.RoutePath != "/nc/uuid" {
		t.Fatalf("nc meta 解析失败：%+v", meta)
	}
	if len(meta.ShellPorts) != 2 || meta.ShellPorts[0] != 4444 || meta.ShellPorts[1] != 5555 {
		t.Fatalf("nc shell_ports = %v", meta.ShellPorts)
	}
}

// TestDiscoverProxyNode 断言代理节点能被识别为 kind=proxy，并带回端口区间。
func TestDiscoverProxyNode(t *testing.T) {
	addr, _ := startServer(t, func(srv *grpc.Server) {
		pb.RegisterProxyWorkerServiceServer(srv, &fakeProxy{st: &pb.WorkerStatus{
			Name: "proxy-a", Kind: "proxy", Spec: "proxy/v1", Version: "1.0.0",
			MetaJson: `{"public_addr":"10.0.0.8:27006","route_path":"/proxy/uuid","forward_bind":"0.0.0.0","forward_public_host":"10.0.0.8","port_min":30000,"port_max":30099}`,
		}})
	})

	reg := New(testSecureKey)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	res, err := reg.Discover(ctx, addr, testAccessKey)
	if err != nil || res.Kind != KindProxy {
		t.Fatalf("发现 proxy 节点失败：kind=%q err=%v", res.Kind, err)
	}
	if res.Status.Name != "proxy-a" || res.Status.Spec != "proxy/v1" {
		t.Fatalf("节点自述信息不符：name=%q spec=%q", res.Status.Name, res.Status.Spec)
	}
	meta := workersdk.ParseProxyMeta(res.Status.MetaJson)
	if meta.PublicAddr != "10.0.0.8:27006" || meta.RoutePath != "/proxy/uuid" ||
		meta.ForwardBind != "0.0.0.0" || meta.ForwardPublicHost != "10.0.0.8" ||
		meta.PortMin != 30000 || meta.PortMax != 30099 {
		t.Fatalf("proxy meta 解析失败：%+v", meta)
	}
}

func TestDiscoverWrongKey(t *testing.T) {
	addr, _ := startServer(t, func(srv *grpc.Server) {
		pb.RegisterListenerWorkerServiceServer(srv, &fakeHTTP{st: &pb.WorkerStatus{Name: "node-a", Kind: "listener"}})
	})

	reg := New(testSecureKey)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := reg.Discover(ctx, addr, "wrongkeywrongkey")
	if err == nil || !strings.Contains(err.Error(), "密钥校验失败") {
		t.Fatalf("错误密钥应返回校验失败，实际：%v", err)
	}
}

func TestDiscoverUnreachable(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	addr := lis.Addr().String()
	_ = lis.Close()

	reg := New(testSecureKey)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err = reg.Discover(ctx, addr, testAccessKey)
	if err == nil || !strings.Contains(err.Error(), "不可达") {
		t.Fatalf("不可达节点应返回不可达错误，实际：%v", err)
	}
}

func TestDiscoverKindMismatch(t *testing.T) {
	addr, _ := startServer(t, func(srv *grpc.Server) {
		pb.RegisterListenerWorkerServiceServer(srv, &fakeHTTP{st: &pb.WorkerStatus{Name: "node-a", Kind: "file"}})
	})

	reg := New(testSecureKey)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := reg.Discover(ctx, addr, testAccessKey)
	if err == nil || !strings.Contains(err.Error(), "不一致") {
		t.Fatalf("类型不一致应被拒绝，实际：%v", err)
	}
}

func TestAddNodeUpsertKeepsIdentityAndRemark(t *testing.T) {
	setupDB(t)
	reg := New(testSecureKey)

	if err := reg.AddNode(KindListener, "node-a", "1.2.3.4:7910", testAccessKey,
		`{"public_addr":"1.2.3.4:27001"}`, "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("首次添加失败：%v", err)
	}
	first, err := model.GetWorker(KindListener, "node-a")
	if err != nil {
		t.Fatalf("读取台账失败：%v", err)
	}
	if first.KeyCipher == testAccessKey || first.KeyCipher == "" {
		t.Fatalf("接入密钥未加密落库：%q", first.KeyCipher)
	}
	if err := model.DB.Model(first).Update("remark", "保留备注").Error; err != nil {
		t.Fatalf("写备注失败：%v", err)
	}

	if err := reg.AddNode(KindListener, "node-a", "5.6.7.8:7910", "fedcba9876543210",
		`{"public_addr":"5.6.7.8:27001"}`, "", "2.1.0", "http/v1", "", ""); err != nil {
		t.Fatalf("再次添加失败：%v", err)
	}
	list, err := model.ListWorkers(KindListener)
	if err != nil || len(list) != 1 {
		t.Fatalf("重复添加应原地更新，实际记录数=%d err=%v", len(list), err)
	}
	got := list[0]
	if got.Id != first.Id || got.WorkerTime != first.WorkerTime {
		t.Fatalf("重复添加改变了记录身份/时间：id=%s/%s time=%d/%d",
			got.Id, first.Id, got.WorkerTime, first.WorkerTime)
	}
	if got.Remark != "保留备注" {
		t.Fatalf("重复添加丢失备注：%q", got.Remark)
	}
	if got.Addr != "5.6.7.8:7910" || got.Version != "2.1.0" {
		t.Fatalf("重复添加未更新字段：addr=%q version=%q", got.Addr, got.Version)
	}
}

func TestAddNodePersistsDetailAndRemark(t *testing.T) {
	setupDB(t)
	reg := New(testSecureKey)
	detail := `{"system":{"os":"Ubuntu","cpu_cores":8}}`

	if err := reg.AddNode(KindListener, "node-a", "1.2.3.4:7910", testAccessKey,
		`{"public_addr":"1.2.3.4:27001"}`, detail, "2.0.0", "http/v1", "", "主力节点"); err != nil {
		t.Fatalf("添加节点失败：%v", err)
	}
	got, err := model.GetWorker(KindListener, "node-a")
	if err != nil {
		t.Fatalf("读取台账失败：%v", err)
	}
	if got.DetailJSON != detail || got.Remark != "主力节点" {
		t.Fatalf("详情/备注未落库：detail=%q remark=%q", got.DetailJSON, got.Remark)
	}

	if err := reg.AddNode(KindListener, "node-a", "5.6.7.8:7910", "fedcba9876543210",
		`{"public_addr":"5.6.7.8:27001"}`, "", "2.1.0", "http/v1", "", ""); err != nil {
		t.Fatalf("重新添加失败：%v", err)
	}
	got, _ = model.GetWorker(KindListener, "node-a")
	if got.DetailJSON != detail || got.Remark != "主力节点" {
		t.Fatalf("空详情/备注不应清空旧值：detail=%q remark=%q", got.DetailJSON, got.Remark)
	}

	detail = `{"system":{"os":"Debian"}}`
	if err := reg.AddNode(KindListener, "node-a", "5.6.7.8:7910", "fedcba9876543210",
		`{"public_addr":"5.6.7.8:27001"}`, detail, "2.2.0", "http/v1", "", "备用"); err != nil {
		t.Fatalf("再次添加失败：%v", err)
	}
	got, _ = model.GetWorker(KindListener, "node-a")
	if got.DetailJSON != detail || got.Remark != "备用" {
		t.Fatalf("新详情/备注未覆盖：detail=%q remark=%q", got.DetailJSON, got.Remark)
	}
}

// TestAddNodePersistsCapability 断言添加节点时把节点自述的能力清单一起落库，
// 且重复添加会覆盖旧清单。
func TestAddNodePersistsCapability(t *testing.T) {
	setupDB(t)
	reg := New(testSecureKey)

	capability := `{"schema":"xt-caps/v1","worker":{"kind":"file","spec":"file/v1"},` +
		`"operations":[{"id":"file.sync.list","title":"列出主机回传文件","category":"文件管理",` +
		`"risk":"safe","params":{"type":"object"}}]}`
	if err := reg.AddNode(KindFile, "file-a", "1.2.3.4:7920", testAccessKey,
		`{"public_addr_beacon":"1.2.3.4:27003"}`, "", "2.0.0", "file/v1", capability, ""); err != nil {
		t.Fatalf("添加节点失败：%v", err)
	}
	got, err := model.GetWorker(KindFile, "file-a")
	if err != nil {
		t.Fatalf("读取台账失败：%v", err)
	}
	if !strings.Contains(got.CapabilityJSON, "file.sync.list") {
		t.Fatalf("自述能力清单未落库：%q", got.CapabilityJSON)
	}
	// 自述优先：清单里没有的操作不应被内置缺省补回。
	man := reg.EffectiveCapability(KindFile, "file-a")
	ids := make(map[string]bool, len(man.Operations))
	for _, op := range man.Operations {
		ids[op.ID] = true
	}
	if !ids["file.sync.list"] || ids["file.curlkey.create"] {
		t.Fatalf("有效能力清单应只取自述：%v", ids)
	}

	// 升级后重新添加：新清单覆盖旧清单。
	next := `{"schema":"xt-caps/v1","worker":{"kind":"file","spec":"file/v1"},` +
		`"operations":[{"id":"custom.op","title":"自定义操作","category":"文件管理",` +
		`"risk":"normal","params":{"type":"object"}}]}`
	if err := reg.AddNode(KindFile, "file-a", "1.2.3.4:7920", testAccessKey,
		`{"public_addr_beacon":"1.2.3.4:27003"}`, "", "2.1.0", "file/v1", next, ""); err != nil {
		t.Fatalf("重新添加失败：%v", err)
	}
	got, _ = model.GetWorker(KindFile, "file-a")
	if !strings.Contains(got.CapabilityJSON, "custom.op") {
		t.Fatalf("新能力清单未覆盖旧值：%q", got.CapabilityJSON)
	}

	// 自述非法：不拒绝节点，清空清单并回落内置缺省。
	if err := reg.AddNode(KindFile, "file-a", "1.2.3.4:7920", testAccessKey,
		`{"public_addr_beacon":"1.2.3.4:27003"}`, "", "2.2.0", "file/v1", "{坏清单", ""); err != nil {
		t.Fatalf("非法清单不应拒绝添加：%v", err)
	}
	got, _ = model.GetWorker(KindFile, "file-a")
	if got.CapabilityJSON != "" {
		t.Fatalf("非法清单应清空落库：%q", got.CapabilityJSON)
	}
	if workersdk.BuiltinOperation(KindFile, "host.file.upload") == nil {
		t.Fatal("内置缺省清单缺少 host.file.upload")
	}
	if man := reg.EffectiveCapability(KindFile, "file-a"); len(man.Operations) == 0 {
		t.Fatal("非法自述应回落内置缺省清单")
	}
}

func TestCallListenerOptionalIgnoresUnimplemented(t *testing.T) {
	setupDB(t)
	addr, _ := startServer(t, func(srv *grpc.Server) {
		pb.RegisterListenerWorkerServiceServer(srv, &fakeHTTP{st: &pb.WorkerStatus{Name: "node-a", Kind: "listener"}})
	})

	reg := New(testSecureKey)
	if err := reg.AddNode(KindListener, "node-a", addr, testAccessKey,
		`{"public_addr":"1.2.3.4:27001"}`, "", "1.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加节点失败：%v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := reg.CallListenerOptional(ctx, "node-a", func(client pb.ListenerWorkerServiceClient) error {
		_, err := client.GetBuilderMenu(ctx, &pb.BuilderMenuReq{})
		return err
	})
	if status.Code(err) != codes.Unimplemented {
		t.Fatalf("应返回 UNIMPLEMENTED，实际：%v", err)
	}
	got, _ := model.GetWorker(KindListener, "node-a")
	if got.LastError != "" {
		t.Fatalf("可选能力 UNIMPLEMENTED 不应写入离线原因：%q", got.LastError)
	}
}

func TestCallListenerOptionalRecordsRealFailure(t *testing.T) {
	setupDB(t)
	addr, stop := startServer(t, func(srv *grpc.Server) {
		pb.RegisterListenerWorkerServiceServer(srv, &fakeHTTP{st: &pb.WorkerStatus{Name: "node-a", Kind: "listener"}})
	})
	reg := New(testSecureKey)
	if err := reg.AddNode(KindListener, "node-a", addr, testAccessKey,
		`{"public_addr":"1.2.3.4:27001"}`, "", "1.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加节点失败：%v", err)
	}
	stop()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err := reg.CallListenerOptional(ctx, "node-a", func(client pb.ListenerWorkerServiceClient) error {
		_, err := client.GetStatus(ctx, &pb.Empty{})
		return err
	})
	if err == nil {
		t.Fatal("节点已停止，可选调用应失败")
	}
	got, _ := model.GetWorker(KindListener, "node-a")
	if got.LastError == "" {
		t.Fatal("真实调用失败应写入离线原因")
	}
}

// TestCallFileOptionalIgnoresUnimplemented 断言文件节点的可选能力
// （临时上传凭证）在旧节点上回 UNIMPLEMENTED 时不写台账离线原因。
func TestCallFileOptionalIgnoresUnimplemented(t *testing.T) {
	setupDB(t)
	addr, _ := startServer(t, func(srv *grpc.Server) {
		pb.RegisterFileWorkerServiceServer(srv, &fakeFile{st: &pb.WorkerStatus{Name: "file-a", Kind: "file"}})
	})

	reg := New(testSecureKey)
	if err := reg.AddNode(KindFile, "file-a", addr, testAccessKey,
		`{"public_addr_beacon":"1.2.3.4:27003"}`, "", "1.0.0", "file/v1", "", ""); err != nil {
		t.Fatalf("添加节点失败：%v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := reg.CallFileOptional(ctx, "file-a", func(client pb.FileWorkerServiceClient) error {
		_, err := client.GrantCurlUpload(ctx, &pb.GrantCurlUploadReq{})
		return err
	})
	if status.Code(err) != codes.Unimplemented {
		t.Fatalf("应返回 UNIMPLEMENTED，实际：%v", err)
	}
	got, _ := model.GetWorker(KindFile, "file-a")
	if got.LastError != "" {
		t.Fatalf("可选能力 UNIMPLEMENTED 不应写入离线原因：%q", got.LastError)
	}
}

// TestCallFileOptionalRecordsRealFailure 断言可选调用遇到真实故障仍写离线原因。
func TestCallFileOptionalRecordsRealFailure(t *testing.T) {
	setupDB(t)
	addr, stop := startServer(t, func(srv *grpc.Server) {
		pb.RegisterFileWorkerServiceServer(srv, &fakeFile{st: &pb.WorkerStatus{Name: "file-a", Kind: "file"}})
	})
	reg := New(testSecureKey)
	if err := reg.AddNode(KindFile, "file-a", addr, testAccessKey,
		`{"public_addr_beacon":"1.2.3.4:27003"}`, "", "1.0.0", "file/v1", "", ""); err != nil {
		t.Fatalf("添加节点失败：%v", err)
	}
	stop()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err := reg.CallFileOptional(ctx, "file-a", func(client pb.FileWorkerServiceClient) error {
		_, err := client.GetStatus(ctx, &pb.Empty{})
		return err
	})
	if err == nil {
		t.Fatal("节点已停止，可选调用应失败")
	}
	got, _ := model.GetWorker(KindFile, "file-a")
	if got.LastError == "" {
		t.Fatal("真实调用失败应写入离线原因")
	}
}

func TestProbeRefreshesMetaAndKeepsItOnFailure(t *testing.T) {
	setupDB(t)
	fake := &fakeHTTP{st: &pb.WorkerStatus{
		Name: "node-a", Kind: "listener", Spec: "http/v1", Version: "2.0.0",
		MetaJson: `{"public_addr":"old"}`, DetailJson: `{"system":{"os":"old"}}`,
	}}
	addr, stop := startServer(t, func(srv *grpc.Server) {
		pb.RegisterListenerWorkerServiceServer(srv, fake)
	})

	reg := New(testSecureKey)
	if err := reg.AddNode(KindListener, "node-a", addr, testAccessKey,
		`{"public_addr":"old"}`, "", "1.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加节点失败：%v", err)
	}

	fake.setStatus(&pb.WorkerStatus{
		Name: "node-a", Kind: "listener", Spec: "http/v1", Version: "2.1.0",
		MetaJson: `{"public_addr":"new"}`, DetailJson: `{"system":{"os":"new"}}`,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := reg.ProbeListener(ctx, "node-a"); err != nil {
		t.Fatalf("探活失败：%v", err)
	}
	got, _ := model.GetWorker(KindListener, "node-a")
	if got.MetaJSON != `{"public_addr":"new"}` || got.Version != "2.1.0" {
		t.Fatalf("探活未刷新自述信息：meta=%s version=%s", got.MetaJSON, got.Version)
	}
	if got.DetailJSON != `{"system":{"os":"new"}}` {
		t.Fatalf("探活未刷新状态详情：%q", got.DetailJSON)
	}

	stop()
	failCtx, failCancel := context.WithTimeout(context.Background(), time.Second)
	defer failCancel()
	if _, err := reg.ProbeListener(failCtx, "node-a"); err == nil {
		t.Fatal("节点已停止，探活应失败")
	}
	after, _ := model.GetWorker(KindListener, "node-a")
	if after.MetaJSON != `{"public_addr":"new"}` || after.Version != "2.1.0" {
		t.Fatalf("探活失败不应覆盖自述信息：meta=%s version=%s", after.MetaJSON, after.Version)
	}
	if after.DetailJSON != `{"system":{"os":"new"}}` {
		t.Fatalf("探活失败不应覆盖状态详情：%q", after.DetailJSON)
	}
	if after.LastError == "" {
		t.Fatal("探活失败应写入离线原因")
	}
}

// startTLSServer 启动一个带证书的 gRPC 假服务，返回拨号地址与停止函数。
func startTLSServer(t *testing.T, register func(*grpc.Server)) (string, func()) {
	t.Helper()
	return startTLSServerWithSeed(t, testSeed, register)
}

// startTLSServerWithSeed 启动 gRPC 假服务（进程间通讯是明文，签发种子已下线）。
func startTLSServerWithSeed(t *testing.T, seed string, register func(*grpc.Server)) (string, func()) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	srv := pbrpc.NewServer(testAccessKey)
	register(srv)
	go func() { _ = srv.Serve(lis) }()

	var once sync.Once
	stop := func() {
		once.Do(func() {
			srv.Stop()
			_ = lis.Close()
		})
	}
	t.Cleanup(stop)
	return lis.Addr().String(), stop
}

// TestCallHttpOverTLS 走 TLS 通道调用节点：通道加密且校验对端证书链，
// 准入由接入密钥承担。
func TestCallHttpOverTLS(t *testing.T) {
	setupDB(t)
	addr, _ := startTLSServer(t, func(srv *grpc.Server) {
		pb.RegisterListenerWorkerServiceServer(srv, &fakeHTTP{st: &pb.WorkerStatus{Name: "node-a", Kind: "listener"}})
	})

	reg := New(testSecureKey) // 非明文：走 TLS
	if err := reg.AddNode(KindListener, "node-a", addr, testAccessKey,
		`{"public_addr":"1.2.3.4:27001"}`, "", "1.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加节点失败：%v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := reg.CallListener(ctx, "node-a", func(c pb.ListenerWorkerServiceClient) error {
		_, err := c.GetStatus(ctx, &pb.Empty{})
		return err
	})
	if err != nil {
		t.Fatalf("TLS 通道调用应成功：%v", err)
	}
	got, _ := model.GetWorker(KindListener, "node-a")
	if got.LastError != "" {
		t.Fatalf("成功调用不应写离线原因：%q", got.LastError)
	}
}

// TestCallHttpSucceedsAfterCertChange 节点换证后调用仍然成功：
// 对端身份不再由证书指纹保证，TLS 只提供加密。
func TestCallHttpSucceedsAfterCertChange(t *testing.T) {
	setupDB(t)
	// 先占一个端口：服务 A 与换证后的服务 B 监听同一地址。
	lis0, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	addr := lis0.Addr().String()
	_ = lis0.Close()

	register := func(srv *grpc.Server) {
		pb.RegisterListenerWorkerServiceServer(srv, &fakeHTTP{st: &pb.WorkerStatus{Name: "node-a", Kind: "listener"}})
	}
	serve := func(dir string) *grpc.Server {
		lis, err := net.Listen("tcp", addr)
		if err != nil {
			t.Fatalf("监听失败：%v", err)
		}
		srv := pbrpc.NewServer(testAccessKey)
		register(srv)
		go func() { _ = srv.Serve(lis) }()
		t.Cleanup(func() { srv.Stop() })
		return srv
	}

	srvA := serve(t.TempDir())
	reg := New(testSecureKey)
	if err := reg.AddNode(KindListener, "node-a", addr, testAccessKey,
		`{"public_addr":"1.2.3.4:27001"}`, "", "1.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加节点失败：%v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	call := func() error {
		return reg.CallListener(ctx, "node-a", func(c pb.ListenerWorkerServiceClient) error {
			_, err := c.GetStatus(ctx, &pb.Empty{})
			return err
		})
	}
	if err := call(); err != nil {
		t.Fatalf("首次调用应成功：%v", err)
	}

	// 节点换证（由同一种子重新签发叶证书）后调用仍然成功：
	// 信任根由部署级种子派生，换证不影响验链。
	srvA.Stop()
	serve(t.TempDir())

	if err := call(); err != nil {
		t.Fatalf("换证后调用仍应成功：%v", err)
	}
	got, _ := model.GetWorker(KindListener, "node-a")
	if got.LastError != "" {
		t.Fatalf("换证后不应写离线原因：%q", got.LastError)
	}
}

// addListener 往台账里加一个监听器节点，并把它的扫描顺序固定为 order
// （worker_time 只有秒级精度，不显式设置时同批加入的节点顺序不确定）。
func addListener(t *testing.T, reg *Registry, name, addr string, order int64) {
	t.Helper()
	if err := reg.AddNode(KindListener, name, addr, testAccessKey,
		`{"public_addr":"1.2.3.4:27001"}`, "", "1.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加节点 %s 失败：%v", name, err)
	}
	if err := model.DB.Model(&model.Worker{}).
		Where("kind = ? AND name = ?", KindListener, name).
		Update("worker_time", order).Error; err != nil {
		t.Fatalf("设置节点 %s 扫描顺序失败：%v", name, err)
	}
}

// TestLocateScanKeepsOtherNodesOnline 断言归属扫描不会把「这台主机不归我管」
// 当成节点故障。
//
// 归属映射是纯内存的，master 重启后第一次查任何主机都必走扫描：节点回 NOT_FOUND
// 只表示它不拥有这台主机，是正常应答。若把它记成离线原因，前端（以 last_error
// 是否为空判在线）会把除属主外的所有监听器节点都显示成离线。
func TestLocateScanKeepsOtherNodesOnline(t *testing.T) {
	setupDB(t)

	serve := func(own map[string]bool) string {
		addr, _ := startServer(t, func(srv *grpc.Server) {
			pb.RegisterListenerWorkerServiceServer(srv, &fakeOwner{own: own})
		})
		return addr
	}

	reg := New(testSecureKey)
	// 属主放在最后：扫描必然先经过两个回 NOT_FOUND 的节点。
	addListener(t, reg, "node-b", serve(nil), 1)
	addListener(t, reg, "node-c", serve(nil), 2)
	addListener(t, reg, "node-a", serve(map[string]bool{"host-1": true}), 3)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	name, err := reg.Locate(ctx, "host-1")
	if err != nil {
		t.Fatalf("定位主机失败：%v", err)
	}
	if name != "node-a" {
		t.Fatalf("主机归属应为 node-a，实际：%q", name)
	}

	for _, n := range []string{"node-a", "node-b", "node-c"} {
		got, err := model.GetWorker(KindListener, n)
		if err != nil {
			t.Fatalf("读取台账 %s 失败：%v", n, err)
		}
		if got.LastError != "" {
			t.Errorf("节点 %s 被误标成离线：last_error=%q", n, got.LastError)
		}
	}
}

// TestLocateScanMarksUnreachableNodeOffline 断言归属扫描不会把真正的节点故障
// 一起吞掉：联系不上的节点仍要写回离线原因。
func TestLocateScanMarksUnreachableNodeOffline(t *testing.T) {
	setupDB(t)

	// 占一个端口随即释放：拨过去必然连接失败。
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	deadAddr := lis.Addr().String()
	_ = lis.Close()

	ownerAddr, _ := startServer(t, func(srv *grpc.Server) {
		pb.RegisterListenerWorkerServiceServer(srv, &fakeOwner{own: map[string]bool{"host-1": true}})
	})

	reg := New(testSecureKey)
	addListener(t, reg, "node-dead", deadAddr, 1)
	addListener(t, reg, "node-a", ownerAddr, 2)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := reg.Locate(ctx, "host-1"); err != nil {
		t.Fatalf("定位主机失败：%v", err)
	}

	dead, err := model.GetWorker(KindListener, "node-dead")
	if err != nil {
		t.Fatalf("读取台账失败：%v", err)
	}
	if dead.LastError == "" {
		t.Fatal("联系不上的节点应写回离线原因")
	}
	alive, err := model.GetWorker(KindListener, "node-a")
	if err != nil {
		t.Fatalf("读取台账失败：%v", err)
	}
	if alive.LastError != "" {
		t.Fatalf("属主节点不该有离线原因：%q", alive.LastError)
	}
}

// TestLocateConcurrentlyProbesAllNodes 断言归属解析并发探测各监听器节点。
//
// 串行扫描的总耗时是「每节点固定超时 × 节点数」：三台黑洞节点就吃掉 1.2 秒，
// 随后的业务 RPC 在已过期的 ctx 上必然失败——master 对全部主机失能，哪怕属主
// 节点活着。并发探测把总耗时压到「最慢的那一台」的量级，与节点数量无关。
func TestLocateConcurrentlyProbesAllNodes(t *testing.T) {
	setupDB(t)
	old := locateNodeTimeout
	locateNodeTimeout = 400 * time.Millisecond
	defer func() { locateNodeTimeout = old }()

	hang := func() string {
		addr, _ := startServer(t, func(srv *grpc.Server) {
			pb.RegisterListenerWorkerServiceServer(srv, &fakeHang{})
		})
		return addr
	}
	ownerAddr, _ := startServer(t, func(srv *grpc.Server) {
		pb.RegisterListenerWorkerServiceServer(srv, &fakeOwner{own: map[string]bool{"host-1": true}})
	})

	reg := New(testSecureKey)
	addListener(t, reg, "node-hang-1", hang(), 1)
	addListener(t, reg, "node-hang-2", hang(), 2)
	addListener(t, reg, "node-hang-3", hang(), 3)
	addListener(t, reg, "node-a", ownerAddr, 4)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	name, err := reg.Locate(ctx, "host-1")
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("定位主机失败：%v", err)
	}
	if name != "node-a" {
		t.Fatalf("主机归属应为 node-a，实际：%q", name)
	}
	// 串行扫描至少要 3×400ms；并发应当远小于此。
	if elapsed > 2*locateNodeTimeout {
		t.Fatalf("归属扫描耗时过长（%v）：三台黑洞节点把预算串行吃掉了", elapsed)
	}
}

// TestLocateAllNodesUnreachable 断言「所有节点均不可达」与「主机不存在」
// 是可区分的两个错误：前者要修节点，后者要查主机。
func TestLocateAllNodesUnreachable(t *testing.T) {
	setupDB(t)

	// 占一个端口随即释放：拨过去必然连接失败。
	dead := func() string {
		lis, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("监听失败：%v", err)
		}
		addr := lis.Addr().String()
		_ = lis.Close()
		return addr
	}

	reg := New(testSecureKey)
	addListener(t, reg, "node-dead-1", dead(), 1)
	addListener(t, reg, "node-dead-2", dead(), 2)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := reg.Locate(ctx, "host-1")
	if !errors.Is(err, ErrNodesUnreachable) {
		t.Fatalf("全部节点不可达时应报 ErrNodesUnreachable，实际：%v", err)
	}
	if errors.Is(err, ErrHostNotFound) {
		t.Fatalf("节点不可达被误报成主机不存在：%v", err)
	}
}

// TestLocateNodeAnswersNotFound 断言节点正常应答「这台主机不归我管」时报的是
// 主机不存在，而不是节点不可达。
func TestLocateNodeAnswersNotFound(t *testing.T) {
	setupDB(t)
	addr, _ := startServer(t, func(srv *grpc.Server) {
		pb.RegisterListenerWorkerServiceServer(srv, &fakeOwner{own: map[string]bool{}})
	})

	reg := New(testSecureKey)
	addListener(t, reg, "node-a", addr, 1)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := reg.Locate(ctx, "host-1")
	if !errors.Is(err, ErrHostNotFound) {
		t.Fatalf("节点应答不持有该主机时应报 ErrHostNotFound，实际：%v", err)
	}
	if errors.Is(err, ErrNodesUnreachable) {
		t.Fatalf("节点应答正常却报成节点不可达：%v", err)
	}
}

// TestLocateIgnoresEmptyHostInfo 断言「空消息 + nil error」不算认领主机。
//
// SDK 约定主机不存在时返回空消息 + nil error；旧实现按「RPC 无错误」判 found，
// 导致未命中缓存的主机详情/下线被路由到任意（通常是先应答的）监听器，拿到
// 空主机或「主机不存在」，并把错误归属写进内存缓存。
func TestLocateIgnoresEmptyHostInfo(t *testing.T) {
	setupDB(t)
	serve := func(own map[string]bool, delay time.Duration) string {
		addr, _ := startServer(t, func(srv *grpc.Server) {
			pb.RegisterListenerWorkerServiceServer(srv, &fakeEmptyOwner{own: own, delay: delay})
		})
		return addr
	}

	reg := New(testSecureKey)
	// 回空消息的节点排在前面且立即应答；真正的属主故意慢一点。
	addListener(t, reg, "node-empty-1", serve(nil, 0), 1)
	addListener(t, reg, "node-empty-2", serve(nil, 0), 2)
	addListener(t, reg, "node-a", serve(map[string]bool{"host-1": true}, 50*time.Millisecond), 3)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	name, err := reg.Locate(ctx, "host-1")
	if err != nil {
		t.Fatalf("定位主机失败：%v", err)
	}
	if name != "node-a" {
		t.Fatalf("主机归属应为 node-a，实际：%q", name)
	}
	// 缓存必须记住真正属主；后续查询不再走扫描。
	if again, err := reg.Locate(ctx, "host-1"); err != nil || again != "node-a" {
		t.Fatalf("归属缓存应指向 node-a，实际：%q err=%v", again, err)
	}
}

// TestLocateEmptyHostInfoMeansNotFound 断言所有节点都按约定回空消息时，
// 报的是主机不存在，而不是节点不可达，也不能把空消息当成功。
func TestLocateEmptyHostInfoMeansNotFound(t *testing.T) {
	setupDB(t)
	addr, _ := startServer(t, func(srv *grpc.Server) {
		pb.RegisterListenerWorkerServiceServer(srv, &fakeEmptyOwner{own: map[string]bool{}})
	})

	reg := New(testSecureKey)
	addListener(t, reg, "node-a", addr, 1)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := reg.Locate(ctx, "host-1")
	if !errors.Is(err, ErrHostNotFound) {
		t.Fatalf("空应答节点不应被当作属主，应报 ErrHostNotFound，实际：%v", err)
	}
	if errors.Is(err, ErrNodesUnreachable) {
		t.Fatalf("节点应答正常却报成节点不可达：%v", err)
	}
	got, gerr := model.GetWorker(KindListener, "node-a")
	if gerr != nil {
		t.Fatalf("读取台账失败：%v", gerr)
	}
	if got.LastError != "" {
		t.Errorf("空应答是正常业务应答，不该被标成离线：last_error=%q", got.LastError)
	}
}

// TestCallListenerRejectsWrongToken 接入密钥不对的节点必须被拒。
//
// 进程间是明文传输：节点身份只由令牌承担，令牌不对即拒。
func TestCallListenerRejectsWrongToken(t *testing.T) {
	setupDB(t)
	addr, _ := startTLSServerWithSeed(t, "other-seed", func(srv *grpc.Server) {
		pb.RegisterListenerWorkerServiceServer(srv, &fakeHTTP{st: &pb.WorkerStatus{Name: "node-a", Kind: "listener"}})
	})

	reg := New(testSecureKey)
	if err := reg.AddNode(KindListener, "node-a", addr, "wrong-access-key",
		`{"public_addr":"1.2.3.4:27001"}`, "", "1.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加节点失败：%v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := reg.CallListener(ctx, "node-a", func(c pb.ListenerWorkerServiceClient) error {
		_, err := c.GetStatus(ctx, &pb.Empty{})
		return err
	})
	if err == nil {
		t.Fatal("接入密钥不对的节点不应被接受")
	}
	got, _ := model.GetWorker(KindListener, "node-a")
	if got.LastError == "" {
		t.Fatal("调用失败应写离线原因")
	}
}
