package proxyworker

import (
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "xuantong/sdk/proto"
	"xuantong/sdk/rpcclient"
	"xuantong/sdk/workersdk"
)

// fakeService 是测试用的业务实现。
type fakeService struct {
	created int
	removed int
}

func (f *fakeService) CreateForward(ctx context.Context, req *pb.CreateForwardReq) (*pb.CreateForwardRsp, error) {
	f.created++
	return &pb.CreateForwardRsp{
		Ok:            true,
		ForwardId:     req.GetForwardId(),
		ControlWsAddr: "ws://1.2.3.4:27006/proxy/abc",
		AccessKey:     "0123456789abcdef",
		PublicAddr:    "1.2.3.4:30000",
		ListenPort:    req.GetListenPort(),
		Target:        req.GetTarget(),
		Status:        "active",
	}, nil
}

func (f *fakeService) CloseForward(ctx context.Context, req *pb.ForwardIdReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true, Message: "转发已关闭"}, nil
}

func (f *fakeService) RemoveForward(ctx context.Context, req *pb.ForwardIdReq) (*pb.Ack, error) {
	f.removed++
	return &pb.Ack{Ok: true, Message: "转发记录已删除"}, nil
}

func (f *fakeService) ListForwards(ctx context.Context, req *pb.ListForwardsReq) (*pb.ListForwardsRsp, error) {
	return &pb.ListForwardsRsp{Forwards: []*pb.ForwardMsg{{
		Id:         "fwd-1",
		ListenPort: 30000,
		Target:     "10.0.0.5:80",
		Status:     "active",
	}}}, nil
}

func (f *fakeService) SetForwardRemark(ctx context.Context, req *pb.SetForwardRemarkReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true, Message: "备注已保存"}, nil
}

func (f *fakeService) GetForwardTask(ctx context.Context, req *pb.ForwardIdReq) (*pb.ForwardTaskRsp, error) {
	return &pb.ForwardTaskRsp{Ok: true, Content: "ws://1.2.3.4:27006/proxy/abc|0123456789abcdef|10.0.0.5:80|fwd-1|port|direct"}, nil
}

// fakeFullService 在六个必需方法之外实现了全部三个可选能力接口。
type fakeFullService struct {
	*fakeService
	probePortCalls   int
	probeTargetCalls int
	linkCalls        int
}

// ProbePort 实现 PortProber。
func (f *fakeFullService) ProbePort(ctx context.Context, req *pb.ProbePortReq) (*pb.ProbePortRsp, error) {
	f.probePortCalls++
	return &pb.ProbePortRsp{Ok: true, Port: 30000, Available: true, PortMin: 20000, PortMax: 60000}, nil
}

// ProbeForwardTarget 实现 ForwardTargetProber。
func (f *fakeFullService) ProbeForwardTarget(ctx context.Context, req *pb.ProbeForwardReq) (*pb.ProbeForwardRsp, error) {
	f.probeTargetCalls++
	return &pb.ProbeForwardRsp{Ok: true, RttMs: 12}, nil
}

// CreateUpstreamLink 实现 UpstreamLinkProvider。
func (f *fakeFullService) CreateUpstreamLink(ctx context.Context, req *pb.CreateUpstreamLinkReq) (*pb.UpstreamLinkRsp, error) {
	f.linkCalls++
	return &pb.UpstreamLinkRsp{Ok: true, Link: &pb.UpstreamLinkMsg{Id: req.GetLinkId(), Status: "active"}}, nil
}

// ListUpstreamLinks 实现 UpstreamLinkProvider。
func (f *fakeFullService) ListUpstreamLinks(ctx context.Context, req *pb.Empty) (*pb.ListUpstreamLinksRsp, error) {
	f.linkCalls++
	return &pb.ListUpstreamLinksRsp{Links: []*pb.UpstreamLinkMsg{{Id: "link-1", Status: "active"}}}, nil
}

// RemoveUpstreamLink 实现 UpstreamLinkProvider。
func (f *fakeFullService) RemoveUpstreamLink(ctx context.Context, req *pb.UpstreamLinkIdReq) (*pb.Ack, error) {
	f.linkCalls++
	return &pb.Ack{Ok: true, Message: "互联通道已删除"}, nil
}

