package workersdk

import (
	"net"
	"net/http"
	"time"

	"google.golang.org/grpc"

	pbrpc "xuantong/sdk/rpc"
)

// HTTPTimeout 是 worker HTTP 服务的超时配置。
//
// 超时是 Slowloris 的基本防御：没有 ReadHeaderTimeout 时，少数慢速连接
// 就能长期占住 goroutine 与 fd。此前全仓用 app.Run（无任何超时）。
type HTTPTimeout struct {
	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
}

// ControlTimeout 是控制面/终端面的超时取值：心跳、任务、终端握手都是短交互。
var ControlTimeout = HTTPTimeout{
	ReadHeaderTimeout: 10 * time.Second,
	ReadTimeout:       120 * time.Second,
	WriteTimeout:      300 * time.Second,
	IdleTimeout:       120 * time.Second,
}

// TransferTimeout 是文件传输面的超时取值：分片上传下载单块可达 MB 级，放宽。
var TransferTimeout = HTTPTimeout{
	ReadHeaderTimeout: 10 * time.Second,
	ReadTimeout:       10 * time.Minute,
	WriteTimeout:      10 * time.Minute,
	IdleTimeout:       2 * time.Minute,
}

// ServeHTTP 启动带超时的 HTTP 服务（自行监听 addr）。
func ServeHTTP(addr string, handler http.Handler, t HTTPTimeout) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: t.ReadHeaderTimeout,
		ReadTimeout:       t.ReadTimeout,
		WriteTimeout:      t.WriteTimeout,
		IdleTimeout:       t.IdleTimeout,
	}
	return srv.ListenAndServe()
}

// ServeHTTPOn 用已有监听器启动带超时的 HTTP 服务。
//
// WebSocket 端点同样适用：gorilla/websocket 在 Upgrade 时会清除连接的
// deadline（vendor/github.com/gorilla/websocket/server.go），握手之后的
// 长连接不受这里的 WriteTimeout 影响。
func ServeHTTPOn(lis net.Listener, handler http.Handler, t HTTPTimeout) error {
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: t.ReadHeaderTimeout,
		ReadTimeout:       t.ReadTimeout,
		WriteTimeout:      t.WriteTimeout,
		IdleTimeout:       t.IdleTimeout,
	}
	return srv.Serve(lis)
}

// ServeTLS 启动带超时的 TLS HTTP 服务。
func ServeTLS(addr, certFile, keyFile string, handler http.Handler, t HTTPTimeout) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: t.ReadHeaderTimeout,
		ReadTimeout:       t.ReadTimeout,
		WriteTimeout:      t.WriteTimeout,
		IdleTimeout:       t.IdleTimeout,
	}
	return srv.ListenAndServeTLS(certFile, keyFile)
}

// NewWorkerRPCServer 装配 worker 的 gRPC 服务端：明文传输 + 单令牌校验。
//
// accessKey 是本 worker 自己的接入密钥（16 位，master 按需调用时携带）。
// 服务端只认这一个令牌，为空时拒绝全部调用（fail-closed）——
// accessKey 由 EnsureAccessKey 保证 16 位。
//
// 进程间传输不做加密：节点身份只由令牌本身承担。
func NewWorkerRPCServer(accessKey string) *grpc.Server {
	return pbrpc.NewServer(accessKey)
}
