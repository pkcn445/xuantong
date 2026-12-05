package rpc

import (
	"context"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	pb "xuantong/sdk/proto"
)

// panicService 是一个在调用时必定 panic 的 gRPC 服务，用于验证 recovery 拦截器。
type panicService struct{}

func (panicService) Boom(ctx context.Context, req *pb.Empty) (*pb.Empty, error) {
	panic("模拟 handler panic")
}

// registerPanicService 注册一个调用即 panic 的服务。
func registerPanicService(srv *grpc.Server) {
	srv.RegisterService(&grpc.ServiceDesc{
		ServiceName: "test.PanicService",
		HandlerType: (*interface{})(nil),
		Methods: []grpc.MethodDesc{{
			MethodName: "Boom",
			Handler: func(srv interface{}, ctx context.Context, dec func(interface{}) error,
				interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
				in := new(pb.Empty)
				if err := dec(in); err != nil {
					return nil, err
				}
				info := &grpc.UnaryServerInfo{Server: srv, FullMethod: "/test.PanicService/Boom"}
				// 必须走拦截器链：鉴权与 panic 兜底都在链上。
				return interceptor(ctx, in, info,
					func(ctx context.Context, req interface{}) (interface{}, error) {
						return panicService{}.Boom(ctx, nil)
					})
			},
		}},
		Metadata: "test.proto",
	}, struct{}{})
}

// startPanicServer 启动一个带鉴权与 panic 兜底的测试服务。
func startPanicServer(t *testing.T, token string) (*grpc.ClientConn, func()) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	srv := NewServer(token)
	registerPanicService(srv)
	go func() { _ = srv.Serve(lis) }()
	time.Sleep(100 * time.Millisecond)

	conn, err := grpc.NewClient(lis.Addr().String(),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("拨号失败：%v", err)
	}
	return conn, func() {
		conn.Close()
		srv.Stop()
	}
}

// TestServerRecoversHandlerPanic handler 里的 panic 不得打挂服务进程。
//
// gRPC 默认不带 recover：panic 发生在服务端的 goroutine 里，未被捕获时
// Go runtime 会终止整个进程。这正是「插件包解压空包 → fileworker 退出」
// 的放大器。
func TestServerRecoversHandlerPanic(t *testing.T) {
	conn, stop := startPanicServer(t, "test-token")
	defer stop()

	// 带正确令牌，鉴权放行后进入 handler 触发 panic。
	authConn, err := grpc.NewClient(conn.Target(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithUnaryInterceptor(UnaryClientAuth("test-token")))
	if err != nil {
		t.Fatalf("拨号失败：%v", err)
	}
	defer authConn.Close()

	// 服务仍在运行：连续两次调用都应拿到 Internal 错误，而不是连接断开。
	for i := 0; i < 2; i++ {
		err = authConn.Invoke(context.Background(), "/test.PanicService/Boom", &pb.Empty{}, &pb.Empty{})
		if err == nil {
			t.Fatal("panic 调用应返回错误")
		}
		if status.Code(err) != codes.Internal {
			t.Fatalf("错误码应为 Internal，实际 %v（进程可能已崩溃）", status.Code(err))
		}
	}
}

// TestServerRejectsMissingToken 缺少令牌时服务端应拒绝调用。
func TestServerRejectsMissingToken(t *testing.T) {
	conn, stop := startPanicServer(t, "test-token")
	defer stop()

	err := conn.Invoke(context.Background(), "/test.PanicService/Boom", &pb.Empty{}, &pb.Empty{})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("缺少令牌应返回 Unauthenticated，实际 %v", status.Code(err))
	}
}
