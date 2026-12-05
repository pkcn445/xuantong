# beacon-scheduling Specification

## Purpose

定义 http 后门的编译期调度、网络健壮性、稳定主机身份、会话恢复与在线状态判定，确保断网、会话失效和 worker 重启后仍能自动恢复。

## Requirements

### Requirement: 编译期调度参数

Beacon MUST 按编译期写入的 profile 执行 sleep、jitter、max retry、backoff、kill date、working hours、proxy 与 request timeout。jitter MUST 在基础 sleep 上增加 0 到 `sleep * jitter_percent / 100` 的随机量。`0x002` MUST 只修改基础 sleep。http_bind_worker MUST NOT 解析或改写任务内容来改变调度。

#### Scenario: jitter 范围

- **WHEN** profile 设置 sleep=60、jitter_percent=20
- **THEN** 相邻心跳间隔 MUST 落在 60 到 72 秒之间
- **AND** jitter_percent=0 时 MUST 精确为 60 秒

#### Scenario: 运行期修改基础 sleep

- **WHEN** master 下发内容为 `30` 的 0x002 任务
- **THEN** Beacon MUST 把基础 sleep 改为 30 秒
- **AND** jitter、backoff、kill date 与 working hours MUST 继续按 profile 生效

#### Scenario: kill date 到期退出

- **WHEN** 当前时间超过 profile 的 kill date
- **THEN** Beacon MUST 停止运行
- **AND** MUST NOT 再发起控制面请求

#### Scenario: 工作时间窗口外不发流量

- **WHEN** 当前本地时间不在 working hours 内
- **THEN** Beacon MUST NOT 发起控制面请求
- **AND** MUST 在窗口外按配置间隔重新检查，窗口恢复后继续心跳

#### Scenario: 代理与超时

- **WHEN** profile 选择 manual 代理或设置 request timeout
- **THEN** 控制面与 fileworker 数据面 HTTP/WS 请求 MUST 使用同一代理与超时策略
- **AND** 请求超时 MUST 被当作 transient 失败处理

### Requirement: Beacon 网络与响应健壮性

Beacon MUST 为控制面请求设置超时，并 MUST 在 HTTP 请求失败时先检查错误再使用响应。缺失或畸形的响应字段 MUST 返回错误，MUST NOT 触发 panic。会话失效或连续 transient 失败达到 max retry 后 MUST 重新握手；只有 `0x001`、kill date 或进程被终止允许结束运行。

#### Scenario: 断网不崩溃

- **WHEN** 控制面地址在心跳时不可达
- **THEN** Beacon MUST 记录失败并按 backoff 重试
- **AND** MUST NOT 因空响应或缺失字段崩溃

#### Scenario: 会话失效自动重握手

- **WHEN** 服务端返回会话失效状态
- **THEN** Beacon MUST 重新生成会话密钥并执行两阶段握手
- **AND** 后续心跳 MUST 使用新会话，不需要人工重启

#### Scenario: 连续失败达上限

- **WHEN** 连续 transient 失败次数达到 profile 的 max retry
- **THEN** Beacon MUST 按 backoff 等待后重新握手
- **AND** MUST NOT 永久退出或无限快速重试

#### Scenario: 结果发送失败重试

- **WHEN** 任务结果上报遇到网络错误
- **THEN** Beacon MUST 在后续心跳前重试发送
- **AND** 服务端 MUST 按任务 ID 幂等回写，不产生重复结果

#### Scenario: 响应重放被拒绝

- **WHEN** 已处理过的控制面响应被重放
- **THEN** Beacon MUST 拒绝该响应
- **AND** MUST NOT 重复执行任务或改变会话状态

### Requirement: 稳定 beacon_id 与会话恢复

Beacon MUST 在运行时由 beacon salt 与主机指纹派生稳定 `beacon_id` 并随上线信息上报。服务端 MUST 以 `beacon_id` 作为主机 ID，并 MUST 校验请求头与载荷中的 beacon_id 一致。`persist_session=true` 时服务端 MUST 持久化 `session_key` 并在 worker 重启后恢复；`false` 时 MUST 返回会话失效并允许重新握手。

#### Scenario: worker 重启后恢复会话

- **WHEN** `persist_session=true` 且 worker 重启
- **THEN** 服务端 MUST 从主机库恢复该 beacon_id 的 session_key
- **AND** Beacon 的后续心跳 MUST 无需重新握手即可继续

#### Scenario: 不持久化时会话失效

- **WHEN** `persist_session=false` 且 worker 重启
- **THEN** 服务端 MUST 返回会话失效状态
- **AND** Beacon MUST 重新执行两阶段握手

#### Scenario: beacon_id 不一致

- **WHEN** 请求头中的 beacon_id 与上线载荷中的 beacon_id 不一致
- **THEN** 服务端 MUST 拒绝上线
- **AND** MUST NOT 创建或更新任何主机记录

#### Scenario: 同一 beacon_id 重复上线

- **WHEN** 同一 beacon_id 再次上报主机信息
- **THEN** 服务端 MUST 更新既有主机记录而不是插入新行
- **AND** 人工备注 MUST 保留

### Requirement: 在线状态按最近心跳与 jitter 余量判定

http_bind_worker MUST 以最近心跳时间、主机 sleep 与 jitter 判定在线状态。超过 `sleep + sleep * jitter_percent / 100 + 60` 秒未心跳 MUST 判定为离线。master MUST 透传该布尔值，前端 MUST 优先信任 worker 的判定结果。

#### Scenario: 心跳在余量内

- **WHEN** 最近心跳距今未超过 sleep 加 jitter 余量
- **THEN** 主机 MUST 显示为在线
- **AND** 睡眠倒计时 MUST 按主机 sleep 展示

#### Scenario: 超过余量判定离线

- **WHEN** 最近心跳距今超过 sleep 加 jitter 余量加 60 秒
- **THEN** 主机 MUST 显示为离线
- **AND** 向其下发任务 MUST 被拒绝为“主机非存活”

#### Scenario: 前端信任 worker 判定

- **WHEN** master 返回主机的 online 布尔值
- **THEN** 前端 MUST 以该值展示在线状态
- **AND** 仅在旧 worker 未返回该字段时才回退到本地时间推算

#### Scenario: 0x002 后在线余量更新

- **WHEN** 后门执行 0x002 并回报包含当前基础 sleep 的结果
- **THEN** 服务端 MUST 用该 sleep 刷新主机记录的在线判定余量
- **AND** 后续在线状态 MUST 按新的 sleep 与 jitter 余量判定
