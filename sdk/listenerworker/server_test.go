package listenerworker

import (
	"context"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "xuantong/sdk/proto"
	"xuantong/sdk/rpcclient"
	"xuantong/sdk/workersdk"
)

// fakeService 是测试用的业务实现：只实现必需方法，不实现任何可选能力。
type fakeService struct {
	listed int
}

func (f *fakeService) ListHosts(ctx context.Context, req *pb.Empty) (*pb.HostList, error) {
	f.listed++
	return &pb.HostList{Hosts: []*pb.HostInfoMsg{{Id: "host-1", Hostname: "demo"}}}, nil
}

func (f *fakeService) GetHostInfo(ctx context.Context, req *pb.HostIdReq) (*pb.HostInfoMsg, error) {
	return &pb.HostInfoMsg{Id: req.GetHostId()}, nil
}

func (f *fakeService) RemoveHost(ctx context.Context, req *pb.HostIdReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true}, nil
}

func (f *fakeService) SetHostRemark(ctx context.Context, req *pb.SetHostRemarkReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true}, nil
}

func (f *fakeService) SendCommand(ctx context.Context, req *pb.SendCommandReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true, TaskId: "task-1"}, nil
}

func (f *fakeService) GetTaskResults(ctx context.Context, req *pb.TaskQueryReq) (*pb.TaskResultList, error) {
	return &pb.TaskResultList{}, nil
}

func (f *fakeService) ClearTaskResults(ctx context.Context, req *pb.HostIdReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true}, nil
}

func (f *fakeService) GetFileDir(ctx context.Context, req *pb.HostDirReq) (*pb.HostDirRsp, error) {
	return &pb.HostDirRsp{Ok: true, Path: req.GetPath()}, nil
}

func (f *fakeService) ModConfig(ctx context.Context, req *pb.ModConfigReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true}, nil
}

// fullService 额外实现两个可选能力接口。
type fullService struct {
	fakeService
	paged int
	menus int
}

func (f *fullService) ListHostsPaged(ctx context.Context, req *pb.ListHostsReq) (*pb.ListHostsRsp, error) {
	f.paged++
	return &pb.ListHostsRsp{Hosts: []*pb.HostInfoMsg{{Id: "host-1"}}, Total: 1, All: 1, Online: 1}, nil
}

func (f *fullService) GetBuilderMenu(ctx context.Context, req *pb.BuilderMenuReq) (*pb.BuilderMenuRsp, error) {
	f.menus++
	return &pb.BuilderMenuRsp{Ok: true, Menu: &pb.BuilderMenu{MenuVersion: workersdk.BuilderMenuVersion, Os: "windows", Arch: "amd64"}}, nil
}

func (f *fullService) GeneratePayload(ctx context.Context, req *pb.GeneratePayloadReq) (*pb.GeneratePayloadRsp, error) {
	return &pb.GeneratePayloadRsp{Ok: true, Payload: "trojan"}, nil
}

// consoleService 额外实现节点控制台可选接口（ConsoleProvider）。
type consoleService struct {
	fakeService
	echoed int
}

func (c *consoleService) ConsoleCommands() []workersdk.ConsoleCommand {
	return []workersdk.ConsoleCommand{
		{
			Name:    "echo",
			Summary: "回显参数",
			Usage:   "echo <text>",
			Run: func(_ context.Context, args []string) (string, error) {
				c.echoed++
				return strings.Join(args, " "), nil
			},
		},
	}
}

