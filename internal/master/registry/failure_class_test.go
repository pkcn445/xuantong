package registry

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

// fakeErr 是只实现 GetStatus 的假服务，按配置返回指定错误。
type fakeErr struct {
	pb.UnimplementedListenerWorkerServiceServer
	err error
}

func (f *fakeErr) GetStatus(context.Context, *pb.Empty) (*pb.WorkerStatus, error) {
	return nil, f.err
}

// fakeHang 的 GetHostInfo 阻塞到 ctx 结束，模拟「IP 可达但端口黑洞」的节点。
type fakeHang struct {
	pb.UnimplementedListenerWorkerServiceServer
}

func (f *fakeHang) GetHostInfo(ctx context.Context, _ *pb.HostIdReq) (*pb.HostInfoMsg, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// fakeBig 返回一个超大应答的假服务，用来验证客户端收包上限。
type fakeBig struct {
	pb.UnimplementedListenerWorkerServiceServer
	size int
}

func (f *fakeBig) GetStatus(context.Context, *pb.Empty) (*pb.WorkerStatus, error) {
	return &pb.WorkerStatus{
		Name:       "node-big",
		Kind:       "listener",
		DetailJson: strings.Repeat("x", f.size),
	}, nil
}

// TestCallFailureClassification 断言「节点已应答」与「通信失败」的分类口径。
//
// 判定方向是默认已应答：只有传输层失败与身份校验失败算节点故障，
// 其余错误码（业务结果、可选方法未实现、响应超限、panic 兜底）都是节点
// 对请求作出的答复——照实记成失败会让前端把活着的节点显示成离线。
func TestCallFailureClassification(t *testing.T) {
	cases := []struct {
		name   string
		code   codes.Code
		fault  bool
		reason string
	}{
		{"传输层不可达", codes.Unavailable, true, "节点连不上"},
		{"调用超时", codes.DeadlineExceeded, true, "节点没在时限内应答"},
		{"上下文取消", codes.Canceled, true, "调用被取消"},
		{"密钥不对", codes.Unauthenticated, true, "接入密钥校验失败"},
		{"非 status 错误", codes.Unknown, true, "传输中断"},
		{"业务结果不存在", codes.NotFound, false, "这台节点不持有该对象"},
		{"请求不合法", codes.InvalidArgument, false, "参数不合法"},
		{"前置条件不满足", codes.FailedPrecondition, false, "状态不允许"},
		{"已存在", codes.AlreadyExists, false, "对象已存在"},
		{"权限不足", codes.PermissionDenied, false, "权限天花板拒绝"},
		{"响应超出收包上限", codes.ResourceExhausted, false, "响应过大"},
		{"可选方法未实现", codes.Unimplemented, false, "节点版本过旧"},
		{"handler 内部错误", codes.Internal, false, "处理出错但节点活着"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setupDB(t)
			addr, _ := startServer(t, func(srv *grpc.Server) {
				pb.RegisterListenerWorkerServiceServer(srv, &fakeErr{err: status.Error(tc.code, tc.reason)})
			})
			reg := New(testSecureKey)
			addListener(t, reg, "node-a", addr, 1)

			err := reg.CallListener(context.Background(), "node-a", func(c pb.ListenerWorkerServiceClient) error {
				_, err := c.GetStatus(context.Background(), &pb.Empty{})
				return err
			})
			if err == nil {
				t.Fatal("调用应当失败")
			}
			w, gerr := model.GetWorker(KindListener, "node-a")
			if gerr != nil {
				t.Fatalf("读取台账失败：%v", gerr)
			}
			if tc.fault {
				if w.LastError == "" {
					t.Fatalf("%s 应写回离线原因", tc.name)
				}
				return
			}
			if w.LastError != "" {
				t.Fatalf("%s 不该写回离线原因，实际：%q", tc.name, w.LastError)
			}
		})
	}
}

// TestCallListenerSurvivesOversizedResponse 断言超大应答不再把节点标成离线。
//
// gRPC 客户端的默认收包上限是 4 MiB，而服务端放行 16 MiB——不对齐的话，
// 超过 4 MiB 的应答会在客户端侧被判成 ResourceExhausted，进而被误标成离线。
func TestCallListenerSurvivesOversizedResponse(t *testing.T) {
	setupDB(t)
	addr, _ := startServer(t, func(srv *grpc.Server) {
		pb.RegisterListenerWorkerServiceServer(srv, &fakeBig{size: 6 << 20})
	})
	reg := New(testSecureKey)
	addListener(t, reg, "node-big", addr, 1)

	err := reg.CallListener(context.Background(), "node-big", func(c pb.ListenerWorkerServiceClient) error {
		_, err := c.GetStatus(context.Background(), &pb.Empty{})
		return err
	})
	if err != nil {
		t.Fatalf("客户端应能收下超过 4 MiB 的应答，实际报错：%v", err)
	}
	w, gerr := model.GetWorker(KindListener, "node-big")
	if gerr != nil {
		t.Fatalf("读取台账失败：%v", gerr)
	}
	if w.LastError != "" {
		t.Fatalf("节点不该被标成离线：%q", w.LastError)
	}
}

// TestLocateScanUsesPerNodeTimeout 断言归属扫描逐节点独立超时。
//
// 共用一段 deadline 时，一台黑洞节点（IP 可达但端口被丢包）会吃光整段预算，
// 后续节点全部因 ctx 已过期而立即失败——主机归属永远解析不出来。
func TestLocateScanUsesPerNodeTimeout(t *testing.T) {
	setupDB(t)
	old := locateNodeTimeout
	locateNodeTimeout = 300 * time.Millisecond
	defer func() { locateNodeTimeout = old }()

	hangAddr, _ := startServer(t, func(srv *grpc.Server) {
		pb.RegisterListenerWorkerServiceServer(srv, &fakeHang{})
	})
	ownerAddr, _ := startServer(t, func(srv *grpc.Server) {
		pb.RegisterListenerWorkerServiceServer(srv, &fakeOwner{own: map[string]bool{"host-1": true}})
	})

	reg := New(testSecureKey)
	// 黑洞节点排在前面：它必须只拖住自己那一次调用。
	addListener(t, reg, "node-hang", hangAddr, 1)
	addListener(t, reg, "node-a", ownerAddr, 2)

	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	name, err := reg.Locate(ctx, "host-1")
	if err != nil {
		t.Fatalf("定位主机失败：%v", err)
	}
	if name != "node-a" {
		t.Fatalf("主机归属应为 node-a，实际：%q", name)
	}
	// 超时只该拖住黑洞节点自己：整体耗时应远小于「两倍超时 + 属主节点」。
	if elapsed := time.Since(start); elapsed > 3*locateNodeTimeout {
		t.Fatalf("归属扫描耗时过长（%v），黑洞节点吃掉了整段预算", elapsed)
	}
}
