# 合规等级与检查（conformance）

本文件把前面的强制要求变成**可判定的等级**与**可执行的检查**。第三方节点不需要"感觉像内置节点"，只需要通过对应等级。

## 1. 合规等级

| 等级 | 名称 | 判定项 | 对应能力 |
|---|---|---|---|
| **L0** | 可构建 | `go build ./...` 通过；不依赖平台主仓源码 | 能编译出二进制 |
| **L1** | 可发现 | `GetStatus` 返回正确 `kind`/`spec`/`name`/`version`/`meta_json`；错误密钥被拒、正确密钥放行 | master 能添加节点、探活 |
| **L2** | 可调用 | 全部**必需**方法存在且能返回业务结果；`capability_json` 合法；业务失败用 `ok=false` | master 能调用全部基础业务 |
| **L3** | 能力完整 | 可选方法按 `UNIMPLEMENTED` 正确降级；`features` 与实现一致；能力清单与实际方法集一致 | master 能安全暴露可选工具 |
| **L4** | 可交付 | 通过 L3；产出 `xt-package/1` 安装包；有版本与变更记录；`workercheck` 全绿 | 安装包可安装，节点可在控制台登记 |

> **要能被 master 添加并调用，至少 L2。** 只实现必需方法、不实现任何可选能力的节点是合法的 L2 节点；master 会按降级路径工作。
> **要暴露可选工具（分页、生成器、curl 上传、NC 释放），必须 L3。**
> **L4 的安装脚本**可直接以 [`templates/install-worker.sh`](../templates/install-worker.sh) 为起点；它实现了 `--init`、配置落盘、服务化与 `xt-deploy/1` 结果写出。服务化只走 systemd：安装包需携带该节点的单元模板（`<二进制名>.service`）与单元安装器 [`templates/install-systemd.sh`](../templates/install-systemd.sh)，渲染逻辑在单元安装器里（见 [`docs/worker-package.md`](../docs/worker-package.md) 第 4 节）。

## 2. 检查矩阵

| 检查 | L1 | L2 | L3 | L4 |
|---|---|---|---|---|
| 服务名/方法集与 proto 完全一致 | ✓ | ✓ | ✓ | ✓ |
| 错误密钥返回 `UNAUTHENTICATED` | ✓ | ✓ | ✓ | ✓ |
| `GetStatus.kind/spec` 正确 | ✓ | ✓ | ✓ | ✓ |
| `meta_json` 可解析且含家族级字段 | ✓ | ✓ | ✓ | ✓ |
| `capability_json` 合法（`xt-caps/v1`） |  | ✓ | ✓ | ✓ |
| 全部必需方法可调用 |  | ✓ | ✓ | ✓ |
| 业务失败用 `ok=false`，不用节点故障码 |  | ✓ | ✓ | ✓ |
| 可选方法返回结果或 `UNIMPLEMENTED` |  |  | ✓ | ✓ |
| `features` 与实现一致 |  |  | ✓ | ✓ |
| 能力清单与实际方法集一致 |  |  | ✓ | ✓ |
| 安装包符合 `xt-package/1` |  |  |  | ✓ |
| `VERSION` / `CHANGELOG` 存在 |  |  |  | ✓ |
| 应答/日志不回显密钥与凭据 | ✓ | ✓ | ✓ | ✓ |

## 3. 本地自检（开发期）

```bash
cd sdk
make check          # gofmt + go vet + go test + 契约漂移
```

`make check` 覆盖：

- 五类 SDK 包编译；
- 启动期契约自检（注册方法集与 `spec/rpc-manifest.json` 一致）；
- 鉴权 fail-closed、`GetStatus` 身份、能力清单、可选方法降级的单测；
- `rpc-manifest.json` 与 proto 一致（漂移即失败）。

## 4. 外部检查（运行期）

```bash
# 对任意节点（不要求用 SDK 实现）
go run ./cmd/workercheck \
  -addr 127.0.0.1:7970 \
  -key 0123456789abcdef \
  -kind listener
```

参数：

| 参数 | 必填 | 说明 |
|---|---|---|
| `-addr` | 是 | gRPC 地址 `host:port` |
| `-key` | 是 | 该节点的 16 位 `access_key`（`key.txt`） |
| `-kind` | 是 | `listener` / `pty` / `file` / `nc` / `proxy` |
| `-timeout` | 否 | 单次调用超时，缺省 10s |
| `-json` | 否 | 输出 JSON 报告（CI 用） |
| `-skip-auth-probe` | 否 | 跳过"错误密钥必须被拒"的探测 |

退出码：

| 码 | 含义 |
|---|---|
| `0` | 通过（可达对应等级；可选能力降级不算失败） |
| `1` | 不合规（必需方法缺失、身份错误、清单非法、鉴权未生效等） |
| `2` | 用法错误、连接失败或目标不可达（无法判定） |

