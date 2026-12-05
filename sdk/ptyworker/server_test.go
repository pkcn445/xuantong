package ptyworker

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

// fakeService 是测试用的业务实现：记录调用、返回固定应答。
type fakeService struct {
	created  int
	closed   int
	lastHost string
	lastUser string
}

func (f *fakeService) CreateSession(ctx context.Context, req *pb.CreateSessionReq) (*pb.CreateSessionRsp, error) {
	f.created++
	f.lastHost = req.GetHostId()
	f.lastUser = req.GetUsername()
	return &pb.CreateSessionRsp{
		Ok:            true,
		SessionId:     "session-1",
		WsAddr:        "ws://1.2.3.4:27004/pty/abc",
		BeaconKey:     "0123456789abcdef",
		OperatorToken: "operator-token",
		Expires:       time.Now().Add(time.Minute).Unix(),
	}, nil
}

func (f *fakeService) CloseSession(ctx context.Context, req *pb.SessionIdReq) (*pb.Ack, error) {
	f.closed++
	return &pb.Ack{Ok: true, Message: "会话已结束"}, nil
}

// startTestNode 起一个真实 TCP 上的节点（明文 gRPC，测试用）。
//
// 返回拨号地址、接入密钥与业务实现。
func startTestNode(t *testing.T, svc Service, opts Options) (addr string, accessKey string, cfg *Config) {
	t.Helper()
	dir := t.TempDir()
	if opts.ConfigPath == "" {
		opts.ConfigPath = filepath.Join(dir, "pty_sdk.json")
	}

	srv, c, err := New(svc, opts)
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
	return lis.Addr().String(), c.Keys.AccessKey, c
}

// call 以指定令牌调用节点。
func call(t *testing.T, addr, token string, fn func(pb.PtyWorkerServiceClient) error) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return rpcclient.Call(ctx, addr, token, func(conn *grpc.ClientConn) error {
		return fn(pb.NewPtyWorkerServiceClient(conn))
	})
}

