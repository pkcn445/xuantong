# Spec Delta

## ADDED Requirements

### Requirement: 文件节点授权接口返回统一凭据

FileWorkerService 的直传授权、操作员授权与临时上传授权三个接口 MUST 返回同一种凭据：32 位十六进制字符串（解码后 16 字节），由文件节点铸造并只存在于文件节点内存。三个接口的响应字段 MUST 统一命名为「凭据」语义，MUST NOT 再以「token」或「key」命名。被控端方向的凭据 MUST 同时充当该次数据面会话的加密密钥。凭据本体 MUST NOT 出现在列举类接口的返回中。

#### Scenario: 三类授权返回同形态凭据

- **WHEN** master 分别调用直传授权、操作员授权与临时上传授权三个接口
- **THEN** 三者返回的凭据 MUST 同为 32 位十六进制字符串
- **AND** 被控端方向的凭据 MUST 可直接用作该次数据面会话的加密密钥

#### Scenario: 列举不返回凭据本体

- **WHEN** master 列举某文件节点上存活的临时上传凭据
- **THEN** 返回的每一项只含凭据标识、申请人、创建时间、过期时间与状态
- **AND** 返回内容中 MUST NOT 出现凭据本体

## MODIFIED Requirements

### Requirement: 版本演进按规范标识路由

proto 包名 MUST 固定为 vb，服务名 MUST NOT 带版本号；worker 的规范标识（如 http/v1、pty/v1、file/v3、nc/v1、proxy/v1）MUST 在 master 添加节点时通过状态查询获得并落库，master MUST 据此选择服务实现。非破坏性演进 MUST 直接新增方法或字段；破坏性演进 MUST 新增并行服务并按规范标识路由，旧规范 MUST 保留过渡期后方下线。

规范标识的提升 MUST 区分两种情形：当服务接口与线上协议未变、仅因 master 新增依赖新 worker RPC 的内置操作而需要区分能力清单版本时，master MUST 继续按节点类型选择服务接口，MUST NOT 因此中断对已添加节点与旧版本节点的调用，该提升 MUST NOT 被视为需要并行服务的破坏性演进；master MUST 以节点自述的规范标识判定该节点支持哪些内置操作，自述标识与内置缺省不一致时以自述为准。当内置操作依赖**节点侧的线上行为**而非 RPC 接口本身时，规范标识的提升即为破坏性变更，master MUST 按台账中的自述标识识别旧节点并对该内置操作给出可读失败，MUST NOT 静默发起必然失败的调用。

监听器节点的规范标识 MUST 承载其**协议身份**：内置 HTTP 监听器上报 `http/v1`，其它协议的监听器 MUST 上报各自的协议标识（如 `tcp/v1`）。master MUST NOT 依据规范标识推断监听器与后门的交互方式，MUST NOT 因协议标识不同于内置缺省而拒绝该节点或中断对其调用。

#### Scenario: 规范标识上报与并行服务并存

- **WHEN** master 添加某节点时，其状态应答中的规范标识为 http/v1
- **THEN** master 台账中记录该标识并透出给控制台，当前实现按发现到的节点类型选定对应的服务实现
- **AND** 未来引入破坏性变更的并行服务
- **THEN** 添加时上报旧标识的 worker 仍可使用旧规范的服务，形成并存过渡期

#### Scenario: 代理节点上报 proxy/v1

- **WHEN** master 添加 proxy_worker
- **THEN** 状态应答自述规范标识 `proxy/v1`，master 按 `proxy` 类型调用 ProxyWorkerService
- **AND** 该标识不改变已添加节点按类型路由的行为

#### Scenario: 文件节点规范标识提升不中断调用

- **WHEN** 台账中存有自述 `file/v1` 的旧文件节点，而 master 内置的文件类型缺省标识已提升为 `file/v2`
- **THEN** master 仍按 `file` 类型调用该节点的 FileWorkerService，调用不受影响
- **AND** 该节点被判定为不支持新版本才提供的内置操作，对应工具不出现

#### Scenario: 依赖线上行为的标识提升被识别

- **WHEN** 台账中存有自述 `file/v2` 的旧文件节点，而 master 内置的文件类型缺省标识已提升为 `file/v3`
- **THEN** master MUST 把该节点判定为不支持凭据握手的数据面操作
- **AND** MUST 在编排该操作前给出可读的版本不匹配错误，MUST NOT 发起必然失败的调用

#### Scenario: 监听器节点自声明协议标识

