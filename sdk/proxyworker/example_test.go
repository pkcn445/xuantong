package proxyworker_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	pb "xuantong/sdk/proto"
	"xuantong/sdk/proxyworker"
)

// exampleService 是一个最小的代理节点实现。
//
// 它只关心业务：创建转发、关闭、删除、列举、备注与重新下发内容。
// 节点的其余部分（身份声明、公开端点、接入密钥、单令牌鉴权）都由 SDK 承担。
type exampleService struct{}

func (exampleService) CreateForward(ctx context.Context, req *pb.CreateForwardReq) (*pb.CreateForwardRsp, error) {
	return &pb.CreateForwardRsp{
		Ok:            true,
		ForwardId:     req.GetForwardId(),
		ControlWsAddr: "ws://1.2.3.4:27006/proxy/8f3c1d2e",
		// AccessKey 是本次铸发的 16 位转发 key，只在这里返回一次。
		AccessKey:  "0123456789abcdef",
		PublicAddr: "1.2.3.4:30000",
		ListenPort: req.GetListenPort(),
		Target:     req.GetTarget(),
		Status:     "active",
	}, nil
}

func (exampleService) CloseForward(ctx context.Context, req *pb.ForwardIdReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true, Message: "转发已关闭"}, nil
}

func (exampleService) RemoveForward(ctx context.Context, req *pb.ForwardIdReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true, Message: "转发记录已删除"}, nil
}

func (exampleService) ListForwards(ctx context.Context, req *pb.ListForwardsReq) (*pb.ListForwardsRsp, error) {
	return &pb.ListForwardsRsp{}, nil
}

func (exampleService) SetForwardRemark(ctx context.Context, req *pb.SetForwardRemarkReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true, Message: "备注已保存"}, nil
}

func (exampleService) GetForwardTask(ctx context.Context, req *pb.ForwardIdReq) (*pb.ForwardTaskRsp, error) {
	return &pb.ForwardTaskRsp{Ok: true, Content: "ws://1.2.3.4:27006/proxy/8f3c1d2e|0123456789abcdef|10.0.0.5:80|fwd-1"}, nil
}

// Example 展示代理节点的最小接入路径。
//
// 真实进程里这样跑：
//
//	if err := proxyworker.Run(context.Background(), exampleService{}, opts); err != nil {
//		log.Fatalln(err)
//	}
//
// Run 会打印 16 位接入密钥，照着它在 master 前端「节点管理」添加本节点即可。
// 这里只演示装配本身（不监听端口）。
func Example() {
	opts := proxyworker.Options{
		// 本地配置与 key.txt 的落盘位置（缺省 ./proxy_sdk.json）。
		ConfigPath: filepath.Join(os.TempDir(), "xuantong-sdk-example", "proxy_sdk.json"),
		//
		// 节点名：master 台账按 (kind, name) 幂等更新。
		Name: "example-proxy",
		// 控制/数据隧道端点的对外地址。
		PublicAddr: "1.2.3.4:27006",
		// 隧道端点的随机路由路径。
		RoutePath: "/proxy/8f3c1d2e",
		// 转发监听绑定地址与允许创建的端口区间。
		ForwardBind:       "0.0.0.0",
		ForwardPublicHost: "1.2.3.4",
		PortMin:           30000,
		PortMax:           30099,
	}

	srv, cfg, err := proxyworker.New(exampleService{}, opts)
	if err != nil {
		fmt.Println("装配失败：", err)
		return
	}
	defer srv.Stop()

	fmt.Printf("节点 %s 已就绪，类型 %s\n", cfg.Name, proxyworker.Kind)
	fmt.Printf("接入密钥长度：%d\n", len(cfg.Keys.AccessKey))

	// Output:
	// 节点 example-proxy 已就绪，类型 proxy
	// 接入密钥长度：16
}
