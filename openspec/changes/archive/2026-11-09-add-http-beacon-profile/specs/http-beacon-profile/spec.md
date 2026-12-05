# Spec Delta

## Purpose

定义 http_bind_worker 的可塑形 HTTP 控制面 profile：配置来源与校验、线上请求形态、原生 HTTPS 与证书固定，以及编译期写入后门模板的方式。

## ADDED Requirements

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

Builder MUST 在编译期把 profile、RSA 公钥、beacon salt 与 TLS pin 写入后门配置。所有写入 Go 源码的字符串 MUST 使用安全转义。四棵 Go 模板树 MUST 保持 profile、加密与控制面共享文件一致；C stager MUST NOT 读取或应用控制面 profile。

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
- **THEN** C stager 生成 MUST 仍使用 fileworker 数据面地址、RAPI[5] 路由与固定 `/api/v1/getcode` 回退
- **AND** MUST NOT 把控制面 profile 写入 C 源码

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
