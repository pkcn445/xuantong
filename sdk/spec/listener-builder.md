# 监听器载荷生成标准（builder-menu/v1）

本文件规定监听器节点的**可选**载荷生成能力：`GetBuilderMenu` 与 `GeneratePayload`。它与协议无关——HTTP、TCP、DNS 监听器都可以实现；不实现时两个 RPC 返回 `UNIMPLEMENTED`，master 回五段全禁用菜单并提示升级。

> 适用对象：`kind=listener` 且声明 `builder_v1` 的节点。
> 不适用：插件加载（`0xA8`）见 [`listener-plugin-loading.md`](listener-plugin-loading.md)。

## 1. 能力声明

| 项 | 要求 |
|---|---|
| 可选接口 | `listenerworker.Builder`（`GetBuilderMenu` + `GeneratePayload`） |
| 行为特征 | `meta_json.features` MUST 含 `builder_v1` |
| 能力操作 | `implant.menu` / `implant.generate` 仅在实现 `Builder` 时声明 |
| 未实现 | 两个 RPC MUST 返回 `codes.Unimplemented`；能力清单 MUST NOT 含上述两项 |

一致性的两个方向都由 SDK 在启动期校验：

- 实现了 `Builder` 却没声明 `builder_v1` → 拒绝启动（master 看不到入口）；
- 声明了 `builder_v1` 却没实现 `Builder` → 拒绝启动（master 按未实现降级）。

## 2. `GetBuilderMenu`

请求 `{os, arch}`：为空表示请求节点默认组合。

应答 `BuilderMenuRsp{ok, message, menu}`。`menu` MUST 满足：

| 字段 | 约束 |
|---|---|
| `menu_version` | 固定 `builder-menu/v1` |
| `os` / `arch` | 节点**实际采用**的目标系统/架构，非空 |
| `available` | 当前组合是否存在可用载荷 |
| `target_os` / `target_arch` / `compile_options` / `payload_generation` / `special_params` | 五段齐全，顺序固定 |

`BuilderSection` 约束：

- `help` MUST 非空；
- `enabled=false` 时 MUST 有非空 `disabled_reason`；
- 前四段 MUST 至少有一个选项；`special_params` 可以没有选项；
- 单段选项数 ≤64；单段/单选项文本 ≤512 字符；
- 选项 `value` MUST 非空且段内唯一；`label`、`help` MUST 非空；
- 选项 `enabled=false` 时 MUST 有非空 `disabled_reason`；
- `default_selected` 只用于表达默认值，不保证一定可用；
- `admin_only` 只对载荷段有意义，master 仍保留自身的敏感载荷门禁。

示例（节选）：

```json
{
  "menu_version": "builder-menu/v1",
  "os": "windows",
  "arch": "amd64",
  "available": true,
  "target_os": {
    "help": "选择目标操作系统",
    "enabled": true,
    "options": [
      {"value": "windows", "label": "Windows", "help": "Windows 10/11/Server", "enabled": true, "default_selected": true}
    ]
  },
  "target_arch": {
    "help": "选择目标架构",
    "enabled": true,
    "options": [
      {"value": "amd64", "label": "x64", "help": "64 位 x86", "enabled": true, "default_selected": true}
    ]
  },
  "compile_options": {
    "help": "编译期选项",
    "enabled": true,
    "options": [
      {"value": "upx", "label": "UPX 压缩", "help": "减小体积，可能提高查杀率", "enabled": true}
    ]
  },
  "payload_generation": {
    "help": "选择载荷类型",
    "enabled": true,
    "options": [
      {"value": "trojan", "label": "后门可执行文件", "help": "常规投递载荷", "enabled": true},
      {"value": "windows_shellcode", "label": "Windows Shellcode", "help": "用于注入/克隆", "enabled": true, "admin_only": true}
    ]
  },
  "special_params": {
    "help": "特殊参数（当前实现不使用）",
    "enabled": false,
    "disabled_reason": "内置实现不支持特殊参数",
    "placeholder": "",
    "max_length": 0,
    "options": []
  }
}
```

- 菜单 MUST 按请求的 `os/arch` 求值：不适用于该组合的选项置 `enabled=false` 并给原因。
- 菜单 MUST NOT 因工具链缺失而整体失败：缺工具链时返回 `available=false` 与全禁用选项及原因，让 master 能展示"缺什么"。
- 节点 MUST 二次校验菜单自身（可用 `workersdk.ValidateBuilderMenu`）；不合法的菜单会被 master 拒绝。

