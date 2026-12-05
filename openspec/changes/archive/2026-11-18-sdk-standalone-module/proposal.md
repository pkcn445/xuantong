# Proposal

## Why

SDK 已经交付给第三方开发者，但 `sdk/` 至今只是主仓 `xuantong` 模块的一个**普通子目录**——它自己没有 `go.mod`，编译时依赖主仓 `pkg/` 下的九个共享底座包（`proto` / `workersdk` / `rpc` / `rpcclient` / `routes` / `sysinfo` / `util` / `safedog` / `beaconcrypto`）与主仓的 `vendor/`。

后果是**SDK 目录本身无法交付**：同事拿到 `sdk/` 编译不过，必须 clone 整个 C2 平台仓库、还要能拉通 Go 依赖。这与「SDK 是给第三方写节点用的东西」的事实相悖——接入门槛被拉高到「理解整个平台仓库结构」，而不是「实现一个业务接口」。内网与离线环境更是直接不可用。

不做的后果：SDK 事实上无法作为源码包分发，第三方接入的第一步是拉平台仓库；共享底座与主仓耦合在同一个模块里，SDK 也永远无法单独演进。

## What Changes

- **新增独立 Go 模块 `xuantong/sdk`**，模块根即仓库的 `sdk/` 目录；该目录**整体可交付**（同事解压即可编译）。
- **九个共享底座包从主仓 `pkg/` 迁入 `sdk/`**，保持**全局单一副本**（迁移，不是复制）：`pkg/proto` → `sdk/proto`、`pkg/workersdk` → `sdk/workersdk`、`pkg/rpc` → `sdk/rpc`、`pkg/rpcclient` → `sdk/rpcclient`、`pkg/routes` → `sdk/routes`、`pkg/sysinfo` → `sdk/sysinfo`、`pkg/util` → `sdk/util`、`pkg/safedog` → `sdk/safedog`、`pkg/beaconcrypto` → `sdk/beaconcrypto`。
- **主仓改用 replace 引用 SDK 模块**：主仓 `go.mod` 增加 `require xuantong/sdk v0.0.0` + `replace xuantong/sdk => ./sdk`；主仓内约 200 个文件的 import 路径随之改写。
- **BREAKING（仅对第三方 import 路径，SDK 尚未对外分发，无存量使用者）**：`xuantong/pkg/proto` → `xuantong/sdk/proto`，`xuantong/pkg/{workersdk,rpc,rpcclient,routes,sysinfo,util,safedog,beaconcrypto}` → `xuantong/sdk/{...}`。SDK 面向使用者的五个包路径**不变**（`xuantong/sdk/{ptyworker,fileworker,listenerworker,ncworker,proxyworker}`），第三方示例代码只需改 `proto` 一处 import（包名仍是 `pb`）。
- **拆出 gin 依赖**：只有内置 worker 使用的控制面 Gin 基座（`ControlGin` / `cors`）从底座包拆到主仓 `pkg/controlgin`；SDK 模块因此只依赖 `grpc` + `protobuf` + `pborman/uuid`，随包分发的 `vendor/` 从约 39MB 降到约 17MB。
- **SDK 模块自带 `vendor/`**：同事断网/内网也能 `go build`，不必配置 module proxy。
- **分发包附 `docs/rpc-spec.md` 副本**：实现数据面（终端 WS、裸 TCP、文件直传、代理隧道）时手边就有协议正文；副本顶部标注事实来源是主仓。
- **`sdk/README.md` 重写接入章节**：模块化导入方式、分发包内容清单、离线构建说明。

## Capabilities

### New Capabilities

（无——本变更不引入新的系统能力，只改变 SDK 的归属与分发形态。）

### Modified Capabilities

- `worker-sdk`: 底座归属从主仓 `pkg/workersdk` 改为 SDK 模块内的单一副本，并新增「SDK 可作为独立源码包分发」这一要求（目录自包含、离线可构建、协议文档随包分发、底座不漂移）。

## Impact

- **协议面：零改动**。本变更**不新增、不修改、不删除任何 RPC 方法与消息**——
  - `pkg/proto/*.proto`（迁至 `sdk/proto/`）：**仅 `option go_package` 的路径字面量**由 `xuantong/pkg/proto;pb` 改为 `xuantong/sdk/proto;pb`，**消息、字段、服务、方法集全部逐字不变**（生成代码仅同步同一处字面量，长度不变）；
  - `docs/rpc-spec.md`：**规范正文零改动**（仅在 SDK 目录内增加一份分发副本）；
  - Beacons 后门模板树（`internal/httpworker/builder/beacons/http/{Linux,Windows,ShellCode/{Windows,Linux}}` 与 C stager 源码树）：**零改动**——它们是独立 module（`trojan_for_linux` / `trojan_for_windows`），不 import 主仓 proto，路由下标 `pkg/routes/layout.go`、控制面 `API[6]`、数据面 `RAPI[7]`、任务类型 `0xA1–0xB5`、token 传输位置、桶权限均不涉及；
  - 规范标识 `http/v1` / `pty/v1` / `file/v2` / `nc/v1` / `proxy/v1` 全部保持不变。
- **进程**：六进程（`cmd/master` 与五类内置 worker）**行为零变化**——只做 import 路径改写；另有 5 处 `workersdk.ControlGin()` 改为 `controlgin.New()`（控制面外观不变：Recovery + CORS + 未匹配路由伪装页）。
- **目录结构**：`pkg/` 下减少九个包（迁入 `sdk/`），新增 `pkg/controlgin/`；`sdk/` 下新增九个底座包、`go.mod`/`go.sum`、`vendor/`、`docs/rpc-spec.md`。
- **依赖**：主仓 `go.mod` 新增一条本地 `replace`（不引入任何新的外部模块）；SDK 模块的外部依赖收敛为 `google.golang.org/grpc`、`google.golang.org/protobuf`、`github.com/pborman/uuid`（版本与主仓一致）。
- **构建与部署**：主仓构建流程（`mise run`、`build.sh`、Docker 多阶段构建）不变——`sdk/` 不被 `.dockerignore` 排除，`go mod vendor` 会跳过嵌套的 `vendor` 目录。
- **兼容与发布**：主仓侧无行为回归；第三方侧仅 `proto` 的 import 路径需改一处。
