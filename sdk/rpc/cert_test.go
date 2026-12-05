package rpc

import (
	"context"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "xuantong/sdk/proto"
)

// echoService 是一个恒定应答的服务，用于验证握手是否通过。
type echoService struct{}

func (echoService) Ping(ctx context.Context, req *pb.Empty) (*pb.Empty, error) {
	return &pb.Empty{}, nil
}

func registerEchoService(srv *grpc.Server) {
	srv.RegisterService(&grpc.ServiceDesc{
		ServiceName: "test.EchoService",
		HandlerType: (*interface{})(nil),
		Methods: []grpc.MethodDesc{{
			MethodName: "Ping",
			Handler: func(srv interface{}, ctx context.Context, dec func(interface{}) error,
				interceptor grpc.UnaryServerInterceptor) (interface{}, error) {
				in := new(pb.Empty)
				if err := dec(in); err != nil {
					return nil, err
				}
				info := &grpc.UnaryServerInfo{Server: srv, FullMethod: "/test.EchoService/Ping"}
				return interceptor(ctx, in, info,
					func(ctx context.Context, req interface{}) (interface{}, error) {
						return echoService{}.Ping(ctx, req.(*pb.Empty))
					})
			},
		}},
		Metadata: "test.proto",
	}, struct{}{})
}

// startServer 启动一个明文 gRPC 服务（进程间通讯不做加密），返回地址。
func startServer(t *testing.T, token string) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	srv := NewServer(token)
	registerEchoService(srv)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() {
		srv.Stop()
		_ = lis.Close()
	})
	return lis.Addr().String()
}

// TestLocalPinMatchesServerCert 本机证书指纹必须与自签证书一致。
func TestLocalPinMatchesServerCert(t *testing.T) {
	certs, err := EnsureCerts(t.TempDir(), nil)
	if err != nil {
		t.Fatalf("生成证书失败：%v", err)
	}
	pin, err := LocalPin(certs)
	if err != nil {
		t.Fatalf("取本机指纹失败：%v", err)
	}
	if len(pin) != 64 {
		t.Fatalf("指纹长度应为 64 位十六进制，实际 %d 位：%q", len(pin), pin)
	}
	// 同一份证书再取一次必须一致（重启后指纹不变的前提）。
	again, err := LocalPin(certs)
	if err != nil || again != pin {
		t.Fatalf("指纹不稳定：%q vs %q err=%v", pin, again, err)
	}
}

// TestDialAcceptsCorrectToken 携带正确令牌 MUST 被放行。
func TestDialAcceptsCorrectToken(t *testing.T) {
	addr := startServer(t, "token")
	conn, err := Dial(addr, "token")
	if err != nil {
		t.Fatalf("拨号失败：%v", err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := conn.Invoke(ctx, "/test.EchoService/Ping", &pb.Empty{}, &pb.Empty{}); err != nil {
		t.Fatalf("调用失败：%v", err)
	}
}

// TestDialRejectsWrongToken 令牌错误的调用 MUST 被拒绝。
func TestDialRejectsWrongToken(t *testing.T) {
	addr := startServer(t, "token")
	conn, err := Dial(addr, "wrong-token")
	if err != nil {
		t.Fatalf("拨号失败：%v", err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = conn.Invoke(ctx, "/test.EchoService/Ping", &pb.Empty{}, &pb.Empty{})
	if err == nil {
		t.Fatal("令牌错误时调用必须失败")
	}
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("失败原因应为未授权，实际：%v", err)
	}
}

// TestServerWithoutTokenRejectsAll 接入密钥缺失时 MUST 拒绝全部调用（fail-closed）。
func TestServerWithoutTokenRejectsAll(t *testing.T) {
	addr := startServer(t, "")
	conn, err := Dial(addr, "token")
	if err != nil {
		t.Fatalf("拨号失败：%v", err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = conn.Invoke(ctx, "/test.EchoService/Ping", &pb.Empty{}, &pb.Empty{})
	if err == nil {
		t.Fatal("服务端未配置令牌时必须拒绝全部调用")
	}
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("失败原因应为未授权，实际：%v", err)
	}
}