## 3. `GeneratePayload`

请求字段：

| 字段 | 语义 |
|---|---|
| `payload` | `payload_generation` 段的 value |
| `os` / `arch` | 目标系统/架构 |
| `compile_options[]` | 选中的 `compile_options` value |
| `special_params` | 特殊参数字符串（按不可信输入处理） |
| `fileworker` / `file_rpc_addr` / `file_meta_json` | 文件节点标识与公开端点（产物落点） |
| `operator` | 操作员（审计） |
| `yun` | 云函数配置（可选） |
| `push_grants` | master 申请的一次性产物推送凭据（`beacon_addr`、`trojan_credential`、`shellcode_credential`） |

强制要求：

1. **二次校验**：`payload`/`os`/`arch`/每个 `compile_options` MUST 存在于菜单且当前组合可用；未知或禁用项 MUST 返回 `ok=false` 且不产生产物。
2. **工具链失败**：编译失败 MUST 返回 `ok=false` + 可读原因；MUST NOT 返回半成品对象 key。
3. **产物推送**：MUST 用 `push_grants` 的凭据把产物推到文件节点**数据面**：
   - 所有产物落 `trojan` 桶（对象 key 由文件节点生成，握手应答回带）；
   - `windows_shellcode` / `stager` 另用绑定固定 key 的 `shellcode_credential` 写 `shellcode/windows` / `shellcode/stager`；
   - **`shellcode_credential` 绑定非常驻对象 key 时**（注入或克隆流程：凭据绑定 `temp` 桶下 `vb-inject-` 前缀的本次请求独立 key），产物 MUST 落在该绑定 key 下，MUST NOT 落回常驻 key；响应中的 `shellcode_object_key` MUST 回填**本次实际落地的对象 key**；
   - 传完凭据即失效；监听器 MUST NOT 持有或使用文件节点 `access_key`；
   - `push_grants` 缺失时 MUST 返回 `ok=false`（无凭据无法推送），MUST NOT 回退到控制面对象写入。
4. **响应最小化**：只返回 `ok/message/payload/filename/object_key/shellcode_object_key/size/size_bytes/sha256/artifact_role`；MUST NOT 返回下载凭证、数据面地址、产物字节或任何推送凭据。
5. **摘要必填**：成功产物 MUST 返回正确的 `sha256` 与 `size_bytes`；master 依赖它们写产物台账与注入前校验。
6. **敏感载荷**：`admin_only` 只是菜单提示，master 的 `implant:danger` 门禁仍是权威；节点 MUST NOT 代替 master 做权限判定，但 MUST NOT 把敏感产物返回给未授权的调用链（由 master 预过滤）。
7. **特殊参数**：`special_params` MUST 按不可信输入处理，MUST NOT 直接拼接进 shell 命令；内置实现置灰不使用。实现者若使用，MUST 做参数化/白名单校验。
8. **幂等/并发**：同一次生成重试 SHOULD 复用临时目录但 MUST NOT 覆盖他人产物；并发生成 MUST 使用独立临时目录。
9. **清理**：生成结束（成功或失败）MUST 清理本地临时文件；MUST NOT 把产物留在监听器数据目录。

## 4. 产物角色与常驻 key

| `artifact_role` | 含义 | `shellcode_object_key` |
|---|---|---|
| `windows` | Windows 可执行后门 | 空（仅写 trojan 桶） |
| `windows_shellcode` | Windows Shellcode | `windows`（常驻） |
| `stager` | C stager | `stager`（常驻） |
| `linux_loader` | Linux loader | 空 |
| 空 | 普通载荷 | 空 |

- `windows_shellcode` / `stager` 必须同时写 trojan 桶与 shellcode 常驻 key；master 只在 `artifact_role` 非空且 `shellcode_object_key`、`sha256` 齐全时写 `payload_artifact`。
- 常驻 key（`windows` / `stager`）是**产物生成器流程**的取件地址，MUST NOT 由调用方随意指定。
- 常驻 key **不是**注入或克隆链路的取件地址：注入与克隆 MUST 使用本次请求专属的、绑定到 `temp` 桶 `vb-inject-` 独立对象 key 的一次性 PULL 凭据取用，MUST NOT 取用 shellcode 桶的常驻对象 key，也 MUST NOT 覆盖 stager 的常驻载荷。分发物在该桶内的生命周期（30 分钟失效、100 MiB 容量封顶）按 `spec/rpc/fileworker.md` 的中转分区分发物规则执行。
- 每份 `windows_shellcode` 的 `beacon_salt` MUST 是本次构建专属随机值（独立主机身份）；`stager` 不含后门配置，其身份继承常驻 `windows` 载荷。该要求属编译实现细节，但产物语义必须一致。

