# FileWorkerService（文件管理节点）

文件管理节点提供七桶对象存储、元数据、被控端/操作员/临时上传三类直传授权，以及插件包加工。**文件字节流由目标端直连本节点数据面，不经过 master。**

## 1. 身份

| 项 | 值 |
|---|---|
| 服务 | `vb.FileWorkerService` |
| `kind` | `file` |
| `spec` | `file/v1`（固定；可选方法的有无不改标识） |
| 必需特征 | `cred_handshake_v1`（数据面凭据握手）+ `fs_proto_v2`（文件面协议 v2：统一帧 + 认证加密，文件面的唯一形态） |

## 2. 七桶

| 桶 | 用途 | 典型写入方 |
|---|---|---|
| `temp` | 操作员上传给后门的中转文件、注入分发物（PULL 直传，取走即删） | 操作员数据面 / 控制面 / 监听器经产物推送凭据 |
| `sync` | 后门回传文件、curl 临时上传文件 | 被控端数据面 |
| `plugin` | 插件包与插件二进制 | `ProcessPlugin` |
| `trojan` | 后门二进制产物 | 监听器经产物推送凭据 |
| `shellcode` | shellcode / stager 常驻载荷（`windows`/`stager` 固定 key） | 监听器经产物推送凭据 |
| `file` | 操作员上传的任意文件（投递到主机的取件库） | 操作员数据面 |
| `cred` | 凭据本：凭据密文对象（见 6.4） | 仅控制面凭据本方法 |

元数据中的"路径"一律是**对象 key**，不是文件系统路径。对象 key 由节点生成或由规范明确指定，MUST NOT 由不可信调用方随意指定（上传方向尤其如此）。

### 2.1 中转分区的注入分发物生命周期

`temp` 分区里的**注入分发物**（进程注入 0xB4 与进程克隆 0xA3 的载荷分发副本）适用更严的规则，实现 MUST 满足：

- **识别**：MUST 以对象 key 前缀 `vb-inject-` 识别分发物。MUST NOT 依赖进程内状态或数据库记录——节点重启后 MUST 仍能识别存量分发物。
- **自动失效**：分发物自最后修改时间起满 **30 分钟** MUST 失效并被清理；MUST 以不超过 5 分钟的周期执行清扫。取件凭据的有效期 MUST NOT 超过 30 分钟（凭据不比分发物活得久）。
- **容量上限**：`temp` 分区内分发物的合计字节数 MUST 不超过 **100 MiB**。新分发物落地时 MUST 立即重新核算该合计，超限时 MUST 按最后修改时间**从最老开始淘汰**，直至回到上限以内。单份分发物自身超过上限时 MUST 照常落地并清空全部更老的分发物。周期清扫 MUST 再次核算一遍（覆盖节点重启后遗留的超额对象）。
- **额度只算分发物**：非分发物的 `temp` 对象（插件包 staging 等）MUST NOT 计入额度，MUST NOT 被淘汰。
- **取走即删优先**：被控端取走即删的既有语义 MUST 保持不变，且优先于时效清理。
- **失败可读**：分发物已被清理、淘汰或取走时，取件 MUST 返回可读的失败原因，MUST NOT 长时间挂起等待对象出现。
- **留痕**：清理与淘汰 MUST 写节点系统日志，记录对象 key、字节数与最后修改时间；MUST NOT 记录凭据、密钥或路由。日志 MUST 能区分「时效到期删除」与「容量淘汰删除」。

## 3. 方法表

