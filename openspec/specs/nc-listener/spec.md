# nc-listener Specification

## Purpose

定义 nc 监听器节点如何以多个裸 TCP 端口接管 nc 反弹 shell，并把连接登记为可查询、可备注、可下线、可打开终端的历史主机记录。

## Requirements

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

执行日志、系统日志与任何面向浏览器的响应 MUST NOT 包含操作员终端凭证、终端 WebSocket 地址或 nc 节点接入密钥。失败申请（例如主机被占用）MUST 记录失败原因，但 MUST NOT 记录凭证内容。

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

### Requirement: 操作员待接入预占可被凭证持有者显式释放

nc 节点 MUST 提供一条按操作员凭证显式释放「待接入」预占的路径。释放 MUST 只认凭证本身（凭证与主机不匹配即拒绝），MUST NOT 影响已挂载的终端（挂载后的占用随连接断开释放，不经本路径），MUST NOT 影响其它主机的占用。凭证未知、已过期或已被消费时 MUST 返回可读失败且不改变任何占用状态。释放成功 MUST 写入节点系统日志留痕，且日志 MUST NOT 包含凭证本体。

#### Scenario: 待接入预占被释放

- **WHEN** 持有某条待接入凭证的一方请求释放该凭证对应的主机占用
- **THEN** 该主机的占用立即解除，另一操作员可立即申请同一主机的终端

#### Scenario: 已挂载终端不被释放接口断开

- **WHEN** 终端已挂载（凭证已被消费）而调用方请求释放该凭证
- **THEN** 请求被拒绝并给出可读原因，已挂载的终端连接与占用保持不变

#### Scenario: 未知凭证的释放请求

- **WHEN** 释放请求携带未知、已过期或与主机不匹配的凭证
- **THEN** 返回可读失败，该主机与其它主机的占用均不改变

#### Scenario: 重复释放

- **WHEN** 同一条凭证被连续释放两次
- **THEN** 第二次返回「已释放或不存在」的可读失败，占用保持已释放状态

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
