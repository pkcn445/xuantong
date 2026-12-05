# Spec Delta

## MODIFIED Requirements

### Requirement: stager 与 windows 载荷使用固定常驻对象 key

stager 与 windows 两类载荷 MUST 使用固定的对象 key 常驻在文件节点的 shellcode 分区，其余类型 MUST 每次生成使用新的对象 key。`windows` 常驻 key MUST 保存 Windows 全量载荷，供 stager 经 `/api/v1/getcode` 拉取与 RAPI[5] 分段拉取取用；进程注入（0xB4）与进程克隆（0xA3）MUST NOT 以无凭证的 key 取用路径获得该载荷，MUST 按产物台账解析出的对象 key 申请一次性 PULL 凭证后取用；`stager` 常驻 key MUST 保存 stager 加载器产物本身，MUST NOT 被 `/api/v1/getcode` 提供。stager 的可用性依赖 `windows` 常驻载荷已生成。

#### Scenario: 连续两次生成 windows 载荷

- **WHEN** master 连续两次发起 windows 类型的载荷生成请求
- **THEN** 两次响应返回同一个固定对象 key
- **AND** 第二次生成把该固定 key 下的内容替换为新的产物
- **AND** 生成 linux 类型加载器时，响应返回的是每次都不同的新对象 key

#### Scenario: 两类固定 key 的职责

- **WHEN** master 分别生成 windows 类型载荷与 stager 类型载荷
- **THEN** windows 产物 MUST 写入 `windows` 常驻 key
- **AND** stager 加载器 MUST 写入 `stager` 常驻 key
- **AND** `/api/v1/getcode` MUST 只把 `windows` 的内容交给 stager

#### Scenario: 先生成 stager 后补 windows 载荷

- **WHEN** 操作员先生成 stager、尚未生成 windows 载荷
- **THEN** stager 加载器 MUST 仍写入 `stager` 常驻 key 并可按对象 key 下载
- **AND** 在 windows 载荷生成前，`/api/v1/getcode` MUST 返回伪装 401
- **AND** 生成 windows 载荷后，同一 stager MUST 能拉取到该载荷

#### Scenario: 注入与克隆不借用常驻 key 取用

- **WHEN** master 编排进程注入或进程克隆
- **THEN** 载荷 MUST 经一次性 PULL 凭证取用
- **AND** MUST NOT 通过无凭证的常驻 key 路径取用


## ADDED Requirements

### Requirement: shellcode 产物使用构建级独立 BeaconSalt

http_bind_worker 编译 `windows` shellcode 载荷时，MUST 为本次构建生成一个独立的 16 字节随机 BeaconSalt 并写入该产物的后门配置，MUST NOT 复用监听器级的 BeaconSalt。由此每份 windows 产物在目标机上的 `beacon_id` 互不相同，被注入或克隆出的实例可作为独立主机上线并接受任务。监听器级 BeaconSalt MUST 继续用于常规植入端二进制产物，其身份语义不变。构建级 BeaconSalt MUST NOT 改变 `payload_salt` 与 `payload_key` 的派生方式，也 MUST NOT 影响 payload 绑定与摘要校验的既有口径。stager 载荷自身不含后门配置，其部署实例的身份继承自它拉取的 `windows` 载荷。

#### Scenario: 每次生成使用新的 BeaconSalt

- **WHEN** 同一监听器连续两次生成 `windows` 产物
- **THEN** 两次产物写入后门配置的 BeaconSalt MUST 互不相同且均非空
- **AND** 监听器配置中的 BeaconSalt MUST 保持不变

#### Scenario: 常规植入端身份不变

- **WHEN** master 生成常规植入端二进制产物
- **THEN** 该产物 MUST 继续使用监听器级 BeaconSalt
- **AND** 其 `beacon_id` 语义与本变更前一致

#### Scenario: 注入实例具备独立身份

- **WHEN** 一份 shellcode 产物被注入到目标进程或用于克隆
- **THEN** 该实例的 `beacon_id` MUST 区别于同一监听器编译出的其它产物在同一台机器上的 `beacon_id`
- **AND** 该实例 MUST 能作为独立主机上线并接受任务

#### Scenario: stager 继承 windows 载荷身份

- **WHEN** 操作员生成 stager 加载器并部署到目标机
- **THEN** stager MUST 拉取文件节点的 `windows` 常驻载荷执行
- **AND** 该实例的 `beacon_id` MUST 由该 `windows` 载荷的构建级 BeaconSalt 导出
- **AND** MUST NOT 由监听器级 BeaconSalt 导出
