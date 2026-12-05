# Spec Delta

## Purpose

监听器节点侧的横向凭据记录（凭据本）：凭据以密文只存节点本地库，供横向投递（0xB8 编排）复用；master 只编排不落库，明文仅在编排时内存经手一次。这是凭据资产层的第一块基石，信任模型对齐「master 只协调、密钥材料由节点持有」。

## ADDED Requirements

### Requirement: 凭据的存储模型与加密

监听器节点 MUST 在本地库维护 `lateral_credential` 表：id（UUID）、username（含域前缀）、kind（v1 仅 `pw`）、secret_cipher、remark、created_by、created_at、last_used_at、use_count；MUST NOT 存在任何明文秘密列。加密密钥 MUST 由节点本地秘密经 HKDF 派生且与 link/relay key 域分离（信息域 `xt-lateral/v1/cred-key`）；轮换节点秘密会使凭据不可解密，该后果 MUST 在节点文档声明。凭据记录 MUST NOT 离开所属监听器节点（不同步、不复制到 master 或其他节点）。

#### Scenario: 落库即密文

- **WHEN** 新增一条凭据记录
- **THEN** 库文件中该行 MUST 只有 secret_cipher，解密需要节点本地秘密
- **AND** 任何接口、日志、审计 MUST NOT 出现明文秘密

#### Scenario: 密钥域分离

- **WHEN** 用凭据加密密钥尝试推导或验证任何 link_key / relay_key
- **THEN** MUST NOT 产生相同密钥（域分离参数不同）

### Requirement: 凭据本的 RPC 契约与降级

`ListenerWorkerService` MUST 新增四个可选方法：`PutLateralCredential`（新增/替换，接收明文并加密落库）、`ListLateralCredentials`（仅返回元数据，MUST NOT 返回明文或密文）、`GetLateralCredential`（返回明文，仅供 master 编排 0xB8 使用，节点 MUST 审计每次读取）、`DelLateralCredential`。未实现方 MUST 回 `UNIMPLEMENTED`；master MUST 走可选调用路径，MUST NOT 把 `UNIMPLEMENTED` 写成节点离线原因。实现在独立的可选接口上（不并入既有 `LateralProvider`），SDK 特征 `lateral_cred_v1` 与实现 MUST 启动期一致性校验。

#### Scenario: 旧节点降级

- **WHEN** master 向未实现凭据方法的节点调用 `ListLateralCredentials`
- **THEN** 节点 MUST 回 `UNIMPLEMENTED`
- **AND** master MUST 只提示「节点未升级」，MUST NOT 写台账离线原因

#### Scenario: 列表不含秘密

- **WHEN** 调用 `ListLateralCredentials`
- **THEN** 返回 MUST 仅含 id、username、kind、remark、created_by、created_at、last_used_at、use_count
- **AND** MUST NOT 含明文或 secret_cipher

#### Scenario: 读取留痕

- **WHEN** master 调用 `GetLateralCredential` 解析凭据引用
- **THEN** 节点系统日志 MUST 记录读取事件（含凭据 id 与调用来源）
- **AND** MUST 记录为一次 use，更新 last_used_at 与 use_count

### Requirement: 控制台与消费边界

master MUST 提供 `POST /api/v1/c2/lateral/cred/{list,put,del}`：list 需 `host:view`，put/del 需 `host:danger`；put/del MUST 写审计（动作 `lateral_cred_put` / `lateral_cred_del`，只记 id、username、操作人，MUST NOT 记明文或密文）。0xB8 编排 MUST 支持凭据引用形态：master 先 `GetLateralCredential` 取明文、内存拼装任务内容，MUST NOT 持久化明文。创建凭据的响应 MUST NOT 回显明文（只回 id）。明文经 master→节点 gRPC 传输的边界与 `relay_key` 相同（管理网络必须受信）。

#### Scenario: 创建不回显

- **WHEN** 操作员新增凭据成功
- **THEN** 响应 MUST 只含 id 与元数据
- **AND** 后续任何接口 MUST NOT 再提供该凭据的明文查询给控制台展示

#### Scenario: 引用消费内存态

- **WHEN** 0xB8 请求携带凭据引用（credref）
- **THEN** master MUST 在编排进程内存中解析并嵌入任务内容
- **AND** 任务落库与展示 MUST 按脱敏规则掩码该段
