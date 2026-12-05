# Spec Delta

## MODIFIED Requirements

### Requirement: 主机管理按监听器节点筛选并展示真实状态

主机管理的“受控主机”视图 MUST 先选择 http 监听器节点，再加载该节点上的后门主机列表；列表 MUST 展示本地 IP、出口 IP、主机名、运行账户、操作系统、PID、最后心跳时间、睡眠倒计时、备注与在线状态。在线状态 MUST 以 http_bind_worker 计算的布尔值为准：最近心跳在 `sleep + sleep * jitter_percent / 100 + 60` 秒内为在线；前端 MUST NOT 仅按 sleep 间隔自行推算，仅在旧 worker 未返回该字段时回退。页面 MUST 支持备注更新、单台/批量下线与删除，其中删除 MUST 先经确认。NC 反弹主机使用独立的“NC 反弹主机”视图，其状态与字段语义不套用本 requirement。

#### Scenario: 切换监听器节点

- **WHEN** 操作员在受控主机视图选择另一个监听器节点
- **THEN** 列表重新加载为新节点承载的主机，统计数同步更新

#### Scenario: 在线状态判定

- **WHEN** master 返回主机的 online 布尔值为 true
- **THEN** 该主机显示为在线，并显示剩余睡眠倒计时
- **AND** 前端 MUST NOT 因本地时间推算与 worker 判定不一致而覆盖该布尔值

#### Scenario: 超过 jitter 余量显示离线

- **WHEN** 最近心跳距今超过 sleep 加 jitter 余量加 60 秒
- **THEN** 该主机显示为离线
- **AND** 睡眠倒计时 MUST 停止

#### Scenario: 批量下线

- **WHEN** 操作员勾选多台在线主机并确认批量下线
- **THEN** 页面对每台主机调用下线接口，并在完成后刷新列表

### Requirement: 节点管理按台账展示五类节点

节点管理 MUST 以 master 的 worker 台账为唯一数据源，并把节点归为五类呈现：监听器节点（kind=http）、NC 节点（kind=nc）、终端节点（kind=pty）、文件管理节点（kind=file）、代理节点（kind=proxy）；监听器节点类别当前只包含 http 协议，MUST NOT 把 kind=nc 并入监听器节点；各类别 MUST 以规范标识（`http/v1`、`nc/v1`、`pty/v1`、`file/v1`、`proxy/v1`）区分协议实现。列表 MUST 展示节点名、拨号地址、类别、规范标识/版本、在线状态、最后在线时间、备注，以及节点上报的资源摘要（若存在）；在线状态 MUST 以台账的失败原因为空判定。监听器节点详情 SHOULD 只读展示 profile 摘要（scheme/mount_prefix/encoding/sleep/jitter/max_retry/TLS/pin/UA）；页面 MUST NOT 展示、复制或请求节点的接入密钥、beacon salt、RSA 私钥或会话密钥，MUST NOT 提供修改已添加节点地址、密钥或 profile 的编辑入口。nc 节点的详情 SHOULD 展示其反弹监听端口；proxy 节点的详情 SHOULD 展示数据面地址、隧道路由、转发绑定地址、对外展示主机与端口区间。

#### Scenario: 展示五类节点

- **WHEN** 台账中同时存在 kind=http、kind=nc、kind=pty、kind=file 与 kind=proxy 的节点
- **THEN** 列表以监听器节点、NC 节点、终端节点、文件管理节点、代理节点五类呈现，并显示各自的规范标识与版本
- **AND** kind=http 显示为监听器节点，kind=nc 独立显示为 NC 节点，二者不合并
- **AND** nc 节点详情展示反弹监听端口，proxy 节点详情展示转发绑定地址与端口区间

#### Scenario: 查看 http 节点 profile 摘要

- **WHEN** 操作员打开某 http 监听器节点的详情
- **THEN** 页面 MUST 展示 scheme、mount prefix、编码、sleep、jitter、max retry、TLS 开关、pin 与 UA 等非敏感摘要
- **AND** MUST NOT 提供 profile 编辑或保存入口

#### Scenario: 按监听器类别筛选

- **WHEN** 操作员在节点类型筛选中选择「监听器节点」
- **THEN** 列表只展示 kind=http 的节点，不包含 kind=nc

#### Scenario: 按 NC 类别筛选

- **WHEN** 操作员在节点类型筛选中选择「NC 节点」
- **THEN** 列表只展示 kind=nc 的节点，不包含 kind=http
- **AND** 节点概览分别显示监听器节点与 NC 节点的数量

#### Scenario: 按代理类别筛选

- **WHEN** 操作员在节点类型筛选中选择「代理节点」
- **THEN** 列表只展示 kind=proxy 的节点
- **AND** 代理节点的统计卡与详情区块使用代理类别文案

#### Scenario: 查看接入密钥

- **WHEN** 操作员尝试在节点列表或详情中查找接入密钥、beacon salt、RSA 私钥或会话密钥
- **THEN** 页面不提供展示或复制入口，仅展示拨号地址、版本与非敏感 profile 摘要

#### Scenario: 节点资源摘要

- **WHEN** 某节点在最近的探活中上报了系统资源摘要
- **THEN** 节点列表或详情展示其 CPU、内存、磁盘与运行时长等摘要信息