- **WHEN** 操作员添加一个自述 `spec=tcp/v1` 的监听器节点
- **THEN** master 按监听器节点类别调用其 ListenerWorkerService，调用不受协议标识影响
- **AND** 该节点的协议标识在台账与节点详情中可见，供操作员区分同类的不同协议实现

### Requirement: worker 状态应答声明节点能力特征

节点的 `meta_json` MUST 支持 `features` 字符串数组作为能力特征声明;监听器节点的载荷编译能力以 `builder_v1` 标识,文件节点的凭据握手能力以 `cred_handshake_v1` 标识,终端节点的数据面会话密钥能力以 `dp_key_v1` 标识。`features` 属 additive 字段,旧 master MUST 能安全忽略未知取值。master MUST 把 `features` 随 meta_json 原样落台账并在节点列表接口中透出,前端与 MCP 执行器 MUST 以台账中的声明作为能力判据;未声明时 MUST NOT 触发对应操作并给出未升级提示。

#### Scenario: 声明随台账流转

- **WHEN** 添加或探活一个上报 features 的节点
- **THEN** 台账 meta_json 保存 features,节点列表接口透出
- **AND** 未重新探活前升级节点不会让声明自动出现

#### Scenario: 未声明即 fail-closed

- **WHEN** 操作员或 MCP 对未声明 builder_v1 的节点发起载荷编译
- **THEN** 控制台不展示编译徽标、MCP 执行器返回未升级失败
- **AND** 不产生对节点的无效 RPC 或台账污染

#### Scenario: 数据面会话密钥能力声明

- **WHEN** 支持凭据握手的文件节点应答节点状态
- **THEN** 其 meta_json 的 features MUST 含 cred_handshake_v1
- **AND** 不支持的旧文件节点 MUST NOT 携带该标识

#### Scenario: 终端节点会话密钥能力声明

- **WHEN** 支持数据面会话密钥的终端节点应答节点状态
- **THEN** 其 meta_json 的 features MUST 含 dp_key_v1
- **AND** 该标识 MUST NOT 被解释为文件面的凭据握手能力

### Requirement: FileWorkerService 承载临时上传凭证的签发、列举与撤销

FileWorkerService MUST 提供 `GrantCurlUpload`、`ListCurlUploads`、`RevokeCurlUpload` 三个方法，且 MUST NOT 改动任何既有方法的字段号与语义。签发方法 MUST 接受调用方身份、有效期与调用方能力清单（以及是否按清单判定的标记），MUST 独立复核后返回凭据本体、凭据标识、数据面上传地址与过期时间；列举方法 MUST 只返回凭证标识、申请人、创建时间、过期时间与状态，MUST NOT 返回凭证本体；撤销方法 MUST 按凭证标识撤销一把尚未使用的凭证。旧版本文件节点 MUST 对这三个方法返回未实现。

#### Scenario: 签发临时上传凭证

- **WHEN** master 向 file 节点调用签发方法并附上调用方能力清单
- **THEN** 文件节点独立复核通过后返回凭据本体、凭证标识、数据面上传地址与过期时间
- **AND** 上传地址指向数据面路径 `/api/v1/curl/<curl_route>`，其中 `curl_route` 与后门路由前缀无关

#### Scenario: 列举不返回凭证本体

- **WHEN** master 向 file 节点调用列举方法
- **THEN** 返回的每一项只含凭证标识、申请人、创建时间、过期时间与状态
- **AND** 返回内容中 MUST NOT 出现凭证本体

#### Scenario: 撤销临时上传凭证

- **WHEN** master 按凭证标识调用撤销方法
- **THEN** 该凭证立即不可用，后续凭它发起的上传被拒绝
- **AND** 其它凭证不受影响

#### Scenario: 旧文件节点返回未实现

- **WHEN** master 向尚未支持该能力的文件节点调用签发方法
- **THEN** 该调用返回未实现，master 转换为可读的文件节点版本过低提示
- **AND** 已添加的旧节点仍可被正常调用与探活

## REMOVED Requirements

### Requirement: 主机信息增加数据面密钥就绪状态字段

**Reason**: 该字段用于表达「后门是否已持有由部署级秘密派生的主机级数据面密钥」，随 `dp_secret` 共享秘密一并取消。新的文件面密钥由数据面握手现场签发，不存在需要跨任务跟踪的「就绪」状态。

**Migration**: `HostInfoMsg` 的该字段号改为保留（不重用），http_bind_worker 不再落库与透出该状态，master 与控制台不再展示该状态。主机能力改由 `caps` 中的 `file_cred_v1` 表达。
