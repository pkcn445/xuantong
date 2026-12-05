# Spec Delta

## MODIFIED Requirements

### Requirement: 监听器对 0xA8 内容只做不透明中转

监听器 MUST 把 `SendCommand` 的 `content` 视为不透明字节串：原样入队、原样送达，MUST NOT 解析、重排、截断、补全、转义或替换其中任何字段。

监听器 MUST NOT 消费、持久化或记录第 2 段的文件面凭据，MUST NOT 代替后门访问文件节点，MUST NOT 解析 BOF 参数、文件类型或执行方式并据此改变任务行为。任务日志、`GetTaskResults` 与错误信息中的凭据段 MUST 脱敏。任务日志的持久化副本 MUST NOT 保留 BOF 插件第 5 段的参数正文，MUST 只保留其字节数；该脱敏 MUST 只作用于持久化副本，MUST NOT 影响入队与送达的内容。

#### Scenario: 监听器原样中转插件加载任务

- **WHEN** master 下发 `0xA8` 且内容含 `|` 分隔的五段
- **THEN** 监听器入队与送达的内容与请求逐字节一致
- **AND** 监听器不解析 base64、不校验插件类型、不改写参数段

#### Scenario: 凭据不回显

- **WHEN** 监听器记录任务日志或返回错误
- **THEN** 日志与错误信息 MUST NOT 包含第 2 段凭据
- **AND** 监听器 MUST NOT 把凭据保存到磁盘或长期内存表

#### Scenario: 未知任务类型不被丢弃

- **WHEN** master 下发一个监听器不认识的任务类型
- **THEN** 监听器仍原样入队与送达
- **AND** 由后门回报「不支持」，监听器不会因类型未知而拒收

#### Scenario: 任务日志不保留 BOF 参数正文

- **WHEN** 监听器把 BOF 插件的 `0xA8` 任务写入任务日志
- **THEN** 落库的持久化副本 MUST NOT 包含第 5 段的参数正文，只保留其字节数
- **AND** 监听器入队的内容 MUST 仍与请求逐字节一致，后门据此完成数据面握手
