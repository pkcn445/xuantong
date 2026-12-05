# Spec Delta

## MODIFIED Requirements

### Requirement: stager 拉取常驻 Windows 载荷

文件节点 MUST NOT 提供任何固定路径的免凭据载荷端点：数据面只挂路由数组里的随机路由，未匹配路径 MUST 落到伪装拦截页。C stager MUST 只经 RAPI[5] 分段拉取 `shellcode` 分区常驻 key `windows` 的内容，MUST NOT 请求或依赖任何固定路径。`windows` 缺失、内容不是偶数长度 hex、或目标节点未挂载 RAPI[5] 时，stager MUST 判定拉取失败并退出，MUST NOT 执行任何未通过最终 CRC 校验的字节，MUST NOT 回退到其它路径。`stager` 常驻 key MUST 仅保存 stager 加载器产物本身。

#### Scenario: stager 拉取全量载荷

- **WHEN** stager 请求文件节点的 RAPI[5] 分段路由
- **THEN** 文件节点 MUST 按 `offset` 与 `checksum` 返回 `shellcode/windows` 的二进制分片
- **AND** MUST NOT 返回 `shellcode/stager` 的内容
- **AND** 响应 MUST 带 `Content-Length` 与 `X-Stage-Total`/`X-Stage-Offset`/`X-Stage-CRC32`

#### Scenario: windows 载荷尚未生成

- **WHEN** `shellcode/windows` 不存在或内容不是偶数长度 hex
- **THEN** RAPI[5] MUST 返回同形诱饵响应，不暴露真实状态
- **AND** stager MUST 因最终 CRC 校验不通过而退出，不执行任何字节
- **AND** MUST NOT 回退返回 `stager` key 的内容

#### Scenario: 大载荷响应

- **WHEN** `shellcode/windows` 的 hex 内容超过 2048 字节
- **THEN** 每个分段响应 MUST 仍为带 `Content-Length` 的定长响应且 MUST NOT 使用 chunked
- **AND** stager 拼接出的二进制 MUST 与对象内容的最终 CRC 一致

#### Scenario: 非伪装 Host

- **WHEN** 请求的 Host 不是 `360.net`、`360.net:80` 或 `360.net:443`，或请求的是任何固定路径（如 `GET /api/v1/getcode`）
- **THEN** 文件节点 MUST 返回伪装拦截页
- **AND** MUST NOT 读取或返回任何 shellcode 对象

### Requirement: 各平台后门模板树保持一致

Linux、Windows、ShellCode/Linux、ShellCode/Windows 四棵后门模板树 MUST 保持一致的 API[6] 与 RAPI[7] 数组形状与下标注释。下标语义或数组长度变更 MUST 同步全部模板树；基于 C 的 stager 模板 MUST 使用编译期写入的 RAPI[5] 分段拉取路由，MUST NOT 内置任何固定拉取路径。两棵 Windows 模板树 MUST 包含行为一致的 BOF 加载器；两棵 Linux 模板树 MUST 在下载前明确拒绝 BOF 任务，且 MUST NOT 尝试解析 COFF。两棵 Linux 模板树 MUST 包含逐字节一致的 `core/memfd_exec.go`，并 MUST 在插件任务中采用一致的内存拉取与 memfd 执行路径；该文件 MUST NOT 引入 cgo 或平台相关的构建标签，以保证两棵树在 `CGO_ENABLED=0` 下均可编译。

#### Scenario: 四棵模板树形状一致

- **WHEN** 比对四棵后门模板树的配置
- **THEN** 它们的控制面数组 MUST 都是 6 项、数据面数组 MUST 都是 7 项
- **AND** 两者对下标含义的注释 MUST 一致

#### Scenario: C 模板不依赖路由数组

- **WHEN** 新 stager 的 RAPI[5] 路由不可用，或目标文件节点未挂载该通道
- **THEN** stager MUST 判定拉取失败并退出
- **AND** MUST NOT 回退到任何固定路径

#### Scenario: C 模板使用 RAPI[5] 分段路由

- **WHEN** 基于 C 的 stager 模板请求文件节点上的常驻产物
- **THEN** 它 MUST 使用编译期写入的 RAPI[5] 随机路由
- **AND** 生成的源码 MUST NOT 包含任何固定拉取路径

#### Scenario: Windows 与 Linux 的 BOF 能力差异

- **WHEN** 比较两棵 Windows 模板树与两棵 Linux 模板树的插件处理逻辑
- **THEN** 两棵 Windows 树 MUST 内置同一套 BOF 加载器
- **AND** 两棵 Linux 树 MUST 对 `filetype=="bof"` 明确回报不支持，且不改变非 BOF 插件行为

#### Scenario: Linux 两棵树的 memfd 加载器一致

- **WHEN** 比较两棵 Linux 模板树的内存拉取与执行实现
- **THEN** 两棵树 MUST 包含逐字节一致的 `core/memfd_exec.go`
- **AND** 两棵树 MUST 在 `CGO_ENABLED=0` 下交叉编译通过
