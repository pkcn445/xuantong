# Spec Delta

## Purpose

定义 nc 监听器节点如何以多个裸 TCP 端口接管 nc 反弹 shell，并把连接登记为可查询、可备注、可下线、可打开终端的历史主机记录。

## ADDED Requirements

### Requirement: nc_worker 按部署配置监听多个裸 TCP 端口

nc_worker MUST 在部署配置中接受一组裸 TCP 监听端口（`shell_bind` 与 `shell_ports`），并在启动时为每个端口建立独立的 accept 循环；所有端口接管的连接 MUST 汇总到同一主机列表。配置 MUST 校验端口非空、取值 1–65535、无重复，且 MUST NOT 与操作员 HTTP/WS 数据面或 gRPC 控制面端口冲突；任一监听端口绑定失败时进程 MUST 失败退出并输出可读原因，MUST NOT 在缺少已配置端口的情况下继续对外提供服务。

nc_worker MUST 以 worker 类型 `nc`、规范标识 `nc/v1` 暴露控制面，并遵循统一连接模型：启动不注册、无周期心跳，由操作员按 IP、gRPC 端口与 16 位接入密钥在 master 前端添加。

#### Scenario: 同时监听两个反弹端口

- **WHEN** 部署配置 `shell_ports` 为 `[4444, 5555]` 且两个端口均可用
- **THEN** nc_worker 在两个端口上同时接受连接，并把两端口接管的连接展示在同一主机列表中
- **AND** 每条记录携带连接实际落入的监听端口

#### Scenario: 配置重复或非法端口

- **WHEN** 部署配置出现重复端口、超出 1–65535 的端口，或与操作员/gRPC 端口冲突
- **THEN** nc_worker 拒绝启动并输出具体冲突项
- **AND** 不创建任何监听或对外服务

#### Scenario: 端口被其他进程占用

- **WHEN** 某个已配置的反弹端口在启动时被占用
- **THEN** nc_worker 启动失败并输出绑定失败的端口
- **AND** 未成功绑定的端口不会进入“部分可用”状态

### Requirement: 每个 nc 反弹连接登记为独立主机记录

nc_worker MUST 为每个 accepted TCP 连接生成唯一标识并持久化一条主机记录，记录 MUST 至少包含反弹端 IP、反弹端端口、监听端口、上线时间、存活状态与备注；记录 MUST 在连接存活期间标记为在线。连接因 EOF、RST、主动下线或进程退出而结束时，nc_worker MUST 标记该记录离线并写入下线时间，MUST NOT 删除历史记录。

nc_worker 重启时 MUST 把库中遗留的在线记录全部置为离线（旧连接已不存在），MUST NOT 让重启后的列表出现虚假在线主机。同一反弹 IP 重新连入 MUST 创建新的主机记录，MUST NOT 复用或合并旧记录。

#### Scenario: 首个反弹连接上线

- **WHEN** 一个 nc 反弹端连接到已配置的监听端口
- **THEN** nc_worker 生成一条在线记录，包含反弹 IP/端口、监听端口与上线时间
- **AND** master 的主机列表可读取到该记录

#### Scenario: 反弹连接断开

- **WHEN** nc 反弹端关闭连接或网络中断被读循环检测到
- **THEN** 该记录被标记为离线并写入下线时间
- **AND** 记录与备注仍保留在历史列表中

#### Scenario: 同一 IP 重新连入

- **WHEN** 先前离线的同一反弹 IP 再次连接到任意监听端口
- **THEN** nc_worker 创建一条新的在线记录，新的上线时间与监听端口按本次连接填写
- **AND** 旧记录保持离线并保留其备注

#### Scenario: 工作进程重启

- **WHEN** nc_worker 重启且库中存在上次运行遗留的在线记录
- **THEN** 这些记录在启动完成后全部显示为离线
- **AND** 历史记录与备注不被清空

### Requirement: 主机列表、备注、下线与删除语义

master MUST 提供按 nc 节点查询主机列表的能力，列表 MUST 包含在线与离线历史记录，并 MUST 按在线优先、上线时间倒序排列；备注 MUST 持久化在 nc_worker 本地库，刷新或重启后 MUST 保留。

操作员 MUST 能对在线主机执行“下线”，该操作 MUST 关闭对应裸 TCP 连接并把记录置为离线；操作员 MUST 能对离线主机执行“删除”，该操作 MUST 删除记录且 MUST NOT 影响其他连接。nc_worker MUST 拒绝对在线记录执行删除并返回“请先下线”一类可读原因。

#### Scenario: 修改主机备注

- **WHEN** 操作员为某条 nc 主机记录填写或清空备注
- **THEN** nc_worker 持久化新备注，后续列表与重启后返回同一内容
- **AND** 该操作写入 master 执行日志

#### Scenario: 下线在线反弹主机

- **WHEN** 操作员对一条在线记录执行下线并确认
- **THEN** nc_worker 关闭该 TCP 连接，记录变为离线并写入下线时间
- **AND** 其他在线记录不受影响

#### Scenario: 删除在线记录被拒绝

- **WHEN** 操作员尝试删除一条仍在线的记录
- **THEN** nc_worker 返回失败 Ack 并提示先下线
- **AND** 该连接与记录保持不变

#### Scenario: 删除离线记录

- **WHEN** 操作员删除一条已离线记录
- **THEN** 该记录从列表与本地库中移除
- **AND** 其他在线/离线记录不受影响

### Requirement: 操作员终端凭证单次使用且单主机单占用

master 校验控制台会话后 MUST 向所选 nc 节点申请操作员终端凭证；nc_worker MUST 在铸发凭证时原子预占目标主机，若该主机已有挂载或待接入凭证 MUST 返回失败并给出“正被某操作员占用”的可读消息，MUST NOT 铸造第二个凭证。

