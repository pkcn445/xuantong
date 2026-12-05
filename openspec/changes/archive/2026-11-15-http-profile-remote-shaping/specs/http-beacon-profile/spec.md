# Spec Delta

## ADDED Requirements

### Requirement: 塑形配置存在可下发子集与影响分类

profile MUST 划分出可经 RPC 下发的字段子集;`tls.*`、`crypto.rsa_key_file/rsa_bits/beacon_salt` 与密钥/容量配置 MUST NOT 进入下发面,worker MUST 在应用下发时保留这些字段的本地值并忽略入参中的同名字段。每个可下发字段 MUST 归入且仅归入一个影响分类:listener(立即生效)、compile(仅新载荷生效)、remount(重建路由挂载,存量兼容)、wire_break(存量载荷失联)。分类判定 MUST 以 `pkg/beaconprofile` 的共享实现为单一来源,master 与 worker 不得各自维护。

#### Scenario: 不可下发字段被忽略

- **WHEN** SetProfile 的入参 JSON 携带 tls 或 beacon_salt 字段
- **THEN** worker MUST 保留本地配置中的对应值
- **AND** 应答回显的生效配置 MUST 不含密钥材料

#### Scenario: 分类单一来源

- **WHEN** master 在下发前向操作员提示某字段的变更影响
- **THEN** 提示 MUST 来自与 worker 判定相同的共享分类实现
- **AND** 两端对同一字段分类不一致时以共享实现为准并视为缺陷

### Requirement: 监听器声明配置下发能力

支持塑形配置远程下发的 http 节点 MUST 在 GetStatus 的 `meta_json` 中携带 `features` 数组且包含 `profile_push`;不支持的下发面的旧节点 `meta_json` MUST NOT 携带该值。`features` 随添加与探活写入台账,前端 MUST 据此决定是否展示塑形编辑入口。能力声明 MUST NOT 提升规范标识,`http/v1` 保持不变。

#### Scenario: 新节点声明能力

- **WHEN** 支持配置下发的 http 节点应答 GetStatus
- **THEN** meta_json 的 features 含 profile_push
- **AND** master 台账在添加或探活后保存该声明

#### Scenario: 旧节点无声明

- **WHEN** 旧版本 http 节点应答 GetStatus
- **THEN** meta_json 不含 features 或不含 profile_push
- **AND** 前端对这类节点只展示只读摘要与未升级提示

### Requirement: 塑形配置支持远程读取

http 节点 MUST 提供可选方法 `GetProfile`,返回可下发子集的完整 JSON、schema 版本标识(`profile_version`)与校验结果;应答 MUST NOT 包含密钥材料。旧节点对本方法回 `UNIMPLEMENTED`,master MUST 按既有可选能力降级语义处理,不写台账离线原因。

#### Scenario: 读取可下发子集

- **WHEN** master 对声明 profile_push 的节点调用 GetProfile
- **THEN** 应答包含可下发子集全文与 profile_version
- **AND** 不含 beacon salt、RSA 私钥、部署密钥或会话密钥

#### Scenario: 旧节点降级

- **WHEN** 对未实现该方法的节点调用 GetProfile 得到 UNIMPLEMENTED
- **THEN** master 返回可读的「节点未升级」失败
- **AND** 台账离线原因与节点在线状态不被改变

### Requirement: 塑形配置支持远程下发并热应用

http 节点 MUST 提供可选方法 `SetProfile`:入参为可下发子集整份 JSON 与 `confirm_break` 标志。worker MUST 依次执行校验、与当前值对比分类、落盘、内存热应用;校验或落盘失败 MUST 整体拒绝且不改变任何状态。变更命中 wire_break 分类而未携带 `confirm_break=true` 时 MUST 拒绝并列出变更字段。成功时 MUST 回显生效配置全文与各分类的变更字段清单(impact)。

#### Scenario: 监听器侧字段热生效

