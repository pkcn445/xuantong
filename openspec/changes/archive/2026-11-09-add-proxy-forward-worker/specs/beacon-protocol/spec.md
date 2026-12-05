# Spec Delta

## ADDED Requirements

### Requirement: 端口转发任务 0xB5

0xB5 MUST 为端口转发任务，内容格式为 `代理节点控制WS地址|16位转发key|目标地址|转发ID`，由 master 在代理管理页创建转发或重新下发时拼装，`http_bind_worker` 只负责排队，不解析、不改写。master MUST 拒绝包含 `|` 的目标地址，并 MUST 用 `net.SplitHostPort` 校验目标为合法的 `host:port`。

植入端收到 0xB5 后 MUST 解析四段内容并校验 ws 地址、16 位 key 与目标格式；MUST 在独立 goroutine 中运行，不得阻塞心跳循环。植入端 MUST 主动出站连接第 1 段控制 WebSocket 并携带 `?type=t&key=<key>`，首帧 MUST 发送 `hello|proxyv1`，收到 `ready|<forward_id>|<listen_port>` 后才可回报「转发已建立」。植入端 MUST 以 `forward_id` 在进程内去重，重复任务 MUST 回报「转发任务已在运行」并返回，MUST NOT 建立第二条控制连接。

控制隧道断开后，植入端 MUST 在 5 秒加抖动后使用同一 key 重试；握手 HTTP 401/404、关闭码 4001/4002/4003 或非 503 的握手失败 MUST 永久退出并回报原因；503、网络错误与关闭码 1001 MUST 重试。植入端 MUST 为控制与数据 WebSocket 设置读超时与 pong handler，MUST NOT 因半开连接永久阻塞。

收到控制帧 `open|<stream_token>` 后，植入端 MUST 先以不超过 10 秒的超时拨号第 3 段目标，成功后再以 `?type=d&key=<key>&stream=<token>` 连接数据 WebSocket；目标拨号失败 MUST 通过控制帧 `error|<token>|<可读原因>` 回报并放弃该 stream。数据 WebSocket MUST 承载 AES 密文文本帧，密钥 MUST 为 `SHA-256(config.KEY + "|" + key + "|" + stream_token)` 前 16 个原始字节；单帧明文上限 32 KiB。TCP EOF MUST 通过明文哨兵 `vbfwd1:fin` 传播为对端 `CloseWrite`，两个方向都结束或任一端错误时关闭 stream。解密失败或空明文 MUST 关闭该 stream，MUST NOT 静默丢帧。

不识别 0xB5 的存量植入端 MUST 继续按未知任务类型回报「不支持该功能」并继续运行。新模板 MUST 在 Linux、Windows、ShellCode/Linux、ShellCode/Windows 四棵树中同时实现 `core/send.go` 的 0xB5 分支与平台无关的 `core/proxy.go`；同平台两棵树（Linux 与 ShellCode/Linux、Windows 与 ShellCode/Windows）的 `core/proxy.go` MUST 逐字节一致，跨平台之间 MUST 逻辑一致且仅允许 module 导入名不同。模板 `AESDecrypt` MUST 对畸形 hex、非块长度整数倍与非法 padding 安全失败而不 panic；四棵树 MUST 提供与 `pkg/crypto.DeriveKey` 一致的派生函数。

#### Scenario: 创建转发后建立控制隧道

- **WHEN** master 下发 0xB5 且内容为 `ws地址|16位key|target|forward_id`
- **THEN** 后门连接控制 WS、发送 hello 并等待 ready
- **AND** 收到 ready 后回报「转发已建立」，控制隧道保持在线

#### Scenario: 外部连接触发数据通道

- **WHEN** 外部客户端连接代理节点监听端口
- **THEN** 后门收到 `open|token`，拨通 target 后连接数据 WS
- **AND** 两侧字节经 AES 帧双向转发

#### Scenario: 断线重连

- **WHEN** 控制 WS 因网络抖动断开
- **THEN** 后门 5 秒加抖动后使用同一 key 重连
- **AND** 重连成功后转发恢复，不重复上报「转发已建立」

#### Scenario: 手动关闭转发

- **WHEN** 代理节点以关闭码 4001 关闭控制 WS
- **THEN** 后门永久退出该转发并回报「转发已关闭」
- **AND** 不再重试；其他 0xB5 转发不受影响

#### Scenario: 存量后门降级

- **WHEN** 不支持 0xB5 的存量后门收到该任务
- **THEN** 它回报「不支持该功能」并继续按心跳节奏运行
- **AND** 代理节点上的转发保持等待，操作员可稍后升级后门或关闭转发

#### Scenario: 目标不可达

- **WHEN** 后门收到 open 但 target 拒绝连接
- **THEN** 后门发送 error 控制帧并放弃该 stream
- **AND** 控制隧道保持在线，后续外部连接仍可重试

#### Scenario: 四棵模板树一致

- **WHEN** 比对四棵后门模板树
- **THEN** 四棵 `core/send.go` 都包含 0xB5 分支
- **AND** 两棵 Linux 树与两棵 Windows 树各自的 `core/proxy.go` 逐字节一致，跨平台仅 module 导入名不同；派生/安全解密实现四棵树逐字节一致
