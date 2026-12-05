# Spec Delta

## MODIFIED Requirements

### Requirement: 版本演进按规范标识路由

proto 包名 MUST 固定为 vb，服务名 MUST NOT 带版本号；worker 的规范标识（如 http/v1、pty/v1、file/v2、nc/v1、proxy/v1）MUST 在 master 添加节点时通过状态查询获得并落库，master MUST 据此选择服务实现。非破坏性演进 MUST 直接新增方法或字段；破坏性演进 MUST 新增并行服务并按规范标识路由，旧规范 MUST 保留过渡期后方下线。

规范标识的提升 MUST 区分两种情形：当服务接口与线上协议未变、仅因 master 新增依赖新 worker RPC 的内置操作而需要区分能力清单版本时（例如 file 节点由 `file/v1` 提升为 `file/v2`），master MUST 继续按节点类型选择服务接口，MUST NOT 因此中断对已添加节点与旧版本节点的调用，该提升 MUST NOT 被视为需要并行服务的破坏性演进；master MUST 以节点自述的规范标识判定该节点支持哪些内置操作，自述标识与内置缺省不一致时以自述为准。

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

### Requirement: worker 状态查询返回节点身份与公开端点信息

worker 的 GetStatus MUST 返回节点名称、类型、规范标识、版本与 `meta_json`。`meta_json` MUST 为 JSON 文本：http 节点包含 `public_addr`、6 条控制面路由与 `profile` 摘要（name/scheme/mount_prefix/encoding/sleep_seconds/jitter_percent/max_retry/tls_enabled/pin_sha256/user_agent）；file 节点包含 `api_addr`、`public_addr_api`、`public_addr_beacon` 与 7 条数据面路由；pty 节点包含 `public_addr` 与 `route_path`；nc 节点包含 `public_addr`、`route_path` 与 `shell_ports`；proxy 节点包含 `public_addr`、`route_path`、`forward_bind`、`forward_public_host`、`port_min` 与 `port_max`。`profile` 摘要 MUST NOT 包含 beacon salt、RSA 私钥、部署密钥或任何会话凭证。master MUST 仅依赖该应答完成添加节点时的类型与公开端点发现。

#### Scenario: 添加 http 节点时取得公开端点

- **WHEN** master 向 http_bind_worker 请求 GetStatus
- **THEN** 应答包含节点名、`http` 类型、`http/v1` 规范标识、版本，以及含 public_addr、6 条 routes 与 profile 摘要的 meta_json
- **AND** master 把该 meta_json 原样写入台账，后续生成后门时据此取回连地址与路由

#### Scenario: profile 摘要不含密钥材料

- **WHEN** master 读取 http 节点的 meta_json.profile
- **THEN** 摘要 MUST 只包含名称、scheme、前缀、编码、调度参数、TLS 开关、pin 与 UA 等非敏感字段
- **AND** MUST NOT 出现 beacon salt、RSA 私钥、部署密钥或会话密钥

#### Scenario: 添加 file 节点时取得公开端点

- **WHEN** master 向 fileworker 请求 GetStatus
- **THEN** 应答包含节点名、`file` 类型、`file/v2` 规范标识、版本，以及含 api_addr、public_addr_api、public_addr_beacon 与 7 条 routes 的 meta_json
- **AND** master 把该 meta_json 原样写入台账，后续文件直传编排从台账读取数据面地址与路由

#### Scenario: ws 骨架返回空端点对象

- **WHEN** master 向已删除的 ws 骨架服务请求 GetStatus（仅历史兼容路径）
- **THEN** 该服务已不存在，master 不再对 ws 类型发起调用
- **AND** pty 与 nc 节点分别返回完整的终端端点 meta_json，不再有空端点对象

#### Scenario: 添加 pty 节点时取得终端端点

- **WHEN** master 向 pty_worker 请求 GetStatus
- **THEN** 应答包含节点名、`pty` 类型、`pty/v1` 规范标识、版本，以及含 public_addr 与 route_path 的 meta_json
- **AND** master 把该 meta_json 原样写入台账，后续超级终端编排从台账读取终端端点地址

#### Scenario: 添加 nc 节点时取得终端端点与反弹端口

- **WHEN** master 向 nc_worker 请求 GetStatus
- **THEN** 应答包含节点名、`nc` 类型、`nc/v1` 规范标识、版本，以及含 public_addr、route_path 与 shell_ports 的 meta_json
- **AND** master 把该 meta_json 原样写入台账，后续 NC 终端编排从台账读取终端端点地址，节点详情展示反弹监听端口

#### Scenario: 添加 proxy 节点时取得转发端点

- **WHEN** master 向 proxy_worker 请求 GetStatus
- **THEN** 应答包含节点名、`proxy` 类型、`proxy/v1` 规范标识、版本，以及含 public_addr、route_path、forward_bind、forward_public_host、port_min 与 port_max 的 meta_json
- **AND** master 把该 meta_json 原样写入台账，后续代理转发编排从台账读取隧道地址与端口区间

## ADDED Requirements

### Requirement: FileWorkerService 承载临时上传凭证的签发、列举与撤销

FileWorkerService MUST 新增 `GrantCurlUpload`、`ListCurlUploads`、`RevokeCurlUpload` 三个方法，且 MUST NOT 改动任何既有方法的字段号与语义。签发方法 MUST 接受调用方身份、有效期与调用方能力清单（以及是否按清单判定的标记），MUST 独立复核后返回凭证本体、凭证标识、数据面上传地址与过期时间；列举方法 MUST 只返回凭证标识、申请人、创建时间、过期时间与状态，MUST NOT 返回凭证本体；撤销方法 MUST 按凭证标识撤销一把尚未使用的凭证。旧版本文件节点 MUST 对这三个方法返回未实现。

#### Scenario: 签发临时上传凭证

- **WHEN** master 向 file 节点调用签发方法并附上调用方能力清单
- **THEN** 文件节点独立复核通过后返回凭证本体、凭证标识、数据面上传地址与过期时间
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

### Requirement: 文件节点数据面提供临时上传端点

数据面上的临时上传端点 MUST 为 `/api/v1/curl/<curl_route>`：`<curl_route>` MUST 由文件节点独立的随机配置项派生，MUST NOT 取自写入后门配置的路由前缀，MUST NOT 占用数据面路由数组的任何一个下标，MUST NOT 出现在任何后门产物中。端点 MUST 接受 `POST` 与 `PUT` 的裸请求体与 `multipart/form-data` 请求体，并 MUST 从查询参数 `key` 或请求头 `X-VB-Curl-Key` 中取出凭证。端点自身产生的错误 MUST 以可解析的结构化响应返回，MUST NOT 退化为与路径错误无法区分的伪装页面；数据面上未匹配的路径 MUST 仍表现为普通页面。

#### Scenario: 目标机用 curl 上传文件

- **WHEN** 目标机凭有效凭证向数据面上传端点提交文件内容
- **THEN** 文件节点直接接收并落盘，master 进程不接收该文件的任何字节
- **AND** 响应中包含对象 key、展示文件名与大小，不包含凭证本体

#### Scenario: 凭证无效时返回可解析错误

- **WHEN** 上传请求携带的凭证无效、已过期或已被撤销
- **THEN** 文件节点返回结构化的鉴权失败响应，不创建任何对象
- **AND** 该响应与「路径写错」的伪装页面在外观上可区分

#### Scenario: 路径写错仍表现为普通页面

- **WHEN** 请求命中数据面上未匹配的路径
- **THEN** 文件节点返回伪装页面，MUST NOT 暴露上传端点的存在
