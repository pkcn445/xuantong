# http-beacon-profile Specification

## Purpose

定义 http_bind_worker 的可塑形 HTTP 控制面 profile：配置来源与校验、线上请求形态、原生 HTTPS 与证书固定，以及编译期写入后门模板的方式。

## Requirements

### Requirement: profile 配置并入 worker 本地配置

http_bind_worker 的本地配置 MUST 包含顶层 `profile` 对象，MUST NOT 依赖独立 profile 文件。缺省值 MUST 在配置加载时补齐并回写；`profile.scheduler.sleep_seconds` MUST 与旧 `sleep_time` 双向同步，冲突时 profile 优先。非法 profile MUST 使启动或生成明确失败，MUST NOT 静默收敛。

#### Scenario: 旧配置自动回填 profile

- **WHEN** 已有的 `http_bind_worker.json` 不含 `profile`
- **THEN** worker 启动后 MUST 在文件中写入完整 profile 默认值
- **AND** 原有路由、密钥、公开地址与数据面配置 MUST 保持不变

#### Scenario: 非法 profile 拒绝启动

- **WHEN** profile 的 mount prefix、method、信封字段、编码、状态码、TLS、RSA 或调度参数不满足约束
- **THEN** worker MUST 拒绝启动或拒绝生成并给出可定位的错误
- **AND** MUST NOT 静默改写为合法值后继续

#### Scenario: sleep 两个来源同步

- **WHEN** profile.scheduler.sleep_seconds 与旧 `sleep_time` 不一致
- **THEN** profile 的值 MUST 生效，旧字段 MUST 被回写为同一值
- **AND** 后续读取 MUST 只得到一个事实来源

### Requirement: profile 驱动控制面线上形态

控制面 MUST 按 profile 使用 mount prefix、method、User-Agent、静态请求头、请求/响应信封字段名、编码、随机 padding、响应状态码与响应头。Beacon 与服务端 MUST 使用同一份 profile；控制面 MUST NOT 再使用 PHPSESSION Cookie、固定 `{username,image}` 信封或共享密钥 AES-CBC。

#### Scenario: 自定义挂载前缀与请求头

- **WHEN** profile 将 mount prefix 设为 `/assets/v2` 并配置自定义 User-Agent 与请求头
- **THEN** 新载荷 MUST 只向该前缀下的 6 条随机路由发起请求
- **AND** 请求 MUST 携带配置的 User-Agent 与静态请求头

#### Scenario: 编码与 padding 往返

- **WHEN** profile 选择 base64url 或 hex 编码并设置 padding.max_bytes
- **THEN** Beacon 与服务端 MUST 能完成载荷编码/解码与 padding 剥离
- **AND** 篡改后的载荷 MUST 被拒绝且不产生任务内容

#### Scenario: 旧控制面格式被拒绝

- **WHEN** 请求仍携带 PHPSESSION 或旧 `{username,image}` 信封
- **THEN** 服务端 MUST 返回 profile 定义的错误状态且 MUST NOT 下发任务
- **AND** 不得回退到旧协议解析

### Requirement: 原生 HTTPS 与 SPKI pinning

`profile.tls.enabled=true` 时控制面 MUST 在同一监听地址启用 TLS。证书 MUST 来自 profile 指定的 cert/key 文件，或在未指定时复用 `pbrpc.EnsureCerts` 生成的自签证书。服务端 MUST 计算叶证书 SPKI SHA-256 并写入生成载荷；Beacon MUST 校验服务端证书的 SPKI pin，不匹配时 MUST 拒绝连接。TLS MUST NOT 改变数据面地址或路径。

#### Scenario: HTTPS 监听与 pin 校验

- **WHEN** profile 启用 TLS 且证书 SPKI pin 被写入载荷
- **THEN** Beacon MUST 通过 HTTPS 完成握手并校验 pin
- **AND** 服务端 MUST 在 profile 指定的同一监听地址提供服务

#### Scenario: pin 不匹配

- **WHEN** 服务端证书被替换，SPKI 与载荷中的 pin 不一致
- **THEN** Beacon MUST 拒绝连接，MUST NOT 发送主机信息或任务结果

#### Scenario: 默认仍为 HTTP

- **WHEN** profile.tls.enabled=false
- **THEN** 控制面 MUST 使用明文 HTTP，且 MUST NOT 要求证书文件存在

### Requirement: profile 在编译期写入后门配置

