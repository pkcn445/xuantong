# Design

## Context

`pkg/` 下有九个包构成 worker 节点的公共底座：`proto`（生成的 gRPC/protobuf 契约）、`workersdk`（配置读写、接入密钥、gRPC 装配、能力清单、meta 结构、控制面 Gin 基座）、`rpc`（进程间 TLS 与双令牌）、`rpcclient`（按需拨号的客户端）、`routes`（路由下标布局）、`sysinfo`（平台资源采样）、`util`、`safedog`、`beaconcrypto`。

SDK（`sdk/`）编译时依赖其中八个（`rpcclient` 仅测试用），依赖关系是单向的：`sdk/` → `pkg/` → 第三方模块。仓内**没有任何代码反向依赖 `sdk/`**——SDK 是叶子。

现状约束：

- 全仓只有一份 proto。protobuf 运行时按「proto 文件路径 + proto 包名」做全局注册，同一份 `.proto` 的两个副本**不能链进同一个二进制**（会 panic），因此「复制一份 proto 给 SDK」不是无代价的选项。
- `pkg/workersdk` 里只有 `ControlGin()` 与 `cors()` 用到 gin；SDK 用到的 45 个 `workersdk` 导出符号里**没有一个**是 gin 相关。gin 会拖进 quic-go、mongo-driver、ugorji/codec、go-playground 等一整套树。
- 主仓有 `vendor/`（已入 git），SDK 靠主仓的 vendor 编译；SDK 自己没有 `go.mod`。
- 本机没有 `protoc` / `protoc-gen-go`，proto 代码只能改不能重新生成。
- Beacons 四棵模板树是独立 module（`trojan_for_linux` / `trojan_for_windows`），不 import 主仓 proto——主仓 proto 换路径对它们无影响。

## Goals / Non-Goals

**Goals:**

- `sdk/` 目录自包含：只拿这个目录就能编译、测试、运行节点。
- 底座保持**全局单一副本**，不引入第二份实现（与 `worker-sdk` spec 的既有要求一致）。
- SDK 模块的外部依赖收敛到最小集合，随包 vendor 后体积可控。
- 主仓侧行为零回归：六进程的构建、运行、部署流程完全不变。

**Non-Goals:**

- 不改动任何协议面：proto 消息/字段/服务/方法、后门路由下标、任务类型、token 传输位置、桶权限、Beacons 模板树。
- 不改动 SDK 对使用者的公开 API 语义：`Service` 接口、选项、能力声明模型、装配入口全部保持原样。
- 不把五个内置 worker 迁移到 SDK 上（它们各自有协议专属逻辑，迁移是另一个量级的变更）。
- 不做包管理器发布（Go module proxy / 私有 git 源），只做源码目录分发。
- 不改主仓的构建与部署流程（`mise run`、`build.sh`、Docker 多阶段构建）。

## Decisions

### 底座归属：迁入 SDK 模块，而不是复制一份

**选择**：九个底座包从 `pkg/` 物理迁入 `sdk/`，成为 `xuantong/sdk` 模块的一部分；主仓 `go.mod` 用 `require xuantong/sdk v0.0.0` + `replace xuantong/sdk => ./sdk` 引用。

**理由**：

- 复制方案会让 proto 有两份。protobuf 全局注册按文件路径 + 包名冲突，两个副本一旦链进同一个二进制就 panic——这不是理论风险，而是「有人在同一个程序里同时用主仓和 SDK」时必然踩到的坑。
- 复制方案会让 `pkg/workersdk` 与 `sdk/workersdk` 长期漂移。仓库里已有的先例（`pkg/crypto` 与四棵模板树的 `tools/aestools.go`、`pkg/bof` 与 `core/bof`）是靠「逐字节一致 + parity 测试」守护的复制方案，代价是每次改底座都要记得同步四处、同步更新 parity 测试。
- 迁移方案让全仓只剩一份 proto，漂移在结构上不可能发生，也不需要 parity 测试。

**代价**：主仓约 200 个文件的 import 路径要改写（纯机械替换）；主仓 `go.mod` 多一条本地 `replace`；`pkg/` 少了九个包。

**被否决的替代方案**：

- *复制 + parity 测试*：改动面小，但复制漂移与 proto 双注册风险都要额外机制去堵。
- *打包脚本（仓库结构不动，分发时组装）*：仓库侧最干净，但同事拿到的是脚本产物，对 SDK 的改动无法直接回流仓库，迭代链路变长；且 SDK 与主仓的 import 路径仍然是两套，第三方看到的示例与实际不符。

### 模块名与导入路径

**选择**：模块名 `xuantong/sdk`，模块根即 `sdk/` 目录。于是 `sdk/ptyworker` 的导入路径是 `xuantong/sdk/ptyworker`——**与今天完全一致**；底座包的导入路径变为 `xuantong/sdk/proto` 等。

**理由**：SDK 尚未对外分发，无存量使用者需要迁移；而底座包路径变更只影响一处 import（`pb "xuantong/pkg/proto"` → `pb "xuantong/sdk/proto"`，包名仍是 `pb`，示例代码里其余部分不动）。

