package rpcserver

import (
	"context"
	"io"
	"testing"
	"time"

	"google.golang.org/grpc"

	"xuantong/internal/fileworker/storage"
	pb "xuantong/sdk/proto"
)

// TestGrantOperatorAccessPushIgnoresCallerKey 上传方向的对象 key 必须由服务端生成。
//
// 调用方若能指定对象 key，就能把上传凭据绑到他人文件的 key 上并就地覆盖它。
func TestGrantOperatorAccessPushIgnoresCallerKey(t *testing.T) {
	s, _ := newTestServer(t)
	ctx := context.Background()

	rsp, err := s.GrantOperatorAccess(ctx, &pb.GrantOperatorAccessReq{
		Bucket: "file", Direction: pb.TransferDirection_TRANSFER_PUSH,
		ObjectKey: "victim-object-key", Role: "operator", Username: "bob",
	})
	if err != nil {
		t.Fatalf("GrantOperatorAccess 返回错误：%v", err)
	}
	if !rsp.Ok {
		t.Fatalf("上传授权应放行：%+v", rsp)
	}
	if rsp.ObjectKey == "" {
		t.Fatal("服务端应生成对象 key")
	}
	if rsp.ObjectKey == "victim-object-key" {
		t.Fatal("对象 key 必须由服务端生成，不得采信调用方指定的值")
	}
	g, ok := s.Transfers.Peek(rsp.Credential, pb.TransferDirection_TRANSFER_PUSH)
	if !ok {
		t.Fatal("签发的凭证应可用")
	}
	if g.ObjectKey != rsp.ObjectKey {
		t.Fatalf("凭据绑定的 key = %q，与回带的 %q 不一致", g.ObjectKey, rsp.ObjectKey)
	}
}

// TestRegisterFileMetaTrojanRequiresObject 产物登记前必须确认对象真的在。
//
// 否则控制台「后门产物」列表会出现必然下载失败的幽灵条目。
func TestRegisterFileMetaTrojanRequiresObject(t *testing.T) {
	s, st := newTestServer(t)
	ctx := context.Background()

	ack, err := s.RegisterFileMeta(ctx, &pb.RegisterFileMetaReq{
		Kind: pb.FileMetaKind_FILE_META_TROJAN, Id: "not-there", Filename: "a.exe",
	})
	if err != nil {
		t.Fatalf("RegisterFileMeta 返回错误：%v", err)
	}
	if ack.Ok {
		t.Fatal("对象不存在时不应登记产物元数据")
	}

	seedObject(t, st, storage.BucketTrojan, "obj-1")
	ack, err = s.RegisterFileMeta(ctx, &pb.RegisterFileMetaReq{
		Kind: pb.FileMetaKind_FILE_META_TROJAN, Id: "obj-1", Filename: "a.exe",
	})
	if err != nil {
		t.Fatalf("RegisterFileMeta 返回错误：%v", err)
	}
	if !ack.Ok {
		t.Fatalf("对象存在时应登记成功：%+v", ack)
	}
}

// putObjectStream 是把分片喂给 PutObject 的辅助函数。
type putObjectStream struct {
	grpc.ServerStream
	ctx    context.Context
	chunks chan *pb.PutChunk
	closed *pb.ObjectInfoMsg
}

func (s *putObjectStream) Recv() (*pb.PutChunk, error) {
	select {
	case c, ok := <-s.chunks:
		if !ok {
			return nil, io.EOF
		}
		return c, nil
	case <-s.ctx.Done():
		return nil, s.ctx.Err()
	}
}

func (s *putObjectStream) SendAndClose(resp *pb.ObjectInfoMsg) error {
	s.closed = resp
	return nil
}

// TestPutObjectStopsOnLastFlag 断言读到 last 标志即收尾。
//
// proto 定义了 PutChunk.last；服务端此前只等 io.EOF，按语义发完最后一片
// （last=true）后保持发送侧打开的客户端会一直等回包而挂死。
func TestPutObjectStopsOnLastFlag(t *testing.T) {
	s, st := newTestServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	stream := &putObjectStream{
		ctx: ctx,
		chunks: make(chan *pb.PutChunk, 1),
	}
	stream.chunks <- &pb.PutChunk{
		Bucket: "file", Key: "obj-1", Offset: 0,
		Data: []byte("hello"), Last: true,
	}
	close(stream.chunks)

	if err := s.PutObject(stream); err != nil {
		t.Fatalf("PutObject 返回错误：%v", err)
	}
	info := stream.closed
	if info == nil || !info.Ok || info.Size != 5 {
		t.Fatalf("对象信息异常：%+v", info)
	}
	if _, err := st.Stat("file", "obj-1"); err != nil {
		t.Fatalf("对象应已落盘：%v", err)
	}
}
