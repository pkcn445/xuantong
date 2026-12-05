package node

import (
	"context"
	"net"
	"testing"
	"time"

	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
)

// hangServer 的 GetObject 一直阻塞，模拟一个挂住的在途流式调用。
type hangServer struct {
	pb.UnimplementedFileWorkerServiceServer
	release chan struct{}
}

func (s *hangServer) GetObject(_ *pb.GetObjectReq, _ pb.FileWorkerService_GetObjectServer) error {
	<-s.release
	return nil
}

// TestStopGracefullyNotBlockedByHangingStream 优雅停止不得被在途流式调用拖死。
//
// gRPC 的 GracefulStop 会等所有在途调用结束，包括流式调用。挂住不放的流
// （如经 GetObject 拉大对象）会让节点永远收不到退出信号——必须限时后
// 强制停止。
func TestStopGracefullyNotBlockedByHangingStream(t *testing.T) {
	old := gracefulStopTimeout
	gracefulStopTimeout = 200 * time.Millisecond
	defer func() { gracefulStopTimeout = old }()

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	srv := pbrpc.NewServer("0123456789abcdef")
	release := make(chan struct{})
	defer close(release)
	pb.RegisterFileWorkerServiceServer(srv, &hangServer{release: release})
	go func() { _ = srv.Serve(lis) }()

	conn, err := pbrpc.Dial(lis.Addr().String(), "0123456789abcdef")
	if err != nil {
		t.Fatalf("拨号失败：%v", err)
	}
	defer conn.Close()

	// 打开一条永不返回的流：服务端 handler 会一直阻塞。
	stream, err := pb.NewFileWorkerServiceClient(conn).GetObject(context.Background(),
		&pb.GetObjectReq{Bucket: "file", Key: "k"})
	if err != nil {
		t.Fatalf("发起流式调用失败：%v", err)
	}
	_ = stream

	// 给 handler 一点时间进入阻塞状态。
	time.Sleep(100 * time.Millisecond)

	done := make(chan struct{})
	go func() {
		stopGracefully(srv)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("优雅停止被在途流式调用拖死，5 秒内未返回")
	}
}
