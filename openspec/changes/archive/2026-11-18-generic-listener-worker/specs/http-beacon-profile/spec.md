# Spec Delta

## REMOVED Requirements

### Requirement: 塑形配置存在可下发子集与影响分类

**Reason**: 塑形配置回归监听器本地配置，不再经 RPC 下发，「可下发子集」这个概念随之消失——节点的身份材料（TLS 证书与 pin、RSA 私钥路径与位数、beacon salt）从来就不该被远程改写，本地配置下它们天然留在本地。

**Migration**: 字段影响分类本身保留，改由节点在启动时用同一份 `pkg/beaconprofile` 实现比对当前配置与上次生效的快照。语义与分类口径不变，见本变更新增的「塑形配置变更在重启后生效并在启动时告警」。

### Requirement: 监听器声明配置下发能力

**Reason**: `profile_push` 特征声明的是「本节点支持塑形配置的远程读取与下发」。该下发面已下线，特征无处可用；继续声明会让 master 误判节点具备一个它不会调用的能力。

**Migration**: `features` 机制本身保留（`builder_v1` / `dp_key_v1` 仍在用）。节点的 `meta_json` 不再含 `profile_push`，控制台与 MCP 据此不再展示塑形入口。

### Requirement: 塑形配置支持远程读取

**Reason**: 塑形配置是监听器自己的实现细节，master 不需要、也不应该读取它——控制台展示一份操作员改不了、也管不到的摘要没有意义。

**Migration**: 协议面 `GetProfile` 方法与 `ProfileReq` / `ProfileRsp` 消息一并移除。操作员直接读节点本地的 `http_bind_worker.json` 即可看到完整配置。

### Requirement: 塑形配置支持远程下发并热应用

**Reason**: 与「master 不关心监听器与后门如何交互」的架构边界冲突：塑形是 HTTP 控制面的实现细节，master 代管它就等于把 HTTP 专属概念塞回协议中立的通用契约。

**Migration**: 协议面 `SetProfile` 方法与 `SetProfileReq` 消息一并移除。塑形配置改由部署者编辑 `http_bind_worker.json` 的 `profile` 段，**重启监听器后生效**；原先的热应用机制（控制面 handler 换 profile、编译期 profile 更新、路由引擎原子重挂载）作为启动期装配保留。

## MODIFIED Requirements

### Requirement: 请求与响应支持伪装扩展字段

profile MUST 支持请求侧(`transport.extra_fields`)与响应侧(`response.extra_fields`)伪装字段:请求侧由后门合成进请求体并编译期固化;响应侧由监听器合并进信封。双方 MUST 按字段名解析、忽略未知字段,伪装字段 MUST NOT 影响既有信封字段与加解密封载,伪装字段名 MUST 与信封字段名互斥。

#### Scenario: 响应伪装字段热改

- **WHEN** 部署者在本地配置里变更 response.extra_fields 并重启监听器
- **THEN** 监听器在新应答中携带伪装字段
- **AND** 存量后门按字段名解析信封不受影响

#### Scenario: 请求伪装字段进新载荷

- **WHEN** 配置 transport.extra_fields 后生成载荷
- **THEN** 新后门的请求体携带伪装字段
- **AND** 监听器解析既有信封字段时忽略伪装字段

## ADDED Requirements

### Requirement: 塑形配置变更在重启后生效并在启动时告警

塑形配置 MUST 存放在监听器自己的本地配置里（内置 HTTP 监听器为 `http_bind_worker.json` 的顶层 `profile` 段）,由部署者自行编辑;节点 MUST 在**重启后**按当前配置装配控制面路由、编译期 profile 与运行时策略,MUST NOT 接受任何运行期的远程塑形改写。

节点 MUST 在启动时把当前 profile 与上次生效的快照（本地配置里的 `profile_applied` 段）比对,并按 `pkg/beaconprofile` 的共享分类实现判定影响;命中 `wire_break` 分类（挂载前缀、请求方法、编码、信封字段名、响应状态码、身份头、padding 上限）时 MUST 在系统日志中列出变更字段并点明「存量载荷会失联,需重新生成并部署载荷」。快照 MUST 在启动后更新为本次生效值,使得同一份配置再次重启不重复告警。

#### Scenario: 改配置后重启生效

- **WHEN** 部署者修改本地配置的 profile 段并重启监听器
- **THEN** 控制面按新配置提供服务（挂载前缀、路由形状、信封字段名等随重启生效）
- **AND** master 侧不存在任何塑形改写通道,控制台与 MCP 均无塑形入口

#### Scenario: 对称字段变更告警

- **WHEN** 本次生效的 profile 与上次快照相比变更了 wire_break 分类的字段
- **THEN** 节点 MUST 在系统日志中列出变更字段并说明存量载荷会失联、需重新生成并部署载荷
- **AND** MUST NOT 静默生效而不留痕

#### Scenario: 首次启动不告警

- **WHEN** 节点首次启动、本地配置里还没有上次生效的快照
- **THEN** 节点 MUST 跳过比对并记录一次快照
- **AND** MUST NOT 报出失联告警

#### Scenario: 失联后的恢复

- **WHEN** 部署者把 profile 改回旧值并重启监听器
- **THEN** 存量载荷按原形态重新连通（路由值不变,只是形状字段回到原值）
- **AND** 节点 MUST NOT 再次就同一组字段报失联告警
