// Package rpcclient 是 master 与各 worker 之间 gRPC 调用的客户端辅助。
//
// 调用模型（见 docs/rpc-spec.md）：按需拨号、用完即关，不缓存连接——
// 平时不保持连接，调用失败即视为节点不可达（由调用方写回台账离线状态）。
//
// 传输是明文：进程间 gRPC 不做加密，节点身份只由随请求携带的接入密钥承担。
package rpcclient

import (
	"context"
	"fmt"

	"google.golang.org/grpc"

	pbrpc "xuantong/sdk/rpc"
)

// Call 对 addr 建立一次性 gRPC 连接执行 fn，返回后立即关闭。
//
// token 是被调节点的接入密钥（16 位），以 `Bearer <token>` 形式随请求携带。
func Call(ctx context.Context, addr, token string, fn func(*grpc.ClientConn) error) error {
	if addr == "" {
		return fmt.Errorf("目标 gRPC 地址为空")
	}
	conn, err := pbrpc.Dial(addr, token)
	if err != nil {
		return err
	}
	defer conn.Close()
	return fn(conn)
}
