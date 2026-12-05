package rpc

import (
	"context"
	"crypto/subtle"
	"log"
	"runtime/debug"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// MetadataKey 是内部令牌所在的 gRPC metadata 键。
const MetadataKey = "authorization"

// MaxMessageSize 是单个 gRPC 消息的体积上限。
//
// 内部调用方的文件传输都按 512 KiB 分片发送（见 rpcclient/fileworker.go），
// 16 MiB 留足余量同时挡住超大消息把内存打爆。
const MaxMessageSize = 16 << 20

// UnaryServerAuth 校验一元调用携带的内部令牌。
//
// 服务端只认一个令牌：本节点自己的 16 位接入密钥（access_key）。
// 令牌为空时一律拒绝（fail-closed），不存在"不校验"的模式——
// 配置缺失时节点绝不能变成对内网完全开放的裸接口。
func UnaryServerAuth(token string) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
		if err := checkToken(ctx, token); err != nil {
			return nil, err
		}
		return handler(ctx, req)
	}
}

// StreamServerAuth 校验流式调用携带的内部令牌。
func StreamServerAuth(token string) grpc.StreamServerInterceptor {
	return func(srv interface{}, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		if err := checkToken(ss.Context(), token); err != nil {
			return err
		}
		return handler(srv, ss)
	}
}

func checkToken(ctx context.Context, want string) error {
	// 令牌为空时**拒绝**全部调用（fail-closed）：节点没拿到接入密钥时，
	// 它的 gRPC 服务不得对任何调用方开放。
	if want == "" {
		return errUnauthorized
	}
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return errUnauthorized
	}
	vals := md.Get(MetadataKey)
	if len(vals) == 0 {
		return errUnauthorized
	}
	// 恒定时间比较：避免逐字节早退泄露令牌前缀。
	if subtle.ConstantTimeCompare([]byte(vals[0]), []byte("Bearer "+want)) == 1 {
		return nil
	}
	return errUnauthorized
}

// UnaryClientAuth 在客户端一元调用里附加内部令牌。
func UnaryClientAuth(token string) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply interface{}, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		return invoker(withToken(ctx, token), method, req, reply, cc, opts...)
	}
}

// StreamClientAuth 在客户端流式调用里附加内部令牌。
func StreamClientAuth(token string) grpc.StreamClientInterceptor {
	return func(ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn, method string, streamer grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
		return streamer(withToken(ctx, token), desc, cc, method, opts...)
	}
}

func withToken(ctx context.Context, token string) context.Context {
	if token == "" {
		return ctx
	}
	return metadata.AppendToOutgoingContext(ctx, MetadataKey, "Bearer "+token)
}

// Dial 建立带内部令牌的客户端连接。
//
// 传输是明文：进程间 gRPC 不做加密，节点身份只由令牌本身承担。
//
// 收包上限与服务端对齐到 MaxMessageSize：gRPC 客户端的默认收包上限是 4 MiB，
// 而服务端放行 16 MiB——不对齐的话，超过 4 MiB 的应答（任务日志全量、文件元数据
// 列表等）会在客户端侧被判成 ResourceExhausted，而该状态码在台账语义里是
// 「节点已应答」，不该被记成节点故障。
//
// 非阻塞：对端可能比本进程晚启动，gRPC 会在后台自动重连，
// 调用方需容忍首次调用失败并重试。
func Dial(addr string, token string) (*grpc.ClientConn, error) {
	opts := []grpc.DialOption{
		grpc.WithUnaryInterceptor(UnaryClientAuth(token)),
		grpc.WithStreamInterceptor(StreamClientAuth(token)),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(MaxMessageSize)),
	}
	return grpc.NewClient(addr, opts...)
}

// NewServer 创建带内部令牌校验与 panic 兜底的 gRPC 服务端。
//
// 拦截器链顺序：panic 兜底 → 令牌校验 → 业务 handler。
//
// 兜底拦截器把 handler 里的 panic 转成 Internal 错误——goroutine 内的
// panic 未被捕获会让整个 worker 进程退出，一次畸形输入就能把节点打挂
// （历史上插件包解压空包即是如此）。
func NewServer(token string) *grpc.Server {
	return grpc.NewServer(
		grpc.UnaryInterceptor(ChainUnaryServer(
			RecoveryUnaryInterceptor(), UnaryServerAuth(token))),
		grpc.StreamInterceptor(ChainStreamServer(
			RecoveryStreamInterceptor(), StreamServerAuth(token))),
		grpc.MaxRecvMsgSize(MaxMessageSize),
		grpc.MaxSendMsgSize(MaxMessageSize),
	)
}

// ChainUnaryServer 把多个一元拦截器按顺序串成一个。
// gRPC 每个 server 只允许注册一个一元拦截器，需要多个时必须自行串联。
func ChainUnaryServer(interceptors ...grpc.UnaryServerInterceptor) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if len(interceptors) == 0 {
			return handler(ctx, req)
		}
		var next grpc.UnaryHandler = handler
		for i := len(interceptors) - 1; i >= 0; i-- {
			ic, inner := interceptors[i], next
			next = func(ctx context.Context, req any) (any, error) {
				return ic(ctx, req, info, inner)
			}
		}
		return next(ctx, req)
	}
}

// ChainStreamServer 把多个流式拦截器按顺序串成一个。
func ChainStreamServer(interceptors ...grpc.StreamServerInterceptor) grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		if len(interceptors) == 0 {
			return handler(srv, ss)
		}
		var next grpc.StreamHandler = handler
		for i := len(interceptors) - 1; i >= 0; i-- {
			ic, inner := interceptors[i], next
			next = func(srv any, ss grpc.ServerStream) error {
				return ic(srv, ss, info, inner)
			}
		}
		return next(srv, ss)
	}
}

// RecoveryUnaryInterceptor 把一元 handler 里的 panic 转成 Internal 错误。
func RecoveryUnaryInterceptor() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("gRPC 一元调用 panic：%s %v\n%s", info.FullMethod, r, debug.Stack())
				resp = nil
				err = status.Error(codes.Internal, "内部处理错误")
			}
		}()
		return handler(ctx, req)
	}
}

// RecoveryStreamInterceptor 把流式 handler 里的 panic 转成 Internal 错误。
func RecoveryStreamInterceptor() grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) (err error) {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("gRPC 流式调用 panic：%s %v\n%s", info.FullMethod, r, debug.Stack())
				err = status.Error(codes.Internal, "内部处理错误")
			}
		}()
		return handler(srv, ss)
	}
}

// errUnauthorized 用 gRPC 状态错误表达鉴权失败，调用方（如 master 添加节点
// 时的探测）可据 codes.Unauthenticated 区分“密钥错误”与“节点不可达”。
var errUnauthorized = status.Error(codes.Unauthenticated, "内部令牌校验失败")
