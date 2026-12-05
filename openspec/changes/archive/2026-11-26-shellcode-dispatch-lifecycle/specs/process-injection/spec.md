# Spec Delta

## ADDED Requirements

### Requirement: 注入分发物落文件节点并与后门产物同一存放链路

监听器为进程注入或进程克隆现场生成的 windows 载荷，投放到文件管理节点的那一份副本 MUST 定义为**注入分发物**。分发物 MUST 落在所选文件节点的 temp 分区下的本次请求独立对象 key，MUST 与后门产物经同一条数据面推送链路写入文件节点，字节流 MUST NOT 经过 master。分发物 MUST NOT 落回 shellcode 分区的常驻对象 key，MUST NOT 覆盖同一节点上其它请求的分发物或 stager 的常驻载荷。分发物在文件节点上的失效与容量规则由对象存储能力规定。

#### Scenario: 分发物落在所选文件节点的独立 key

- **WHEN** 操作员指定某个文件管理节点发起注入或克隆
- **THEN** 分发物 MUST 写入该节点的 temp 分区下的本次请求独立对象 key
- **AND** 该对象 key MUST 以 `vb-inject-` 前缀开头

#### Scenario: 分发物与后门产物同一存放链路

- **WHEN** 监听器把现场生成的载荷推送到所选文件节点
- **THEN** 分发物 MUST 与后门产物一样经文件节点数据面写入该节点
- **AND** 字节流 MUST NOT 经过 master

#### Scenario: 分发物不占用常驻对象 key

- **WHEN** 注入或克隆的分发物写入所选文件节点
- **THEN** 该分发物 MUST NOT 写入 shellcode 分区的常驻对象 key
- **AND** MUST NOT 覆盖同一节点上 stager 的常驻载荷

### Requirement: 注入取件凭据的有效期不得长于分发物寿命

master 为注入或克隆铸发的 PULL 凭据，其有效期 MUST 不超过 **1800 秒**，且 MUST NOT 超过按主机心跳间隔推算的既有凭据窗口。凭据的失效 MUST 不晚于其绑定分发物的失效：MUST NOT 出现「凭据仍然有效但分发物已被清理」的错配窗口。被控端的取件窗口随分发物寿命一并关闭。

#### Scenario: 凭据有效期被钳制到上限

- **WHEN** 目标主机的心跳间隔推算出的凭据窗口超过 1800 秒
- **THEN** master MUST 按 1800 秒铸发该 PULL 凭据
- **AND** MUST NOT 按更大的窗口铸发

#### Scenario: 心跳较慢的主机不被放大窗口

- **WHEN** 目标主机的心跳间隔推算出的凭据窗口小于 1800 秒
- **THEN** master MUST 沿用既有窗口，不因分发物寿命而延长

#### Scenario: 凭据先于分发物失效

- **WHEN** 注入或克隆的下发完成，分发物与凭据同时存在
- **THEN** 凭据 MUST 不晚于分发物失效
- **AND** 凭据失效后 MUST NOT 留下任何可取走分发物的有效凭据

### Requirement: 分发物失效或被淘汰后取件必须明确报错

被控端凭注入或克隆的 PULL 凭据取件时，若目标分发物已被时效清理、被容量淘汰或此前已被取走，文件节点 MUST 返回可读的失败原因，MUST NOT 长时间挂起等待该对象出现。master MUST NOT 因此重铸凭据或重新编排本次注入与克隆；后门 MUST 回报可读的失败原因而非停留在等待态。

#### Scenario: 分发物已被时效清理

- **WHEN** 被控端在分发物已过 30 分钟时效后凭凭据取件
- **THEN** 文件节点 MUST 返回可读的失败原因
- **AND** MUST NOT 长时间挂起等待

#### Scenario: 分发物已被容量淘汰

- **WHEN** 被控端凭凭据取一个已被容量淘汰的分发物
- **THEN** 文件节点 MUST 返回可读的失败原因
- **AND** master MUST NOT 重铸凭据或重新编排本次注入

#### Scenario: 取件失败回报到任务结果

- **WHEN** 被控端取件失败并回报结果
- **THEN** 结果 MUST 描述失败原因
- **AND** MUST NOT 停留在等待态或永久 pending
