# lateral-movement Specification（Delta）

## MODIFIED Requirements

### Requirement: master 一键投递编排

`POST /api/v1/c2/lateral/exec`（权限 `host:danger`）MUST 按以下顺序编排：预检（父级在线、平台矩阵、能力标识、深度与链路上限、所选文件节点在线、凭据形态）→ 铸 trojan+temp 双推送凭据 → `CreateLateralLink`（带 technique 与 exec_options）→ 为 temp 对象铸 PULL 凭据 → 拼装 0xB8 并下发父级 → 同步返回「已受理」。凭据形态预检 MUST：`token` 形态校验父级 `token_ops_v1`；`pw` 形态为内联或凭据本引用，引用时 MUST 向**请求所选文件节点**（不再是父级所属监听器）解析——所选节点未自述 `cred_store_v1` 特征或凭据条目 kind 非 `pw` 时 MUST 以业务失败拒绝（fail-closed，不下发任务、不写台账离线原因）；明文仅在编排进程内存经手一次。接口 MUST NOT 同步等待投递完成。后台管线 MUST 轮询 0xB8 任务结果：成功且 `auto_start=true`（缺省真）时自动下发 0xB6；失败或超时 MUST 写审计终态，链路保持 pending 供重试或手工处理。

#### Scenario: 受理即返回

- **WHEN** 预检全部通过并下发 0xB8
- **THEN** 接口 MUST 立即返回受理结果（含 link_id 与产物元数据）
- **AND** MUST NOT 等待父级拉取或投递完成

#### Scenario: 投递成功自动启动

- **WHEN** 0xB8 结果为成功且请求 `auto_start` 未显式置否
- **THEN** 后台管线 MUST 自动下发 0xB6
- **AND** 审计 MUST 记录 `lateral_exec` 成功终态（含 link_id、技术、目标）

#### Scenario: 投递失败不连坐

- **WHEN** 0xB8 结果为失败或轮询超时
- **THEN** 后台管线 MUST 写失败审计且 MUST NOT 下发 0xB6
- **AND** 链路 MUST 保持 pending 状态

#### Scenario: 凭据引用跨监听器可用

- **WHEN** 父级主机属于监听器 A，请求所选文件节点上存有操作员录入的凭据条目
- **THEN** master MUST 能以该凭据引用完成投递编排
- **AND** 同一凭据 id MUST 可被监听器 B 的父级投递引用（凭据本不再绑定监听器）

#### Scenario: 文件节点未支持凭据本时拒绝

- **WHEN** 凭据引用非空而所选文件节点未自述 `cred_store_v1`
- **THEN** master MUST 以业务失败拒绝并提示「文件节点未升级（探活后生效）」
- **AND** MUST NOT 写台账离线原因、MUST NOT 改变节点在线状态
