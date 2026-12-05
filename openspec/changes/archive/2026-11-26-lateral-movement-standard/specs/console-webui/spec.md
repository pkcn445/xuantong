# Spec Delta

## ADDED Requirements

### Requirement: 主机详情提供横向链路面板

主机详情 MUST 提供「横向链路」入口，面板至少展示：

- 当前主机是**出口父级**还是**内网叶子**；
- 叶子的父级主机、根主机、深度、传输（`smb`/`tcp`）、方向（`bind`/`reverse`）、地址与链路状态；
- 父级的子链路列表（子主机、传输/方向、状态、创建时间、备注）；
- 叶子与父级都按链路状态提供「断开链路」；
- `pending`/`offline` 链路提供「启动链路/重新下发」。

面板数据 MUST 来自 listener 节点返回的 `HostInfoMsg.lateral` 与 `ListLateralLinks`；MUST NOT 在前端伪造父子关系或在线状态。MUST NOT 展示 `link_key`、`relay_key` 或 0xB6 正文。

#### Scenario: 内网主机详情

- **WHEN** 操作员打开一台 `lateral.parent_host_id` 非空的主机
- **THEN** 面板 MUST 显示父级、根、深度、传输、方向、地址与状态
- **AND** MUST 提供「断开链路」；已断开的链路 MUST 提供「重新下发」

#### Scenario: 父级主机详情

- **WHEN** 操作员打开一台在线且 `caps` 含 `lateral_parent_v1` 的主机
- **THEN** 面板 MUST 列出其子链路并显示「创建链路」入口
- **AND** 子链路 MUST 可逐条断开

#### Scenario: 不展示密钥

- **WHEN** 面板加载或刷新
- **THEN** 任何响应/前端状态 MUST NOT 含 `link_key`/`relay_key`
- **AND** 任务摘要中的 `relay_key` MUST 显示为 `***`

### Requirement: 主机列表标识内网主机

主机列表 MUST 对 `lateral.parent_host_id` 非空的主机显示「内网」标识，并在提示中给出父级主机名或 IP；MUST NOT 把内网主机与直连主机在状态口径上区别对待（在线/离线仍按同一 grace 判定）。列表 SHOULD 支持按「内网/直连」筛选；不实现筛选时 MUST 至少提供可见标识。

#### Scenario: 列表标识

- **WHEN** 主机列表包含一台经链路接入的主机
- **THEN** 该行 MUST 显示「内网」标识与父级信息
- **AND** 其在线状态 MUST 与既有直连主机使用同一判定

#### Scenario: 直连主机无标识

- **WHEN** 主机通过直连控制面上线
- **THEN** 列表 MUST NOT 显示「内网」标识
- **AND** MUST NOT 出现空白的父级提示

### Requirement: 创建横向链路对话框按能力与平台约束

「创建链路」对话框 MUST 至少包含：目标主机/IP、传输（`smb`/`tcp`）、方向（`bind`/`reverse`）、管道名或端口、目标系统/架构、技术（v1 仅 `manual`）、备注，以及**叶子载荷落点文件节点**。传输/方向 MUST 按父级 `caps` 与平台过滤：SMB 只对 Windows 父级+Windows 目标开放；TCP 对跨平台开放；未声明的组合 MUST 置灰并给出原因。无在线文件节点时 MUST 禁止提交并说明。

提交 MUST 只调用 master 的创建接口；成功后 MUST 展示可下载的叶子载荷（object key/sha256/大小）与「启动链路」按钮。对话框 MUST NOT 直接持有或展示 `relay_key`/`link_key`，MUST NOT 允许浏览器直接调用 worker 的 `GetLateralTask`。

#### Scenario: SMB 选项按平台过滤

- **WHEN** 父级是 Linux 主机
- **THEN** 传输下拉 MUST NOT 提供 `smb`
- **AND** MUST 给出「SMB 需要 Windows 父级」的原因

#### Scenario: 创建后展示载荷

- **WHEN** 创建接口成功返回 object key 与 sha256
- **THEN** 对话框 MUST 展示载荷下载入口与校验值
- **AND** MUST 提示操作员先投递/执行载荷再点「启动链路」

#### Scenario: 启动链路不经过浏览器

- **WHEN** 操作员点「启动链路」
- **THEN** 前端 MUST 只调用 master 的 start 接口
- **AND** MUST NOT 在请求/响应中传输 0xB6 正文或 `relay_key`
