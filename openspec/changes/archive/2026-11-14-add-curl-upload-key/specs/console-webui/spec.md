# Spec Delta

## MODIFIED Requirements

### Requirement: 节点管理按台账展示五类节点

节点管理 MUST 以 master 的 worker 台账为唯一数据源，并把节点归为五类呈现：监听器节点（kind=http）、NC 节点（kind=nc）、终端节点（kind=pty）、文件管理节点（kind=file）、代理节点（kind=proxy）；监听器节点类别当前只包含 http 协议，MUST NOT 把 kind=nc 并入监听器节点；各类别 MUST 以规范标识（`http/v1`、`nc/v1`、`pty/v1`、`file/v2`、`proxy/v1`）区分协议实现。列表 MUST 展示节点名、拨号地址、类别、规范标识/版本、在线状态、最后在线时间、备注，以及节点上报的资源摘要（若存在）；在线状态 MUST 以台账的失败原因为空判定。列表与详情 MUST NOT 展示节点证书指纹。监听器节点详情 SHOULD 只读展示 profile 摘要（scheme/mount_prefix/encoding/sleep/jitter/max_retry/TLS/pin/UA）；页面 MUST NOT 展示、复制或请求节点的接入密钥、beacon salt、RSA 私钥或会话密钥，MUST NOT 提供修改已添加节点地址、密钥或 profile 的编辑入口。nc 节点的详情 SHOULD 展示其反弹监听端口；proxy 节点的详情 SHOULD 展示数据面地址、隧道路由、转发绑定地址、对外展示主机与端口区间。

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

#### Scenario: 列表不展示节点证书指纹

- **WHEN** 操作员查看节点列表或某个节点的详情
- **THEN** 页面 MUST NOT 出现节点证书指纹相关的列、条目或文案
- **AND** 监听器节点 profile 摘要中的 pin 仍可展示（它是后门控制面的 SPKI 固定值，不是节点证书指纹）

#### Scenario: 查看接入密钥

- **WHEN** 操作员尝试在节点列表或详情中查找接入密钥、beacon salt、RSA 私钥或会话密钥
- **THEN** 页面不提供展示或复制入口，仅展示拨号地址、版本与非敏感 profile 摘要

#### Scenario: 节点资源摘要

- **WHEN** 某节点在最近的探活中上报了系统资源摘要
- **THEN** 节点列表或详情展示其 CPU、内存、磁盘与运行时长等摘要信息

## ADDED Requirements

### Requirement: 文件管理提供 curl 临时上传凭证面板

文件管理页 MUST 提供 curl 临时上传凭证面板：操作员先选择文件节点，再申请一把一次性的上传凭证，页面 MUST 展示该节点上现存凭证的标识、申请人、创建时间、剩余有效期与状态，并提供撤销入口。申请入口 MUST 仅对持有文件管理操作权限的操作员开放。凭证本体 MUST 只在申请成功的那一次响应中展示，页面 MUST 提供可直接复制给目标机的 curl 命令；关闭该展示后 MUST NOT 能从列表再次读到凭证本体，列表 MUST NOT 提供凭证本体的展示或复制入口。页面 MUST NOT 把凭证本体写入任何本地存储、浏览器日志或控制台输出。

节点版本过低不支持该能力时，页面 MUST 给出可读提示（提示升级该文件节点并执行一次探活以刷新规范标识），MUST NOT 展示申请入口以外的失败堆栈。回传文件列表 MUST NOT 因来源不同而区分展示，curl 上传产生的文件与被控端回传的文件在列表中同构，均可下载、删除与投递到其它主机。

#### Scenario: 申请临时上传凭证

- **WHEN** 持有文件管理操作权限的操作员在文件管理页为一个文件节点申请上传凭证
- **THEN** 页面展示该次响应中的凭证本体与可直接执行的 curl 命令，并提供复制入口
- **AND** 页面把该凭证登记进列表，列表项显示标识、申请人、创建时间、剩余有效期与状态

#### Scenario: 列表不展示凭证本体

- **WHEN** 操作员查看该文件节点的凭证列表
- **THEN** 列表只展示标识、申请人、创建时间、剩余有效期与状态
- **AND** 页面不提供从列表重新读取凭证本体的入口

#### Scenario: 撤销凭证

- **WHEN** 操作员对列表中一把尚未使用的凭证执行撤销
- **THEN** 该凭证立即不可用，列表中其状态更新为已撤销

#### Scenario: 无操作权限时不展示申请入口

- **WHEN** 操作员不具备文件管理操作权限
- **THEN** 页面不展示申请上传凭证的入口，或展示权限不足的失败提示
