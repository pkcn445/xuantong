# Spec Delta

## REMOVED Requirements

### Requirement: 控制台默认以 TLS 提供服务

**Reason**: 控制台默认 https 会把浏览器直连的数据面（终端 WebSocket、文件直传）变成混合内容并被浏览器全部拦截，默认部署下超级终端与文件收发直接不可用；加密能力本身保留，改由运维显式开启。

**Migration**: 想要加密的部署把 `ssl.enabled` 显式置为 `true`——证书来源、证书失败不回落明文、HSTS 与证书指纹的语义全部不变；不需要加密的部署无需任何改动，控制台继续以明文 HTTP 提供服务。

## ADDED Requirements

### Requirement: 控制台默认以明文提供服务且加密由运维显式开启

master MUST 默认以明文 HTTP 提供控制台 API 与前端静态资源。开启加密 MUST 只能由运维显式配置触发；master MUST NOT 在同一监听地址上同时提供明文与加密两套控制台服务；加密开启状态下 TLS 不可用时 master MUST NOT 回落到明文监听。

#### Scenario: 缺省配置下控制台走明文

- **WHEN** 操作员使用未显式开启加密的配置启动 master
- **THEN** 控制台 API 与前端静态资源以明文 HTTP 提供
- **AND** 浏览器直连的数据面不因控制台协议而触发混合内容拦截

#### Scenario: 运维显式开启加密

- **WHEN** 运维把控制台加密开关显式置为开启后启动 master
- **THEN** 控制台以 TLS 提供服务
- **AND** 启动输出给出加密访问地址与证书指纹

#### Scenario: 证书不可用时不回落明文

- **WHEN** 控制台加密处于开启状态但证书缺失或无法加载
- **THEN** master 终止启动并给出失败原因
- **AND** master MUST NOT 在同一地址上以明文继续提供服务

#### Scenario: 加密控制台下明文数据面被浏览器按混合内容拦截

- **WHEN** 运维显式开启加密，而浏览器直连的数据面（终端 WebSocket、文件直传）仍以明文提供
- **THEN** 浏览器按混合内容拦截这些连接，控制台明确告知成因与处置路径
- **AND** 处置路径至少包含：给数据面配置 TLS 反向代理，或由运维把控制台加密重新关闭

## MODIFIED Requirements

### Requirement: 控制台访问地址与证书指纹在启动时可见

master 启动时 MUST 在启动输出中给出控制台的访问地址；加密时该地址 MUST 包含 https 协议并另给本次使用的证书指纹，指纹的呈现方式 MUST 与节点证书指纹一致以便操作员逐字符比对；证书指纹 MUST NOT 包含私钥材料。明文模式下 MUST 说明控制台当前未加密。

#### Scenario: 启动输出给出地址与指纹

- **WHEN** master 启动控制台
- **THEN** 启动输出给出控制台的访问地址
- **AND** 加密时另给本次使用的证书指纹，明文时说明控制台当前未加密

#### Scenario: 指纹可与实际证书比对

- **WHEN** 操作员从浏览器或命令行取到控制台证书并计算指纹
- **THEN** 计算结果与启动输出中的指纹一致
