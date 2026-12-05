package ptyworker_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	pb "xuantong/sdk/proto"
	"xuantong/sdk/ptyworker"
)

// exampleService 是一个最小的终端节点实现。
//
// 它只关心业务：铸发会话凭证、结束会话。节点的其余部分（身份声明、公开端点、
// 接入密钥、单令牌鉴权）都由 SDK 承担。
type exampleService struct{}

func (exampleService) CreateSession(ctx context.Context, req *pb.CreateSessionReq) (*pb.CreateSessionRsp, error) {
	return &pb.CreateSessionRsp{
		Ok:        true,
		Message:   "会话已建立",
		SessionId: "session-" + req.GetHostId(),
		// WsAddr 是终端端点的对外地址，浏览器与被控端各自直连它。
		WsAddr:        "ws://1.2.3.4:27004/pty/8f3c1d2e",
		BeaconKey:     "0123456789abcdef",
		OperatorToken: "operator-token",
	}, nil
}

func (exampleService) CloseSession(ctx context.Context, req *pb.SessionIdReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true, Message: "会话已结束"}, nil
}

// Example 展示终端节点的最小接入路径。
//
// 真实进程里这样跑：
//
//	if err := ptyworker.Run(context.Background(), exampleService{}, opts); err != nil {
//		log.Fatalln(err)
//	}
//
// Run 会打印 16 位接入密钥，照着它在 master 前端「节点管理」添加本节点即可。
// 这里只演示装配本身（不监听端口）。
func Example() {
	opts := ptyworker.Options{
		// 本地配置与 key.txt 的落盘位置（缺省 ./pty_sdk.json）。
		ConfigPath: filepath.Join(os.TempDir(), "xuantong-sdk-example", "pty_sdk.json"),
		//
		// 节点名：master 台账按 (kind, name) 幂等更新。
		Name: "example-pty",
		// 终端数据面的对外地址：浏览器与被控端各自直连它。
		PublicAddr: "1.2.3.4:27004",
		// 终端端点的随机路由路径。
		RoutePath: "/pty/8f3c1d2e",
		// 声明节点支持数据面会话密钥（0xB6 下发 + 声明头选钥）。
		// 不声明即 fail-closed——master 会保持存量共享密钥通道。
		Features: []string{"dp_key_v1"},
	}

	srv, cfg, err := ptyworker.New(exampleService{}, opts)
	if err != nil {
		fmt.Println("装配失败：", err)
		return
	}
	defer srv.Stop()

	fmt.Printf("节点 %s 已就绪，类型 %s\n", cfg.Name, ptyworker.Kind)
	fmt.Printf("接入密钥长度：%d\n", len(cfg.Keys.AccessKey))

	// Output:
	// 节点 example-pty 已就绪，类型 pty
	// 接入密钥长度：16
}
