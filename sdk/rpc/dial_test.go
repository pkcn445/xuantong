package rpc

import (
	"context"
	"net"
	"strings"
	"testing"

	pb "xuantong/sdk/proto"
)

// bigListServer 返回一个可控大小的应答，用来验证客户端的收包上限。
type bigListServer struct {
	pb.UnimplementedFileWorkerServiceServer
	size int
}

func (s *bigListServer) ListObjects(context.Context, *pb.ListObjectsReq) (*pb.ObjectListRsp, error) {
	rsp := &pb.ObjectListRsp{}
	for i := 0; i < s.size; i++ {
		rsp.Objects = append(rsp.Objects, &pb.ObjectInfoMsg{
			Ok: true, Bucket: "file", Key: "k", Filename: strings.Repeat("a", 200),
		})
	}
	return rsp, nil
}

// TestDialClientRecvLimitMatchesServer 客户端的收包上限必须与服务端一致。
//
// gRPC 客户端的默认收包上限是 4 MiB，而服务端放行 MaxMessageSize（16 MiB）。
// 不对齐的话，超过 4 MiB 的应答（任务日志全量、文件元数据列表等）会在客户端侧
// 被判成 ResourceExhausted——而该状态码在台账语义里是「节点已应答」，
// 不该被记成节点故障。
func TestDialClientRecvLimitMatchesServer(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	srv := NewServer("0123456789abcdef")
	pb.RegisterFileWorkerServiceServer(srv, &bigListServer{size: 30000})
	go func() { _ = srv.Serve(lis) }()
	defer srv.Stop()

	conn, err := Dial(lis.Addr().String(), "0123456789abcdef")
	if err != nil {
		t.Fatalf("拨号失败：%v", err)
	}
	defer conn.Close()

	// 30000 × 约 217 字节 ≈ 6.5 MB：超过 gRPC 客户端默认的 4 MiB 收包上限。
	rsp, err := pb.NewFileWorkerServiceClient(conn).ListObjects(context.Background(),
		&pb.ListObjectsReq{Bucket: "file"})
	if err != nil {
		t.Fatalf("客户端应能收下超过 4 MiB 的应答，实际报错：%v", err)
	}
	if len(rsp.Objects) != 30000 {
		t.Fatalf("应收回 30000 个对象，实际 %d", len(rsp.Objects))
	}
}
