# 监听器插件加载标准（0xA8）

本文件规定**监听器节点**在插件加载链路上的义务。适用对象是 `kind=listener` 的所有实现，与监听器的传输协议无关（HTTP、TCP、DNS 或任何自定义通道都一样）。

> 一句话：**插件加载是 master 与后门之间的契约，监听器只做不透明中转。** 监听器不需要理解 BOF、ELF、memfd、文件面凭据或数据面握手；它一旦开始"理解"，就会把协议演进变成节点升级。

## 1. 角色分工

| 角色 | 职责 |
|---|---|
| **master** | 查插件元数据、校验主机平台/架构、向文件节点申请一次性拉取凭据、拼好五段内容、调用 `SendCommand(type="0xA8", content=...)`、按 `task_id` 取回结果 |
| **监听器** | 把 `0xA8` 任务原样入队、原样送达后门、按 `(host_id, token)` 回写结果、在 `GetTaskResults` 中返回 |
| **后门（beacon）** | 解析五段内容、用第 2 段凭据直连第 1 段文件节点数据面、拉取插件对象、按文件类型/执行方式/参数执行、回报结果 |
| **文件节点** | 铸造并校验一次性凭据、提供插件对象的数据面读取 |

关键点：**监听器不持有文件节点 `access_key`，也不消费第 2 段凭据。** 它只把凭据当作内容的一部分原样搬运。

## 2. 固定任务格式

任务类型：`0xA8`（字符串形式，节点按不透明字符串记录）。

内容：五段，以 `|` 分隔，**参数段放最后，允许包含 `|`**：

```
文件节点数据面地址 | 一次性拉取凭据 | 文件类型 | 执行方式 | 参数
```

| 段 | 名称 | 约束 |
|---|---|---|
| 1 | `beacon_addr` | 文件节点数据面对外地址 `host:port` |
| 2 | `credential` | 文件节点铸造的 32 位十六进制一次性拉取凭据（同时用作数据面握手密钥） |
| 3 | `filetype` | `bof` / `pe`（bof-pe）/ `elf` / 其它既有插件类型；大小写不敏感，由 master 按插件元数据填写 |
| 4 | `executor` | BOF / PE 时为入口符号或导出名（默认 `go`）；其余为执行方式（如 `sh`、`bash`、空） |
| 5 | `param` | BOF / PE 时为 `base64(CS bof_pack 字节)`；其余为操作员填写的参数字符串 |

示例：

```
10.0.0.5:27003|0123456789abcdef0123456789abcdef|bof|go|AAECAwQ=
10.0.0.5:27003|00112233445566778899aabbccddeeff|pe|go|AAECAwQ=
10.0.0.5:27003|fedcba9876543210fedcba9876543210|elf|sh|--target 10.0.0.1 | tee /tmp/out
10.0.0.5:27003|00112233445566778899aabbccddeeff|exe||
```

> 第 2 段在真实环境中是 32 位十六进制、不区分大小写；上面仅为格式示例。
> 第 5 段允许包含 `|`，监听器 MUST NOT 按 `|` 重新切分或截断。

## 3. 监听器 MUST

1. **原样入队**：把 `SendCommandReq.content` 作为不透明字节串保存，不解析、不重排、不截断、不补全、不转义、不替换任何段。
2. **原样送达**：后门取任务时，把保存的内容原样写入任务报文；不得按监听器自己的协议重新编码内容字段。
3. **稳定标识**：入队成功返回 `Ack{ok=true, task_id=<稳定标识>}`；`task_id` 在任务生命周期内不变，可被 `GetTaskResults` 精确查询。
4. **结果关联**：用后续回报中的任务令牌（master 下发时写入报文的 `time` 字段）与 `(host_id, token)` 精确匹配，回写到同一条任务记录；不得按"最新一条"猜测。
5. **保留类型**：任务日志、`GetTaskResults` 与摘要里保留 `type="0xA8"` 与内容摘要（凭据段必须脱敏）。
6. **未知类型放行**：不得维护"支持的任务类型白名单"来拒收新类型码；未知类型应原样送达，由后门回报"不支持"。
7. **能力如实声明**：只有通道确实能把 `0xA8` 原样送达时，才在 `capability_json` 中声明 `plugin.load`。
8. **失败可读**：主机不存在、队列满、通道不可用等失败返回 `ok=false` + 可读原因；MUST NOT 用 `Unavailable`/`Internal`/`Unknown` 表达业务失败。

## 4. 监听器 MUST NOT

1. 解析第 2 段凭据、拿它访问文件节点、校验其格式或判断其有效性。
2. 解析 BOF 参数（base64）、文件类型、执行方式，或据此改变任务行为。
3. 把第 2 段凭据写入磁盘、数据库、日志、审计、`detail_json`、`capability_json` 或错误信息。
4. 代替后门拉取插件对象、解包插件、执行插件或做任何文件面操作。
5. 把 `0xA8` 拆成"监听器自己的任务"（如本地下载插件后再转发）——这会让文件面凭据出现在监听器上。
6. 在未收到后门结果时返回伪造结果，或把 `SendCommand` 的 `ok=true` 解释为"后门已执行"。
7. 因为 `0xA8` 内容是"敏感任务"而拒绝入队；权限与平台校验由 master 负责。