操作员凭证 MUST 为高熵随机串、单次使用并带短 TTL（默认 60 秒，服务端 MUST 将其限制在 10 秒–10 分钟）；凭证 MUST 与目标主机、申请操作员绑定。WebSocket 升级失败时 nc_worker MUST 归还凭证允许重试；挂载成功后 MUST 把预占转为已挂载；操作员断开、主机下线或凭证过期后 MUST 释放占用。过期预占 MUST 由周期清理回收。

#### Scenario: 铸发凭证并挂载终端

- **WHEN** master 为某在线主机向 nc 节点申请操作员凭证，浏览器随即携带凭证连接终端端点
- **THEN** nc_worker 校验凭证后完成 WebSocket 升级并把占用者记录为申请操作员
- **AND** 后续该主机的列表显示当前占用者

#### Scenario: 第二个操作员被拒绝

- **WHEN** 主机已被某操作员占用或存在待接入凭证时，另一操作员申请终端
- **THEN** master 收到 `ok=false` 与包含占用者的可读消息并透出给前端
- **AND** nc_worker 不铸造第二个凭证

#### Scenario: 凭证复用被拒绝

- **WHEN** 同一操作员凭证第二次用于 WebSocket 连接
- **THEN** nc_worker 拒绝该连接
- **AND** 已建立的终端连接不受影响

#### Scenario: 升级失败后重试

- **WHEN** 浏览器携带有效凭证连接但 WebSocket 升级失败
- **THEN** nc_worker 归还凭证，操作员可在 TTL 内重试
- **AND** 该失败不改变主机占用状态

#### Scenario: 操作员断开后可重新接入

- **WHEN** 操作员关闭终端弹窗或网络断开
- **THEN** nc_worker 释放占用但保持裸 TCP 连接与主机在线状态
- **AND** 其他操作员随后可申请新的终端凭证

### Requirement: 浏览器直连终端数据面且字节流不经 master

nc_worker MUST 在操作员 HTTP/WS 数据面的随机路由上提供终端端点，并在 `CreateOperatorSession` 应答中返回该端点的对外 WebSocket 地址；浏览器 MUST 凭操作员凭证直连该地址，master MUST NOT 代理或中转终端字节流。

终端输出 MUST 以二进制帧下发并在挂载时先回放最近的有界滚动缓存（ring buffer）；终端输入 MUST 以文本帧原样写入裸 TCP。nc_worker MUST NOT 解释 pty 的 resize 控制帧、MUST NOT 把魔术字符串 `exit` 作为关闭指令，MUST NOT 因操作员断开而关闭反弹 shell。慢速浏览器 MUST NOT 阻塞裸 TCP 读循环；发送队列持续拥塞时 nc_worker MAY 断开该操作员以保护 shell 与其他会话。

#### Scenario: 挂载时回放最近输出

- **WHEN** 操作员在反弹 shell 已产生输出后接入终端
- **THEN** nc_worker 先把滚动缓存中的最近输出回放给浏览器
- **AND** 随后的实时输出继续以二进制帧下发

#### Scenario: 关闭终端不等于终止 shell

- **WHEN** 操作员关闭终端弹窗或 WebSocket 断开
- **THEN** 裸 TCP 连接保持存活，主机仍显示在线
- **AND** 再次申请终端时可继续交互并看到新的回放

#### Scenario: 慢速浏览器

- **WHEN** 浏览器停止读取导致某操作员的发送队列持续满
- **THEN** nc_worker 断开该操作员但保持裸 TCP 读循环与主机在线
- **AND** 操作员可重新申请终端

### Requirement: nc 操作写入审计且敏感凭证不出现在日志

master MUST 为“打开 NC 终端”“修改 NC 主机备注”“下线 NC 主机”“删除 NC 主机记录”写入执行日志，记录 MUST 包含操作人、来源地址、nc 节点名、主机标识（可用反弹 IP:端口）与成功与否；只读的主机列表查询 MUST NOT 写入执行日志。

执行日志、系统日志与任何面向浏览器的响应 MUST NOT 包含操作员终端凭证、终端 WebSocket 地址、nc 节点接入密钥或 `keys.key`。失败申请（例如主机被占用）MUST 记录失败原因，但 MUST NOT 记录凭证内容。

#### Scenario: 打开终端留痕

- **WHEN** 操作员成功为某 nc 主机建立终端会话
- **THEN** 执行日志新增一条 NC 终端动作记录，含节点名与反弹 IP:端口
- **AND** 日志中不出现操作员凭证或终端 WebSocket 地址

#### Scenario: 主机被占用时留痕

- **WHEN** 操作员申请终端但主机已被其他操作员占用
- **THEN** master 记录失败结果与占用原因
- **AND** 不记录任何凭证内容

#### Scenario: 只读列表不写日志

- **WHEN** 操作员刷新 NC 主机列表
- **THEN** 执行日志不新增记录

### Requirement: 裸 nc 通道的信任边界明确

nc_worker MUST 把每个进入配置端口的 TCP 连接视为一次反弹主机上线；裸 nc 通道本身没有认证、加密或主机标识，nc_worker MUST NOT 声称或伪造这些属性。v1 不提供来源 IP 白名单、最大连接数或自动保留策略，操作员 MUST 自行判断连接的来源与用途。

#### Scenario: 任意连接被登记

- **WHEN** 任意来源连接到已配置的反弹端口
- **THEN** nc_worker 按统一规则登记为一条在线主机记录
- **AND** 不要求连接方提供口令、证书或主机标识

#### Scenario: 连接断开后仍可追溯

- **WHEN** 该连接断开
- **THEN** 记录转为离线并保留反弹 IP、端口、上线/下线时间与备注
- **AND** 历史可在主机列表中查询，直到操作员手动删除
