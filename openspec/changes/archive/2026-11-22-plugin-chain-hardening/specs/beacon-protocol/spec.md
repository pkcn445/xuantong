# Spec Delta

## ADDED Requirements

### Requirement: 插件任务的执行期约束

后门执行 0xA8 插件任务时 MUST 受执行期约束：插件挂死、输出过量或架构不匹配 MUST NOT 导致任务永久挂起、MUST NOT 耗尽后门内存、MUST NOT 中断后门心跳；MUST 回报可读的失败原因。Windows 后门对非 BOF 插件的落盘执行路径 MUST 落在后端进程可写的临时目录、文件名 MUST 不可预测、创建时 MUST 独占、MUST NOT 复用既有文件；无论下载成功还是失败 MUST 清理落地文件。

Linux 后门的执行超时、输出上限与架构校验细则归属 `linux-plugin-loader` 能力，BOF 入口超时归属 `bof-loader` 能力；本要求只约束跨平台通则与 Windows 落盘路径。

#### Scenario: 插件异常不拖住后门

- **WHEN** 插件挂死、输出过量或架构与目标主机不符
- **THEN** 后门 MUST 结束该任务并回报可读的失败原因
- **AND** MUST 继续按心跳节奏运行
- **AND** MUST NOT 因该插件耗尽后门内存

#### Scenario: Windows 非 BOF 插件落地路径不可预测

- **WHEN** Windows 后门执行非 BOF 插件任务
- **THEN** 落地文件 MUST 位于后端进程可写的临时目录
- **AND** 文件名 MUST 不可预测，MUST NOT 复用既有文件
- **AND** 无论下载成功还是失败 MUST 清理该落地文件
