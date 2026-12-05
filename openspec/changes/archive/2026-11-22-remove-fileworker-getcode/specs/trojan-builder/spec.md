# Spec Delta

## MODIFIED Requirements

### Requirement: stager 与 windows 载荷使用固定常驻对象 key

stager 与 windows 两类载荷 MUST 使用固定的对象 key 常驻在文件节点的 shellcode 分区，其余类型 MUST 每次生成使用新的对象 key。`windows` 常驻 key MUST 保存 Windows 全量载荷，供 stager 经 RAPI[5] 分段拉取取用；文件节点 MUST NOT 提供任何固定路径的免凭据取用入口，`windows` 只经路由数组里的 RAPI[5] 随机路由下发。进程注入（0xB4）与进程克隆（0xA3）MUST NOT 以无凭证的 key 取用路径获得该载荷，MUST 使用本次请求专属的、绑定到中转分区独立对象 key 的一次性 PULL 凭证取用；MUST NOT 按产物台账解析常驻对象 key。`stager` 常驻 key MUST 保存 stager 加载器产物本身，MUST NOT 被 RAPI[5] 或任何其它下载路径作为 shellcode 下发。stager 的可用性依赖 `windows` 常驻载荷已生成。

#### Scenario: 连续两次生成 windows 载荷

- **WHEN** master 连续两次发起 windows 类型的载荷生成请求
- **THEN** 两次响应返回同一个固定对象 key
- **AND** 第二次生成把该固定 key 下的内容替换为新的产物
- **AND** 生成 linux 类型加载器时，响应返回的是每次都不同的新对象 key

#### Scenario: 两类固定 key 的职责

- **WHEN** master 分别生成 windows 类型载荷与 stager 类型载荷
- **THEN** windows 产物 MUST 写入 `windows` 常驻 key
- **AND** stager 加载器 MUST 写入 `stager` 常驻 key
- **AND** 数据面 MUST NOT 存在任何固定路径入口取用这两个 key

#### Scenario: 先生成 stager 后补 windows 载荷

- **WHEN** 操作员先生成 stager、尚未生成 windows 载荷
- **THEN** stager 加载器 MUST 仍写入 `stager` 常驻 key 并可按对象 key 下载
- **AND** 在 windows 载荷生成前，RAPI[5] MUST 返回同形诱饵、stager 拉取失败退出
- **AND** 生成 windows 载荷后，同一 stager MUST 能经 RAPI[5] 拉取到该载荷

#### Scenario: 注入与克隆不借用常驻 key 取用

- **WHEN** master 编排进程注入或进程克隆
- **THEN** 载荷 MUST 经一次性 PULL 凭证取用
- **AND** MUST NOT 通过无凭证的常驻 key 路径取用
- **AND** MUST NOT 取用 shellcode 分区的常驻对象 key，注入 MUST NOT 覆盖 stager 的常驻载荷

### Requirement: stager 编译期嵌入分段拉取路由

http_bind_worker 编译 stager 时 MUST 把目标文件节点的数据面地址、端口与 RAPI[5] 分段拉取路由写入 C 源码占位符；目标数据面路由不足 7 条或取不到下标 5 时 MUST 返回明确错误并中止生成，MUST NOT 产出会访问错误路径的加载器。生成的 stager MUST 只使用该路由分段拉取，MUST NOT 内置任何固定拉取路径或回退分支。

#### Scenario: 生成带分段路由的 stager

- **WHEN** master 选择了一个已上报 7 条数据面路由的文件节点并请求生成 stager
- **THEN** 编译前的 C 源码 MUST 被替换为目标节点的地址、端口与 RAPI[5] 路由
- **AND** 产物 MUST 仍以十六进制文本推送到该文件节点的 shellcode 分区
- **AND** 生成的源码 MUST NOT 含固定拉取路径

#### Scenario: 数据面路由不足

- **WHEN** 目标文件节点的 meta 中数据面路由少于 7 条
- **THEN** http_bind_worker MUST 返回明确错误并中止生成
- **AND** MUST NOT 产出会因下标越界或错误路由而失联的 stager

#### Scenario: 旧文件节点回退

- **WHEN** stager 请求 RAPI[5] 路由但目标文件节点未挂载该通道
- **THEN** stager MUST 判定拉取失败并退出
- **AND** MUST NOT 回退到任何固定路径（文件节点不再提供固定路径入口）
