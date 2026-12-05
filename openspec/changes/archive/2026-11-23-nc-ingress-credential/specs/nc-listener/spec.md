# Spec Delta

## MODIFIED Requirements

### Requirement: 裸 nc 通道的信任边界明确

nc_worker MUST 把每个进入配置端口的 TCP 连接视为一次**待认证的**反弹主机上线；裸 nc 通道本身没有加密，也没有主机标识，nc_worker MUST NOT 声称或伪造这些属性。

反弹连接 MUST 先携带由 nc_worker 铸发的接入凭据完成认证，凭据认证通过后 nc_worker 才登记主机记录。认证失败、超时或凭据不可用时，nc_worker MUST 关闭该连接，MUST NOT 写入主机记录、MUST NOT 建立会话、MUST NOT 向操作员展示该连接。nc_worker MUST NOT 把接入凭据写入主机记录、系统日志或任何返回给 master 的响应。

nc_worker MUST 对离线主机历史设置保留上限。离线记录总数超过上限时，nc_worker MUST 淘汰最早上线且已离线的记录，直到离线记录数回到上限以内；淘汰 MUST NOT 影响在线记录的存活，MUST NOT 拒绝新的反弹连接，MUST NOT 改动被淘汰记录的在线状态判定口径。

nc_worker 返回给 master 的主机列表 MUST 只包含保留范围内的记录：在线记录全量返回，离线记录按上线时间倒序返回且总数不超过保留上限。nc_worker MUST NOT 因为历史记录增长而让单次列表调用的响应体积无界增长。

#### Scenario: 携带有效凭据的连接被登记

- **WHEN** 一个连接在首行携带 nc_worker 铸发且未过期的接入凭据连入已配置的反弹端口
- **THEN** nc_worker 校验通过后登记为一条在线主机记录
- **AND** 接入凭据那一行不进入操作员终端的输出缓冲

#### Scenario: 无凭据的连接不被登记

- **WHEN** 一个来源连接到已配置的反弹端口但未携带接入凭据
- **THEN** nc_worker 关闭该连接，不生成主机记录、不建立会话
- **AND** 该连接不出现在 master 的主机列表中

#### Scenario: 凭据已被使用过则拒绝

- **WHEN** 已被使用过一次的接入凭据再次出现在新连接的首行
- **THEN** nc_worker 关闭该连接且不生成主机记录

#### Scenario: 任意连接被登记

- **WHEN** 一个来源连接到已配置的反弹端口
- **THEN** nc_worker 先校验接入凭据，凭据有效才登记为一条在线主机记录
- **AND** 凭据无效、超时或缺失时不登记任何主机记录

#### Scenario: 连接断开后仍可追溯

- **WHEN** 该连接断开
- **THEN** 记录转为离线并保留反弹 IP、端口、上线/下线时间与备注
- **AND** 历史可在主机列表中查询，直到被保留上限淘汰或操作员手动删除

#### Scenario: 离线历史超过上限时淘汰最旧记录

- **WHEN** 离线记录总数超过保留上限
- **THEN** nc_worker 淘汰最早上线且已离线的记录直到回到上限以内
- **AND** 在线记录不被淘汰，新连接仍被正常登记

#### Scenario: 主机列表不返回保留范围外的历史

- **WHEN** master 列举某 nc 节点的主机
- **THEN** 返回在线记录与保留上限内的离线记录，离线记录按上线时间倒序
- **AND** 返回的离线记录数不超过保留上限

### Requirement: 每个 nc 反弹连接登记为独立主机记录

nc_worker MUST 为每个**通过接入凭据认证的** accepted TCP 连接生成唯一标识并持久化一条主机记录，记录 MUST 至少包含反弹端 IP、反弹端端口、监听端口、上线时间、存活状态与备注；记录 MUST 在连接存活期间标记为在线。连接因 EOF、RST、主动下线或进程退出而结束时，nc_worker MUST 标记该记录离线并写入下线时间，MUST NOT 删除历史记录。未通过接入凭据认证的连接 MUST NOT 产生主机记录（见「裸 nc 通道的信任边界明确」）。

nc_worker 重启时 MUST 把库中遗留的在线记录全部置为离线（旧连接已不存在），MUST NOT 让重启后的列表出现虚假在线主机。同一反弹 IP 重新连入 MUST 创建新的主机记录，MUST NOT 复用或合并旧记录。

#### Scenario: 首个反弹连接上线

- **WHEN** 一个携带有效接入凭据的 nc 反弹端连接到已配置的监听端口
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

## ADDED Requirements

### Requirement: 反弹接入凭据由 nc_worker 铸发且单次使用

nc_worker MUST 提供一个可选的控制面方法用于铸发反弹接入凭据。凭据 MUST 由 nc_worker 自行生成，MUST NOT 由 master 生成或转交；master MUST 只转发调用与结果，MUST NOT 持有凭据的生成材料。

凭据 MUST 为不低于 128 位的随机值，MUST 单次使用（MUST 在一次成功认证后立即失效），MUST 有明确的到期时间且有效期不超过 10 分钟，MUST 绑定到具体的反弹端口。凭据 MUST 只存在于 nc_worker 进程内存，MUST NOT 落库，MUST NOT 出现在系统日志、主机记录、主机列表响应或任何日志接口中。

凭据未过期且未被使用时，nc_worker MUST 接受其对应的反弹连接；凭据已使用、已过期或不存在时，nc_worker MUST 拒绝该连接。

#### Scenario: 铸发凭据返回可用凭据

- **WHEN** master 向 nc_worker 请求一个反弹接入凭据
- **THEN** nc_worker 返回凭据与其到期时间
- **AND** 该凭据可被用于对应反弹端口的一次连接认证

#### Scenario: 凭据不落库也不入日志

- **WHEN** 凭据被铸发并被使用
- **THEN** nc_worker 的本地数据库中不存在该凭据的任何副本
- **AND** 系统日志中不出现该凭据

#### Scenario: 凭据过期后不再可用

- **WHEN** 一个已过期的接入凭据出现在新连接的首行
- **THEN** nc_worker 关闭该连接且不生成主机记录

### Requirement: master 提供反弹接入凭据的编排入口且不持有凭据

master MUST 提供一个受权限点保护的控制台接口用于申请反弹接入凭据：接口接受 nc 节点与反弹端口，MUST 经该节点的 gRPC 控制面申请凭据，并返回凭据与可直接使用的反弹命令。

master MUST NOT 在自己的数据库中保存接入凭据，MUST NOT 把凭据写入执行日志、审计记录或操作员终端会话日志。返回给操作员的反弹命令 MUST 包含凭据首行，MUST 标注凭据的用途，使操作员能把它放进受害端的反弹命令里。

当目标 nc 节点不支持铸发凭据时，master MUST 明确提示该节点未升级、不支持接入鉴权，MUST NOT 静默失败，也 MUST NOT 把该情况记为节点离线原因。

#### Scenario: 申请凭据并得到反弹命令

- **WHEN** 操作员为某 nc 节点申请反弹接入凭据
- **THEN** master 返回凭据与含凭据首行的反弹命令
- **AND** 执行日志不出现该凭据

#### Scenario: 旧节点不支持时明确提示

- **WHEN** 操作员向不支持铸发凭据的旧 nc 节点申请接入凭据
- **THEN** master 返回该节点未升级、不支持接入鉴权的明确提示
- **AND** 该节点的在线状态与离线原因不被改写

#### Scenario: 无权限者不能申请凭据

- **WHEN** 缺少主机操作权限的账号调用凭据申请接口
- **THEN** master 拒绝该请求且不向任何 nc 节点发起调用
