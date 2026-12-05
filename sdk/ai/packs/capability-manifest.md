---
id: capability-manifest
type: pack
title: 能力清单与行为特征
---

# 功能包：能力清单（`capability_json`）与行为特征（`features`）

## 适用项目

所有 worker 节点（`worker-listener` / `worker-file` / `worker-pty` / `worker-nc` / `worker-proxy`）。建议在实现任何可选能力之前先读。

## 它解决什么

master 不读你的代码，只读 `GetStatus` 里的三份 JSON 决定：

- **`capability_json`（`xt-caps/v1`）**：你支持哪些**业务操作** → 决定 MCP 工具目录与操作员入口是否出现（fail-closed：没声明就不出现）。
- **`features`**：节点支持哪些**运维动作/数据面能力** → 决定数据面编排是否对你开放（如 `dp_key_v1`、`cred_handshake_v1`）。
- **`meta_json`**：家族级地址/路由/端口 → 决定 master 往哪里拨、后门往哪里连。

三者都不参与调度路由，但错一个就会「节点在线但入口消失」或「入口出现但任务必然失败」。

## 规范与 SDK

| 内容 | 位置 |
|---|---|
| 家族级字段、features 表、清单语义 | `spec/rpc-contract.md` §4 |
| 各类型清单要求 | `spec/rpc/{listenerworker,fileworker,ptyworker,ncworker,proxyworker}.md` |
| 清单结构与校验 | `sdk/workersdk/capability.go` |
| 缺省清单与裁剪 | `workersdk.BuiltinCapability` / `DefaultListenerCapability` |
| features 常量 | `sdk/workersdk/meta.go` |

## 实现步骤

### 1. 声明 features（与实现严格一致）

| 特征 | 何时声明 | 不声明时 master 行为 |
|---|---|---|
| `builder_v1` | listener 实现了 `Builder` | 不显示编译徽标，生成菜单按未实现降级 |
| `console_v1` | listener 实现了 `ConsoleProvider` | 控制台入口回可读提示 |
| `host_command_v1` | listener 实现了 `HostCommandProvider` | 主机后门指令回未实现 |
| `lateral_v1` | listener 实现了 `LateralProvider`（且必须有 `builder_v1`） | 横向入口回「节点未升级」 |
| `lateral_relay_v1` | listener 开启 `lateral.relay` 白名单中继（`OPEN(connect)` 代拨 / `OPEN(relay)` 多级） | 自述型提示，不硬门控；未声明时 master 不承诺经该节点中继可用 |
| `dp_key_v1` | pty 支持终端面会话密钥 | fail-closed，不编排超级终端 |
| `cred_handshake_v1` | file 支持数据面凭据握手（必需） | fail-closed，不编排文件/插件/注入 |
| `cred_store_v1` | file 实现凭据本 | 凭据本入口隐藏 |
| `proxy_stream_key_v1` | proxy 支持 per-stream 密钥（必需） | fail-closed，不编排端口转发 |
| `socks5_v1` | proxy 监听口支持 SOCKS5 动态目标（`mode=socks5`） | fail-closed：拒绝创建 `mode=socks5` 转发 |
| `upstream_v1` | proxy 支持本机出口与互联通道（`exit_mode=worker/upstream`、实现 `UpstreamLinkProvider`） | fail-closed：拒绝 `exit_mode=worker/upstream` 与互联通道编排 |
| `port_probe_v1` | proxy 实现 `PortProber`（端口探测） | 端口推荐/校验入口降级为手填端口 |
| `fs_proto_v2` | file 支持文件面协议 v2（文件节点的实际必需项） | fail-closed：文件投递/回传与注入链路拒绝编排 |

使用 SDK 时，`Options.Features` 与可选接口实现不一致会在**启动期拒绝启动**；这是保护，不是障碍。

### 2. 选择清单策略

- **监听器：整体采用语义。** 你提供的清单就是完整清单，master 不补内置操作。这样才能表达「我的后门不支持注入/进程克隆/终端」。
- 不给清单（`Options.Capability=nil`）时，SDK 给出**最小缺省清单**：核心 `Service` 操作 + 已实现可选接口对应的操作，可选接口未实现时对应操作被裁掉。
- **依赖后门或其它数据面节点的操作默认不声明**：`host.inject`、`host.clone`、`host.proc.kill`、`host.terminal.*`、`proxy.forward.create`、`host.file.*`、`plugin.load` 等；需要时由实现者显式声明（并且通道必须真的支持）。
- **非监听器类型**：`Options.ExtraCapability` 在内置清单上追加操作；不要声明未实现的可选方法对应的操作。

### 3. 清单结构（`xt-caps/v1`）

```json
{
  "schema": "xt-caps/v1",
  "worker": { "kind": "listener", "spec": "tcp/v1" },
  "operations": [
    {
      "id": "host.list",
      "title": "列出受控主机",
      "description": "给 AI 看的操作说明（≤2048 字符）",
      "category": "主机管理",
      "risk": "safe",
      "params": {
        "type": "object",
        "properties": { "host_id": { "type": "string", "description": "主机标识" } },
        "required": ["host_id"]
      }
    }
  ]
}
```

约束：

- `schema` 必须 `xt-caps/v1`；`worker.kind`/`worker.spec` 必须与 `GetStatus` 一致。
- 操作 `id` 匹配 `^[a-z0-9][a-z0-9_.]{0,63}$`，最多 64 个操作、整份 ≤64 KiB。
- `risk` 只能 `safe` / `normal` / `dangerous`（`dangerous` 在 MCP 面走人工审批）。
- 参数 schema 只支持顶层 `object` 与 `string`/`integer`/`number`/`boolean`/`array`/`object` 属性。
- 清单**绝不包含**密钥、令牌、会话凭证或任何秘密。
- 只声明**实际实现**的操作：未实现的可选能力不得声明；声明了就要能跑通。

### 4. 自检

- SDK 启动期会校验清单结构、kind/spec 一致、可选接口与声明匹配；不符合直接启动失败。
- `workercheck` 的 `capability` 项会校验 `xt-caps/v1`、kind/spec 一致与结构合法性；**它无法验证业务语义**（「声明了但没实现」需人工评审或联调）。
- 控制台台账里的 `capability_json` 与 `features` 只在添加/探活时刷新——升级后记得探活。

## 验收

- [ ] `workercheck` 的 `capability` 项 PASS；
- [ ] 控制台节点列表的 `spec`、`features` 与实现一致；
- [ ] 清单里每个操作都有对应实现，且没有遗漏已实现能力；
- [ ] 未实现的可选能力没有出现在清单里；
- [ ] `meta_json` / `capability_json` 中无密钥材料。

## 常见错误

- 声明 `host.inject` 但通道根本不支持 `0xB4`；或实现 `Builder` 却忘记 `builder_v1`。
- 监听器给了不完整清单（期望 master 补内置操作）——监听器是整体采用语义。
- 分页（`PagedLister`）不是业务操作，不需要也不应该造一个能力操作。
- 把凭据/一次性 token 放进清单描述或参数默认值。