// TestGetStatus 断言节点身份、公开端点与能力清单由 SDK 正确组装。
func TestGetStatus(t *testing.T) {
	svc := &fakeService{}
	addr, key, _ := startTestNode(t, svc, Options{
		Name:       "my-pty",
		PublicAddr: "1.2.3.4:27004",
		RoutePath:  "/pty/abc123",
		Features:   []string{workersdk.FeatureDPKeyV1},
	})

	err := call(t, addr, key, func(c pb.PtyWorkerServiceClient) error {
		rsp, err := c.GetStatus(context.Background(), &pb.Empty{})
		if err != nil {
			return err
		}
		if rsp.GetKind() != Kind || rsp.GetSpec() != Spec {
			t.Errorf("节点标识错误：kind=%q spec=%q", rsp.GetKind(), rsp.GetSpec())
		}
		if rsp.GetName() != "my-pty" {
			t.Errorf("节点名错误：%q", rsp.GetName())
		}
		if rsp.GetVersion() != workersdk.Version {
			t.Errorf("版本缺省值不对：%q", rsp.GetVersion())
		}
		meta := workersdk.ParsePtyMeta(rsp.GetMetaJson())
		if meta.PublicAddr != "1.2.3.4:27004" || meta.RoutePath != "/pty/abc123" {
			t.Errorf("meta_json 的公开端点不对：%+v", meta)
		}
		if len(meta.Features) != 1 || meta.Features[0] != workersdk.FeatureDPKeyV1 {
			t.Errorf("meta_json 的能力特征不对：%v", meta.Features)
		}
		manifest, err := workersdk.ParseCapabilityManifest(rsp.GetCapabilityJson())
		if err != nil {
			t.Errorf("能力清单不合法：%v", err)
		} else {
			if manifest.Worker.Kind != workersdk.CapKindPty || manifest.Worker.Spec != Spec {
				t.Errorf("能力清单的节点类型不对：%+v", manifest.Worker)
			}
			if len(manifest.Operations) == 0 {
				t.Error("能力清单没有内置操作")
			}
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
	addr, key, _ := startTestNode(t, svc, Options{})

	err := call(t, addr, key, func(c pb.PtyWorkerServiceClient) error {
		rsp, err := c.CreateSession(context.Background(), &pb.CreateSessionReq{
			HostId:   "host-1",
			Username: "alice",
		})
		if err != nil {
			return err
		}
		if !rsp.GetOk() || rsp.GetSessionId() != "session-1" {
			t.Errorf("CreateSession 应答不对：%+v", rsp)
		}
		ack, err := c.CloseSession(context.Background(), &pb.SessionIdReq{SessionId: "session-1"})
		if err != nil {
			return err
		}
		if !ack.GetOk() {
			t.Errorf("CloseSession 应答不对：%+v", ack)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("调用失败：%v", err)
	}
	if svc.created != 1 || svc.lastHost != "host-1" || svc.lastUser != "alice" {
		t.Errorf("业务实现未被正确调用：created=%d host=%s user=%s", svc.created, svc.lastHost, svc.lastUser)
	}
	if svc.closed != 1 {
		t.Errorf("CloseSession 未被调用：%d", svc.closed)
	}
}

// TestAccessKeyEnforced 断言错误令牌被拒、正确令牌放行（单令牌装配没漏）。
func TestAccessKeyEnforced(t *testing.T) {
	addr, key, _ := startTestNode(t, &fakeService{}, Options{})

	err := call(t, addr, "wrong-token", func(c pb.PtyWorkerServiceClient) error {
		_, err := c.GetStatus(context.Background(), &pb.Empty{})
		return err
	})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("错误令牌应被拒，实际：%v", err)
	}

	if err := call(t, addr, key, func(c pb.PtyWorkerServiceClient) error {
		_, err := c.GetStatus(context.Background(), &pb.Empty{})
		return err
	}); err != nil {
		t.Fatalf("正确令牌应放行，实际：%v", err)
	}

	// 其它任何令牌都不是有效凭证（节点只认自己的接入密钥）。
	if err := call(t, addr, "some-other-token", func(c pb.PtyWorkerServiceClient) error {
		_, err := c.GetStatus(context.Background(), &pb.Empty{})
		return err
	}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("非本节点令牌应被拒，实际：%v", err)
	}
}

// TestConfigPersistence 断言配置与接入密钥在重启后保持不变。
func TestConfigPersistence(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "pty_sdk.json")
	svc := &fakeService{}

	_, cfg1, err := New(svc, Options{ConfigPath: cfgPath, PublicAddr: "1.2.3.4:27004"})
	if err != nil {
		t.Fatalf("首次装配失败：%v", err)
	}
	if cfg1.Keys.AccessKey == "" || len(cfg1.Keys.AccessKey) != workersdk.AccessKeyLen {
		t.Fatalf("接入密钥长度不对：%q", cfg1.Keys.AccessKey)
	}
	if cfg1.RoutePath == "" {
		t.Fatal("终端端点路径未生成")
	}

	_, cfg2, err := New(svc, Options{ConfigPath: cfgPath})
	if err != nil {
		t.Fatalf("二次装配失败：%v", err)
	}
	if cfg2.Keys.AccessKey != cfg1.Keys.AccessKey {
		t.Fatalf("接入密钥在重启后变了：%q → %q", cfg1.Keys.AccessKey, cfg2.Keys.AccessKey)
	}
	if cfg2.RoutePath != cfg1.RoutePath {
		t.Fatalf("终端端点路径在重启后变了：%q → %q", cfg1.RoutePath, cfg2.RoutePath)
	}
}

// TestInvalidCapabilityRejected 断言不合规的能力清单让启动失败。
func TestInvalidCapabilityRejected(t *testing.T) {
	dir := t.TempDir()
	_, _, err := New(&fakeService{}, Options{
		ConfigPath: filepath.Join(dir, "pty_sdk.json"),
		ExtraCapability: &workersdk.CapabilityManifest{
			Schema: workersdk.CapabilitySchema,
			Worker: workersdk.CapabilityWorker{Kind: workersdk.CapKindPty, Spec: Spec},
			Operations: []workersdk.CapabilityOperation{{
				ID:          "BAD ID",
				Title:       "非法操作",
				Description: "操作 id 含空格，违反清单约束",
				Category:    "测试",
				Risk:        workersdk.RiskSafe,
			}},
		},
	})
	if err == nil {
		t.Fatal("不合规的能力清单应导致启动失败")
	}
}

// TestCapabilityIDCollisionRejected 断言追加项与内置清单同 id 时启动失败。
//
// 合并时内置清单优先（master 侧组装工具目录时是同一规则），追加项会被整条
// 丢弃——允许它静默通过等于让使用者的声明悄悄失效。
func TestCapabilityIDCollisionRejected(t *testing.T) {
	dir := t.TempDir()
	builtin := workersdk.BuiltinCapability(workersdk.CapKindPty)
	if builtin == nil || len(builtin.Operations) == 0 {
		t.Fatal("内置能力清单为空，无法构造冲突用例")
	}
	clash := builtin.Operations[0].ID

	_, _, err := New(&fakeService{}, Options{
		ConfigPath: filepath.Join(dir, "pty_sdk.json"),
		ExtraCapability: &workersdk.CapabilityManifest{
			Schema: workersdk.CapabilitySchema,
			Worker: workersdk.CapabilityWorker{Kind: workersdk.CapKindPty, Spec: Spec},
			Operations: []workersdk.CapabilityOperation{{
				ID:          clash,
				Title:       "追加的同 id 操作",
				Description: "与内置清单的同 id 操作冲突",
				Category:    "测试",
				Risk:        workersdk.RiskSafe,
			}},
		},
	})
	if err == nil {
		t.Fatalf("追加项与内置清单同 id（%s）时应导致启动失败", clash)
	}
}
