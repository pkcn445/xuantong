# Spec Delta

## REMOVED Requirements

### Requirement: worker 经 master 远程校验操作员令牌

**Reason**: 该要求描述的是 `MasterService.ValidateToken` 这个扩展点——worker 远程向 master 校验操作员令牌，master 只接受携带部署级共享内部令牌的调用方。部署级共享令牌与 `MasterService` 一并下线后，master 不再暴露任何接受 worker 调用的 gRPC 服务端，这个接口连同它依赖的共享令牌准入一起消失，要求本身不再有可实现的对象。

**Migration**: 内置五类 worker 都不持有会话存储，其操作员面一律走 master 铸发的临时凭证（`GrantOperatorAccess` / `CreateOperatorSession`）本地校验。第三方节点若依赖该扩展点会中断，需改走既有的一次性凭证链路。master 侧的操作员鉴权仍由内置会话存储自校验，语义见 `auth-session` 其余 requirement。
