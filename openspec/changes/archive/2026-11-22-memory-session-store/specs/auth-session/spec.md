# Spec Delta

## RENAMED Requirements

- FROM: `### Requirement: 内置会话存储仅回环可达且不持久化`
- TO: `### Requirement: 内置会话存储不对外暴露网络面且不持久化`

## MODIFIED Requirements

### Requirement: master 独占会话存储与用户数据

master MUST 是操作员会话与用户数据的唯一持有者：master MUST 独占用户库与登记登录会话的内置会话存储，worker MUST NOT 持有用户库或建立自己的会话存储；内置会话存储 MUST 是 master 进程内存中的数据结构，随 master 进程启停，MUST NOT 对外提供任何网络监听端口，MUST NOT 依赖外部 Redis 或其它中间件；内置会话存储不可用时 master MUST 拒绝启动，MUST NOT 以本地降级方式继续提供服务。

#### Scenario: master 启动时会话存储就绪

- **WHEN** master 进程启动且内置会话存储完成初始化
- **THEN** master 直接进入控制台接口阶段
- **AND** master MUST NOT 为会话存储监听任何网络端口
- **AND** master MUST NOT 尝试连接外部 Redis 或其它外部会话存储

#### Scenario: master 启动时会话存储不可达

- **WHEN** master 进程启动时内置会话存储不可用，无法提供会话读写能力
- **THEN** master 终止启动并返回失败原因，不进入控制台接口阶段

#### Scenario: worker 进程启动

- **WHEN** 任一 worker 进程启动
- **THEN** worker 不建立用户库与自己的会话存储，操作员令牌的校验改由 master 远程完成

### Requirement: 内置会话存储不对外暴露网络面且不持久化

内置会话存储 MUST 是 master 进程内存中的数据结构，MUST NOT 监听任何网络端口，MUST NOT 对本机之外的主机提供会话读写；存储 MUST 支持带固定有效期的写入、读取与删除语义，读取已过期的键 MUST 表现为不存在，同名键再次写入 MUST 覆盖旧值。该存储 MUST NOT 将会话写入磁盘、数据库或日志；master 退出后所有会话 MUST 失效。

#### Scenario: 会话到期后不可读

- **WHEN** 一条会话记录的 3 小时有效期已过
- **THEN** 使用该会话签发的令牌请求控制台接口时被判定为无效，操作员须重新登录

#### Scenario: 内置服务不对外暴露

- **WHEN** 任何进程（无论是否运行在 master 主机上）尝试通过网络访问会话存储
- **THEN** 不存在可连接的会话存储端口或接口，会话读写只在 master 进程内完成
- **AND** master MUST NOT 因会话存储监听任何网络端口

#### Scenario: master 重启后会话清空

- **WHEN** master 进程重启完成
- **THEN** 重启前签发的所有登录令牌均被判定为无效，操作员须重新登录

#### Scenario: 不写入持久化存储

- **WHEN** 操作员登录并产生会话记录
- **THEN** master 的磁盘、数据库与日志中均不出现该会话记录或会话时间戳
