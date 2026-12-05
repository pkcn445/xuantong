# deployment-bootstrap 增量规格

## MODIFIED Requirements

### Requirement: 引导输出部署所需信息且不泄露到持久化存储

`--init` 成功后 MUST 打印实际使用的配置文件绝对路径；worker MUST 打印 16 位接入密钥、接入密钥文件路径、节点名、gRPC 地址与路由前缀；master MUST 打印控制台监听、数据库路径与控制台访问地址（控制台前端已内嵌进二进制，不再存在静态资源目录，MUST NOT 要求运维配置或查看该目录）。引导 MUST NOT 把上述密钥写入任何数据库、日志文件或审计日志；密钥只出现在终端输出与权限为 `0600` 的配置/密钥文件中。

#### Scenario: worker 引导后可直接录入节点

- **WHEN** 操作员执行 `xuantong-pty-worker --init` 或 `xuantong-proxy-worker --init`
- **THEN** 终端输出包含 16 位接入密钥、`key.txt` 路径、gRPC 监听地址与随机路由前缀
- **AND** 输出中提示 proxy 节点的转发绑定地址与端口区间
- **AND** 输出的接入密钥与 `key.txt` 内容一致

#### Scenario: 引导不产生审计数据

- **WHEN** 操作员执行任一进程的 `--init`
- **THEN** 审计日志中 MUST NOT 出现任何引导记录
