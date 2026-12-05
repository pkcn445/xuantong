package fileworker_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"google.golang.org/grpc"

	"xuantong/sdk/fileworker"
	pb "xuantong/sdk/proto"
)

// exampleService 是一个最小的文件节点实现。
//
// 它只关心业务：对象读写、元数据、直传授权与插件加工。
// 节点的其余部分（身份声明、公开端点、接入密钥、单令牌鉴权）都由 SDK 承担。
type exampleService struct{}

func (exampleService) PutObject(stream grpc.ClientStreamingServer[pb.PutChunk, pb.ObjectInfoMsg]) error {
	for {
		chunk, err := stream.Recv()
		if err != nil {
			break
		}
		_ = chunk
	}
	return stream.SendAndClose(&pb.ObjectInfoMsg{Ok: true, Bucket: "temp", Key: "obj-1"})
}

func (exampleService) GetObject(req *pb.GetObjectReq, stream grpc.ServerStreamingServer[pb.GetChunk]) error {
	return stream.Send(&pb.GetChunk{Data: []byte("hello"), Last: true})
}

func (exampleService) StatObject(ctx context.Context, req *pb.StatObjectReq) (*pb.ObjectInfoMsg, error) {
	return &pb.ObjectInfoMsg{Ok: true, Bucket: req.GetBucket(), Key: req.GetKey()}, nil
}

func (exampleService) DeleteObject(ctx context.Context, req *pb.DeleteObjectReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true}, nil
}

func (exampleService) ListObjects(ctx context.Context, req *pb.ListObjectsReq) (*pb.ObjectListRsp, error) {
	return &pb.ObjectListRsp{}, nil
}

func (exampleService) GetPluginMeta(ctx context.Context, req *pb.GetPluginMetaReq) (*pb.PluginMetaMsg, error) {
	return &pb.PluginMetaMsg{Ok: true}, nil
}

func (exampleService) ListFileMeta(ctx context.Context, req *pb.ListFileMetaReq) (*pb.ListFileMetaRsp, error) {
	return &pb.ListFileMetaRsp{}, nil
}

func (exampleService) DeleteFileMeta(ctx context.Context, req *pb.DeleteFileMetaReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true}, nil
}

func (exampleService) RegisterFileMeta(ctx context.Context, req *pb.RegisterFileMetaReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true}, nil
}

func (exampleService) GrantTransfer(ctx context.Context, req *pb.GrantTransferReq) (*pb.GrantTransferRsp, error) {
	return &pb.GrantTransferRsp{
		Ok:         true,
		Credential: "transfer-credential",
		BeaconAddr: "1.2.3.4:27003",
	}, nil
}

func (exampleService) GrantOperatorAccess(ctx context.Context, req *pb.GrantOperatorAccessReq) (*pb.GrantOperatorAccessRsp, error) {
	return &pb.GrantOperatorAccessRsp{
		Ok:         true,
		Credential: "operator-credential",
		ApiAddr:    "http://1.2.3.4:27002/api/v1/object",
		ObjectKey:  req.GetObjectKey(),
	}, nil
}

func (exampleService) ProcessPlugin(ctx context.Context, req *pb.ProcessPluginReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true}, nil
}

// Example 展示文件节点的最小接入路径。
//
// 真实进程里这样跑：
//
//	if err := fileworker.Run(context.Background(), exampleService{}, opts); err != nil {
//		log.Fatalln(err)
//	}
//
// Run 会打印 16 位接入密钥，照着它在 master 前端「节点管理」添加本节点即可。
// 这里只演示装配本身（不监听端口）。
func Example() {
	opts := fileworker.Options{
		// 本地配置与 key.txt 的落盘位置（缺省 ./file_sdk.json）。
		ConfigPath: filepath.Join(os.TempDir(), "xuantong-sdk-example", "file_sdk.json"),
		//
		// 节点名：master 台账按 (kind, name) 幂等更新。
		Name: "example-file",
		// master 代理操作员请求时拨号用的地址（内网可达即可）。
		APIAddr: "10.0.0.2:7920",
		// 浏览器直连操作员接口的地址。
		PublicAddrAPI: "1.2.3.4:27002",
		// 被控端直连数据面的地址（写进任务内容）。
		PublicAddrBeacon: "1.2.3.4:27003",
		// 声明节点支持数据面会话密钥（0xB6 下发 + 声明头选钥）。
		Features: []string{"dp_key_v1"},
	}

	srv, cfg, err := fileworker.New(exampleService{}, opts)
	if err != nil {
		fmt.Println("装配失败：", err)
		return
	}
	defer srv.Stop()

	fmt.Printf("节点 %s 已就绪，类型 %s\n", cfg.Name, fileworker.Kind)
	fmt.Printf("接入密钥长度：%d\n", len(cfg.Keys.AccessKey))

	// Output:
	// 节点 example-file 已就绪，类型 file
	// 接入密钥长度：16
}
