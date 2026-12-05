# Spec Delta

## MODIFIED Requirements

### Requirement: 被控端直传凭证由文件节点铸造且一次性消费

master 在编排投递或回传任务前 SHALL 调用文件节点的直传授权接口，由文件节点用密码学随机源铸发 16 位随机密钥作为凭证；凭证 SHALL 仅存在于文件节点内存态，默认有效期 600 秒，成功消费一次后立即失效，方向不符、已过期或已使用过的凭证 SHALL 一律被拒绝。拉取方向的凭证 SHALL 绑定目标分区与目标对象：SHALL 允许绑定中转分区、存储文件分区与 shellcode 产物分区，SHALL NOT 绑定回传分区与 trojan 产物分区。

#### Scenario: 为投递任务申请一次性凭证

- **WHEN** master 为某台主机申请拉取方向的一次性直传凭证
- **THEN** 文件节点返回凭证与数据面地址，并在内存授权表中登记为拉取方向
- **AND** 请求携带的对象在所指定的分区不存在时，授权 SHALL 被拒绝

#### Scenario: 凭证被重复使用

- **WHEN** 被控端凭已经成功消费过的一次性凭证再次发起拉取
- **THEN** 文件节点拒绝该请求，凭证不复用

#### Scenario: 凭证已过期

- **WHEN** 被控端凭超过有效期的一次性凭证发起直传
- **THEN** 文件节点拒绝该请求并返回失败语义

#### Scenario: 为存储文件分区签发拉取凭证

- **WHEN** master 申请拉取存储文件分区中某个已登记文件的凭证
- **THEN** 文件节点把该分区与对象一并绑定进凭证并返回
- **AND** 该凭证消费后，被控端取走的仅是文件内容的副本，存储文件分区中的源对象不被删除

#### Scenario: 为 shellcode 产物签发拉取凭证

- **WHEN** master 为进程注入申请拉取 shellcode 分区中某个已存在对象的凭证
- **THEN** 文件节点把 shellcode 分区与该对象一并绑定进凭证并返回
- **AND** 该凭证消费后，shellcode 分区中的源对象 MUST 保留

### Requirement: 被控端拉取按桶白名单放行

被控端拉取 SHALL 受桶白名单约束而非由帧内容任意指定：中转分区与存储文件分区 SHALL 必须携带有效的拉取方向一次性凭证，插件分区 SHALL 允许按对象 key 拉取，shellcode 分区 SHALL 允许常驻对象 key（stager 与 windows）或携带有效 PULL 凭证的绑定对象，回传分区与 trojan 产物分区 SHALL 拒绝被控端拉取。凭证绑定的分区 SHALL 优先于帧内声明的分区。

#### Scenario: 无凭证拉取中转文件

- **WHEN** 被控端不带有效一次性凭证请求拉取中转分区的文件
- **THEN** 文件节点拒绝该请求，不返回任何文件内容

#### Scenario: 拉取非常驻 shellcode

- **WHEN** 被控端不带有效凭证请求拉取 shellcode 分区中既非 stager 也非 windows 的对象
- **THEN** 文件节点拒绝该请求

#### Scenario: 凭 token 拉取 shellcode 对象

- **WHEN** 被控端携带 master 铸造的 shellcode PULL 凭证请求拉取绑定对象
- **THEN** 文件节点按凭证绑定的分区与对象返回内容
- **AND** 凭证被消费后不可复用

#### Scenario: 按对象 key 拉取插件

- **WHEN** 被控端凭插件加载任务中下发的对象 key 请求拉取插件分区
- **THEN** 文件节点返回该插件二进制，该路径不需要一次性凭证

#### Scenario: 帧内声明的分区与凭证绑定的分区不一致

- **WHEN** 拉取帧声明的分区与凭证所绑定的分区不一致
- **THEN** 文件节点按凭证绑定的分区与对象取用，帧内声明被忽略

## ADDED Requirements

### Requirement: stage 分段拉取按偏移与校验和

文件节点 MUST 在数据面 RAPI[5] 提供 stage 分段拉取，按 512 KiB 二进制分片返回 `shellcode/windows` 解码后的内容。请求 MUST 携带 512 KiB 对齐的 `offset` 与已收字节前缀的 CRC32；服务端 MUST 校验校验和后才返回该片，并在响应中携带 `X-Stage-Total`（二进制总长）、`X-Stage-Offset` 与 `X-Stage-CRC32`（全量 CRC32）。首个请求 MUST 为 `offset=0` 且校验和为 `00000000`；收到的累计 CRC 与 `X-Stage-CRC32` 不一致时，客户端 MUST 放弃执行。

#### Scenario: 顺序拉取完整载荷

- **WHEN** C stager 以 `offset=0&checksum=00000000` 发起首次请求
- **THEN** 文件节点返回第一片二进制与 `X-Stage-Total`、`X-Stage-CRC32`
- **AND** stager 按累计 CRC 继续请求后续分片，直到收满总长且最终 CRC 一致

#### Scenario: 校验和错误

- **WHEN** 请求的 `checksum` 与服务端该偏移的前缀 CRC32 不一致
- **THEN** 文件节点 MUST NOT 返回真实载荷分片
- **AND** MUST 返回等长诱饵响应，使请求方无法区分校验是否通过

#### Scenario: 越过末尾

- **WHEN** 请求的 `offset` 大于等于载荷总长
- **THEN** 文件节点 MUST 返回空 body 与 `X-Stage-Total`
- **AND** stager MUST 据此停止请求

### Requirement: stage 拉取的传输与伪装约束

stage 响应 MUST 显式设置 `Content-Length` 并 MUST NOT 使用 `Transfer-Encoding: chunked`。载荷缺失、内容非法 hex、`offset` 未对齐或校验和错误时，文件节点 MUST 返回 HTTP 200 与同形响应头（含一个稳定的合理 `X-Stage-Total`），MUST NOT 返回 401/404 等可区分状态。服务端 MAY 缓存分片边界的累计 CRC 索引，但 MUST 在对象大小或修改时间变化时失效。

#### Scenario: 大载荷不分块

- **WHEN** 单次响应体超过 2048 字节
- **THEN** 响应 MUST 仍带 `Content-Length`
- **AND** MUST NOT 出现 `Transfer-Encoding: chunked`

#### Scenario: 载荷尚未生成

- **WHEN** `shellcode/windows` 不存在或内容不是合法 hex
- **THEN** 文件节点 MUST 返回与正常响应同形的诱饵
- **AND** MUST NOT 暴露「载荷不存在」的独立状态码

### Requirement: WebSocket 拉取在投递完成后关闭连接

文件节点在 WebSocket 拉取通道把请求对象完整写出后 MUST 关闭连接（或等价地结束本次拉取会话），使客户端可以以连接关闭作为流结束信号。MUST NOT 在发完最后一片后无限期等待客户端继续发送帧。

#### Scenario: 旧客户端等待连接关闭

- **WHEN** 只按读取错误判断流结束的旧后门拉取对象
- **THEN** 文件节点在最后一片发出后 MUST 关闭连接
- **AND** 旧后门 MUST 能结束读取并继续处理已收到的数据

#### Scenario: 新客户端按总量停止

- **WHEN** 按 `Totalsize` 判断结束的新客户端拉取对象
- **THEN** 客户端在收满总量后 MAY 主动关闭连接
- **AND** 服务端 MUST 正常结束该次拉取并消费凭证