**被否决的替代方案**：模块名取 `xuantong`、根放 `sdk/`——那 `sdk/ptyworker` 就变成 `xuantong/ptyworker`，五个包的路径全变，代价更大。

### 拆出 gin：控制面基座归主仓

**选择**：把 `ControlGin()` 与 `cors()` 从底座包拆到主仓新包 `pkg/controlgin`，5 个内置 worker 的调用点改为 `controlgin.New()`。SDK 模块因此不依赖 gin。

**理由**：

- 控制面 Gin 基座（Recovery + CORS + 未匹配路由伪装页）服务的是**内置 worker 的后门控制面与操作面**，第三方用 SDK 写的节点不挂这些路由——SDK 从未使用 `ControlGin`。
- gin 依赖树会把 SDK 的 vendor 从约 17MB 推到约 39MB，并给第三方带来一整套与「写一个 gRPC 节点」无关的供应链面。

**代价**：主仓多一个包、5 处调用点改名。控制面外观（Recovery + CORS + 伪装页）逐字不变。

**被否决的替代方案**：保留 gin 在底座包里（SDK 一起带着）——只是多 22MB vendor 与一棵无用依赖树，没有功能收益。

### proto 的 go_package 与生成代码

**选择**：七个 `.proto` 的 `option go_package` 改为 `xuantong/sdk/proto;pb`；十三个 `.pb.go` 里内嵌的同一处字面量同步替换。

**事实**：`.pb.go` 的 rawDesc 里嵌着 `xuantong/pkg/proto;pb`（长度前缀 `\x15` = 21 字节）。`pkg` 与 `sdk` 同为 3 字节，**替换后长度不变，长度前缀无需调整**，是等长文本替换。本机无 protoc，走这条路线而非重新生成。

**配套**：`sdk/proto/protogen.sh` 的输出参数改为 `--go_out=.. --go_opt=module=xuantong/sdk`（脚本已 `cd` 到自身目录，`..` 即 `sdk/`，产物落到 `sdk/proto/`），使日后重新生成的结果与仓库内一致。

**验证**：新增一条描述符往返测试，用 `protodesc.ToFileDescriptorProto` 断言 `go_package` 为 `xuantong/sdk/proto;pb`——手改 rawDesc 出错时立刻暴露，而不是等到运行时行为异常。

**为什么不干脆不改**：go_package 在 protobuf 运行时无语义作用（注册用的是文件路径与 proto 包名），保持旧字符串也不会出错。改它是为了让「仓库里的 `.proto`」与「仓库里的 `.pb.go`」在语义上自洽，避免日后有人重新生成时看到一份无法解释的 diff。

### 依赖与 vendor

**选择**：SDK 模块 `go.mod` 只 require `google.golang.org/grpc`、`google.golang.org/protobuf`、`github.com/pborman/uuid`（版本与主仓一致）；SDK 目录内提交自己的 `vendor/`（与主仓 `vendor/` 已入 git 的做法一致）。

**注意**：本机 Go module 缓存里只有 grpc v1.62.0 / protobuf v1.34.2，`go mod tidy` 需要联网拉 v1.85.0 / v1.36.12。无网络时的兜底是从主仓 `vendor/` 复制对应第三方源码并照主仓 `vendor/modules.txt` 的三段格式手写 `sdk/vendor/modules.txt`。

**主仓侧**：主仓 `go mod vendor` 会把 `xuantong/sdk` 的包复制进 `vendor/xuantong/sdk/`；`go mod vendor` 跳过嵌套的 `vendor` 与 `testdata` 目录，因此 `sdk/vendor/` 不会被复制进去，两份 vendor 互不污染。

## Risks / Trade-offs

- **主仓 ~200 个文件改 import** → 纯机械替换（带引号精确匹配，避免 `rpc` 误伤 `rpcclient`），`go build ./... && go test ./...` 全量兜底；`git diff --stat` 复核只动 import 行。
- **本机无 protoc，rawDesc 靠等长文本替换** → 等长替换不改任何字节偏移；用 `protodesc` 往返测试断言 go_package；失败时的兜底是保持旧 go_package 字符串不动（该字段运行时无语义影响）。
- **`go mod tidy` 需要联网** → 兜底路径是照主仓 vendor 复制 + 手写 modules.txt。
- **两模块并存期** → 设计上排除：全仓只有一份 proto；主仓不 import SDK 的五个对外包，SDK 不 import 主仓。没有「两份 proto 同时链进一个二进制」的可能。
- **底座迁出主仓 `pkg/`** → 主仓 `pkg/` 的公共底座语义变化（配置/密钥/gRPC 装配改从 `xuantong/sdk/workersdk` 来）。这是本变更的核心代价，用 spec 里「底座全仓唯一一份」的要求把它固定下来。
- **SDK 分发包里的 `docs/rpc-spec.md` 是副本** → 会与主仓漂移。副本顶部标注事实来源是主仓；主仓的 `docs/rpc-spec.md` 仍是唯一事实来源。
