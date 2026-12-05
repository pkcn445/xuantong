# Spec Delta

## ADDED Requirements

### Requirement: 插件声明架构必须与目标主机匹配

master MUST 在申请任何一次性凭据之前比对插件声明的架构与目标主机的架构：插件声明了架构且与目标主机不一致时 MUST 拒绝下发并说明插件架构与目标主机架构，MUST NOT 铸发凭据、MUST NOT 下发 0xA8。插件未声明架构时 master MUST 跳过该前置校验，由后端在执行前按插件真实字节校验，master MUST NOT 因此拒绝。

架构比对的取值 MUST 归一化到主机上报的架构口径（`x64`/`x86_64`/`amd64` 视为同一架构，`aarch64`/`arm64` 视为同一架构），MUST NOT 因声明写法不同而误判。

#### Scenario: 架构不符被拒绝

- **WHEN** 插件声明的架构与目标主机架构不一致
- **THEN** master MUST 拒绝下发并说明插件架构与目标主机架构
- **AND** MUST NOT 向文件节点申请 PULL 凭据
- **AND** MUST NOT 下发 0xA8

#### Scenario: 未声明架构时跳过前置校验

- **WHEN** 插件未声明架构
- **THEN** master MUST 继续按既有编排校验节点、主机与对象
- **AND** MUST NOT 因缺少声明而拒绝下发

#### Scenario: 声明写法不同但架构一致

- **WHEN** 插件声明 `x64` 或 `x86_64` 而目标主机架构为 `amd64`
- **THEN** master MUST 视为架构一致并继续编排
