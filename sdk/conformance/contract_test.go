package conformance_test

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"

	"xuantong/sdk/conformance"
	"xuantong/sdk/listenerworker"
	pb "xuantong/sdk/proto"
)

// TestManifestMatchesProto 断言签入的 rpc-manifest.json 与 proto 描述符一致。
func TestManifestMatchesProto(t *testing.T) {
	path := filepath.Join("..", "spec", "rpc-manifest.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取契约清单失败：%v", err)
	}
	want, err := json.MarshalIndent(conformance.BuildManifest(), "", "  ")
	if err != nil {
		t.Fatalf("生成契约清单失败：%v", err)
	}
	want = append(want, '\n')
	if string(raw) != string(want) {
		t.Fatalf("%s 与 proto 描述符不一致，请执行 `go run ./cmd/specgen` 重新生成", path)
	}
}

// TestContractsBasics 断言五套服务的名称、类别与可选方法。
func TestContractsBasics(t *testing.T) {
	contracts := conformance.Contracts()
	if len(contracts) != 5 {
		t.Fatalf("应返回五套契约，实际 %d", len(contracts))
	}
	want := map[string][]string{
		"vb.ListenerWorkerService": {"ListHostsPaged", "GetBuilderMenu", "GeneratePayload", "ConsoleExec", "CreateLateralLink", "RevokeLateralLink", "ListLateralLinks", "GetLateralTask", "HostExec"},
		"vb.PtyWorkerService":      nil,
		"vb.FileWorkerService":     {"GrantCurlUpload", "ListCurlUploads", "RevokeCurlUpload", "PutCredential", "ListCredentials", "GetCredential", "DelCredential"},
		"vb.NcWorkerService":       {"ReleaseOperatorSession", "CreateAccessCredential"},
		"vb.ProxyWorkerService":    {"GetClientKey", "ProbePort", "ProbeForwardTarget", "CreateUpstreamLink", "ListUpstreamLinks", "RemoveUpstreamLink"},
	}
	for _, c := range contracts {
		optional, ok := want[c.Name]
		if !ok {
			t.Errorf("出现未知服务：%s", c.Name)
			continue
		}
		got := c.OptionalMethods()
		if strings.Join(got, ",") != strings.Join(optional, ",") {
			t.Errorf("%s 的可选方法不对：%v，期望 %v", c.Name, got, optional)
		}
		if len(c.Methods) == 0 {
			t.Errorf("%s 方法表为空", c.Name)
		}
	}
}

// TestCheckServerRegisteredContract 断言用生成代码注册的完整方法集能通过校验。
func TestCheckServerRegisteredContract(t *testing.T) {
	srv := grpc.NewServer()
	pb.RegisterListenerWorkerServiceServer(srv, &pb.UnimplementedListenerWorkerServiceServer{})
	if err := conformance.CheckServerService(srv, "ListenerWorkerService"); err != nil {
		t.Fatalf("完整注册应通过：%v", err)
	}
	if err := conformance.CheckServer(srv); err != nil {
		t.Fatalf("CheckServer 应通过：%v", err)
	}
}

// TestCheckServerMissingMethod 断言服务只注册部分方法时校验失败。
func TestCheckServerMissingMethod(t *testing.T) {
	srv := grpc.NewServer()
	srv.RegisterService(&grpc.ServiceDesc{
		ServiceName: "vb.ListenerWorkerService",
		HandlerType: (*interface{})(nil),
		Methods: []grpc.MethodDesc{{
			MethodName: "GetStatus",
			Handler: func(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
				return &pb.WorkerStatus{}, nil
			},
		}},
	}, struct{}{})

	err := conformance.CheckServerService(srv, "vb.ListenerWorkerService")
	if err == nil {
		t.Fatal("缺少必需方法时应失败")
	}
	if !strings.Contains(err.Error(), "ListHosts") {
		t.Fatalf("错误应指出缺失方法：%v", err)
	}
}