// startTestNode 起一个真实 TCP 上的节点（明文 gRPC，测试用）。
func startTestNode(t *testing.T, svc Service, opts Options) (addr, accessKey string) {
	t.Helper()
	dir := t.TempDir()
	if opts.ConfigPath == "" {
		opts.ConfigPath = filepath.Join(dir, "proxy_sdk.json")
	}

	srv, cfg, err := New(svc, opts)
	if err != nil {
		t.Fatalf("装配节点失败：%v", err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() {
		srv.Stop()
		_ = lis.Close()
	})
	return lis.Addr().String(), cfg.Keys.AccessKey
}

// call 以指定令牌调用节点。
func call(t *testing.T, addr, token string, fn func(pb.ProxyWorkerServiceClient) error) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return rpcclient.Call(ctx, addr, token, func(conn *grpc.ClientConn) error {
		return fn(pb.NewProxyWorkerServiceClient(conn))
	})
}

// TestGetStatus 断言节点身份、公开端点与能力清单由 SDK 正确组装。
func TestGetStatus(t *testing.T) {
	addr, key := startTestNode(t, &fakeService{}, Options{
		Name:              "my-proxy",
		PublicAddr:        "1.2.3.4:27006",
		RoutePath:         "/proxy/abc123",
		ForwardBind:       "0.0.0.0",
		ForwardPublicHost: "1.2.3.4",
		PortMin:           30000,
		PortMax:           30099,
	})

	err := call(t, addr, key, func(c pb.ProxyWorkerServiceClient) error {
		rsp, err := c.GetStatus(context.Background(), &pb.Empty{})
		if err != nil {
			return err
		}
		if rsp.GetKind() != Kind || rsp.GetSpec() != Spec {
			t.Errorf("节点标识错误：kind=%q spec=%q", rsp.GetKind(), rsp.GetSpec())
		}
		if rsp.GetName() != "my-proxy" {
			t.Errorf("节点名错误：%q", rsp.GetName())
		}
		meta := workersdk.ParseProxyMeta(rsp.GetMetaJson())
		if meta.PublicAddr != "1.2.3.4:27006" || meta.RoutePath != "/proxy/abc123" {
			t.Errorf("meta_json 的公开端点不对：%+v", meta)
		}
		if meta.ForwardBind != "0.0.0.0" || meta.ForwardPublicHost != "1.2.3.4" {
			t.Errorf("meta_json 的转发绑定不对：%+v", meta)
		}
		if meta.PortMin != 30000 || meta.PortMax != 30099 {
			t.Errorf("meta_json 的端口区间不对：%+v", meta)
		}
		manifest, err := workersdk.ParseCapabilityManifest(rsp.GetCapabilityJson())
		if err != nil {
			t.Errorf("能力清单不合法：%v", err)
		} else if manifest.Worker.Kind != workersdk.CapKindProxy || manifest.Worker.Spec != Spec {
			t.Errorf("能力清单的节点类型不对：%+v", manifest.Worker)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("GetStatus 调用失败：%v", err)
	}
}

// TestBusinessMethodsForward 断言业务方法正确转发到使用者的实现。
func TestBusinessMethodsForward(t *testing.T) {
	svc := &fakeService{}
	addr, key := startTestNode(t, svc, Options{})

	err := call(t, addr, key, func(c pb.ProxyWorkerServiceClient) error {
		created, err := c.CreateForward(context.Background(), &pb.CreateForwardReq{
			ForwardId:  "fwd-1",
			ListenPort: 30000,
			Target:     "10.0.0.5:80",
		})
		if err != nil {
			return err
		}
		if !created.GetOk() || created.GetAccessKey() != "0123456789abcdef" {
			t.Errorf("CreateForward 应答不对：%+v", created)
		}
		list, err := c.ListForwards(context.Background(), &pb.ListForwardsReq{})
		if err != nil {
			return err
		}
		if len(list.GetForwards()) != 1 || list.GetForwards()[0].GetId() != "fwd-1" {
			t.Errorf("ListForwards 应答不对：%+v", list)
		}
		if _, err := c.SetForwardRemark(context.Background(), &pb.SetForwardRemarkReq{ForwardId: "fwd-1"}); err != nil {
			return err
		}
		if _, err := c.CloseForward(context.Background(), &pb.ForwardIdReq{ForwardId: "fwd-1"}); err != nil {
			return err
		}
		task, err := c.GetForwardTask(context.Background(), &pb.ForwardIdReq{ForwardId: "fwd-1"})
		if err != nil {
			return err
		}
		if !task.GetOk() || task.GetContent() == "" {
			t.Errorf("GetForwardTask 应答不对：%+v", task)
		}
		if _, err := c.RemoveForward(context.Background(), &pb.ForwardIdReq{ForwardId: "fwd-1"}); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("调用失败：%v", err)
	}
	if svc.created != 1 || svc.removed != 1 {
		t.Errorf("业务实现未被正确调用：created=%d removed=%d", svc.created, svc.removed)
	}
}

// TestOptionalMethodsUnimplemented 断言未实现可选接口时五个新方法回 UNIMPLEMENTED。
func TestOptionalMethodsUnimplemented(t *testing.T) {
	addr, key := startTestNode(t, &fakeService{}, Options{})
	err := call(t, addr, key, func(c pb.ProxyWorkerServiceClient) error {
		ctx := context.Background()
		calls := map[string]func() error{
			"ProbePort": func() error {
				_, err := c.ProbePort(ctx, &pb.ProbePortReq{Port: 0})
				return err
			},
			"ProbeForwardTarget": func() error {
				_, err := c.ProbeForwardTarget(ctx, &pb.ProbeForwardReq{ForwardId: "f", Target: "1.2.3.4:80"})
				return err
			},
			"CreateUpstreamLink": func() error {
				_, err := c.CreateUpstreamLink(ctx, &pb.CreateUpstreamLinkReq{LinkId: "l"})
				return err
			},
			"ListUpstreamLinks": func() error {
				_, err := c.ListUpstreamLinks(ctx, &pb.Empty{})
				return err
			},
			"RemoveUpstreamLink": func() error {
				_, err := c.RemoveUpstreamLink(ctx, &pb.UpstreamLinkIdReq{LinkId: "l"})
				return err
			},
		}
		for name, fn := range calls {
			if err := fn(); status.Code(err) != codes.Unimplemented {
				t.Errorf("%s 未实现时应回 UNIMPLEMENTED，实际 %v", name, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("调用失败：%v", err)
	}
}

// TestOptionalMethodsForward 断言实现可选接口后五个新方法正确转发给使用者的实现。
func TestOptionalMethodsForward(t *testing.T) {
	svc := &fakeFullService{fakeService: &fakeService{}}
	addr, key := startTestNode(t, svc, Options{
		Features: []string{workersdk.FeaturePortProbeV1, workersdk.FeatureUpstreamV1, workersdk.FeatureSocksV1},
	})
	err := call(t, addr, key, func(c pb.ProxyWorkerServiceClient) error {
		ctx := context.Background()
		probe, err := c.ProbePort(ctx, &pb.ProbePortReq{Port: 0})
		if err != nil || !probe.GetOk() || probe.GetPort() != 30000 {
			t.Errorf("ProbePort 应答异常：%+v err=%v", probe, err)
		}
		target, err := c.ProbeForwardTarget(ctx, &pb.ProbeForwardReq{ForwardId: "f", Target: "1.2.3.4:80"})
		if err != nil || target.GetRttMs() != 12 {
			t.Errorf("ProbeForwardTarget 应答异常：%+v err=%v", target, err)
		}
		if _, err := c.CreateUpstreamLink(ctx, &pb.CreateUpstreamLinkReq{LinkId: "l"}); err != nil {
			t.Errorf("CreateUpstreamLink 调用失败：%v", err)
		}
		if list, err := c.ListUpstreamLinks(ctx, &pb.Empty{}); err != nil || len(list.GetLinks()) != 1 {
			t.Errorf("ListUpstreamLinks 应答异常：%+v err=%v", list, err)
		}
		if ack, err := c.RemoveUpstreamLink(ctx, &pb.UpstreamLinkIdReq{LinkId: "l"}); err != nil || !ack.GetOk() {
			t.Errorf("RemoveUpstreamLink 应答异常：%+v err=%v", ack, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("调用失败：%v", err)
	}
	if svc.probePortCalls != 1 || svc.probeTargetCalls != 1 || svc.linkCalls != 3 {
		t.Errorf("可选能力实现未被正确调用：probe=%d target=%d link=%d",
			svc.probePortCalls, svc.probeTargetCalls, svc.linkCalls)
	}
}

// TestCapabilityGatingByOptionalInterfaces 断言能力清单按可选接口实现裁剪：
// 未实现的操作不声明（master 据此对旧节点 fail-closed）。
func TestCapabilityGatingByOptionalInterfaces(t *testing.T) {
	loadOps := func(t *testing.T, svc Service, features []string) map[string]bool {
		t.Helper()
		addr, key := startTestNode(t, svc, Options{Features: features})
		ops := map[string]bool{}
		err := call(t, addr, key, func(c pb.ProxyWorkerServiceClient) error {
			rsp, err := c.GetStatus(context.Background(), &pb.Empty{})
			if err != nil {
				return err
			}
			m, err := workersdk.ParseCapabilityManifest(rsp.GetCapabilityJson())
			if err != nil {
				return err
			}
			for _, op := range m.Operations {
				ops[op.ID] = true
			}
			return nil
		})
		if err != nil {
			t.Fatalf("GetStatus 调用失败：%v", err)
		}
		return ops
	}

	// 只实现六个必需方法：可选操作全部裁掉。
	minOps := loadOps(t, &fakeService{}, nil)
	for _, id := range []string{"proxy.port.recommend", "proxy.port.check", "proxy.forward.probe",
		"proxy.link.list", "proxy.link.create", "proxy.link.remove"} {
		if minOps[id] {
			t.Errorf("未实现可选接口时不应声明操作 %s", id)
		}
	}
	if !minOps["proxy.forward.list"] || !minOps["proxy.forward.create"] {
		t.Error("必需操作不应被裁剪")
	}

	// 实现全部可选接口：可选操作出现。
	fullOps := loadOps(t, &fakeFullService{fakeService: &fakeService{}}, []string{
		workersdk.FeaturePortProbeV1, workersdk.FeatureUpstreamV1, workersdk.FeatureSocksV1,
	})
	for _, id := range []string{"proxy.port.recommend", "proxy.port.check", "proxy.forward.probe",
		"proxy.link.list", "proxy.link.create", "proxy.link.remove"} {
		if !fullOps[id] {
			t.Errorf("实现可选接口后应声明操作 %s", id)
		}
	}
}

// TestFeatureBindingRejectsMismatch 断言行为特征声明与可选接口实现必须一致。
func TestFeatureBindingRejectsMismatch(t *testing.T) {
	// 声明了端口探测但没实现 PortProber。
	if _, _, err := New(&fakeService{}, Options{
		ConfigPath: filepath.Join(t.TempDir(), "a.json"),
		Features:   []string{workersdk.FeaturePortProbeV1},
	}); err == nil {
		t.Fatal("声明端口探测特征但未实现 PortProber 应报错")
	}
	// 实现了 PortProber 但没声明特征。
	if _, _, err := New(&fakeFullService{fakeService: &fakeService{}}, Options{
		ConfigPath: filepath.Join(t.TempDir(), "b.json"),
	}); err == nil {
		t.Fatal("实现 PortProber 但未声明特征应报错")
	}
	// SOCKS5 特征是数据面能力，无实现绑定：可自由声明。
	if _, _, err := New(&fakeService{}, Options{
		ConfigPath: filepath.Join(t.TempDir(), "c.json"),
		Features:   []string{workersdk.FeatureSocksV1},
	}); err != nil {
		t.Fatalf("SOCKS5 特征不应要求可选接口：%v", err)
	}
}