- **WHEN** SetProfile 仅变更 response.headers 等监听器侧字段
- **THEN** worker 落盘并立即按新值应答后续请求
- **AND** 应答 impact 清单把变更字段归入 listener

#### Scenario: wire_break 未确认被拒

- **WHEN** 变更 envelope 或 encoding 等对称字段且 confirm_break 为 false
- **THEN** worker 拒绝并回列变更字段与失联后果
- **AND** 本地配置与内存状态均不变

#### Scenario: 确认后重挂载并回推恢复

- **WHEN** 操作员确认后重发,worker 应用挂载前缀变更
- **THEN** 控制面按新前缀原子重挂载,新载荷按新前缀编译
- **AND** 回推旧值后存量载荷恢复通信(路由值不变)

#### Scenario: 先落盘再应用

- **WHEN** 落盘失败
- **THEN** worker 返回可读失败且内存中的 profile 保持旧值
- **AND** 不发生「文件是新值、内存是旧值」的分裂

### Requirement: 控制面路由支持 URI 后缀池形状化

profile 的 `shapes` 段 MUST 为各控制面路由声明 URI 后缀池(`suffixes`);新载荷每次请求 MUST 从池中随机选形追加在路由值之后。监听器 MUST 对每条控制面路由同时挂载 exact 与通配两种路径,存量无后缀载荷 MUST 照常命中。后缀 MUST 满足字符集与长度约束(限 `[A-Za-z0-9._~/-]`、禁 `..`、单条 ≤64 字符、每池 ≤8 条),路由值本身 MUST NOT 被重生成或改写。

#### Scenario: 新载荷带后缀上线

- **WHEN** profile 为心跳路由配置后缀池且生成新载荷
- **THEN** 后门请求路径形如 `<挂载前缀>/<路由值>/<随机后缀>`
- **AND** 监听器按该路由的正常信封校验处理并返回任务

#### Scenario: 存量载荷不受影响

- **WHEN** 同一监听器上存量载荷继续请求无后缀的 exact 路径
- **THEN** 请求照常命中并完成加解密往返
- **AND** 后缀池配置变更不需要重新生成路由

### Requirement: 请求与响应支持伪装扩展字段

profile MUST 支持请求侧(`transport.extra_fields`)与响应侧(`response.extra_fields`)伪装字段:请求侧由后门合成进请求体并编译期固化;响应侧由监听器合并进信封。双方 MUST 按字段名解析、忽略未知字段,伪装字段 MUST NOT 影响既有信封字段与加解密封载,伪装字段名 MUST 与信封字段名互斥。

#### Scenario: 响应伪装字段热改

- **WHEN** SetProfile 仅变更 response.extra_fields
- **THEN** 监听器立即在新应答中携带伪装字段
- **AND** 存量后门按字段名解析信封不受影响

#### Scenario: 请求伪装字段进新载荷

- **WHEN** 配置 transport.extra_fields 后生成载荷
- **THEN** 新后门的请求体携带伪装字段
- **AND** 监听器解析既有信封字段时忽略伪装字段

### Requirement: 心跳事务支持 GET 化

profile 的 `shapes.heartbeat` MUST 支持把心跳事务(路由下标 1)改为 GET:上行密封数据放 query 参数(字段名 `query_field`,缺省 `q`),下行任务仍在响应体。监听器 MUST 对心跳路由同时挂载 GET 与 POST。后门 MUST 在上行密封数据超过 1500 字节时回落 POST。握手、结果回报与进程回报路由 MUST NOT 提供 GET 形态。该开关缺省 MUST 为关闭。

#### Scenario: GET 心跳往返

- **WHEN** method_get 开启且新载荷心跳数据未超限
- **THEN** 后门以 GET 携 query 参数请求心跳路由并从响应体取任务
- **AND** 监听器对同一会话的 GET 与 POST 心跳等价处理

#### Scenario: 超长回落

- **WHEN** 心跳上行密封数据超过 1500 字节
- **THEN** 后门 MUST 改以 POST 形态发送
- **AND** 监听器照常处理,不视为协议错误