| # | 方法 | 请求 → 应答 | 必需 | 说明 |
|---|---|---|---|---|
| 1 | `PutObject` | `stream PutChunk → ObjectInfoMsg` | 是 | 客户端流式写入（512 KiB 分片、可乱序） |
| 2 | `GetObject` | `GetObjectReq → stream GetChunk` | 是 | 服务端流式读取 |
| 3 | `StatObject` | `StatObjectReq → ObjectInfoMsg` | 是 | 对象元信息 |
| 4 | `DeleteObject` | `DeleteObjectReq → Ack` | 是 | 删除对象 |
| 5 | `ListObjects` | `ListObjectsReq → ObjectListRsp` | 是 | 列举桶内对象（可前缀过滤） |
| 6 | `GetPluginMeta` | `GetPluginMetaReq → PluginMetaMsg` | 是 | 按插件名取元数据 |
| 7 | `ListFileMeta` | `ListFileMetaReq → ListFileMetaRsp` | 是 | 按类别列举元数据 |
| 8 | `DeleteFileMeta` | `DeleteFileMetaReq → Ack` | 是 | 删除元数据 |
| 9 | `RegisterFileMeta` | `RegisterFileMetaReq → Ack` | 是 | 登记元数据 |
| 10 | `GrantTransfer` | `GrantTransferReq → GrantTransferRsp` | 是 | 为被控端/监听器铸发一次性直传凭据 |
| 11 | `GrantOperatorAccess` | `GrantOperatorAccessReq → GrantOperatorAccessRsp` | 是 | 为浏览器铸发短 TTL 访问凭据 |
| 12 | `GrantCurlUpload` | `GrantCurlUploadReq → GrantCurlUploadRsp` | **否** | 临时上传凭据（面向只有 curl 的目标机） |
| 13 | `ListCurlUploads` | `ListCurlUploadsReq → ListCurlUploadsRsp` | **否** | 列举存活凭证（不含凭据本体） |
| 14 | `RevokeCurlUpload` | `RevokeCurlUploadReq → Ack` | **否** | 撤销凭证 |
| 15 | `ProcessPlugin` | `ProcessPluginReq → Ack` | 是 | 解包 temp 桶插件 zip 并登记 |
| 16 | `PutCredential` | `PutCredentialReq → CredentialAck` | **否** | 新增/替换凭据（密文落 cred 桶）；未实现回 `UNIMPLEMENTED` |
| 17 | `ListCredentials` | `ListCredentialsReq → CredentialList` | **否** | 列举凭据元数据（无明文/密文）；未实现回 `UNIMPLEMENTED` |
| 18 | `GetCredential` | `GetCredentialReq → CredentialSecretRsp` | **否** | 取凭据明文（供 master 编排 0xB8 与控制台按需回显）；未实现回 `UNIMPLEMENTED` |
| 19 | `DelCredential` | `DelCredentialReq → Ack` | **否** | 删除凭据；未实现回 `UNIMPLEMENTED` |
| 20 | `GetStatus` | `Empty → WorkerStatus` | 是 | 探活与身份发现；由 SDK 组装 |

方法总数 20，必需 13，可选 7。三个 curl 方法与四个凭据方法未实现时 MUST 返回 `codes.Unimplemented`；master 提示「文件节点未升级」，不写台账离线原因。

## 4. 对象读写

### 4.1 `PutObject`

- 客户端流式发送 `PutChunk{bucket, key, offset, data, last, filename}`；每个分片 SHOULD ≤512 KiB。
- 节点 MUST 按 `offset` 写入（支持乱序），MUST NOT 假设分片有序到达。
- 最后一个分片 `last=true` 时收尾：按实际写入长度截断对象（短内容覆盖长内容不留旧尾巴），返回 `ObjectInfoMsg{ok,bucket,key,filename,size}`。
- 分片序号/offset 有上限（参考实现：单次请求体 64 MiB、分片序号上限 1024）；超限 MUST 返回业务失败并清理半成品。
- 上传方向的对象 key MUST 由节点生成或校验；MUST NOT 允许调用方用上传凭据覆盖他人对象的 key。

### 4.2 `GetObject`

- 服务端按 `bucket/key` 流式返回 `GetChunk{data, offset, last}`；对象不存在时 MUST 返回 `codes.NotFound`，非法请求返回 `codes.InvalidArgument`。调用方 MUST 把这些状态当作业务结果，不得据此判节点离线（见总则 §3 的流式例外）。
- 读取 MUST NOT 修改对象；不存在的 key MUST NOT 被创建。
- 空对象也 MUST 发送一个 `last=true` 的终止分片，不得以"零分片"结束流。

### 4.3 元信息 / 删除 / 列举

- `StatObject` 返回对象存在性与大小；不存在返回 `ok=false`。
- `DeleteObject` 删除对象；不存在时 SHOULD 幂等返回 `ok=true`。
- `ListObjects` 按 `bucket` + 可选 `prefix` 列举；结果 MUST NOT 含对象内容。
- 所有对象方法 MUST 校验桶名属于七桶之一；未知桶 MUST NOT 隐式创建。带 `ok` 字段的对象方法用 `ok=false` 表达；`ListObjects` 的应答没有 `ok` 字段，未知桶 MUST 用 `codes.InvalidArgument` 表达，MUST NOT 返回 `Internal`/`Unavailable`（那会被当成节点故障）。

