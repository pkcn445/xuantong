#!/bin/sh
# 重新生成 gRPC/protobuf 的 Go 代码。
#
# 六套 RPC 规范（见 docs/rpc-spec.md）：
#   listenerworker.proto ListenerWorkerService 监听器节点实现，master 调用（协议中立：主机台账 / 指令下发 / 结果取回）
#   ptyworker.proto PtyWorkerService    pty_worker 实现，master 调用（终端节点 / 超级终端会话）
#   ncworker.proto  NcWorkerService     nc_worker 实现，master 调用（nc 监听器 / 反弹主机终端）
#   proxyworker.proto ProxyWorkerService proxy_worker 实现，master 调用（端口转发代理）
#   fileworker.proto FileWorkerService  fileworker 实现，master 与监听器节点调用（文件管理）
#   common.proto   公共类型（Ack/Empty/WorkerKind/TransferDirection）
#
# 依赖：protoc + protoc-gen-go + protoc-gen-go-grpc
#   go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12
#   go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2
# 请确保 $(go env GOPATH)/bin（或 GOBIN）在 PATH 中。
set -e
cd "$(dirname "$0")"

# 输出目录取本目录的上一级（SDK 模块根）：go_package 是 xuantong/sdk/proto，
# 配合 module=xuantong/sdk 后 protoc 写入 sdk/proto/。
protoc -I . \
  --go_out=.. --go_opt=module=xuantong/sdk \
  --go-grpc_out=.. --go-grpc_opt=module=xuantong/sdk \
  common.proto listenerworker.proto ptyworker.proto ncworker.proto proxyworker.proto fileworker.proto

echo "已重新生成 sdk/proto/*.pb.go"
