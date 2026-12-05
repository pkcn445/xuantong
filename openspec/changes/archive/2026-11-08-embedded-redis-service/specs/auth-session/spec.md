# Spec Delta

## MODIFIED Requirements

### Requirement: master 独占会话存储与用户数据

master MUST 是操作员会话与用户数据的唯一持有者：master MUST 独占用户库与登记登录会话的内置会话存储，worker MUST NOT 持有用户库或建立自己的会话存储；内置会话存储 MUST 由 master 进程在启动时拉起、在退出时关闭，MUST NOT 依赖外部 Redis 或其它中间件；内置会话存储无法监听时 master MUST 拒绝启动，MUST NOT 以本地降级方式继续提供服务。

#### Scenario: master 启动时会话存储就绪

- **WHEN** master 进程启动且内置会话存储成功绑定回环地址
- **THEN** master 完成会话服务初始化后进入控制台接口与 gRPC 服务阶段
- **AND** master MUST NOT 尝试连接外部 Redis

#### Scenario: master 启动时会话存储不可达

- **WHEN** master 进程启动时内置会话存储因地址或系统资源原因无法监听
- **THEN** master 终止启动并返回失败原因，不进入控制台接口与 gRPC 服务阶段

#### Scenario: worker 进程启动

- **WHEN** 任一 worker 进程启动
- **THEN** worker 不建立用户库与自己的会话存储，操作员令牌的校验改由 master 远程完成

## ADDED Requirements

### Requirement: 内置会话存储仅回环可达且不持久化

master 的内置会话存储服务 MUST 使用 Redis RESP 协议，MUST 仅监听回环地址并由系统分配端口，MUST 支持登录链路所需的 `PING`、带过期时间的 `SET`（`EX` 或 `PX`）、`GET` 与 `DEL` 语义；读取已过期的键 MUST 表现为不存在，同名键再次写入 MUST 覆盖旧值。该服务 MUST NOT 将会话写入磁盘、数据库或日志；master 退出后所有会话 MUST 失效。

#### Scenario: 会话到期后不可读

- **WHEN** 一条会话记录的 3 小时有效期已过
- **THEN** 使用该会话签发的令牌请求控制台接口时被判定为无效，操作员须重新登录

#### Scenario: 内置服务不对外暴露

- **WHEN** 操作员从 master 主机之外尝试连接内置会话存储的端口
- **THEN** 连接不可达，master 只在本机回环地址上提供会话读写

#### Scenario: master 重启后会话清空

- **WHEN** master 进程重启完成
- **THEN** 重启前签发的所有登录令牌均被判定为无效，操作员须重新登录

#### Scenario: 不写入持久化存储

- **WHEN** 操作员登录并产生会话记录
- **THEN** master 的磁盘、数据库与日志中均不出现该会话记录或会话时间戳
