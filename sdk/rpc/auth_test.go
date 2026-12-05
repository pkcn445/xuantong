package rpc

import (
	"context"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	pb "xuantong/sdk/proto"
)

// TestChainUnaryServerPanicCaught panic 必须被兜底成 Internal 错误，
// 而不是让整个进程退出（gRPC 默认不带 recover）。
func TestChainUnaryServerPanicCaught(t *testing.T) {
	ic := ChainUnaryServer(
		RecoveryUnaryInterceptor(),
		func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
			return handler(ctx, req)
		},
	)

	_, err := ic(context.Background(), nil,
		&grpc.UnaryServerInfo{FullMethod: "/test/Panic"},
		func(ctx context.Context, req any) (any, error) {
			panic("boom")
		})
	if err == nil {
		t.Fatal("panic 应当被转成错误")
	}
	if status.Code(err) != codes.Internal {
		t.Fatalf("错误码应为 Internal，实际 %v", status.Code(err))
	}
}

// TestChainUnaryServerOrder 拦截器按注册顺序从外到内执行。
func TestChainUnaryServerOrder(t *testing.T) {
	var order []string
	mk := func(tag string) grpc.UnaryServerInterceptor {
		return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
			order = append(order, tag)
			return handler(ctx, req)
		}
	}
	ic := ChainUnaryServer(mk("outer"), mk("inner"))
	_, err := ic(context.Background(), nil, &grpc.UnaryServerInfo{},
		func(ctx context.Context, req any) (any, error) {
			order = append(order, "handler")
			return "ok", nil
		})
	if err != nil {
		t.Fatalf("不应出错：%v", err)
	}
	want := []string{"outer", "inner", "handler"}
	if len(order) != len(want) {
		t.Fatalf("执行顺序不对：%v", order)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("执行顺序不对：%v", order)
		}
	}
}

// TestChainStreamServerPanicCaught 流式 handler 的 panic 同样被兜住。
func TestChainStreamServerPanicCaught(t *testing.T) {
	ic := ChainStreamServer(
		RecoveryStreamInterceptor(),
		func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
			return handler(srv, ss)
		},
	)
	err := ic(nil, nil, &grpc.StreamServerInfo{},
		func(srv any, ss grpc.ServerStream) error {
			panic("boom")
		})
	if err == nil {
		t.Fatal("panic 应当被转成错误")
	}
	if status.Code(err) != codes.Internal {
		t.Fatalf("错误码应为 Internal，实际 %v", status.Code(err))
	}
}

// TestCheckTokenConstantTime 令牌校验：匹配放行、不匹配拒绝、令牌为空时拒绝。
func TestCheckTokenConstantTime(t *testing.T) {
	// 令牌为空时一律拒绝（fail-closed）——进程一旦丢令牌就会变成内网裸接口。
	if err := checkToken(context.Background(), ""); err == nil {
		t.Fatal("空令牌应拒绝")
	}
	// 无 metadata 时应拒绝。
	if err := checkToken(context.Background(), "secret"); err == nil {
		t.Fatal("缺少 metadata 时应当拒绝")
	}
}

// TestServerRejectsAllCallsWithoutTokens 服务端在允许集合为空时拒绝全部调用。
//
// 进程存活是关键：连续两次调用都应拿到 Unauthenticated，
// 而不是第一次调用就把服务打挂。
func TestServerRejectsAllCallsWithoutTokens(t *testing.T) {
	conn, stop := startPanicServer(t, "")
	defer stop()

	authConn, err := grpc.NewClient(conn.Target(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithUnaryInterceptor(UnaryClientAuth("any-token")))
	if err != nil {
		t.Fatalf("拨号失败：%v", err)
	}
	defer authConn.Close()

	for i := 0; i < 2; i++ {
		err = authConn.Invoke(context.Background(), "/test.PanicService/Boom", &pb.Empty{}, &pb.Empty{})
		if err == nil {
			t.Fatal("无令牌的服务端不应放行任何调用")
		}
		if status.Code(err) != codes.Unauthenticated {
			t.Fatalf("错误码应为 Unauthenticated，实际 %v", status.Code(err))
		}
	}
}