Builder MUST 在编译期把 profile、RSA 公钥、beacon salt 与 TLS pin 写入后门配置。所有写入 Go 源码的字符串 MUST 使用安全转义。四棵 Go 模板树 MUST 保持 profile、加密与控制面共享文件一致；C stager MUST NOT 读取或应用控制面 profile，其载荷拉取 MUST 只使用 fileworker 数据面的 RAPI[5] 路由，MUST NOT 依赖任何固定路径回退。

#### Scenario: 生成配置安全转义

- **WHEN** profile 的 User-Agent 或请求头包含引号、反斜杠或换行
- **THEN** 生成的 `config/conf.go` MUST 仍是合法 Go 源码
- **AND** 编译 MUST 不因字符串注入失败

#### Scenario: 四棵模板树一致

- **WHEN** 比较 Linux、Windows、ShellCode/Linux、ShellCode/Windows 四棵树
- **THEN** 新增的 profile/加密共享文件 MUST 按约定逐字节一致
- **AND** profile 配置字段与默认值 MUST 保持同形

#### Scenario: C stager 不应用控制面 profile

- **WHEN** 控制面 profile 启用 TLS 或自定义前缀
- **THEN** C stager 生成 MUST 仍使用 fileworker 数据面地址与 RAPI[5] 路由
- **AND** MUST NOT 把控制面 profile 写入 C 源码
- **AND** MUST NOT 内置任何固定路径的载荷拉取回退

### Requirement: --init 不生成控制面密钥材料

http_bind_worker 的 `--init` MUST 只生成或补齐配置与 `key.txt` 后退出；MUST NOT 生成 RSA 私钥、TLS 证书或 beacon salt，MUST NOT 监听端口。RSA 私钥、TLS 证书与 beacon salt MUST 在正常启动时生成或加载并持久化。

#### Scenario: 离线引导后无密钥材料

- **WHEN** 操作员执行 `http_bind_worker --init`
- **THEN** 进程 MUST 退出且不监听端口
- **AND** cert_dir 下 MUST NOT 新增 RSA 私钥或监听器 TLS 证书

#### Scenario: 正常启动生成材料

- **WHEN** worker 正常启动且 profile 缺少 beacon salt 或 RSA 私钥
- **THEN** worker MUST 生成并持久化这些材料
- **AND** 后续生成的后门 MUST 能使用对应公钥与 salt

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

- **WHEN** 部署者在本地配置里变更 response.extra_fields 并重启监听器
- **THEN** 监听器在新应答中携带伪装字段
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

### Requirement: 塑形配置变更在重启后生效并在启动时告警

塑形配置 MUST 存放在监听器自己的本地配置里（内置 HTTP 监听器为 `http_bind_worker.json` 的顶层 `profile` 段）,由部署者自行编辑;节点 MUST 在**重启后**按当前配置装配控制面路由、编译期 profile 与运行时策略,MUST NOT 接受任何运行期的远程塑形改写。

节点 MUST 在启动时把当前 profile 与上次生效的快照（本地配置里的 `profile_applied` 段）比对,并按 `pkg/beaconprofile` 的共享分类实现判定影响;命中 `wire_break` 分类（挂载前缀、请求方法、编码、信封字段名、响应状态码、身份头、padding 上限）时 MUST 在系统日志中列出变更字段并点明「存量载荷会失联,需重新生成并部署载荷」。快照 MUST 在启动后更新为本次生效值,使得同一份配置再次重启不重复告警。

#### Scenario: 改配置后重启生效

- **WHEN** 部署者修改本地配置的 profile 段并重启监听器
- **THEN** 控制面按新配置提供服务（挂载前缀、路由形状、信封字段名等随重启生效）
- **AND** master 侧不存在任何塑形改写通道,控制台与 MCP 均无塑形入口

#### Scenario: 对称字段变更告警

- **WHEN** 本次生效的 profile 与上次快照相比变更了 wire_break 分类的字段
- **THEN** 节点 MUST 在系统日志中列出变更字段并说明存量载荷会失联、需重新生成并部署载荷
- **AND** MUST NOT 静默生效而不留痕

#### Scenario: 首次启动不告警

- **WHEN** 节点首次启动、本地配置里还没有上次生效的快照
- **THEN** 节点 MUST 跳过比对并记录一次快照
- **AND** MUST NOT 报出失联告警

#### Scenario: 失联后的恢复

- **WHEN** 部署者把 profile 改回旧值并重启监听器
- **THEN** 存量载荷按原形态重新连通（路由值不变,只是形状字段回到原值）
- **AND** 节点 MUST NOT 再次就同一组字段报失联告警
