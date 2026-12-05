# Spec Delta

## ADDED Requirements

### Requirement: 节点添加与探活时拉取并持久化能力清单

master MUST 在添加节点与探活成功时读取 `GetStatus` 应答中的 `capability_json`，校验其符合 `xt-caps/v1` 格式后写入台账的能力清单列；探活失败 MUST NOT 覆盖已有能力清单。校验失败或字段为空时 MUST NOT 拒绝该节点：master MUST 回落到该节点类型的内置缺省能力清单用于展示与工具组装，并记入系统日志。台账列表 MUST 透出能力清单来源（节点自述/内置缺省）。

#### Scenario: 新 worker 上报能力清单

- **WHEN** 操作员添加一个在 `GetStatus` 中返回合法 `capability_json` 的 worker
- **THEN** 台账保存该清单，节点详情展示其声明的操作集合与风险档

#### Scenario: 旧 worker 未上报

- **WHEN** 操作员添加一个 `capability_json` 为空的旧版 worker
- **THEN** 添加成功，master 使用其类型的内置缺省能力清单
- **AND** 台账把来源标记为内置缺省

#### Scenario: 清单格式非法

- **WHEN** worker 上报的 `capability_json` 不是合法 JSON 或不符合 `xt-caps/v1`
- **THEN** 节点仍被登记且可正常调用，系统日志记录校验失败原因，展示回落内置缺省清单

#### Scenario: 探活刷新清单

- **WHEN** worker 升级后修改了能力清单并重启，操作员随后探活该节点
- **THEN** 台账能力清单被新内容覆盖，工具目录在下次查询时反映新操作集合
