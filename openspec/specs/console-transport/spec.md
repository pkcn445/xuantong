# console-transport Specification

## Purpose

定义玄同控制台（master 的 HTTP 面）的传输安全：控制台默认以明文 HTTP 提供服务与前端静态资源、加密由运维显式开启、证书来源由运维指定或自动生成且不随重启轮换、启用 TLS 时响应携带 HSTS 头、以及控制台访问地址与证书指纹在启动时可见。本能力只约束控制台这一条链路的传输层；登录凭据与令牌语义属 `auth-session`，进程间 gRPC 的 TLS 属 `rpc-contract`，前端页面行为属 `console-webui`。

## Requirements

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

### Requirement: 控制台证书来源可配置且不随重启轮换

master MUST 支持两种证书来源：运维显式提供的证书与私钥文件，或 master 首次启动时自动生成的自签证书。自动生成的证书 MUST 包含控制台对外可达主机名的名称条目；已存在的证书 MUST 被复用，MUST NOT 随重启轮换；运维提供的证书 MUST 原样使用，master MUST NOT 修改其内容。

#### Scenario: 未提供证书时自动生成自签证书

- **WHEN** 运维未指定证书与私钥且证书目录中尚无证书
- **THEN** master 生成一套自签证书并用于控制台服务
- **AND** 该证书的名称条目包含运维配置的对外可达主机名

#### Scenario: 证书复用不随重启轮换

- **WHEN** master 在证书目录已有证书的情况下重启
- **THEN** 复用同一套证书，证书指纹与重启前一致

#### Scenario: 运维自带证书

- **WHEN** 运维指定了证书与私钥文件路径
- **THEN** master 原样使用该证书提供控制台服务
- **AND** master MUST NOT 修改该证书文件

### Requirement: 启用 TLS 时响应携带 HSTS 头

控制台以 TLS 提供服务时，master MUST 在响应中附带严格传输安全头，指示浏览器在后续访问中只用加密方式连接控制台；控制台以明文提供服务时 MUST NOT 附带该头。

#### Scenario: 加密响应带 HSTS 头

- **WHEN** 操作员以 TLS 访问控制台的任意接口
- **THEN** 响应头中包含严格传输安全指示

#### Scenario: 明文响应不带 HSTS 头

- **WHEN** 控制台以明文方式提供服务
- **THEN** 响应头中不包含严格传输安全指示

### Requirement: 控制台访问地址与证书指纹在启动时可见

master 启动时 MUST 在启动输出中给出控制台的访问地址；加密时该地址 MUST 包含 https 协议并另给本次使用的证书指纹，指纹 MUST 以 64 位十六进制（SHA-256/SPKI）呈现以便操作员逐字符比对；证书指纹 MUST NOT 包含私钥材料。明文模式下 MUST 说明控制台当前未加密。控制台的证书指纹 MUST NOT 与进程间 gRPC 的节点证书指纹互为参照——后者已不再存在。

#### Scenario: 启动输出给出地址与指纹

- **WHEN** master 启动控制台
- **THEN** 启动输出给出控制台的访问地址
- **AND** 加密时另给本次使用的证书指纹，明文时说明控制台当前未加密

#### Scenario: 指纹可与实际证书比对

- **WHEN** 操作员从浏览器或命令行取到控制台证书并计算指纹
- **THEN** 计算结果与启动输出中的指纹一致

#### Scenario: 控制台指纹不依赖节点指纹

- **WHEN** 运维在启用控制台加密后读取启动输出中的证书指纹
- **THEN** 该指纹 MUST 可独立与控制台证书比对得出结论
- **AND** MUST NOT 依赖任何 worker 节点的证书指纹作为比对基准