## 5. 元数据

`FileMetaKind`：`FILE_META_SYNC`、`FILE_META_TROJAN`、`FILE_META_PLUGIN`、`FILE_META_FILE`（`FILE_META_UNSPECIFIED` 非法）。

- `ListFileMeta` 按类别返回 `FileMetaMsg{id, filename, key, size, size_text, time, extra, manifest}`；`manifest` 仅 BOF / PE（bof-pe）插件非空——两种形态共用 `bof_pack` 参数模型，master 加载时按它打包参数并校验节点确实提供了 manifest。`extra` 见下条。
- 插件元数据的 `extra` 格式为 `pluginname|filetype|executor|version|author|descript|arch|category`：前 6 段顺序固定，第 7 段（可选）是插件包 `config.json` 声明的架构，未声明时为空串；第 8 段是插件分类的规范 ID（`privilege_escalation` / `lateral_movement` / `credential_access` / `persistence` / `proxy` / `other`），未声明或未知时为 `other`。master 用第 7 段与目标主机架构做下发前比对，缺该段时跳过该比对、由后端按插件二进制校验；第 8 段只用于展示与筛选，不参与下发。段内 MUST NOT 含 `|`（会破坏段位结构）。
- `DeleteFileMeta` 删除一条元数据记录；不存在时 SHOULD 幂等。
- `RegisterFileMeta` 由监听器/ master 在产物上传后登记；`id` 为对象 key，`extra` 为类型相关附加字段（如后门产物 `operator|arch|payload_salt`）。
- `GetPluginMeta` 按 `plugin_name` 返回 `PluginMetaMsg{ok,filename,filetype,executor,object_key}`；不存在返回 `ok=false`。
- 元数据 MUST NOT 含凭据；`extra` 是自由格式，但节点 MUST NOT 把密钥写进去。

## 6. 直传授权

### 6.1 `GrantTransfer`（被控端 / 监听器）

请求 `{direction, object_key, filename, ttl_seconds, bucket}`：

- `PULL`：`bucket` 指定 `temp` 或 `file`，`object_key` 必填；返回凭据绑定该对象。
- `PUSH`：`bucket` 指定 `sync`（后门回传）、`trojan` / `shellcode`（监听器产物推送）、`temp`（注入分发物）；`object_key` 可空（由节点生成并在数据面握手应答回带）或指定固定 key（如 `shellcode/windows`、注入分发物的 `vb-inject-` 独立 key）。
- 应答 `{ok, message, credential, beacon_addr, expires}`；`credential` MUST 为 32 位十六进制（16 字节），由节点密码学随机源铸发，只存内存、握手即消费。
- `beacon_addr` 是本节点数据面对外地址；MUST 与 `meta_json.public_addr_beacon` 一致。
- 一个凭据 MUST 只绑定一个方向、一个分区、一个对象 key（固定或待生成）与一个元数据类别。
- 凭据 MUST NOT 写入磁盘、MUST NOT 出现在列表/日志/错误信息中。

### 6.2 `GrantOperatorAccess`（浏览器）

请求 `{username, role, bucket, direction, object_key, filename, ttl_seconds, capabilities, use_capabilities}`：

- `PULL`：`object_key` 必填；`PUSH`：`filename` 必填，`object_key` 由节点生成并回带。
- 应答 `{ok, message, credential, api_addr, object_key, expires}`；`api_addr` MUST 是带 scheme 的绝对 URL（如 `http://1.2.3.4:27002`），浏览器可直接使用。
- 权限复核：`use_capabilities=true` 时按 `capabilities` 清单判定；`false` 时回落按 `role` 判定（兼容旧 master）。复核规则：
  - `sync`/`temp`/`file` 桶读写需 `file:op`；
  - `plugin` 桶 PULL 需 `file:op`，PUSH 需 `file:danger`；
  - `trojan`/`shellcode` 桶 PULL 需 `implant:danger`；
  - 清单为空时 MUST 拒绝（fail-closed），不得回落成高权限。
