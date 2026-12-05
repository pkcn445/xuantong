# Design

## Context

既有 SDK 交付面（worker-sdk、plugin-sdk）都不覆盖 beacon 侧；beacon 契约的事实来源有三层：`sdk/proto/`（机读）、`openspec/specs/beacon-protocol/`（行为基线）、`docs/rpc-spec.md` §6/§7（通讯规范视角），另有四棵模板树作为唯一可运行参考实现（独立 go1.20 module + vendor，锁在主仓构建链内，第三方不可 import）。文件面帧协议与密文实现的主仓单一来源在 `pkg/beacondp` / `pkg/crypto`，模板树副本由 builder 下 parity 测试守护；SDK 模块内已有同模式先例（`sdk/bof`、`sdk/beaconcrypto`、`sdk/lateral`）。

## Goals / Non-Goals

**Goals:**

- 第三方在只有 `sdk/` 目录的环境里，靠规范文档 + 契约层包 + 示例即可写出对接平台完整能力的 beacon（与自研监听器成对）。
- 契约层零新增第三方依赖（纯标准库 + 既有 vendor），可离线构建测试。
- 主仓与模板树零改动（除 parity 测试扩展与两处文档交叉引用），无任何协议面变化。

**Non-Goals:**

- 不迁移文件面帧协议 / 密文实现的单一来源（仍以 `pkg/beacondp` / `pkg/crypto` 为源，SDK 持副本；迁移到 SDK 模块另立变更）。
- 不抽取模板树业务实现：终端 / 代理 / 横向客户端、任务执行体、调度循环、HTTP profile 控制面栈一律不进 SDK（三面只给全线格式规范，代码留第三方或后续变更）。
- 不提供 WebSocket 传输的文件面客户端（v1 只做 HTTP 传输，见决策 4）。
- 不做 C/C++ beacon 头文件；不改 proto / 路由下标 / 任务类型 / 令牌位置 / 桶权限；不动 master、前端、四棵模板树与主仓 vendor。

## Decisions

**1. 规范文档是「收敛转述」，不是第二事实来源。**
`sdk/spec/beacon-development.md` 面向 beacon 作者重组既有契约（任务目录 / caps 门控 / 数据面 / 护栏），文档内声明层级：与 `sdk/proto/`、`openspec/specs/beacon-protocol/`、`docs/rpc-spec.md` 冲突时以事实来源为准。备选「直接把 rpc-spec §7 扩写成双受众文档」被否：平台内部视角与开发者视角的详略取舍互相冲突，塞进一份文档两头都难读；收敛版 + 交叉引用与 `plugin-development.md` / `lateral-movement.md` 的既有范式一致。

**2. 契约层包零依赖、纯标准库。**
`sdk/beaconsdk` 只用标准库。不 import 主仓 `pkg/`（sdk 模块须独立交付，主仓包不随 SDK 分发）；不做「主仓反向依赖 SDK 再别名转发」（会引入 vendor 同步与构建顺序耦合，且本次主仓不需要消费这些类型）。任务编解码为纯字符串解析，caps / 丢失回执为常量——足以支撑「按需参考开发」，重实现（执行体、通道）刻意不进包。

**3. fsproto / aesv3 采用「SDK 副本 + 既有 parity 链扩展」，不迁移单一来源。**
备选是把单一来源迁到 SDK、`pkg/` 改为消费 SDK（`sdk/bof` 的先例）。被否的原因：`pkg/beacondp` / `pkg/crypto` 的消费方横跨 master 与 fileworker，迁移要动主仓代码、vendor 与构建链，违背本变更「纯新增」的边界。采用副本后一致性由测试守护：扩展 builder 下 parity 测试为三方比对（`pkg/` 单一来源 ↔ `sdk/beaconsdk` 副本 ↔ 四棵模板树副本，除包名与 import 前缀外逐字节一致），主仓不 import SDK 包、不动 vendor。树内既有两方比对升级为三方，闭合传递链。

**4. 文件面客户端只实现 HTTP 传输。**
HTTP 的 check/work/end + `X-VB-Session` 是 0xA3/0xB4 的固定通道，也是第三方最易实现、最易排错的路径（纯 `net/http`，无 WS 生命周期）；WS 传输需要 gorilla/websocket 与连接管理，v1 引入即破坏「零新增依赖」。规范文档言明 WS 传输的帧格式与编译期二选一语义，指引自实现。客户端参数化（地址 / 凭据 / 路由 / 目标路径全由调用方传入），不依赖任何配置文件形态——与树内 `fsclient` 的差异只在装配层，线上行为以针对假节点（httptest）的帧级一致性测试守护。

**5. 示例用示例私有的行分隔 JSON TCP 协议，不复用 HTTP profile。**
第三方路径是「自有监听器 + 自有 beacon」：内置 HTTP 监听器的载荷证明要求 builder 编译期注入 `PAYLOAD_KEY`，第三方 beacon 对接内置监听器**按设计不可行**，规范中言明而非绕过。示例协议（hello / poll / result）在两端文件头显著标注「示例私有协议，不是平台契约」；listener-tcp 的接入循环只做台账登记、任务送达与 `(host_id, token)` 回写，既有 0xA8 不透明中转演示保持原样。

**6. 常量与文案和内置后门逐字对齐。**
caps 常量、丢失回执正文（「结果丢失：本地结果队列已满，该任务的结果未能上报」）、任务类型字面量与树内一致，漂移由单元测试比对树内源文件守护（同 parity 的读文件比对模式，不 import）。

**7. 无破坏性协议演进。**
本变更不产生新旧规范并存问题；后续若契约层随事实来源演进，按 `xt-worker-contract/v1` 既有口径（additive 不升版本、任务内容格式变更属破坏性须提变更）处理。

## Risks / Trade-offs

- [规范转述与事实来源漂移] → 同步义务写进 requirement：任务内容格式 / caps 门控 / 帧协议变化的提案必须把 `beacon-development.md` 与契约层列入同步清单；归档评审时核对。
- [SDK 副本与单一来源漂移] → 三方 parity 测试进主仓 `go test ./internal/httpworker/builder/...`，与既有守护同一入口。
- [示例协议被误当平台契约] → 两端文件头与规范文档双重标注；协议字段名刻意与平台术语区分。
- [SDK 文件面客户端与树内实现行为分歧（HTTP 超时、重试策略等非帧级差异）] → 帧级一致由测试守护；策略级差异在文档中标注「以规范为准，实现自由」；后续抽取收敛后自然消除。
- [caps 收录不全或门控点描述失实] → 实施任务里有一项「对照 master 各编排 handler 的 caps 检查逐项核对注册表」的专项，验证方式明确。

## Migration Plan

纯新增，无存量迁移：交付物全部是新文件 + 两处文档交叉引用 + parity 测试扩展。回滚即删除新增文件、还原示例与文档改动；不涉及任何数据、配置或线上行为。
