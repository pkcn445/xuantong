# Proposal

## Why

Windows BOF 与 Linux ELF 插件都经 0xA8 加载，但这条编排链路是文件类任务里唯一没有对齐「操作员显式选文件节点 + 先校验后下发」的一条。当前 `PluginLoad` 的实现有四个结构性问题。

**其一：文件节点是隐式的，且可以缺省。**

`PluginLoad` 用 `fileWorkerQuery(c)` 取节点名；取不到时 `Registry.ResolveFile("")` 会回落到「最早添加的文件节点」。控制台虽然总会带节点，但接口与 MCP 路径都允许缺省。多文件节点部署里，插件登记在 A 节点、缺省解析到 B 节点，表现是「查询插件信息失败」；操作员既不知道 master 用了哪个节点，也无法从执行日志追到。文件节点是本次插件对象的取件来源，和注入链路里的产物落点一样，必须由操作员显式指定并被台账记录下来。

**其二：先铸凭据、后做校验。**

`PluginLoad` 的顺序是：取插件元数据 → 申请插件分区的 PULL 凭据 → 再校验目标平台、解析 manifest、打包参数。平台不支持、manifest 非法、参数越界这些**纯输入错误**也会真实铸发一把一次性凭据。文件节点三类凭据共用同一张内存授权表（缺省上限 100），超限会淘汰最早创建且未占用的凭据——一个持有 `host:op` 的调用方可以用连续的非法的 BOF 参数把表刷满，挤掉其它正在等待被控端取件的凭据。这是可被低成本触发的凭证表耗尽面，而修法不需要任何新机制：把校验全部前移，校验不通过就不铸凭据。

**其三：不校验主机是否在线，也不校验插件对象是否真的存在。**

主机离线时任务照样入队，凭据 TTL 按心跳间隔放大到 15–60 分钟；被控端可能永远不回来取件，操作员却看到「任务已下发」。插件元数据也可能指向一个已被清理或损坏的对象，当前只能由 `GrantTransfer` 的「目标文件不存在」兜底，错误文案与「凭据铸发失败」混在一起，排障时要逐个节点翻。

**其四：执行日志只记插件 id，不记节点。**

`/api/v1/c2/loadplugin` 的审计内容只有 `加载插件 <pluginid>`。同名插件可以登记在多个文件节点，事后无法回答「这次加载用的是哪个节点上的哪份对象」。

不做的后果：BOF 链路继续与注入链路保持两套编排口径；多文件节点部署里的插件加载失败不可自解释；凭证表耗尽面保留；MCP 调用方继续可以省略节点并命中一个操作员没有选择的文件节点。

## What Changes

### 1. 插件加载必须显式指定文件管理节点

- `POST /api/v1/c2/loadplugin` 请求体新增 `fileworker`（文件管理节点名），MCP `plugin.load` 的 `file_node` 改为必填。
- 为兼容旧控制台，节点名仍接受查询串 `?fileworker=` 作为回落；两者都为空时 MUST 返回「请先选择文件管理节点」，MUST NOT 回落到「最早添加的文件节点」。
- master MUST 校验所选节点已添加、类别为 `file`、自述 `features` 含 `cred_handshake_v1`、`meta_json.public_addr_beacon` 非空；任一条件不满足 MUST 返回明确错误。

### 2. 先校验、后铸凭据

- master MUST 在申请任何一次性凭据之前完成：主机存在且在线；BOF 目标为 Windows amd64、ELF 目标为 Linux；主机 `caps` 含 `file_cred_v1`；插件元数据存在且属于所选节点；BOF manifest 合法且参数可按 CS `bof_pack` 打包（非 BOF 插件参数为字符串）。
- 任一项不通过 MUST 返回可读错误，MUST NOT 铸发凭据、MUST NOT 下发 0xA8。
- 校验顺序固定为「节点 → 插件元数据 → 主机 → 参数包 → 对象存在 → 铸凭据 → 下发」，便于错误定位与测试。

### 3. 下发前确认插件对象存在

- master MUST 在下发前向所选节点 `StatObject(plugin, <插件对象 key>)` 确认对象存在且大小大于 0；不存在时 MUST 拒绝下发并提示重新上传加工插件。
- 确认通过后才 `GrantTransfer(PULL)`，凭据绑定该对象、TTL 按目标主机心跳间隔放大（与注入链路共用 900–3600 秒口径）。

### 4. 0xA8 内容格式不变

- 任务内容仍为 `文件节点数据面地址|临时拉取凭据|文件类型|执行方式|参数`；BOF 的第 4 段仍是入口符号、第 5 段仍是 base64(bof_pack 字节)。
- 后门、监听器模板树、`sdk/proto`、`sdk/spec/` 与文件节点均不需要改动；插件对象仍从 `plugin` 分区凭单次凭据拉取，字节流仍不经 master。

### 5. 审计与界面同步

- `/api/v1/c2/loadplugin` 的执行日志内容改为「加载插件 `<pluginid>` @ `<文件节点>`」；凭据、对象 key 与载荷字节 MUST NOT 入日志。
- 控制台「加载插件」对话框：未选文件节点时 MUST 禁止提交；提交请求体携带 `fileworker`；master 返回的校验失败原因 MUST 原样展示；成功提示明确为「已校验并下发」。
- MCP `plugin.load`：`file_node` 必填，缺参 MUST 返回可读错误且 MUST NOT 执行任何动作。

### Impact

- **受影响进程**：master（编排与审计）。
- **受影响文件**：`internal/master/api/plugin.go`、`internal/master/api/audit.go`、`internal/master/api/mcp_tools_plugin.go`、`web-client/src/api/files.js`、`web-client/src/components/BofLoadDialog.vue`、`docs/bof-plugin.md`、`docs/rpc-spec.md`、`CLAUDE.md`、`openspec/config.yaml`。
- **不受影响**：后门模板树（`internal/httpworker/builder/beacons/http/*`）、`sdk/proto/*.proto`、`sdk/spec/`、`sdk/` 全部代码、fileworker、pty_worker、nc_worker、proxy_worker、任务类型与 0xA8 五段内容格式。
- **不新增**：协议方法、能力标识、数据库表与配置项。
