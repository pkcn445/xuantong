# Spec Delta

## MODIFIED Requirements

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
