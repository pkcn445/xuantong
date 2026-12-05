---
id: builder
type: pack
title: 载荷生成（builder-menu/v1）
---

# 功能包：载荷生成（`builder-menu/v1`）

## 适用项目

`worker-listener`（另：`lateral` 项目的前置能力——叶子载荷必须由本节点编译）。

## 它解决什么

实现 `GetBuilderMenu` / `GeneratePayload` 后，master 的后门生成器可以：

1. 拉取你节点的标准五段式菜单（目标系统、系统架构、编译选项、载荷生成、特殊参数）；
2. 按菜单键发起生成；
3. 你编译产物，经 master 下发的一次性 `push_grants` **推送到文件节点数据面**（监听器不持有文件节点 `access_key`）。

不实现时两个 RPC 必须回 `codes.Unimplemented`，master 回五段全禁用菜单并提示「监听器节点版本过旧」。

## 规范与 SDK

| 内容 | 位置 |
|---|---|
| 完整标准 | `spec/listener-builder.md` |
| 方法语义 | `spec/rpc/listenerworker.md` §4.2 |
| SDK 接口 | `listenerworker.Builder` |
| 菜单校验/禁用菜单/版本 | `workersdk.ValidateBuilderMenu` / `DisabledBuilderMenu` / `BuilderMenuVersion` |
| 常驻 key | `workersdk.ShellcodeResidentKey` |
| feature | `workersdk.FeatureBuilderV1`（`builder_v1`） |
| 能力操作 | `implant.menu` / `implant.generate`（实现后才可声明） |

## 实现步骤

### 1. 声明能力

- 在 `Options.Features` 加 `builder_v1`；
- 在 `Options.Capability` 里（若不使用缺省清单）保留 `implant.menu` / `implant.generate`；
- 实现 `listenerworker.Builder` 并把方法加进 `Service` 实现类型。SDK 启动期校验「实现 ⇔ 声明」。

### 2. `GetBuilderMenu`

返回五段式菜单，必须满足：

- `menu_version = "builder-menu/v1"`；`os` / `arch` 是**实际采用**的值，非空；
- 五段齐全、顺序固定；每段 `help` 非空；
- 前四段至少一个选项；单段选项 ≤64；单段/单选项文本 ≤512 字符；
- 选项 `value` 非空且段内唯一；`label`/`help` 非空；
- `enabled=false` 的段/选项必须有非空 `disabled_reason`；
- `default_selected` 只表达默认值；`admin_only` 只是提示（权限门禁在 master）；
- **工具链缺失时不要整体失败**：返回 `available=false` + 全禁用选项与原因，让 master 能展示缺什么；
- 实现最后用 `workersdk.ValidateBuilderMenu` 自检。

### 3. `GeneratePayload`

强制要求：

1. **二次校验**：`payload`/`os`/`arch`/每个 `compile_options` 必须存在于菜单且当前组合可用；未知或禁用项返回 `ok=false`，不产生产物。
2. **工具链失败**：返回 `ok=false` + 可读原因；不得返回半成品 object key。
3. **推送产物**：用请求里的 `push_grants.beacon_addr` 拨文件节点数据面，以 `trojan_credential` 加密握手、分片上传输；
   - 所有产物落 `trojan` 桶（对象 key 由文件节点生成并在握手应答回带）；
   - `windows_shellcode` / `stager` 另用绑定固定 key 的 `shellcode_credential` 写 `shellcode/windows` / `shellcode/stager`；
   - **`shellcode_credential` 绑定非常驻对象 key 时**（注入/克隆流程的 `vb-inject-` 独立 key），产物必须落在该绑定 key 下，响应 `shellcode_object_key` 回填**本次实际落地 key**；
   - `push_grants` 缺失时必须 `ok=false`，**不得**回退到控制面对象写入或本地目录。
4. **响应最小化**：只返回 `ok/message/payload/filename/object_key/shellcode_object_key/size/size_bytes/sha256/artifact_role`；不得返回下载凭证、数据面地址、产物字节或推送凭据。
5. **摘要必填**：成功的产物必须返回正确 `sha256` 与 `size_bytes`（master 依赖它们写台账/注入前校验）。
6. **special_params 按不可信输入处理**：不得直接拼进 shell 命令；内置实现置灰不使用。
7. **并发与清理**：并发生成使用独立临时目录；结束（成功/失败）清理本地临时文件。

### 4. 数据面推送（与文件面同构）

1. 用 `push_grants.beacon_addr` 拨文件节点数据面；
2. 以 `trojan_credential` 加密握手首帧 → 文件节点签发一次性会话密钥；
3. 分片加密上传，完成后凭据失效；
4. 文件节点在握手应答回带对象 key；元数据（`operator|arch|payload_salt`）由你上传时提供。

监听器 **不得**直接调用文件节点的 `PutObject`/`RegisterFileMeta` 等控制面方法（它没有文件节点 `access_key`）。

## 验收

- [ ] `workercheck` 对两个方法报 `PASS`（不实现时 `DEGRADED` 合规）；
- [ ] 菜单通过 `ValidateBuilderMenu`；缺工具链时 `available=false` 且有原因；
- [ ] `GeneratePayload` 对非法 payload/os/arch/compile_options 全部拒绝且无产物；
- [ ] 实机生成一次 `trojan`，文件节点 `trojan` 桶出现对象，`sha256` 正确；
- [ ] 生成 `windows_shellcode` 时同时返回 trojan key 与 `shellcode_object_key=windows`；
- [ ] 响应/日志不含凭据、数据面地址、产物字节；
- [ ] 控制台后门生成器页显示菜单并可生成。

## 常见错误

- 菜单硬编码所有选项都可用，编译时才失败。
- `GeneratePayload` 只校验 `payload`、不校验 `compile_options`。
- 缺 `push_grants` 时把产物留在监听器本地，期望 master 来取。
- `shellcode_credential` 绑定了非常驻 key，却仍把产物写回 `windows` 常驻 key。
- 成功响应里返回 `credential` / `beacon_addr` / 产物字节。
- 实现 `Builder` 却没声明 `builder_v1`，或反之（SDK 拒绝启动）。
- 把 `special_params` 直接拼进 `exec.Command("sh","-c",...)`。