## 5. 任务标识与结果关联

```
master ── SendCommand(0xA8, five_segment) ──▶ listener
listener: 生成 task_id（UUID）→ 入队 → Ack{ok, task_id}
beacon: 心跳取任务 ← listener 原样送达 content
beacon: 解析五段 → 数据面拉取 → 执行 → 回报 result（带原任务令牌）
listener: 按 (host_id, token) 写回任务记录
master ── GetTaskResults(host_id, task_id) ──▶ listener
```

- `Ack.task_id` 是**对外稳定标识**；与后门回报用的内部纳秒令牌不是同一个值。监听器 MUST NOT 把内部令牌当作 `task_id` 返回给 master。
- `task_id` 为空或每次查询变化的实现不合规。
- 结果排序 MUST 为 `task_time` 倒序、同秒按 `id` 倒序，保证分页不重不漏。
- 任务长时间无结果时，监听器 SHOULD 保留"待结果"状态；master 侧负责超时展示，监听器 MUST NOT 伪造超时结果。

## 6. 能力声明

- `plugin.load` 是监听器基础能力清单中的业务操作（`xt-caps/v1`），描述"让指定在线主机加载已登记的插件"。
- 声明该操作意味着：master 可以把 `plugin.load` 工具暴露给该节点，节点收到 `0xA8` 后能原样送达。
- **不声明即不暴露**：通道不支持 `0xA8`、或只能送达部分类型时，MUST NOT 声明；master 的工具目录不会出现该操作。
- 能力清单采用**整体采用**语义：节点上报什么就是什么，master 不补内置操作。因此裁剪 `plugin.load` 是合法且安全的。
- 能力清单 MUST NOT 声明与插件加载无关的密钥材料；`plugin.load` 的参数只描述 `host_id`/`plugin_id`/`file_node`/`params`/`arguments`。

## 7. 凭据卫生

- 第 2 段凭据是一次性秘密：只在任务内容里出现，由后门消费；监听器只做搬运。
- 监听器在日志/摘要/错误中 MUST 用固定占位符（如 `***`）或省略第 2 段，MUST NOT 打印原值。
- 如果监听器实现会持久化任务内容（如 SQLite），MUST 对第 2 段做加密或脱敏存储；至少在 `GetTaskResults` / 列表 / 审计中不得回显。
- 监听器 MUST NOT 把第 2 段凭据放进 `meta_json`、`capability_json`、系统日志或统计。

## 8. 与"载荷生成"的区别

| 能力 | 任务/方法 | 监听器职责 |
|---|---|---|
| **插件加载**（本文件） | `SendCommand(type="0xA8")` | 不透明中转；不接触插件对象 |
| **载荷生成**（[`listener-builder.md`](listener-builder.md)） | `GetBuilderMenu` / `GeneratePayload` | 编译后门产物，经 `push_grants` 推文件节点数据面 |

两者都涉及"文件"，但方向相反：插件加载是**后门拉**插件，载荷生成是**监听器推**产物。不要把 `push_grants` 与 `0xA8` 的拉取凭据混用。

## 9. 可执行校验

### 9.1 SDK 辅助类型（只供测试/工具）

`sdk/listenerworker/plugin.go` 提供：

- `TaskPluginLoad = "0xA8"` 及常用任务类型常量；
- `PluginLoadTask` 五段结构；
- `ParsePluginLoadTask(content)` / `(PluginLoadTask).Content()`；
- `ValidatePluginLoadTask(task)` 检查段数、凭据形状、非空字段。

**这些 API MUST NOT 被 `SendCommand` 的转发路径调用。** 它们的用途是：master 侧工具、测试向量、诊断脚本、离线校验。监听器转发路径只做 `string` 搬运。

### 9.2 测试向量

| 用例 | 输入 | 期望 |
|---|---|---|
| 合法 BOF | `addr\|32hex\|bof\|go\|AAECAwQ=` | 解析出 5 段，`Param` 保留 base64 |
| 参数含 `\|` | `addr\|32hex\|elf\|sh\|a \| b` | 第 5 段为 `a \| b`，不被切开 |
| 凭据非法 | 第 2 段不是 32 hex | `Validate` 失败 |
| 段数不足 | 只有 4 段 | `Parse` 失败 |
| 空参数 | `addr\|32hex\|exe\|\|` | 合法，第 5 段为空 |
| 地址为空 | `\|32hex\|exe\|\|` | `Validate` 失败 |

### 9.3 `workercheck` 相关检查

`workercheck -kind listener` 会验证 `SendCommand` 接受 `0xA8` 并返回非空 `task_id`。它不校验后门是否真的执行——那是端到端联调的事。

## 10. 反例（会被判不合规）

- 监听器把 `0xA8` 内容按 `|` 切分后重新拼接，丢掉参数里的分隔符。
- 监听器看到 `bof` 就自己去下载 `main.o`，把凭据留在本地。
- 监听器把第 2 段写进任务日志。
- 监听器在通道不支持插件加载时仍声明 `plugin.load`。
- `SendCommand` 返回 `ok=true` 但 `task_id` 为空。
- 监听器把未知任务类型直接丢弃（协议演进后新任务永远到不了后门）。
