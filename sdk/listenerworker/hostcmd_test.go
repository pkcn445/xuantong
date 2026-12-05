package listenerworker

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// hostCommandService 额外实现主机指令可选接口（HostCommandProvider）。
type hostCommandService struct {
	fakeService
	sent *pb.SendCommandReq
}

func (h *hostCommandService) GetHostInfo(ctx context.Context, req *pb.HostIdReq) (*pb.HostInfoMsg, error) {
	return &pb.HostInfoMsg{Id: req.GetHostId(), Hostname: "demo", OsType: "linux", Cpu: "amd64", Online: true}, nil
}

func (h *hostCommandService) SendCommand(ctx context.Context, req *pb.SendCommandReq) (*pb.Ack, error) {
	h.sent = req
	return &pb.Ack{Ok: true, TaskId: "task-host-1"}, nil
}

func (h *hostCommandService) HostCommands() []workersdk.HostCommand {
	return []workersdk.HostCommand{
		{
			Name:    workersdk.HostCmdShell,
			Summary: "在目标 shell 中执行命令",
			Usage:   "shell <命令>",
			RawArgs: true,
			Run: func(_ context.Context, req workersdk.HostCommandRequest) (workersdk.HostCommandResult, error) {
				return workersdk.HostCommandResult{Task: &workersdk.HostTask{Type: "0xA1", Content: req.Raw}}, nil
			},
		},
		{
			Name:    workersdk.HostCmdExecute,
			Summary: "直接执行程序",
			Usage:   "execute <路径> [参数...]",
			Run: func(_ context.Context, req workersdk.HostCommandRequest) (workersdk.HostCommandResult, error) {
				return workersdk.HostCommandResult{Task: &workersdk.HostTask{
					Type: "0xB2", Content: req.Args[0] + "|" + strings.Join(req.Args[1:], " "),
				}}, nil
			},
		},
	}
}

// TestHostExecUnimplemented 断言未实现 HostCommandProvider 的节点回 UNIMPLEMENTED。
func TestHostExecUnimplemented(t *testing.T) {
	addr, key := startTestNode(t, &fakeService{}, Options{})
	err := call(t, addr, key, func(c pb.ListenerWorkerServiceClient) error {
		_, callErr := c.HostExec(context.Background(), &pb.HostExecReq{HostId: "host-1", Command: "shell whoami"})
		return callErr
	})
	if status.Code(err) != codes.Unimplemented {
		t.Fatalf("HostExec 应回 UNIMPLEMENTED，实际：%v", err)
	}
}

// TestHostExecShellForwards 断言 shell 指令经执行器翻译成 0xA1 并经 SendCommand 入队。
func TestHostExecShellForwards(t *testing.T) {
	svc := &hostCommandService{}
	addr, key := startTestNode(t, svc, Options{Features: []string{workersdk.FeatureHostCommandV1}})

	err := call(t, addr, key, func(c pb.ListenerWorkerServiceClient) error {
		rsp, err := c.HostExec(context.Background(), &pb.HostExecReq{
			HostId: "host-1", Command: `shell echo "a b"`, Operator: "alice",
		})
		if err != nil {
			return err
		}
		if !rsp.GetOk() || !rsp.GetQueued() || rsp.GetTaskId() != "task-host-1" || rsp.GetTaskType() != "0xA1" {
			t.Fatalf("HostExec 应答不符：%+v", rsp)
		}
		if svc.sent == nil || svc.sent.GetType() != "0xA1" || svc.sent.GetContent() != `echo "a b"` || svc.sent.GetOperator() != "alice" {
			t.Fatalf("SendCommand 入参不符：%+v", svc.sent)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("HostExec 调用失败：%v", err)
	}
}

// TestHostExecHelpAndUnknown 断言 help 不产生任务、未知指令以业务失败回报。
func TestHostExecHelpAndUnknown(t *testing.T) {
	svc := &hostCommandService{}
	addr, key := startTestNode(t, svc, Options{Features: []string{workersdk.FeatureHostCommandV1}})

	err := call(t, addr, key, func(c pb.ListenerWorkerServiceClient) error {
		help, err := c.HostExec(context.Background(), &pb.HostExecReq{HostId: "host-1", Command: "help"})
		if err != nil {
			return err
		}
		if !help.GetOk() || help.GetQueued() || help.GetTaskId() != "" {
			t.Errorf("help 不应产生任务：%+v", help)
		}
		for _, want := range []string{"shell", "execute", "help"} {
			if !strings.Contains(help.GetOutput(), want) {
				t.Errorf("help 输出缺少 %s：%s", want, help.GetOutput())
			}
		}
		bad, err := c.HostExec(context.Background(), &pb.HostExecReq{HostId: "host-1", Command: "nosuch"})
		if err != nil {
			return err
		}
		if bad.GetOk() || !strings.Contains(bad.GetMessage(), "未知指令") {
			t.Errorf("未知指令应业务失败：%+v", bad)
		}
		if svc.sent != nil {
			t.Errorf("help/未知指令不应调用 SendCommand：%+v", svc.sent)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("HostExec 调用失败：%v", err)
	}
}

// TestHostExecEmptyHost 断言空主机标识以业务失败回报。
func TestHostExecEmptyHost(t *testing.T) {
	svc := &hostCommandService{}
	addr, key := startTestNode(t, svc, Options{Features: []string{workersdk.FeatureHostCommandV1}})
	err := call(t, addr, key, func(c pb.ListenerWorkerServiceClient) error {
		rsp, err := c.HostExec(context.Background(), &pb.HostExecReq{HostId: " ", Command: "help"})
		if err != nil {
			return err
		}
		if rsp.GetOk() || !strings.Contains(rsp.GetMessage(), "主机标识") {
			t.Errorf("空主机标识应失败：%+v", rsp)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("HostExec 调用失败：%v", err)
	}
}

// TestHostCommandFeatureBinding 断言 host_command_v1 与 HostCommandProvider 的
// 一致性校验两个方向都拒绝启动。
func TestHostCommandFeatureBinding(t *testing.T) {
	cases := []struct {
		name string
		svc  Service
		feat []string
	}{
		{
			name: "实现了主机指令但没声明特征",
			svc:  &hostCommandService{},
			feat: nil,
		},
		{
			name: "声明了主机指令特征但没实现接口",
			svc:  &fakeService{},
			feat: []string{workersdk.FeatureHostCommandV1},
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