- 凭据 MUST 短 TTL、单次使用、绑定桶/对象/方向/操作员；MUST NOT 在列举或日志中回显。

### 6.3 临时上传（可选三方法）

- `GrantCurlUpload{username, ttl_seconds, capabilities, use_capabilities, role}`：
  - 目标分区固定 `sync`；`use_capabilities=true` 时需 `file:op`。
  - 应答 `{ok, credential, key_id, upload_url, expires, evicted}`；`credential` 为 32 位十六进制，只在本次应答出现；`key_id` 为非秘密标识。
  - 存活凭据有上限（参考实现默认 100，`credential_limit`），超限淘汰最早创建且未占用的凭据，`evicted=true`。
- `ListCurlUploads` 只返回 `{id, username, created_at, expires, state}`；**MUST NOT** 返回 `credential` 或 `upload_url`。
- `RevokeCurlUpload{id}` 撤销；不存在时 SHOULD 幂等。

### 6.4 凭据本（可选四方法）

凭据本是**平台级凭据资产层**：一条凭据 = `cred` 桶里的一个密文对象（对象 key 即凭据 id）+ 一行 `file_cred` 元数据（元数据表 MUST NOT 含任何明文或密文列）。持有方唯一化为文件节点——凭据因此可被任何监听器的父级引用做横向投递，不绑监听器。

- `PutCredentialReq{id, username, kind, secret, remark, operator}`：
  - `id` 空表示新建、非空表示替换；`username`/`secret` 非空且不含分隔符。
  - `kind` 取 `pw`（缺省）/ `hash` / `sshkey`；校验 MUST 宽松（哈希与私钥的形态不强制），单条凭据材料上限 64 KiB。
  - 密文 MUST 用节点本地秘密经**域分离**（信息域 `xt-cred/v1/store-key`）派生的 AES-256-GCM 密钥加密后落 `cred` 桶；该密钥 MUST NOT 轮换（轮换即全部凭据不可解密，实现者 MUST 在文档声明该后果），且 MUST NOT 与接入密钥绑定（`--regen-key` 不应毁掉凭据本）。
  - 应答 `CredentialAck{ok, message, id}`——MUST NOT 回显明文。
- `ListCredentials` 返回 `CredentialMsg` 元数据列表（id/username/kind/remark/created_by/created_at/last_used_at/use_count），MUST NOT 含明文或密文。
- `GetCredentialReq{id, operator}` 应答 `CredentialSecretRsp{ok, message, username, kind, secret}`：节点 MUST 对每次读取写系统日志（只记凭据 id 与操作员）并更新 `last_used_at`/`use_count`；明文仅供 master 编排 0xB8 时内存经手。
- `DelCredential` 幂等：删除不存在的 id 也返回 `ok=true`（记录与对象一并删除）。
- 业务失败（空 username/secret、kind 不支持、id 不存在等）MUST 以 `ok=false + message` 表达，MUST NOT 用 gRPC 错误码。
- **桶权限**：`cred` 分区 MUST NOT 开放给任何数据面凭证——`GrantTransfer` 与 `GrantOperatorAccess` 遇 `bucket=cred` MUST 拒绝签发（任何角色、任何方向）；被控端数据面 MUST NOT 存在能命中 `cred` 桶对象的路径。凭据的唯一读写路径是本组控制面方法。
- 实现在独立的 `fileworker.CredentialStore` 可选接口上；MUST 在 `meta_json.features` 声明 `cred_store_v1`，声明/实现不一致时 SDK 拒绝启动。

## 7. `ProcessPlugin`

请求 `{object_key}`（temp 桶里的插件 zip）：

- 节点 MUST 校验 zip 结构（单顶层目录、无路径穿越/绝对路径/链接、体积与文件数上限）、`config.json` 字段、插件二进制类型：
  - BOF：`main.o/main.obj/main` 或 `config.json.binary`，COFF `Machine=0x8664`，`executor` 固定 `bof`；`manifest` 由 `config.json.args` 派生并落元数据；
  - PE（bof-pe）：`filetype=pe`、`executor=pe`，载荷为 `config.json.binary` / `main.dll` / `main.exe`（`main.exe` 仅当文件头是 MZ），必须是 x64 PE32+（MZ、PE 签名、`Machine=0x8664`、`Magic=0x20b`）且导出表含 `entry`；上限 32 MiB，导入描述符 ≤64、导出名 ≤4096、节 ≤96；`manifest` 与 BOF 同构（同样由 `args` 派生、供 `bof_pack` 打包）；
  - Linux ELF：`filetype=elf`，ELF magic、`e_type`（ET_EXEC/ET_DYN）、可选 `arch` 对应 `e_machine`；
  - 其它普通插件：按既有约定。
