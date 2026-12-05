# Spec Delta

## ADDED Requirements

### Requirement: 节点类别固定为五类且后续 worker 按功能归属

玄同 1.0 的节点类别 MUST 固定为五类：监听器节点、NC 节点、终端节点、文件管理节点、代理节点；当前 kind 映射为 `http` / `nc` / `pty` / `file` / `proxy`。后续新增 worker MUST 按功能属性归入上述五类之一：监听与后门回连归监听器节点，裸 TCP 反弹归 NC 节点，终端会话中继归终端节点，文件/对象存储与传输归文件管理节点，端口转发代理归代理节点。MUST NOT 为单个 worker 新增第六个节点类别；类别内可扩展 kind 或规范标识，但类别集合 MUST NOT 因新增 worker 而变化。新 worker 无法归入任一类时，MUST 先通过 OpenSpec 变更扩展类别集合，扩展前 master MUST NOT 登记、控制台 MUST NOT 作为独立类别展示。

#### Scenario: 新增终端类 worker 归入终端节点

- **WHEN** 新增一个提供终端会话中继能力的 worker，并在 GetStatus 中自述终端类规范标识
- **THEN** master 台账与节点管理把它归入终端节点
- **AND** 节点类别集合仍为五类，不新增第六类

#### Scenario: 类别内新增实现或规范标识

- **WHEN** 现有五类中的某一类新增一个协议实现或升级规范标识
- **THEN** 该 worker 仍归入其功能对应的既有类别
- **AND** kind 或 spec 可以扩展，但监听器、NC、终端、文件管理、代理五个类别名称与数量保持不变

#### Scenario: 无法归类的 worker

- **WHEN** 新 worker 的功能无法归入五类中的任何一类
- **THEN** master MUST NOT 将其登记为第六类节点，控制台 MUST NOT 展示独立类别
- **AND** 必须先通过 OpenSpec 变更扩展类别集合，扩展完成后才能纳管
