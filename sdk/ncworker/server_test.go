package ncworker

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

// fakeService 是测试用的业务实现：不实现 SessionReleaser（可选能力）。
type fakeService struct {
	listed int
}

func (f *fakeService) ListHosts(ctx context.Context, req *pb.ListNcHostsReq) (*pb.ListNcHostsRsp, error) {
	f.listed++
	return &pb.ListNcHostsRsp{Hosts: []*pb.NcHostMsg{{
		Id:         "host-1",
		RemoteIp:   "10.0.0.5",
		RemotePort: 12345,
		ListenPort: 4444,
		Alive:      true,
	}}}, nil
}

func (f *fakeService) SetHostRemark(ctx context.Context, req *pb.NcHostRemarkReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true, Message: "备注已保存"}, nil
}

func (f *fakeService) CloseHost(ctx context.Context, req *pb.NcHostIdReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true, Message: "主机已下线"}, nil
}

func (f *fakeService) RemoveHost(ctx context.Context, req *pb.NcHostIdReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true, Message: "记录已删除"}, nil
}

func (f *fakeService) CreateOperatorSession(ctx context.Context, req *pb.CreateNcSessionReq) (*pb.CreateNcSessionRsp, error) {
	return &pb.CreateNcSessionRsp{
		Ok:            true,
		HostId:        req.GetHostId(),
		WsAddr:        "ws://1.2.3.4:27005/nc/abc",
		OperatorToken: "operator-token",
		Expires:       time.Now().Add(time.Minute).Unix(),
	}, nil
}

// releaserService 额外实现 SessionReleaser（可选能力）。
type releaserService struct {
	fakeService
	released int
}

func (r *releaserService) ReleaseOperatorSession(ctx context.Context, req *pb.ReleaseNcSessionReq) (*pb.Ack, error) {
	r.released++
	return &pb.Ack{Ok: true, Message: "占用已释放"}, nil
}

// startTestNode 起一个真实 TCP 上的节点（明文 gRPC，测试用）。
func startTestNode(t *testing.T, svc Service, opts Options) (addr, accessKey string) {
	t.Helper()
	dir := t.TempDir()
	if opts.ConfigPath == "" {
		opts.ConfigPath = filepath.Join(dir, "nc_sdk.json")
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
func call(t *testing.T, addr, token string, fn func(pb.NcWorkerServiceClient) error) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return rpcclient.Call(ctx, addr, token, func(conn *grpc.ClientConn) error {
		return fn(pb.NewNcWorkerServiceClient(conn))
	})
}

// TestGetStatus 断言节点身份、公开端点与能力清单由 SDK 正确组装。
func TestGetStatus(t *testing.T) {
	addr, key := startTestNode(t, &fakeService{}, Options{
		Name:       "my-nc",
		PublicAddr: "1.2.3.4:27005",
		RoutePath:  "/nc/abc123",
		ShellPorts: []int{4444, 5555},
	})

	err := call(t, addr, key, func(c pb.NcWorkerServiceClient) error {
		rsp, err := c.GetStatus(context.Background(), &pb.Empty{})
		if err != nil {
			return err
		}
		if rsp.GetKind() != Kind || rsp.GetSpec() != Spec {
			t.Errorf("节点标识错误：kind=%q spec=%q", rsp.GetKind(), rsp.GetSpec())
		}
		if rsp.GetName() != "my-nc" {
			t.Errorf("节点名错误：%q", rsp.GetName())
		}
		meta := workersdk.ParseNcMeta(rsp.GetMetaJson())
		if meta.PublicAddr != "1.2.3.4:27005" || meta.RoutePath != "/nc/abc123" {
			t.Errorf("meta_json 的公开端点不对：%+v", meta)
		}
		if len(meta.ShellPorts) != 2 || meta.ShellPorts[0] != 4444 || meta.ShellPorts[1] != 5555 {
			t.Errorf("meta_json 的反弹端口不对：%v", meta.ShellPorts)
		}
		manifest, err := workersdk.ParseCapabilityManifest(rsp.GetCapabilityJson())
		if err != nil {
			t.Errorf("能力清单不合法：%v", err)
		} else if manifest.Worker.Kind != workersdk.CapKindNc || manifest.Worker.Spec != Spec {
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

	err := call(t, addr, key, func(c pb.NcWorkerServiceClient) error {
		list, err := c.ListHosts(context.Background(), &pb.ListNcHostsReq{AliveOnly: true})
		if err != nil {
			return err
		}
		if len(list.GetHosts()) != 1 || list.GetHosts()[0].GetId() != "host-1" {
			t.Errorf("ListHosts 应答不对：%+v", list)
		}
		if _, err := c.SetHostRemark(context.Background(), &pb.NcHostRemarkReq{HostId: "host-1", Remark: "备注"}); err != nil {
			return err
		}
		if _, err := c.CloseHost(context.Background(), &pb.NcHostIdReq{HostId: "host-1"}); err != nil {
			return err
		}
		if _, err := c.RemoveHost(context.Background(), &pb.NcHostIdReq{HostId: "host-1"}); err != nil {
			return err
		}
		sess, err := c.CreateOperatorSession(context.Background(), &pb.CreateNcSessionReq{HostId: "host-1", Username: "alice"})
		if err != nil {
			return err
		}
		if !sess.GetOk() || sess.GetOperatorToken() != "operator-token" {
			t.Errorf("CreateOperatorSession 应答不对：%+v", sess)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("调用失败：%v", err)
	}
	if svc.listed != 1 {
		t.Errorf("ListHosts 未被调用：%d", svc.listed)
	}
}

// TestOptionalReleaseDegrades 断言未实现可选能力时回 UNIMPLEMENTED。
func TestOptionalReleaseDegrades(t *testing.T) {
	addr, key := startTestNode(t, &fakeService{}, Options{})

	err := call(t, addr, key, func(c pb.NcWorkerServiceClient) error {
		_, err := c.ReleaseOperatorSession(context.Background(), &pb.ReleaseNcSessionReq{
			HostId:        "host-1",
			OperatorToken: "token",
		})
		return err
	})
	if status.Code(err) != codes.Unimplemented {
		t.Fatalf("未实现可选能力时应回 UNIMPLEMENTED，实际：%v", err)
	}
}

// TestOptionalReleaseImplemented 断言实现了可选能力时正常转发。
func TestOptionalReleaseImplemented(t *testing.T) {
	svc := &releaserService{}
	addr, key := startTestNode(t, svc, Options{})

	err := call(t, addr, key, func(c pb.NcWorkerServiceClient) error {
		ack, err := c.ReleaseOperatorSession(context.Background(), &pb.ReleaseNcSessionReq{
			HostId:        "host-1",
			OperatorToken: "token",
		})
		if err != nil {
			return err
		}
		if !ack.GetOk() {
			t.Errorf("ReleaseOperatorSession 应答不对：%+v", ack)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("调用失败：%v", err)
	}
	if svc.released != 1 {
		t.Errorf("ReleaseOperatorSession 未被调用：%d", svc.released)
	}
}
