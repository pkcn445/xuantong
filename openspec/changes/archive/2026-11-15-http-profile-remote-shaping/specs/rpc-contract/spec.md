# Spec Delta

## ADDED Requirements

### Requirement: HttpWorkerService 提供塑形配置读取与下发方法

HttpWorkerService MUST 新增可选方法 `GetProfile(ProfileReq) → ProfileRsp` 与 `SetProfile(SetProfileReq) → ProfileRsp`:`ProfileRsp` 携带 `ok`、`message`、`profile_json`(GetProfile 为可下发子集全文;SetProfile 为生效后回显)、`profile_version` 与 `impact_json`;`SetProfileReq` 携带 `profile_json` 与 `confirm_break`。两方法均不改变规范标识(`http/v1` 不变);旧节点回 `UNIMPLEMENTED`,master MUST 按既有「可选能力探测不污染节点离线原因」降级,不写台账 `last_error`、不改节点在线状态。

#### Scenario: 方法表同步

- **WHEN** 比较 `pkg/proto/httpworker.proto` 与 `docs/rpc-spec.md` §3.2
- **THEN** 两处都包含 GetProfile 与 SetProfile 的方法、消息与降级语义
- **AND** 生成的 pb 文件由 protogen.sh 重新产出且 `go build ./...` 通过

#### Scenario: 旧节点调用降级

- **WHEN** master 对未升级节点调用 SetProfile 得到 UNIMPLEMENTED
- **THEN** 控制台返回「节点未升级,不支持配置下发」的可读失败
- **AND** 该错误不出现在节点台账的离线原因里

#### Scenario: 应答回显防丢字段

- **WHEN** SetProfile 成功
- **THEN** 应答的 profile_json 是 worker 实际生效的配置全文
- **AND** master 比对回显与提交值,不一致时向操作员告警

### Requirement: worker 状态应答声明节点能力特征

http 节点的 `meta_json` MUST 支持 `features` 字符串数组作为能力特征声明;塑形配置远程下发能力以 `profile_push` 标识。`features` 属 additive 字段,旧 master MUST 能安全忽略未知取值。master MUST 把 `features` 随 meta_json 原样落台账并在节点列表接口中透出,前端与 MCP 执行器 MUST 以台账中的声明作为能力判据;未声明时 MUST NOT 调用对应可选方法并给出未升级提示。

#### Scenario: 声明随台账流转

- **WHEN** 添加或探活一个上报 features 的 http 节点
- **THEN** 台账 meta_json 保存 features,节点列表接口透出
- **AND** 未重新探活前升级节点不会让声明自动出现

#### Scenario: 未声明即 fail-closed

- **WHEN** 操作员或 MCP 对未声明 profile_push 的节点发起塑形配置读取或下发
- **THEN** 前端隐藏编辑入口、MCP 执行器返回未升级失败
- **AND** 不产生对节点的无效 RPC 或台账污染
