# Spec Delta

## MODIFIED Requirements

### Requirement: 节点添加、探活与移除

节点管理 MUST 通过 IP、端口、16 位接入密钥与可选备注添加节点，并由 master 自动发现节点类型与名称；页面 MUST 校验密钥为 16 位、端口为 1–65535；添加节点 MUST NOT 要求操作员填写或提供节点证书指纹等额外信任材料；添加、探活与移除失败时 MUST 展示 master 返回的可读原因；移除 MUST 先经操作员确认，且只对具备管理员权限的会话开放。

#### Scenario: 添加节点

- **WHEN** 操作员填写 IP、端口、16 位密钥与备注后提交
- **THEN** 页面调用添加接口，成功后刷新台账并显示新节点

#### Scenario: 密钥格式非法

- **WHEN** 操作员提交的接入密钥不是 16 位
- **THEN** 页面在提交前阻止请求并提示密钥必须为 16 位

#### Scenario: 添加节点无需证书指纹

- **WHEN** 操作员打开添加节点表单
- **THEN** 表单 MUST 只包含 IP、gRPC 端口、16 位接入密钥与可选备注
- **AND** MUST NOT 出现证书指纹输入框或与之相关的填写提示

#### Scenario: 按需探活

- **WHEN** 操作员点击某节点的测试按钮
- **THEN** 页面请求探活接口，展示可达状态、版本与节点自述的附加状态

#### Scenario: 移除节点

- **WHEN** 具备管理员权限的操作员确认移除某个节点
- **THEN** 页面调用移除接口并在成功后刷新台账

### Requirement: 节点管理按台账展示五类节点

节点管理 MUST 以 master 的 worker 台账为唯一数据源，并把节点归为五类呈现：监听器节点（kind=http）、NC 节点（kind=nc）、终端节点（kind=pty）、文件管理节点（kind=file）、代理节点（kind=proxy）；监听器节点类别当前只包含 http 协议，MUST NOT 把 kind=nc 并入监听器节点；各类别 MUST 以规范标识（`http/v1`、`nc/v1`、`pty/v1`、`file/v1`、`proxy/v1`）区分协议实现。列表 MUST 展示节点名、拨号地址、类别、规范标识/版本、在线状态、最后在线时间、备注，以及节点上报的资源摘要（若存在）；在线状态 MUST 以台账的失败原因为空判定。列表与详情 MUST NOT 展示节点证书指纹。监听器节点详情 SHOULD 只读展示 profile 摘要（scheme/mount_prefix/encoding/sleep/jitter/max_retry/TLS/pin/UA）；页面 MUST NOT 展示、复制或请求节点的接入密钥、beacon salt、RSA 私钥或会话密钥，MUST NOT 提供修改已添加节点地址、密钥或 profile 的编辑入口。nc 节点的详情 SHOULD 展示其反弹监听端口；proxy 节点的详情 SHOULD 展示数据面地址、隧道路由、转发绑定地址、对外展示主机与端口区间。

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
