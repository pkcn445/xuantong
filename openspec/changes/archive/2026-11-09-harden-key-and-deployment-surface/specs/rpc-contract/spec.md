# Spec Delta

## MODIFIED Requirements

### Requirement: worker 服务端接受双令牌且任一匹配即放行

worker 的 gRPC 服务端 MUST 同时接受自身 access_key 与部署级 rpc_token 两个令牌，任一匹配即放行，以同时支持 master 的按需调用与对等 worker 的调用。允许集合为空时 MUST 拒绝全部调用，MUST NOT 因缺少令牌而放行任何调用。

#### Scenario: 两种来源的调用都被放行

- **WHEN** http_bind_worker 收到携带部署级 rpc_token 的对等调用
- **THEN** 调用被放行并正常执行
- **AND** 同一 worker 收到携带自身 access_key 的 master 调用
- **THEN** 调用同样被放行

#### Scenario: 允许集合为空时拒绝全部调用

- **WHEN** 某个 worker 的 gRPC 服务端在启动时两个令牌都为空
- **THEN** 任何调用都被拒绝，调用方收到鉴权失败错误
- **AND** 该 worker 进程保持运行，不因鉴权失败而退出
