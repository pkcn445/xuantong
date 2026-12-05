# Proposal

## Why

平台对第三方开发者已有两类收敛入口：节点开发者有 `sdk/listenerworker` 等五包 + `sdk/spec/`（worker-sdk），插件作者有 `sdk/pluginsdk` + `sdk/spec/plugin-development.md`，横向链路作者有 `sdk/spec/lateral-movement.md`。唯独 **beacon（植入体）作者没有任何入口**——listenerworker SDK 的包文档明确写着「后门侧的一切交互都不在 SDK 范围内，按 docs/rpc-spec.md 对应章节与你的协议设计自行实现」，而那套文档是平台内部视角：任务格式表在 §7.5、护栏在 §7.6、文件面在 §6.1/§6.4、密文在 §6.3，caps 门控矩阵散在 master 各 handler 里，唯一可运行的参考实现锁在主仓四棵模板树的构建链中（独立 go1.20 module，第三方拿不到、也不能直接依赖）。

不做的后果：第三方想写一个能收文件、开终端、打横车的 beacon，只能逐节啃主仓内部文档 + 逆向模板树源码；每一家都会在凭据握手、fsproto 分片、AAD 构造、丢失回执这些「错了不报错、只是静默不通」的细节上重新踩一遍坑；写出来的 beacon caps 上报不实（声明了做不到、或做得到不声明），master 侧的 fail-closed 门控形同虚设。生态上，「监听器协议中立」的开放承诺只有一半——监听器一侧有 SDK，与它成对出现的 beacon 一侧是空白。

## What Changes

纯新增，**不改任何线上协议面**（控制面 / 数据面 / RPC / 后门模板全部不动）：

- 新增 **`sdk/spec/beacon-development.md`**：beacon 侧收敛规范（面向 beacon 作者，对齐 `plugin-development.md` / `lateral-movement.md` 的文档范式）——角色与成对开发模型、caps 能力注册表（常量 / 语义 / master 门控点 / 如实声明原则）、任务目录逐类型契约（内容段格式 / 所需 caps / 结果期望 / 平台降级）、主机身份与上线、文件面对接（RAPI 下标 / 凭据握手 / fsproto v2 帧）、密文格式引用、终端面 / 代理面 / 横向面对接、运行时护栏（有界队列 / 丢失回执 / panic 兜底 / 凭据不回显）、Go 契约层 API 索引、监听器侧对接义务、开发路径与自检清单。
- 新增 **`sdk/beaconsdk`** Go 契约层包（SDK 模块内，零第三方新依赖）：任务类型常量与逐类型内容解析、caps 常量全集与拼装、结果信封（token 回带 / sleep 附加字段 / 丢失回执文案）、HostInfo 上报模型、进程列表 v2 JSON schema 类型、文件面帧协议与 AES v3 编解码的 SDK 侧副本（纳入既有逐字节一致守护链）、最小文件面客户端（凭据握手 + HTTP 传输拉取/回传，参数化、无模板树依赖）。
- 新增 **`sdk/examples/beacon-tcp`** 最小 beacon 示例；补全 **`sdk/examples/listener-tcp`** 的后门回连接入循环（示例私有 TCP 行协议：hello / poll / result），两者成对闭环，演示「beacon + 监听器成对开发、平台能力即插即用」的完整路径。
- 同步：`sdk/spec/README.md`（阅读顺序 + 文档关系）、`sdk/CHANGELOG.md`、主仓 `docs/rpc-spec.md` §0.3 与 §7 开头加交叉引用（指向收敛版）、`CLAUDE.md` SDK 段落补一句；主仓 builder 下 parity 测试把 `sdk/beaconsdk` 的 fsproto / aesv3 副本纳入既有「`pkg/` ↔ 四棵树」一致性链（读文件比对，主仓不 import 新包，不动 vendor）。

不涉及路由下标、任务类型、token 传输位置、桶权限的任何改动，因此**无后门模板与 Beacons 源码同步项**；四棵模板树与 master / 前端零改动。

## Capabilities

### New Capabilities

- `beacon-sdk`: 面向第三方 beacon（植入体）作者的开发 SDK 交付面——收敛规范文档（`sdk/spec/beacon-development.md`）、Go 契约层包（`sdk/beaconsdk`：任务编解码 / caps 注册表 / 结果信封 / hostinfo 模型 / 文件面帧与密文副本 / 最小文件面客户端）、配套示例（`sdk/examples/beacon-tcp` 与 `examples/listener-tcp` 闭环）及其文档同步、副本一致性义务。

### Modified Capabilities

（无——`worker-sdk` 的「SDK 只覆盖 master RPC 控制面」约束针对五类节点包，beaconsdk 是另一交付面，不改动其任何 requirement；`beacon-protocol` 是行为基线，本次只引用不修改。）

## Impact

- **受影响进程**：无。六个进程与前端的行为、协议、配置全部不变。
- **SDK 模块（`sdk/`）**：新增 `spec/beacon-development.md`、`beaconsdk/`（含测试）、`examples/beacon-tcp/`；修改 `examples/listener-tcp/main.go`（补 TCP 接入循环，保持既有 0xA8 不透明中转演示）、`spec/README.md`、`CHANGELOG.md`。`sdk/spec/rpc-manifest.json` 不变（无 proto 改动），`make check` 与 `make spec` 漂移测试必须保持通过。
- **主仓**：`internal/httpworker/builder` 下 parity 测试扩展（fsproto / aesv3 的 SDK 副本纳入一致性链，模式同既有 `cipher_parity_test.go` 读 `sdk/beaconcrypto`）；`docs/rpc-spec.md` 两处交叉引用；`CLAUDE.md` 一句。主仓不 import `xuantong/sdk/beaconsdk`，**vendor 无需同步**。
- **协议面**：控制面 / 数据面 / RPC / 后门模板四面零改动；本变更是对既有契约的**收敛转述 + 可复用实现**，契约事实来源仍在 `openspec/specs/beacon-protocol/`、`docs/rpc-spec.md` 与 `sdk/proto/`。
- **风险**：规范转述与事实来源措辞漂移——用「规范同步义务」requirement 约束（任务内容格式或 caps 门控变化时必须同步 beacon-development.md）；SDK 侧 fsproto / aesv3 副本与单一来源漂移——纳入既有逐字节 parity 守护。