输出示例：

```
workercheck xt-worker-contract/v1
target  127.0.0.1:7970  kind=listener
[PASS] auth            错误密钥被拒（UNAUTHENTICATED），正确密钥放行
[PASS] status          kind=listener spec=tcp/v1 name=demo-tcp-listener
[PASS] meta            public_addr=127.0.0.1:27900 protocol=tcp/v1
[PASS] capability      xt-caps/v1, 12 operations, worker.kind/spec 一致
[PASS] ListHosts       返回业务结果
[PASS] GetHostInfo     返回业务结果
...
[DEGRADED] ListHostsPaged   UNIMPLEMENTED（master 降级为整表列举）
[DEGRADED] GetBuilderMenu   UNIMPLEMENTED（master 回全禁用菜单）
[DEGRADED] GeneratePayload  UNIMPLEMENTED
[PASS] 结论             合规等级 L2（3 项可选能力降级）
```

## 5. 检查项细节

### 5.1 鉴权

- 用**错误密钥**（与正确密钥等长的随机串）调用 `GetStatus`，期望 `codes.Unauthenticated`。
- 用正确密钥调用 `GetStatus`，期望成功。
- 若错误密钥也成功，判定不合规（服务端未校验或存在放行分支）。
- 工具 MUST NOT 在输出中打印密钥。

### 5.2 身份与公开端点

- `kind` 必须等于 `-kind`。
- `spec` 必须符合类型规则：监听器匹配 `^[a-z][a-z0-9-]{1,15}/v[0-9]{1,3}$`；其余等于固定值。
- `name`、`version` 非空。
- `meta_json` 必须是 JSON 对象；按类型检查家族级字段（见总则 §4.1）。
- 必需的数据面行为特征：`file` 必须同时含 `cred_handshake_v1` 与 `fs_proto_v2`；`pty` 必须含 `dp_key_v1`；`proxy` 必须含 `proxy_stream_key_v1`（缺任一项 master 会 fail-closed，判不合规）。
- 监听器的 `meta_json.protocol` 必须等于 `spec`。

### 5.3 能力清单

- 解析 JSON，校验 `schema=xt-caps/v1`、`worker.kind`/`worker.spec` 与身份一致、操作 id/risk/数量/长度合法。
- 不要求清单覆盖所有内置操作；但清单里声明的操作必须与节点实现一致（工具只能做结构校验，"声明了但没实现"由启动期自检与人工评审兜底）。

### 5.4 方法探测

- 按 `spec/rpc-manifest.json` 的顺序逐方法调用。
- **必需方法**：返回任何非 `Unimplemented` 的结果（成功或业务失败）都算"方法存在"；`Unimplemented` 算缺失，判不合规。
- **可选方法**：返回业务结果算"已实现"；`Unimplemented` 算"降级"，不判失败；其它错误（`Unknown`/`Unavailable`）判不合规。
- 写方法用最小无效参数探测（空请求/空 ID），期望业务校验拒绝；工具文档明确说明"探测可能触发实现不严谨的节点的副作用，建议对测试节点运行"。
- 流式方法只建立流并立即结束/读取首个响应，不传输大文件。
- 探测顺序固定，输出逐项结果；某项失败不阻断后续项（除非连接断开）。

## 6. 与 master 行为的一致性

- `workercheck` 对 `Unimplemented` 的判定与 master 的降级路径一致：不把可选能力缺失当故障。
- 对 `Unauthenticated`/`Unavailable`/`DeadlineExceeded`/`Canceled`/`Unknown` 的判定与 master 的 `isNodeFault` 一致：视为节点故障（`workercheck` 报错或退出 2）。
- 对 `NotFound`/`InvalidArgument` 等业务结果码：视为"方法已应答"，不判节点故障。
- 工具不模拟 master 的权限、台账、任务编排；它只验证 RPC 契约。

## 7. 接入 master 前的最小清单

1. `make check` 全绿；
2. `workercheck` 退出 0（至少 L2）；
3. 启动横幅打印 16 位接入密钥；
4. 在 master「节点管理」按 `IP + gRPC 端口 + 密钥` 添加成功；
5. 探活后台账 `spec`、`meta_json`、`capability_json` 正确；
6. 至少跑一次真实业务（如 `ListHosts` 或 `SendCommand`）并取回结果。

## 8. 限制

- `workercheck` 无法验证业务语义（如任务是否真的送达后门、插件是否真的执行），这些需要端到端联调。
- 它不能替代 master 的权限模型、审计与审批；那些是 master 侧职责。
- 它假设节点使用明文 gRPC + `access_key`；不支持其它鉴权方式。
- 它不验证数据面（终端 WS、文件直传、代理隧道、裸 TCP 反弹）——数据面按 `docs/rpc-spec.md` 单独验收。