// startTestNode 起一个真实 TCP 上的节点（明文 gRPC，测试用）。
func startTestNode(t *testing.T, svc Service, opts Options) (addr, accessKey string) {
	t.Helper()
	dir := t.TempDir()
	if opts.ConfigPath == "" {
		opts.ConfigPath = filepath.Join(dir, "listener_sdk.json")
	}
	if opts.Protocol == "" {
		opts.Protocol = "tcp/v1"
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
func call(t *testing.T, addr, token string, fn func(pb.ListenerWorkerServiceClient) error) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return rpcclient.Call(ctx, addr, token, func(conn *grpc.ClientConn) error {
		return fn(pb.NewListenerWorkerServiceClient(conn))
	})
}

// TestGetStatus 断言节点身份、公开端点与能力清单由 SDK 正确组装。
func TestGetStatus(t *testing.T) {
	addr, key := startTestNode(t, &fakeService{}, Options{
		Name:       "my-listener",
		PublicAddr: "1.2.3.4:27001",
		Protocol:   "tcp/v1",
	})

	err := call(t, addr, key, func(c pb.ListenerWorkerServiceClient) error {
		rsp, err := c.GetStatus(context.Background(), &pb.Empty{})
		if err != nil {
			return err
		}
		if rsp.GetKind() != Kind {
			t.Errorf("节点类别错误：kind=%q", rsp.GetKind())
		}
		if rsp.GetSpec() != "tcp/v1" {
			t.Errorf("协议标识错误：spec=%q", rsp.GetSpec())
		}
		if rsp.GetName() != "my-listener" {
			t.Errorf("节点名错误：%q", rsp.GetName())
		}
		meta := workersdk.ParseListenerMeta(rsp.GetMetaJson())
		if meta.PublicAddr != "1.2.3.4:27001" {
			t.Errorf("meta_json 的回连地址不对：%+v", meta)
		}
		if meta.Protocol != "tcp/v1" {
			t.Errorf("meta_json 的协议标识不对：%+v", meta)
		}
		manifest, err := workersdk.ParseCapabilityManifest(rsp.GetCapabilityJson())
		if err != nil {
			t.Errorf("能力清单不合法：%v", err)
		} else if manifest.Worker.Kind != workersdk.CapKindListener || manifest.Worker.Spec != "tcp/v1" {
			t.Errorf("能力清单的节点标识不对：%+v", manifest.Worker)
		} else {
			// 最小实现不应回落到 39 项完整内置清单；只允许核心 + 已实现可选接口。
			if len(manifest.Operations) > 15 {
				t.Errorf("最小实现自述了 %d 项能力，疑似回落完整内置清单", len(manifest.Operations))
			}
			// 缺省清单只保留 Service 核心操作与已实现的可选接口操作：
			// 未实现 Builder/Console/HostCommand/Lateral 时对应操作必须被裁掉，
			// 依赖后门或其它数据面的高级操作不得出现在缺省清单里。
			for _, id := range []string{
				"implant.menu", "implant.generate",
				"worker.console.exec",
				"host.command", "host.command.help",
				"host.lateral.list", "host.lateral.create", "host.lateral.start",
				"host.lateral.close", "host.lateral.remove", "host.lateral.exec",
				"host.inject", "host.clone", "host.proc.kill",
				"host.terminal.open", "host.terminal.relay.open",
				"host.file.upload", "host.file.download", "host.file.dispatch",
				"proxy.forward.create", "plugin.load",
			} {
				if hasCapabilityOp(manifest, id) {
					t.Errorf("未实现对应能力时不应自述 %s", id)
				}
			}
			for _, id := range []string{
				"host.list", "host.detail", "host.cmd", "host.dir.list",
				"host.proc.list", "host.tasklog", "host.task.get",
				"host.remove", "host.remark", "host.tasklog.clear",
			} {
				if !hasCapabilityOp(manifest, id) {
					t.Errorf("缺省清单应包含核心操作 %s", id)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("GetStatus 调用失败：%v", err)
	}
}

// TestCapabilityGatesFollowOptionalInterfaces 断言能力门控跟随可选接口实现。
//
// 缺省清单里的可选操作必须按实际实现裁剪；否则未实现 Console/HostCommand/
// Lateral 的节点仍会在 master/MCP 里暴露点不动的入口。
func TestCapabilityGatesFollowOptionalInterfaces(t *testing.T) {
	gateState := func(svc Service) map[string]bool {
		out := make(map[string]bool)
		for _, g := range capabilityGates(svc) {
			out[g.Capability] = g.Implemented
		}
		return out
	}

	if got := gateState(&fakeService{}); len(got) != 4 {
		t.Fatalf("门控项数量 = %d，期望 4：%+v", len(got), got)
	} else {
		for name, implemented := range got {
			if implemented {
				t.Errorf("fakeService 未实现可选接口，%s 不应为 true", name)
			}
		}
	}
	if got := gateState(&fullService{}); !got["载荷生成（Builder）"] {
		t.Errorf("fullService 实现 Builder，生成门控应为 true：%+v", got)
	}
	if got := gateState(&consoleService{}); !got["节点控制台（ConsoleProvider）"] {
		t.Errorf("consoleService 实现 ConsoleProvider，控制台门控应为 true：%+v", got)
	}
}

// hasCapabilityOp 判断清单里是否声明了某个操作。
func hasCapabilityOp(m *workersdk.CapabilityManifest, id string) bool {
	for i := range m.Operations {
		if m.Operations[i].ID == id {
			return true
		}
	}
	return false
}

// TestExtraMetaInMeta 断言协议专属元数据进 meta_json 的 extra 段。
func TestExtraMetaInMeta(t *testing.T) {
	addr, key := startTestNode(t, &fakeService{}, Options{
		Protocol: "dns/v1",
		ExtraMeta: map[string]any{
			"domains": []string{"a.example.com", "b.example.com"},
			"port":    53,
		},
	})

	err := call(t, addr, key, func(c pb.ListenerWorkerServiceClient) error {
		rsp, err := c.GetStatus(context.Background(), &pb.Empty{})
		if err != nil {
			return err
		}
		meta := workersdk.ParseListenerMeta(rsp.GetMetaJson())
		if len(meta.Extra) != 2 {
			t.Fatalf("meta_json 的 extra 段不对：%+v", meta.Extra)
		}
		if string(meta.Extra["port"]) != "53" {
			t.Errorf("extra 段的端口不对：%s", meta.Extra["port"])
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

	err := call(t, addr, key, func(c pb.ListenerWorkerServiceClient) error {
		list, err := c.ListHosts(context.Background(), &pb.Empty{})
		if err != nil {
			return err
		}
		if len(list.GetHosts()) != 1 {
			t.Errorf("ListHosts 应答不对：%+v", list)
		}
		if _, err := c.GetHostInfo(context.Background(), &pb.HostIdReq{HostId: "host-1"}); err != nil {
			return err
		}
		ack, err := c.SendCommand(context.Background(), &pb.SendCommandReq{HostId: "host-1", Type: "0xA1", Content: "whoami"})
		if err != nil {
			return err
		}
		if !ack.GetOk() || ack.GetTaskId() != "task-1" {
			t.Errorf("SendCommand 应答不对：%+v", ack)
		}
		if _, err := c.GetTaskResults(context.Background(), &pb.TaskQueryReq{HostId: "host-1"}); err != nil {
			return err
		}
		if _, err := c.ClearTaskResults(context.Background(), &pb.HostIdReq{HostId: "host-1"}); err != nil {
			return err
		}
		if _, err := c.GetFileDir(context.Background(), &pb.HostDirReq{HostId: "host-1", Path: "/tmp"}); err != nil {
			return err
		}
		if _, err := c.SetHostRemark(context.Background(), &pb.SetHostRemarkReq{HostId: "host-1"}); err != nil {
			return err
		}
		if _, err := c.ModConfig(context.Background(), &pb.ModConfigReq{PublicAddr: "1.2.3.4:27001"}); err != nil {
			return err
		}
		if _, err := c.RemoveHost(context.Background(), &pb.HostIdReq{HostId: "host-1"}); err != nil {
			return err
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

// TestOptionalDegrades 断言未实现可选能力时全部回 UNIMPLEMENTED。
func TestOptionalDegrades(t *testing.T) {
	addr, key := startTestNode(t, &fakeService{}, Options{})

	err := call(t, addr, key, func(c pb.ListenerWorkerServiceClient) error {
		if _, err := c.ListHostsPaged(context.Background(), &pb.ListHostsReq{}); status.Code(err) != codes.Unimplemented {
			t.Errorf("ListHostsPaged 应回 UNIMPLEMENTED，实际：%v", err)
		}
		if _, err := c.GetBuilderMenu(context.Background(), &pb.BuilderMenuReq{}); status.Code(err) != codes.Unimplemented {
			t.Errorf("GetBuilderMenu 应回 UNIMPLEMENTED，实际：%v", err)
		}
		if _, err := c.GeneratePayload(context.Background(), &pb.GeneratePayloadReq{}); status.Code(err) != codes.Unimplemented {
			t.Errorf("GeneratePayload 应回 UNIMPLEMENTED，实际：%v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("调用失败：%v", err)
	}
}

// TestOptionalImplemented 断言实现了可选能力时正常转发。
func TestOptionalImplemented(t *testing.T) {
	svc := &fullService{}
	addr, key := startTestNode(t, svc, Options{
		Features: []string{workersdk.FeatureBuilderV1},
	})

	err := call(t, addr, key, func(c pb.ListenerWorkerServiceClient) error {
		// 实现了 Builder，缺省清单里的生成操作应保留（否则 master 会隐藏工具）。
		st, err := c.GetStatus(context.Background(), &pb.Empty{})
		if err != nil {
			return err
		}
		manifest, err := workersdk.ParseCapabilityManifest(st.GetCapabilityJson())
		if err != nil {
			t.Errorf("能力清单不合法：%v", err)
		} else {
			for _, id := range []string{"implant.menu", "implant.generate"} {
				if !hasCapabilityOp(manifest, id) {
					t.Errorf("实现 Builder 后清单应包含 %s", id)
				}
			}
		}
		if _, err := c.ListHostsPaged(context.Background(), &pb.ListHostsReq{}); err != nil {
			return err
		}
		if _, err := c.GetBuilderMenu(context.Background(), &pb.BuilderMenuReq{}); err != nil {
			return err
		}
		if _, err := c.GeneratePayload(context.Background(), &pb.GeneratePayloadReq{Payload: "trojan"}); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("调用失败：%v", err)
	}
	if svc.paged != 1 || svc.menus != 1 {
		t.Errorf("可选能力未被正确调用：paged=%d menus=%d", svc.paged, svc.menus)
	}
}

// TestProtocolRequired 断言协议标识缺失或非法时拒绝启动。
func TestProtocolRequired(t *testing.T) {
	cases := []struct {
		name     string
		protocol string
	}{
		{name: "缺失协议标识", protocol: ""},
		{name: "缺少版本段", protocol: "tcp"},
		{name: "版本段格式不对", protocol: "tcp/v"},
		{name: "协议名含大写", protocol: "TCP/v1"},
		{name: "协议名过短", protocol: "t/v1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := New(&fakeService{}, Options{
				ConfigPath: filepath.Join(t.TempDir(), "listener_sdk.json"),
				Protocol:   tc.protocol,
			})
			if err == nil {
				t.Fatal("协议标识不合法时应导致启动失败")
			}
		})
	}
}

// TestFeatureMismatchRejected 断言特征声明与实现不一致时启动失败。
func TestFeatureMismatchRejected(t *testing.T) {
	cases := []struct {
		name string
		svc  Service
		feat []string
	}{
		{
			name: "声明了编译能力但没实现对应接口",
			svc:  &fakeService{},
			feat: []string{workersdk.FeatureBuilderV1},
		},
		{
			name: "实现了编译能力但没声明对应特征",
			svc:  &fullService{},
			feat: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := New(tc.svc, Options{
				ConfigPath: filepath.Join(t.TempDir(), "listener_sdk.json"),
				Protocol:   "tcp/v1",
				Features:   tc.feat,
			})
			if err == nil {
				t.Fatal("特征声明与实现不一致时应导致启动失败")
			}
		})
	}
}

// TestCapabilityOwnSemantics 断言能力清单是整体采用：不与内置清单合并。
func TestCapabilityOwnSemantics(t *testing.T) {
	// 使用者自述的能力清单只含一条操作，且不含内置的注入等危险操作。
	own := &workersdk.CapabilityManifest{
		Schema: workersdk.CapabilitySchema,
		Worker: workersdk.CapabilityWorker{Kind: workersdk.CapKindListener, Spec: "tcp/v1"},
		Operations: []workersdk.CapabilityOperation{
			{
				ID:          "host.cmd",
				Title:       "执行命令",
				Description: "在受控主机执行命令",
				Category:    "主机管理",
				Risk:        workersdk.RiskNormal,
				Params:      workersdk.CapabilityParamSchema{Type: "object"},
			},
		},
	}
	addr, key := startTestNode(t, &fakeService{}, Options{
		Protocol:   "tcp/v1",
		Capability: own,
	})

	err := call(t, addr, key, func(c pb.ListenerWorkerServiceClient) error {
		rsp, err := c.GetStatus(context.Background(), &pb.Empty{})
		if err != nil {
			return err
		}
		manifest, err := workersdk.ParseCapabilityManifest(rsp.GetCapabilityJson())
		if err != nil {
			t.Errorf("能力清单不合法：%v", err)
			return nil
		}
		if len(manifest.Operations) != 1 {
			t.Errorf("能力清单应只含使用者声明的操作，实际 %d 条：%v",
				len(manifest.Operations), manifest.Operations)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("GetStatus 调用失败：%v", err)
	}
}

// TestCapabilityKindSpecMismatch 断言自述清单的类别或协议与节点身份不符时拒绝启动。
func TestCapabilityKindSpecMismatch(t *testing.T) {
	base := func(kind, spec string) *workersdk.CapabilityManifest {
		return &workersdk.CapabilityManifest{
			Schema: workersdk.CapabilitySchema,
			Worker: workersdk.CapabilityWorker{Kind: kind, Spec: spec},
			Operations: []workersdk.CapabilityOperation{
				{
					ID:          "host.cmd",
					Title:       "执行命令",
					Description: "在受控主机执行命令",
					Category:    "主机管理",
					Risk:        workersdk.RiskNormal,
					Params:      workersdk.CapabilityParamSchema{Type: "object"},
				},
			},
		}
	}
	cases := []struct {
		name string
		cap  *workersdk.CapabilityManifest
	}{
		{name: "类别不符", cap: base("file", "tcp/v1")},
		{name: "协议标识不符", cap: base(workersdk.CapKindListener, "dns/v1")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := New(&fakeService{}, Options{
				ConfigPath: filepath.Join(t.TempDir(), "listener_sdk.json"),
				Protocol:   "tcp/v1",
				Capability: tc.cap,
			})
			if err == nil {
				t.Fatal("能力清单与节点身份不一致时应导致启动失败")
			}
		})
	}
}

// TestConsoleExecUnimplemented 断言未实现 ConsoleProvider 的节点回 UNIMPLEMENTED。
func TestConsoleExecUnimplemented(t *testing.T) {
	addr, key := startTestNode(t, &fakeService{}, Options{})

	err := call(t, addr, key, func(c pb.ListenerWorkerServiceClient) error {
		if _, err := c.ConsoleExec(context.Background(), &pb.ConsoleExecReq{Command: "help"}); status.Code(err) != codes.Unimplemented {
			t.Errorf("ConsoleExec 应回 UNIMPLEMENTED，实际：%v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("调用失败：%v", err)
	}
}

// TestConsoleFeatureBinding 断言 console_v1 特征与 ConsoleProvider 实现的
// 一致性校验两个方向都拒绝启动。
func TestConsoleFeatureBinding(t *testing.T) {
	cases := []struct {
		name string
		svc  Service
		feat []string
	}{
		{
			name: "实现了控制台但没声明特征",
			svc:  &consoleService{},
			feat: nil,
		},
		{
			name: "声明了控制台特征但没实现接口",
			svc:  &fakeService{},
			feat: []string{workersdk.FeatureConsoleV1},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := New(tc.svc, Options{
				ConfigPath: filepath.Join(t.TempDir(), "listener_sdk.json"),
				Protocol:   "tcp/v1",
				Features:   tc.feat,
			})
			if err == nil {
				t.Fatal("特征声明与实现不一致时应导致启动失败")
			}
		})
	}
}

// TestConsoleExecForwards 断言实现 ConsoleProvider 后命令经执行器正常回显。
func TestConsoleExecForwards(t *testing.T) {
	svc := &consoleService{}
	addr, key := startTestNode(t, svc, Options{
		Features: []string{workersdk.FeatureConsoleV1},
	})

	err := call(t, addr, key, func(c pb.ListenerWorkerServiceClient) error {
		rsp, err := c.ConsoleExec(context.Background(), &pb.ConsoleExecReq{Command: "echo \"hello world\"", Operator: "tester"})
		if err != nil {
			return err
		}
		if !rsp.GetOk() || rsp.GetOutput() != "hello world" {
			t.Errorf("echo 回显不符：%+v", rsp)
		}
		// 固定 help：SDK 渲染，含 echo 摘要与用法。
		help, err := c.ConsoleExec(context.Background(), &pb.ConsoleExecReq{Command: "help"})
		if err != nil {
			return err
		}
		if !help.GetOk() || !strings.Contains(help.GetOutput(), "echo") || !strings.Contains(help.GetOutput(), "回显参数") {
			t.Errorf("help 输出不符：%+v", help)
		}
		// 未知命令：业务失败，不用 gRPC 错误码。
		bad, err := c.ConsoleExec(context.Background(), &pb.ConsoleExecReq{Command: "nosuch"})
		if err != nil {
			return err
		}
		if bad.GetOk() || !strings.Contains(bad.GetMessage(), "未知命令") {
			t.Errorf("未知命令应以业务失败回报：%+v", bad)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("调用失败：%v", err)
	}
	if svc.echoed != 1 {
		t.Fatalf("echo 应被调用一次，实际 %d 次", svc.echoed)
	}
}

// TestOptionsOnlyInitialAndSetsWin 断言：
//   - Options 只在配置文件首次创建时作为初始值；
//   - --set 在 Options 之后生效，部署期注入不会被写死的 Options 盖掉；
//   - 第二次启动时已有配置优先，不再被 Options 改写。
func TestOptionsOnlyInitialAndSetsWin(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	opts := Options{
		ConfigPath: cfgPath,
		Name:       "from-options",
		PublicAddr: "1.2.3.4:27001",
		Protocol:   "tcp/v1",
		Sets:       []string{"name=from-set", "public_addr=5.6.7.8:27002"},
	}
	_, cfg, err := New(&fakeService{}, opts)
	if err != nil {
		t.Fatalf("首次装配失败：%v", err)
	}
	if cfg.Name != "from-set" || cfg.PublicAddr != "5.6.7.8:27002" {
		t.Fatalf("--set 应覆盖 Options，实际 name=%q public_addr=%q", cfg.Name, cfg.PublicAddr)
	}

	// 第二次启动：配置文件已存在，Options 里的值不能再改写它。
	_, cfg2, err := New(&fakeService{}, Options{
		ConfigPath: cfgPath,
		Name:       "second-start",
		PublicAddr: "9.9.9.9:1",
		Protocol:   "tcp/v1",
	})
	if err != nil {
		t.Fatalf("第二次装配失败：%v", err)
	}
	if cfg2.Name != "from-set" || cfg2.PublicAddr != "5.6.7.8:27002" {
		t.Fatalf("已有配置应优先，实际 name=%q public_addr=%q", cfg2.Name, cfg2.PublicAddr)
	}
}
