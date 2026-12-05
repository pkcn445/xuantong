# Spec Delta

## MODIFIED Requirements

### Requirement: 按节点类型提供五个 SDK 包

平台 MUST 为五类 worker 节点各提供一个可被仓外模块导入的 SDK 包：`sdk/listenerworker`、`sdk/ptyworker`、`sdk/fileworker`、`sdk/ncworker`、`sdk/proxyworker`。每个包 MUST 对应既有 RPC 规范中的一套服务（`ListenerWorkerService` / `PtyWorkerService` / `FileWorkerService` / `NcWorkerService` / `ProxyWorkerService`），并 MUST 复用 SDK 模块内的 `workersdk` 底座包作为公共底座，MUST NOT 复制其配置读写、接入密钥、gRPC 装配或能力清单实现。该底座包 MUST 是全仓唯一一份——平台主仓与 SDK 分发包 MUST NOT 各自持有一份副本。

SDK 包 MUST NOT 依赖平台主仓 `internal/` 下的任何包——仓外模块无法导入 `internal/`，依赖它等于让 SDK 不可用。SDK 模块内部自用的共享脚手架 MUST 置于该模块的 `internal/` 之下：它对使用者不可导入，但 MUST NOT 影响使用者对五个 SDK 包的导入能力。

监听器节点的 SDK 包 MUST 与具体协议无关：协议身份由使用者在装配选项中声明，SDK MUST NOT 内置协议常量表，MUST NOT 要求实现者实现任何协议专属的可选能力。

#### Scenario: 第三方按节点类型选择 SDK 包

- **WHEN** 开发者要实现一个端口转发代理节点
- **THEN** 其只需导入 `xuantong/sdk/proxyworker`，不接触其余四类包的任何代码

#### Scenario: SDK 不复制公共底座逻辑

- **WHEN** 检查 SDK 五个包的实现
- **THEN** 配置装载、接入密钥读写、双令牌 gRPC 装配、能力清单与菜单校验均调用 SDK 模块内 `workersdk` 底座包的既有导出函数，无第二份实现

#### Scenario: 底座包在全仓只有一份

- **WHEN** 在全仓检索协议消息类型与 worker 底座包
- **THEN** 每种底座包只存在一处定义，平台主仓与 SDK 分发包引用的是同一份

#### Scenario: 监听器 SDK 不绑定具体协议

- **WHEN** 开发者用 `sdk/listenerworker` 实现一个 tcp 协议的监听器
- **THEN** 其无需引用任何 HTTP 专属的概念（控制面路由、流量塑形配置、HTTP 信封）
- **AND** 该 SDK 包内不存在 `http` 命名的协议常量或类型

## ADDED Requirements

### Requirement: SDK 可作为独立源码包分发

SDK MUST 以独立 Go 模块交付，模块目录本身 MUST 自包含——编译 MUST NOT 依赖平台主仓的任何源码文件。SDK 模块 MUST 随包携带第三方依赖的 vendor 目录，使无网络环境可直接构建。SDK 分发包 MUST 附 RPC 通讯规范副本，供实现者离线查阅。协议消息类型与 worker 底座包的导入路径 MUST 随其归属模块一并稳定，使用者改动 MUST 仅限底座包的导入前缀。

#### Scenario: 拿到 SDK 目录即可编译

- **WHEN** 开发者只拿到 SDK 目录（不含平台主仓）并在其中构建
- **THEN** 构建成功，产出可运行的节点程序
- **AND** 构建过程 MUST NOT 需要主仓的源码或依赖目录

#### Scenario: 离线环境构建 SDK

- **WHEN** 开发者在无外网的环境里构建 SDK 模块
- **THEN** 构建成功，MUST NOT 因拉取第三方依赖而失败

#### Scenario: 分发包含协议正文

- **WHEN** 开发者查阅 SDK 分发包
- **THEN** 包内含 RPC 通讯规范文档副本，并标注其事实来源是平台主仓

#### Scenario: 底座导入前缀随模块迁移

- **WHEN** 使用者导入 SDK 的协议消息类型与 worker 底座包
- **THEN** 其导入路径以 `xuantong/sdk/` 为前缀，协议消息类型的包名仍为 `pb`
- **AND** 五个节点包的导入路径保持 `xuantong/sdk/<节点类型>` 不变
