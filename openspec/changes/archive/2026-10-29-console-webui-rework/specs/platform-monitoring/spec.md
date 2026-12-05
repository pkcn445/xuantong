# Spec Delta

## Purpose

定义 master 控制台的平台可观测能力：按需采集 master 所在主机的资源快照，聚合 worker 台账与各监听器节点上的主机数据，按日累计任务下发量并留存在线主机快照，为控制台仪表盘提供真实、可解释且不伪造历史的监控数据。本能力不改变 worker 的心跳与连接模型，也不覆盖后门协议。

## ADDED Requirements

### Requirement: master 提供平台资源快照接口

master MUST 提供需登录的 `POST /api/v1/c2/sysinfo`，返回 master 所在主机的 CPU 使用率与负载、内存与交换分区、磁盘分区占用、网络吞吐、进程 CPU/内存排行与运行时长；采样 MUST 来自操作系统提供的实时数据，MUST NOT 返回随机值或占位假数据；非 Linux 平台 MUST 明确标记资源不可用；短时间内的重复请求 MUST 复用最近一次采样结果，避免频繁采样拖慢控制台。

#### Scenario: 获取资源快照

- **WHEN** 已登录操作员请求平台资源快照
- **THEN** master 返回 CPU、内存、磁盘、网络、进程排行与运行时长，且数值来自当前主机

#### Scenario: 非 Linux 平台

- **WHEN** master 运行在无法读取 Linux 资源数据的平台
- **THEN** 接口明确返回资源不可用的标记，前端不得展示伪造数值

#### Scenario: 短时间重复请求

- **WHEN** 前端在采样缓存有效期内重复请求资源快照
- **THEN** master 返回最近一次采样结果，不重复执行完整采样

### Requirement: 仪表盘聚合接口汇总节点与主机

master MUST 提供需登录的 `POST /api/v1/c2/dashboard/overview`，汇总台账中按类型区分的节点总数与在线数、所有 http 节点上的主机总数与在线数、活跃会话数、任务下发总数与今日数、默认文件节点的后门产物数、操作系统分布；单个 http 节点不可达 MUST NOT 使整个接口失败，响应 MUST 标记不可达节点；对每个节点的调用 MUST 设置超时上限。

#### Scenario: 汇总全部节点

- **WHEN** 台账中存在多个 http 节点且均可达
- **THEN** 接口汇总所有节点上的主机并返回节点、主机、会话、任务、样本与操作系统分布统计

#### Scenario: 单个节点不可达

- **WHEN** 台账中某个 http 节点拨号失败
- **THEN** 接口仍返回其余节点的汇总数据，并在响应中标记该节点不可达

#### Scenario: 尚无文件节点

- **WHEN** 台账中没有可用的文件节点
- **THEN** 接口仍返回节点与主机统计，样本数与分区用量按零值或空值处理

### Requirement: 任务下发按日累计并持久化

master MUST 在每次成功把任务排入 worker 队列后，按服务器本地日期累加当日任务计数；计数 MUST 持久化在 master 自有数据库并 MUST 在 master 重启后保留；未成功入队的任务 MUST NOT 计数；计数 MUST 只统计经 master 下发的任务。

#### Scenario: 任务成功入队

- **WHEN** master 成功向某 http 节点排入一条任务
- **THEN** 当日任务计数增加一，任务总数同步增加

#### Scenario: 任务入队失败

- **WHEN** master 因节点不可达或主机非存活而未能排入任务
- **THEN** 当日任务计数保持不变

#### Scenario: master 重启

- **WHEN** master 进程重启后再次查询任务统计
- **THEN** 重启前已累计的当日与历史任务计数仍然存在

### Requirement: 仪表盘趋势按日快照且不伪造历史

master MUST 在处理仪表盘聚合请求时按服务器本地日期记录当日的在线主机数与主机总数快照；趋势数据 MUST 覆盖最近 7 个自然日的任务计数与主机快照；缺失的日期 MUST 以空值返回，MUST NOT 回填、插值或使用虚构数据；历史数据 MUST 只从本能力上线后开始积累。

#### Scenario: 首次上线当天

- **WHEN** 本能力上线当天首次加载仪表盘
- **THEN** 趋势只包含当天及可用的任务计数，之前日期显示为空档

#### Scenario: 某日未打开仪表盘

- **WHEN** 某个日期 master 没有处理过聚合请求
- **THEN** 该日期的主机快照为空，趋势接口不以邻近日期数据补齐

#### Scenario: 连续多日使用

- **WHEN** 操作员连续多日加载仪表盘
- **THEN** 每日快照逐日累积，趋势展示最近 7 个自然日的可用数据

### Requirement: 监控数据仅存 master 本地

master MUST NOT 把资源采样、任务统计或日快照写入 worker 数据库、Redis 或后门侧存储；相关数据 MUST 落在 master 自有数据库表中，并 MUST 随 master 启动自动迁移，MUST 在已有数据库上增量创建而不破坏既有记录。

#### Scenario: 旧库升级

- **WHEN** master 在已有数据库上启动新版本
- **THEN** 自动创建任务统计与日快照表，既有用户、台账与日志记录保持不变

#### Scenario: 资源数据不落 worker

- **WHEN** master 采集平台资源或累计任务统计
- **THEN** 数据只写入 master 自有数据库，不产生面向 worker 的写入调用