## 5. 错误语义与降级

| 场景 | 返回 |
|---|---|
| 未实现 `Builder` | `GetBuilderMenu` / `GeneratePayload` → `codes.Unimplemented` |
| 菜单组合不可用 | `ok=false` + 原因（不是 `Unimplemented`） |
| 请求 payload/os/arch/选项非法 | `ok=false` + 原因，不产生产物 |
| 工具链缺失/编译失败 | `ok=false` + 原因 |
| `push_grants` 缺失 | `ok=false` + 原因 |
| 产物推送失败 | `ok=false` + 原因；已写入的半成品由文件节点/监听器清理 |
| 内部 panic | SDK 转 `codes.Internal`；节点 MUST NOT 崩溃 |

- 业务失败 MUST NOT 使用 `Unavailable`/`Unknown`。
- `UNIMPLEMENTED` 只用于"整项能力未实现"，不得用于"这次生成失败"。
- master 对 `UNIMPLEMENTED` 的处理是回全禁用菜单并提示升级，**不写台账离线原因**。

## 6. 数据面推送协议

产物推送与"后门回传文件"同构：

1. 监听器用 `push_grants.beacon_addr` 拨文件节点数据面；
2. 以 `trojan_credential` 加密握手首帧，文件节点试解命中后签发一次性会话密钥；
3. 分片加密上传，完成后凭据失效；
4. 文件节点在握手应答中回带生成的对象 key（固定 key 时就是绑定值）；
5. 元数据（`operator|arch|payload_salt`）由监听器在上传时提供，文件节点按凭据绑定的类别登记。

监听器 MUST NOT 直接调用文件节点的 `PutObject`/`RegisterFileMeta` 等控制面方法；它没有文件节点 `access_key`，也不应该拥有。

## 7. SDK 对应物

| SDK 符号 | 说明 |
|---|---|
| `listenerworker.Builder` | 可选接口 |
| `workersdk.FeatureBuilderV1` | 必须声明的特征 |
| `workersdk.ValidateBuilderMenu` | 菜单校验（可作为实现的最后一道自检） |
| `workersdk.BuilderMenuVersion` | `builder-menu/v1` |
| `workersdk.DisabledBuilderMenu` | 节点侧构造全禁用菜单的参考 |
| `workersdk.ShellcodeResidentKey` | 常驻 key 映射（`windows`/`stager`） |
| `listenerworker.Options.Capability` | 完整能力清单；实现 Builder 时保留 `implant.menu`/`implant.generate` |
| `listenerworker.Options.Features` | 必须含 `builder_v1` |

## 8. 测试向量

| 用例 | 期望 |
|---|---|
| 未实现 Builder | 两个 RPC 均 `UNIMPLEMENTED`；能力清单无 `implant.*` |
| 菜单缺段 | master 拒绝；节点侧 `ValidateBuilderMenu` 失败 |
| 选项 value 重复 | 校验失败 |
| `enabled=false` 无原因 | 校验失败 |
| `payload` 不在菜单 | `GeneratePayload` 返回 `ok=false`，无产物 |
| `compile_options` 含禁用项 | `ok=false`，无产物 |
| 缺 `push_grants` | `ok=false`，不得回退控制面写入 |
| 成功生成 trojan | `ok=true`、`object_key` 非空、`sha256` 64 位十六进制 |
| 成功生成 windows_shellcode | 同时返回 trojan key 与 `shellcode_object_key=windows` |
| `shellcode_credential` 绑定 `vb-inject-` 独立 key | 产物落在该绑定 key 下，`shellcode_object_key` 等于该 key，MUST NOT 是 `windows` |
| 响应泄露凭据/地址 | 判不合规 |

## 9. 反例

- 菜单硬编码所有选项都可用，实际编译时才失败。
- `GeneratePayload` 只检查 `payload` 不检查 `compile_options`。
- 缺 `push_grants` 时用监听器本地目录存产物，再让 master 来取。
- `shellcode_credential` 绑定了非常驻 key 仍把产物写回常驻 key，或 `shellcode_object_key` 回填常驻 key 而非本次实际落地的 key。
- 成功响应返回 `credential` / `beacon_addr` / 产物字节。
- 实现 `Builder` 却没声明 `builder_v1`，或反之。
- 把 `special_params` 直接拼进 `exec.Command("sh", "-c", ...)`。
