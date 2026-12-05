package ncworker_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"xuantong/sdk/ncworker"
	pb "xuantong/sdk/proto"
)

// exampleService 是一个最小的 nc 节点实现。
//
// 它只关心业务：列举反弹主机、备注、下线、删除与铸发终端凭证。
// 节点的其余部分（身份声明、公开端点、接入密钥、单令牌鉴权）都由 SDK 承担。
type exampleService struct{}

func (exampleService) ListHosts(ctx context.Context, req *pb.ListNcHostsReq) (*pb.ListNcHostsRsp, error) {
	return &pb.ListNcHostsRsp{}, nil
}

func (exampleService) SetHostRemark(ctx context.Context, req *pb.NcHostRemarkReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true, Message: "备注已保存"}, nil
}

func (exampleService) CloseHost(ctx context.Context, req *pb.NcHostIdReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true, Message: "主机已下线"}, nil
}

func (exampleService) RemoveHost(ctx context.Context, req *pb.NcHostIdReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true, Message: "记录已删除"}, nil
}

func (exampleService) CreateOperatorSession(ctx context.Context, req *pb.CreateNcSessionReq) (*pb.CreateNcSessionRsp, error) {
	return &pb.CreateNcSessionRsp{
		Ok:            true,
		HostId:        req.GetHostId(),
		WsAddr:        "ws://1.2.3.4:27005/nc/8f3c1d2e",
		OperatorToken: "operator-token",
	}, nil
}

// Example 展示 nc 节点的最小接入路径。
//
// 真实进程里这样跑：
//
//	if err := ncworker.Run(context.Background(), exampleService{}, opts); err != nil {
//		log.Fatalln(err)
//	}
//
// Run 会打印 16 位接入密钥，照着它在 master 前端「节点管理」添加本节点即可。
// 这里只演示装配本身（不监听端口）。
func Example() {
	opts := ncworker.Options{
		// 本地配置与 key.txt 的落盘位置（缺省 ./nc_sdk.json）。
		ConfigPath: filepath.Join(os.TempDir(), "xuantong-sdk-example", "nc_sdk.json"),
		//
		// 节点名：master 台账按 (kind, name) 幂等更新。
		Name: "example-nc",
		// 操作员数据面的对外地址。
		PublicAddr: "1.2.3.4:27005",
		// 终端端点的随机路由路径。
		RoutePath: "/nc/8f3c1d2e",
		// 裸 TCP 反弹监听端口。
		ShellPorts: []int{4444},
	}

	srv, cfg, err := ncworker.New(exampleService{}, opts)
	if err != nil {
		fmt.Println("装配失败：", err)
		return
	}
	defer srv.Stop()

	fmt.Printf("节点 %s 已就绪，类型 %s\n", cfg.Name, ncworker.Kind)
	fmt.Printf("接入密钥长度：%d\n", len(cfg.Keys.AccessKey))

	// Output:
	// 节点 example-nc 已就绪，类型 nc
	// 接入密钥长度：16
}
