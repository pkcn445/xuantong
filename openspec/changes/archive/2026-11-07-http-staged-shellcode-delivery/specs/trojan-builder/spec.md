# Spec Delta

## ADDED Requirements

### Requirement: stager 编译期嵌入分段拉取路由

http_bind_worker 编译 stager 时 MUST 把目标文件节点的数据面地址、端口与 RAPI[5] 分段拉取路由写入 C 源码占位符；目标数据面路由不足 7 条或取不到下标 5 时 MUST 返回明确错误并中止生成，MUST NOT 产出会访问错误路径的加载器。新 stager MUST 优先使用该路由分段拉取，并在路由不可用时回退旧 `/api/v1/getcode`。

#### Scenario: 生成带分段路由的 stager

- **WHEN** master 选择了一个已上报 7 条数据面路由的文件节点并请求生成 stager
- **THEN** 编译前的 C 源码 MUST 被替换为目标节点的地址、端口与 RAPI[5] 路由
- **AND** 产物 MUST 仍以十六进制文本推送到该文件节点的 shellcode 分区

#### Scenario: 数据面路由不足

- **WHEN** 目标文件节点的 meta 中数据面路由少于 7 条
- **THEN** http_bind_worker MUST 返回明确错误并中止生成
- **AND** MUST NOT 产出会因下标越界或错误路由而失联的 stager

#### Scenario: 旧文件节点回退

- **WHEN** 新 stager 请求 RAPI[5] 路由但目标文件节点未挂载该通道
- **THEN** stager MUST 检测不到 `X-Stage-Total` 并回退到旧 `/api/v1/getcode`
- **AND** 回退路径 MUST 复用既有 JSON hex 解析语义