- 上述文件头/结构校验可直接复用 `sdk/pluginsdk` 的 `ParseConfig` / `FindPayload` / `ValidatePayload`（与 master 内置实现同源），不要另写一套判定。
- 校验通过后：二进制入 `plugin` 桶、写 `plugin` 表（含由 `config.json.args` 派生的 `manifest`，BOF / PE 时）、删除 temp 原包。
- 校验失败 MUST 返回 `ok=false` + 可读原因，MUST NOT 登记插件，MUST NOT 删除 temp 原包（允许修正后重传）。
- 加工结果 MUST NOT 含凭据或对象内容。

## 8. `GetStatus` 与能力声明

- `kind=file`、`spec=file/v1`。
- `meta_json` MUST 含 `api_addr`、`public_addr_api`、`public_addr_beacon`、`routes`（7 条），`features` MUST 同时含 `cred_handshake_v1` 与 `fs_proto_v2`；实现凭据本时 MUST 含 `cred_store_v1`。
- `capability_json` MUST 合法，`worker.kind=file`、`worker.spec=file/v1`；至少声明文件/插件/产物相关操作。
- 未实现三个 curl 方法时 MUST NOT 声明 `file.curlkey.*`；未实现四个凭据方法时 MUST NOT 声明 `file.cred.*`；使用 SDK 时启动期会裁掉。
- 未声明 `cred_handshake_v1` 或 `fs_proto_v2` 时 master fail-closed：前者拒绝文件/插件/注入类任务，后者拒绝文件投递/回传与注入类任务；`workercheck` 会把缺任一项判为不合规。

## 9. 数据面边界

- 三类直传的数据面端点、凭据握手、会话密钥、分片加密、`X-VB-Session` 等属于数据面，不在本服务内；按 `docs/rpc-spec.md` 文件面章节实现。
- 本服务 MUST NOT 传输文件字节流（流式 `PutObject`/`GetObject` 是控制面对象读写，不是端到端直传）。
- 节点 MUST NOT 把数据面密钥材料写进 `meta_json`/`capability_json`/元数据。

## 10. SDK 对应物

| SDK 符号 | 说明 |
|---|---|
| `fileworker.Service` | 13 个必需方法（含两个流式） |
| `fileworker.CurlUploadGranter` | 可选：三个 curl 方法 |
| `fileworker.Options.APIAddr` / `PublicAddrAPI` / `PublicAddrBeacon` / `Routes` | `meta_json` 来源 |
| `fileworker.Options.Features` | 必须同时含 `workersdk.FeatureCredHandshakeV1` 与 `workersdk.FeatureFsProtoV2`（缺任一项 master fail-closed） |
| `fileworker.Options.ExtraCapability` | 追加能力操作 |
| `fileworker.Kind` / `fileworker.Spec` | 固定 `file` / `file/v1` |

## 11. 合规检查要点

1. 鉴权 fail-closed；
2. `GetStatus` 身份、`meta_json` 四字段与 7 条路由、`features` 含 `cred_handshake_v1` 与 `fs_proto_v2`；
3. 13 个必需方法可调用（含两个流式方法能建立流并返回业务结果）；
4. 7 个可选方法（3 个 curl + 4 个凭据本）返回业务结果或 `UNIMPLEMENTED`；
5. 授权应答的 `credential` 为 32 位十六进制，列表/日志不回显；
6. `capability_json` 与实现一致（未实现 curl 时不声明 `file.curlkey.*`）。

## 12. 反例

- `GrantTransfer` 返回的凭据是短随机串或可预测值。
- `ListCurlUploads` 回显 `credential`。
- `GrantOperatorAccess` 在 `use_capabilities=true` 且清单为空时放行。
- 上传方向允许调用方指定 `/etc/passwd` 之类路径或覆盖他人 key。
- 未声明 `cred_handshake_v1` 却实现凭据握手。
