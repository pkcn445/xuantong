# Spec Delta

## ADDED Requirements

### Requirement: SDK 交付插件开发包

SDK 模块 MUST 交付一个面向第三方插件作者的插件开发包，MUST 包含：统一的插件包配置模型与清单、参数打包、载荷校验、插件包打包能力、插件构建命令、Beacon API 头文件，以及 BOF 与 ELF 两类示例。该包 MUST 以可被仓外模块导入的公开包形式提供，MUST NOT 依赖平台主仓 `internal/` 下的任何包。SDK 的 `README.md` MUST 列出该包与其构建命令，SDK 的 `Makefile` MUST 提供构建该包与命令的入口。

#### Scenario: 仓外模块可导入插件开发包

- **WHEN** 仓外模块导入插件开发包
- **THEN** 导入 MUST 成功
- **AND** MUST NOT 需要平台主仓的源码

#### Scenario: SDK 文档与构建入口覆盖插件开发包

- **WHEN** 开发者阅读 SDK 的 `README.md` 与 `Makefile`
- **THEN** 两者 MUST 指出插件开发包的导入路径、示例位置与插件构建命令的用法

#### Scenario: 插件构建命令随 SDK 分发

- **WHEN** 开发者只拿到 SDK 目录
- **THEN** 其 MUST 能构建并运行插件构建命令以产出插件包
- **AND** MUST NOT 需要平台主仓或任何额外依赖

## MODIFIED Requirements

### Requirement: SDK 规范文档版本化且与实现同步

SDK MUST 在 `spec/` 下提供带版本标识的规范文档：RPC 总则、五类服务的逐方法规范、监听器插件加载标准、监听器载荷生成标准、插件开发标准与合规等级说明。规范 MUST 使用 `MUST` / `MUST NOT` / `SHOULD` / `MAY` 表达约束，并 MUST 声明所对应的契约版本（`xt-worker-contract/v1`）。

RPC 语义、方法可选性、错误语义或任务内容格式变化时，同一变更 MUST 同时更新：`sdk/proto/*.proto`（若涉及消息）、`sdk/spec/` 对应文档、`spec/rpc-manifest.json` 与 `CHANGELOG.md`。SDK MUST NOT 在 `README.md` 或 `docs/` 中保留与当前架构不一致的鉴权描述（部署级共享令牌、进程间 TLS、双令牌、`cert_dir`、`rpc_token`）。

`docs/rpc-spec.md` 是主仓规范的**分发副本**，MUST 在文件头声明事实来源；副本 MUST 与主仓正文保持同步，仅允许模块内路径前缀改写。

#### Scenario: 规范变更与实现同步

- **WHEN** 有人改变某个 RPC 的可选性或错误语义
- **THEN** 同一变更包含 spec 文档、manifest 与 CHANGELOG 的更新
- **AND** `go test ./conformance/` 能检出 manifest 与 proto 的漂移

#### Scenario: 文档不再描述已下线的鉴权方式

- **WHEN** 检索 SDK 的 `README.md` 与 `docs/`
- **THEN** 不出现 `rpc_token`、`XT_RPC_TOKEN`、进程间 TLS、双令牌鉴权或 `cert_dir` 作为节点配置项的描述
- **AND** 进程间通讯只描述为「明文 gRPC + 本节点 16 位 access_key」

#### Scenario: 分发副本标注来源

- **WHEN** 开发者打开 `sdk/docs/rpc-spec.md`
- **THEN** 文件头声明事实来源是平台主仓的 `docs/rpc-spec.md`
- **AND** 正文与主仓规范语义一致

#### Scenario: 插件开发标准随 SDK 交付

- **WHEN** 第三方插件作者查阅 SDK 的 `spec/` 目录
- **THEN** 其中 MUST 有插件开发标准文档，覆盖插件包结构、配置字段、参数类型与打包、载荷校验与打包流程
- **AND** 该文档 MUST 与插件开发包的实际行为一致
