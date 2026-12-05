package listenerworker_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"xuantong/sdk/listenerworker"
	pb "xuantong/sdk/proto"
)

// exampleService 是一个最小的监听器节点实现。
//
// 它只关心业务：主机列表、详情、指令下发、结果查询等。
// 节点的其余部分（身份声明、公开端点、接入密钥、单令牌鉴权）都由 SDK 承担。
//
// 注意这里没有任何「后门怎么连」相关的东西——传输协议、加密封装、上线握手
// 全部由实现者自行定义，master 不关心。
type exampleService struct{}

func (exampleService) ListHosts(ctx context.Context, req *pb.Empty) (*pb.HostList, error) {
	return &pb.HostList{}, nil
}

func (exampleService) GetHostInfo(ctx context.Context, req *pb.HostIdReq) (*pb.HostInfoMsg, error) {
	return &pb.HostInfoMsg{Id: req.GetHostId()}, nil
}

func (exampleService) RemoveHost(ctx context.Context, req *pb.HostIdReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true}, nil
}

func (exampleService) SetHostRemark(ctx context.Context, req *pb.SetHostRemarkReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true}, nil
}

func (exampleService) SendCommand(ctx context.Context, req *pb.SendCommandReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true, TaskId: "task-1"}, nil
}

func (exampleService) GetTaskResults(ctx context.Context, req *pb.TaskQueryReq) (*pb.TaskResultList, error) {
	return &pb.TaskResultList{}, nil
}

func (exampleService) ClearTaskResults(ctx context.Context, req *pb.HostIdReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true}, nil
}

func (exampleService) GetFileDir(ctx context.Context, req *pb.HostDirReq) (*pb.HostDirRsp, error) {
	return &pb.HostDirRsp{Ok: true, Path: req.GetPath()}, nil
}

func (exampleService) ModConfig(ctx context.Context, req *pb.ModConfigReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true}, nil
}

// Example 展示监听器节点的最小接入路径。
//
// 真实进程里这样跑：
//
//	if err := listenerworker.Run(context.Background(), exampleService{}, opts); err != nil {
//		log.Fatalln(err)
//	}
//
// Run 会打印 16 位接入密钥，照着它在 master 前端「节点管理」添加本节点即可。
// 这里只演示装配本身（不监听端口）。
func Example() {
	opts := listenerworker.Options{
		// 本地配置与 key.txt 的落盘位置（缺省 ./listener_sdk.json）。
		ConfigPath: filepath.Join(os.TempDir(), "xuantong-sdk-example", "listener_sdk.json"),
		//
		// 节点名：master 台账按 (类别, 名) 幂等更新。
		Name: "example-listener",
		// 协议标识：声明本节点走哪种协议，master 据此区分同类节点的不同实现。
		Protocol: "tcp/v1",
		// 后门回连地址（写进后门编译配置）。
		PublicAddr: "1.2.3.4:27001",
		// 协议专属的公开元数据（进 meta_json 的 extra 段，master 只展示）。
		ExtraMeta: map[string]any{"port": 4444},
		// 未实现 Builder 时，不要声明 builder_v1 特征——
		// 声明与实现不一致会让启动失败。
		Features: []string{},
	}

	srv, cfg, err := listenerworker.New(exampleService{}, opts)
	if err != nil {
		fmt.Println("装配失败：", err)
		return
	}
	defer srv.Stop()

	fmt.Printf("节点 %s 已就绪，类别 %s\n", cfg.Name, listenerworker.Kind)
	fmt.Printf("接入密钥长度：%d\n", len(cfg.Keys.AccessKey))

	// Output:
	// 节点 example-listener 已就绪，类别 listener
	// 接入密钥长度：16
}
