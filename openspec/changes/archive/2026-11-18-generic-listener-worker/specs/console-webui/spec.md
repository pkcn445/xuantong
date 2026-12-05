# Spec Delta

## REMOVED Requirements

### Requirement: 节点管理提供监听器塑形配置编辑

**Reason**: 塑形配置回归监听器本地配置，由部署者自行编辑并重启监听器生效；控制台保留编辑器会让操作员改一份节点根本收不到的配置。

**Migration**: 控制台节点详情不再展示塑形摘要，也不提供塑形编辑入口；操作员要看塑形形态，直接读节点本地的 `http_bind_worker.json`。

## MODIFIED Requirements

### Requirement: 节点管理按台账展示五类节点

节点管理 MUST 以 master 的 worker 台账为唯一数据源，并把节点归为五类呈现：监听器节点（kind=listener）、NC 节点（kind=nc）、终端节点（kind=pty）、文件管理节点（kind=file）、代理节点（kind=proxy）；监听器节点类别可并存多种协议实现，MUST NOT 把 kind=nc 并入监听器节点；各类别 MUST 以规范标识（`http/v1`、`tcp/v1`、`nc/v1`、`pty/v1`、`file/v2`、`proxy/v1`）区分协议实现。列表 MUST 展示节点名、拨号地址、类别、规范标识/版本、在线状态、最后在线时间、备注，以及节点上报的资源摘要（若存在）；在线状态 MUST 以台账的失败原因为空判定。列表与详情 MUST NOT 展示节点证书指纹。页面 MUST NOT 展示、复制或请求节点的接入密钥、beacon salt、RSA 私钥或会话密钥，MUST NOT 提供修改已添加节点地址或密钥的编辑入口，MUST NOT 展示或提供流量塑形配置的入口。nc 节点的详情 SHOULD 展示其反弹监听端口；proxy 节点的详情 SHOULD 展示数据面地址、隧道路由、转发绑定地址、对外展示主机与端口区间。

#### Scenario: 展示五类节点

- **WHEN** 台账中同时存在 kind=listener、kind=nc、kind=pty、kind=file 与 kind=proxy 的节点
- **THEN** 列表以监听器节点、NC 节点、终端节点、文件管理节点、代理节点五类呈现，并显示各自的规范标识与版本
- **AND** kind=listener 显示为监听器节点，kind=nc 独立显示为 NC 节点，二者不合并
- **AND** nc 节点详情展示反弹监听端口，proxy 节点详情展示转发绑定地址与端口区间

#### Scenario: 查看 http 节点 profile 摘要

- **WHEN** 操作员打开某监听器节点的详情
- **THEN** 页面 MUST NOT 展示流量塑形配置的摘要、字段或编辑入口（塑形是节点本地配置，master 不感知）

#### Scenario: 按监听器类别筛选

- **WHEN** 操作员在节点类型筛选中选择「监听器节点」
- **THEN** 列表只展示 kind=listener 的节点，不包含 kind=nc

#### Scenario: 按 NC 类别筛选

- **WHEN** 操作员在节点类型筛选中选择「NC 节点」
- **THEN** 列表只展示 kind=nc 的节点，不包含 kind=listener

#### Scenario: 按代理类别筛选

- **WHEN** 操作员在节点类型筛选中选择「代理节点」
- **THEN** 列表只展示 kind=proxy 的节点
- **AND** 代理节点的统计卡与详情区块使用代理类别文案

#### Scenario: 列表不展示节点证书指纹

- **WHEN** 操作员查看节点列表或某个节点的详情
- **THEN** 页面 MUST NOT 出现节点证书指纹相关的列、条目或文案

#### Scenario: 查看接入密钥

- **WHEN** 操作员尝试在节点列表或详情中查找接入密钥、beacon salt、RSA 私钥或会话密钥
- **THEN** 页面不提供展示或复制入口，仅展示拨号地址、版本与节点上报的资源摘要

#### Scenario: 节点资源摘要

- **WHEN** 某节点在最近的探活中上报了系统资源摘要
- **THEN** 节点列表或详情展示其 CPU、内存、磁盘与运行时长等摘要信息

## MODIFIED

### Requirement: 仪表盘展示五类节点聚合统计与近 7 日趋势

仪表盘 MUST 从聚合接口加载并展示：按节点类别（监听器、NC、终端、文件管理、代理）区分的节点总数与在线数、主机总数与在线/离线数、活跃会话数、任务下发总数与今日数、已生成样本数、操作系统分布、近 7 日上线主机与任务下发的趋势；汇总数据 MUST 周期性刷新；趋势中缺失的日期 MUST 以空值呈现，MUST NOT 用伪造数据补齐。

#### Scenario: 加载汇总数据

- **WHEN** 操作员打开仪表盘
- **THEN** 页面展示节点、主机、会话、任务与样本统计，以及操作系统分布和近 7 日趋势

#### Scenario: 按五类汇总节点统计

- **WHEN** 台账中同时存在 kind=listener、kind=nc、kind=pty、kind=file 与 kind=proxy 的节点
- **THEN** 仪表盘的节点统计与类型分布以监听器、NC、终端、文件管理、代理五类展示
- **AND** kind=listener 计入监听器节点，kind=nc 独立计入 NC 节点，kind=proxy 单独计入代理节点

#### Scenario: 趋势存在空档

- **WHEN** 某个历史日期没有留存的主机快照或任务统计
- **THEN** 该日期在趋势图上显示为空档，不显示虚构数值

#### Scenario: 汇总接口部分节点不可达

- **WHEN** 聚合接口因某个监听器节点不可达而只返回部分主机数据
- **THEN** 页面仍展示可取得的数据，并提示部分节点不可达