// TestCheckServerExtraMethod 断言服务注册了 proto 之外的方法时校验失败。
func TestCheckServerExtraMethod(t *testing.T) {
	srv := grpc.NewServer()
	desc := &grpc.ServiceDesc{
		ServiceName: "vb.ListenerWorkerService",
		HandlerType: (*interface{})(nil),
		Methods: []grpc.MethodDesc{
			fakeMethod("GetStatus", &pb.WorkerStatus{}),
			fakeMethod("Bogus", &pb.Ack{}),
		},
	}
	srv.RegisterService(desc, struct{}{})

	err := conformance.CheckServerService(srv, "vb.ListenerWorkerService")
	if err == nil {
		t.Fatal("注册 proto 之外的方法时应失败")
	}
	if !strings.Contains(err.Error(), "Bogus") {
		t.Fatalf("错误应指出多余方法：%v", err)
	}
}

// fakeMethod 返回一个总是成功应答的 unary 方法描述。
func fakeMethod(name string, resp interface{}) grpc.MethodDesc {
	return grpc.MethodDesc{
		MethodName: name,
		Handler: func(srv interface{}, ctx context.Context, dec func(interface{}) error, interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
			return resp, nil
		},
	}
}

// fakeListener 实现全部必需方法，统一返回业务失败；用于端到端 CheckNode 测试。
type fakeListener struct{}

func (fakeListener) ListHosts(context.Context, *pb.Empty) (*pb.HostList, error) {
	return &pb.HostList{}, nil
}
func (fakeListener) GetHostInfo(context.Context, *pb.HostIdReq) (*pb.HostInfoMsg, error) {
	return &pb.HostInfoMsg{}, nil
}
func (fakeListener) RemoveHost(context.Context, *pb.HostIdReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: false, Message: "not found"}, nil
}
func (fakeListener) SetHostRemark(context.Context, *pb.SetHostRemarkReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: false, Message: "not found"}, nil
}
func (fakeListener) SendCommand(context.Context, *pb.SendCommandReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: false, Message: "host offline"}, nil
}
func (fakeListener) GetTaskResults(context.Context, *pb.TaskQueryReq) (*pb.TaskResultList, error) {
	return &pb.TaskResultList{}, nil
}
func (fakeListener) ClearTaskResults(context.Context, *pb.HostIdReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true}, nil
}
func (fakeListener) GetFileDir(context.Context, *pb.HostDirReq) (*pb.HostDirRsp, error) {
	return &pb.HostDirRsp{Ok: false, Path: ""}, nil
}
func (fakeListener) ModConfig(context.Context, *pb.ModConfigReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true}, nil
}

// TestCheckNode 对一个由 SDK 装配的真实节点跑完整黑盒检查。
func TestCheckNode(t *testing.T) {
	dir := t.TempDir()
	srv, cfg, err := listenerworker.New(fakeListener{}, listenerworker.Options{
		ConfigPath: filepath.Join(dir, "listener_sdk.json"),
		Protocol:   "tcp/v1",
		PublicAddr: "127.0.0.1:27900",
	})
	if err != nil {
		t.Fatalf("装配节点失败：%v", err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	go func() { _ = srv.Serve(lis) }()
	defer srv.Stop()
	defer lis.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	report, err := conformance.CheckNode(ctx, lis.Addr().String(), cfg.Keys.AccessKey, "listener", conformance.Options{ProbeTimeout: 3 * time.Second})
	if err != nil {
		t.Fatalf("检查失败：%v", err)
	}
	if !report.OK {
		t.Fatalf("合规节点被判不合规：%+v", report.Items)
	}
	if report.Level != "L2" {
		t.Fatalf("未实现可选能力应判 L2，实际 %q", report.Level)
	}
	for _, item := range report.Items {
		if item.State == conformance.StateFail {
			t.Errorf("出现失败项：%+v", item)
		}
	}
}
