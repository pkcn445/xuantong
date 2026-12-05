# Tasks

## 1. 文件节点凭据表与授权接口

- [x] 1.1 把 `internal/fileworker/transfer/transfer.go` 的三类凭据合并为单一内存表，统一铸造为 32 位十六进制（解码 16 字节）——验证：`go test ./internal/fileworker/transfer/` 通过，新增单测断言三类凭据长度均为 32 且登记在同一张表
- [x] 1.2 给凭据表加统一配额（缺省 100，可配）与「最早创建且未被占用」的 FIFO 淘汰，替掉 curl 类独有的 50 上限——验证：单测断言灌满 100 把后第 101 把挤掉最早的一把，且被占用的那把不被淘汰
- [x] 1.3 给凭据加「已被会话占用」标记与占用/释放接口——验证：单测断言占用中的凭据不参与淘汰、释放后可被淘汰
- [x] 1.4 把 `internal/fileworker/rpcserver/server.go` 的三个授权接口响应改为返回 32 位凭据（直传授权、操作员授权、临时上传授权）——验证：单测断言三个接口返回同形态凭据
- [x] 1.5 把文件节点的 `GetStatus` 规范标识改为 `file/v3`、能力特征改为 `cred_handshake_v1`——验证：单测断言 `GetStatus` 应答中的 spec 与 features 取值
- [x] 1.6 从 `internal/fileworker/localcfg/localcfg.go` 删除 `Keys.DPSecret` 与 `Crypto.RequireSessionKey`，把 `Keys.Key` 降为可选，新增凭据配额配置项——验证：`go test ./internal/fileworker/localcfg/` 通过且首启生成的配置不再含 `dp_secret`
- [x] 1.7 同步更新 proto：`sdk/proto/fileworker.proto` 把三个授权响应的 `token`/`key` 字段改名为 `credential`（**字段号不变**），并重新生成 `sdk/proto/fileworker.pb.go`——验证：重新生成后 git diff 只出现字段名改动、线格式字段号不变
- [x] 1.8 同步更新 proto：`sdk/proto/listenerworker.proto` 把 `dp_key_ready`（字段号 19）改为 `reserved 19;` 并重新生成——验证：重新生成后 `dp_key_ready` 不再出现在生成代码里
- [x] 1.9 同步更新 `docs/rpc-spec.md` 的文件直传授权与文件数据面章节——验证：文档中的授权接口响应字段名与 `sdk/proto/fileworker.proto` 一致

## 2. 文件数据面握手与会话层

- [x] 2.1 在 `internal/fileworker/beaconapi/` 新增握手帧结构（magic + 凭据指纹 + nonce + 操作类型）与应答帧结构（会话标识 + 会话密钥）——验证：单测断言 hello 明文的指纹与 `sha256(凭据)[:8]` 一致
- [x] 2.2 实现凭据试解：遍历内存凭据表逐把解密首帧，magic 与指纹同时命中者胜出——验证：单测覆盖命中、未命中、已消费凭据三种情形
- [x] 2.3 实现会话签发/查找/销毁：签发一次性会话密钥（与凭据不同、不可由凭据推导）并绑定方向/分区/对象——验证：单测断言会话密钥与凭据不同、销毁后按会话标识取不到
- [x] 2.4 失败语义：凭据无效、已过期或已消费时统一返回可读原因，且原因中不含任何凭据或会话密钥——验证：单测断言错误文本不含凭据本体
- [x] 2.5 把 `internal/fileworker/beaconapi/pull.go` 的 WebSocket 拉取接入握手（hello → helloack → 既有帧序，帧内不再带凭据）——验证：单测覆盖握手成功后按会话密钥解密数据帧、凭据在握手时即被消费
- [x] 2.6 把 `internal/fileworker/beaconapi/push.go` 的 WebSocket 推送接入握手——验证：单测覆盖推送方向的握手与凭据消费
- [x] 2.7 把 `internal/fileworker/beaconapi/http.go` 的 HTTP 拉取与推送接入握手：`check` 承载 hello 并回带会话标识与会话密钥，`work`/`end` 用会话密钥加密——验证：单测覆盖三段式流程
- [x] 2.8 关闭 WebSocket/HTTP 数据面上凭常驻对象 key 直取 shellcode 产物的路径，保留 `RAPI[5]` stage 通道不变——验证：单测断言数据面直取被拒、stage 通道仍可取
- [x] 2.9 从 `internal/fileworker/beaconapi/common.go` 删除 `DPSecret`、`RequireSessionKey`、数据面密钥来源声明头与按主机派生选钥的逻辑——验证：`go build ./...` 通过且仓库内 grep 不到 `X-VB-DP-Key` 与 `X-VB-Beacon-Id`
- [x] 2.10 删除 `internal/fileworker/beaconapi/dpkey_test.go` 与 `internal/fileworker/server.go` 中的 dp_secret 解析——验证：`go test ./internal/fileworker/...` 通过

## 3. master 编排侧

- [x] 3.1 把 `internal/master/api/file.go` 的 0xA5 投递与 0xA6 回传改为申请 32 位凭据并下发，在下发前校验主机 `caps` 含 `file_cred_v1` 且目标文件节点 `features` 含 `cred_handshake_v1`——验证：单测断言能力不匹配时返回可读错误且不发起下发
- [x] 3.2 把 `internal/master/api/plugin.go` 的 0xA8 改为先申请 plugin 分区的 PULL 凭据、再把凭据放进第 2 段下发——验证：单测断言任务内容第 2 段是凭据而非对象 key
- [x] 3.3 把 `internal/master/api/inject.go` 的 0xB4 注入与 0xA3 克隆的第 3 段由一次性 token 换成 32 位凭据——验证：单测断言任务内容格式与凭据来源
- [x] 3.4 把 `internal/master/api/filemgr.go` 的操作员授权响应字段改为 `credential` 并在返回中带出 32 位凭据——验证：单测断言响应字段名与长度
- [x] 3.5 把 `internal/master/api/curlkey.go` 的临时上传凭据改为 32 位并保留一次性语义——验证：单测断言签发结果为 32 位
- [x] 3.6 更新 `internal/master/api/tasksummary.go` 与 `cmd.go` 的摘要与脱敏表：0xA5/0xA6/0xA8 的凭据段、0xA3/0xB4 的凭据段必须脱敏，0xB6 分支删除——验证：单测断言摘要与脱敏结果不含凭据
- [x] 3.7 删除 `internal/master/api/dpkey.go` 与 `internal/master/api/dpkey_test.go`——验证：`go build ./...` 通过且仓库内 grep 不到 `0xB6` 的下发逻辑
- [x] 3.8 把 `internal/master/api/pty.go` 里 `dp_key_v1` 的判定收窄为终端面用途，与文件面的 `file_cred_v1` 分离——验证：单测断言终端会话模式选择不受文件面能力影响
- [x] 3.9 从 `pkg/model/c2.go`、`internal/master/api/host.go` 与 `internal/httpworker/httplisten/v2.go` 删除 `dp_key_ready` 字段与上报——验证：`go build ./...` 通过且主机详情响应不再含该字段
- [x] 3.10 删除 `pkg/beacondp/` 整个包与 `pkg/config/config.go` 中的 `Keys.DPSecret` 与 `DataPlaneKey()`——验证：`go build ./...` 通过且仓库内 grep 不到 `beacondp` 与 `dp_secret`
- [x] 3.11 从 `internal/ptyworker/localcfg/localcfg.go` 与 `internal/ptyworker/server.go` 删除从未被消费的 `Keys.DPSecret`——验证：`go build ./...` 通过且 ptyworker 首个启动不再校验 dp_secret

## 4. Beacons 四棵模板树

- [x] 4.1 同步更新 Beacons 模板：在四棵树的 `core/` 下新增握手帧与会话密钥管理（hello / helloack 的构造、加密与会话密钥选取）——验证：`go test ./internal/httpworker/builder/` 的跨树一致性测试通过
- [x] 4.2 同步更新 Beacons 模板：把四棵树的 `core/fileopt.go` 的数据面选钥改为「握手得到的会话密钥优先、无会话则握手」，删除部署级密钥兜底与两个声明头——验证：一致性测试通过且 grep 不到 `X-VB-DP-Key`
- [x] 4.3 同步更新 Beacons 模板：把四棵树的 `core/plugin.go` 与 `core/plugin_bof.go` 的插件/载荷拉取改为凭握手取用——验证：一致性测试通过
- [x] 4.4 同步更新 Beacons 模板：删除四棵树的 `core/send.go` 里的 `0xB6` 分支，`caps` 串保留 `dp_key_v1` 并新增 `file_cred_v1`——验证：一致性测试通过且 `caps` 断言含新标识
- [x] 4.5 同步更新 Beacons 模板：删除四棵树的 `core/datakey.go` 整个文件并清理 `core/beaconproto.go` 里的 `DpKeyReady` 上报——验证：一致性测试通过且四棵树均无 `datakey.go`
- [x] 4.6 改写 `internal/httpworker/builder/beacon_parity_test.go`：不再校验 datakey.go / 0xB6 / dp_key_ready，改为校验握手逻辑与会话密钥逻辑四树逐字节一致——验证：`go test ./internal/httpworker/builder/` 通过
- [x] 4.7 确认 `pkg/crypto` 与四棵树 `tools/aestools.go` 仍逐字节一致（本次不改这两处）——验证：`go test ./internal/httpworker/builder/ -run Cipher` 通过

## 5. SDK 底座与 SDK 包

- [x] 5.1 在 `sdk/workersdk/meta.go` 新增凭据握手能力特征常量，并把 `dp_key_v1` 的注释收窄为终端面会话密钥模式——验证：`cd sdk && go build ./...` 通过
- [x] 5.2 把文件节点 SDK 包的规范标识改为 `file/v3` 并上报新的能力特征——验证：`cd sdk && go test ./fileworker/...` 的契约测试通过
- [x] 5.3 同步 `sdk/fileworker/` 与 `sdk/ptyworker/` 的示例与测试到新的凭据语义与字段名——验证：`cd sdk && go test ./...` 通过
- [x] 5.4 同步 `sdk/docs/rpc-spec.md`（分发副本）与主仓 `docs/rpc-spec.md` 的文件数据面章节——验证：两份文档对应章节一致
- [x] 5.5 重新生成 `vendor/xuantong/sdk/**` 使其与 `sdk/**` 保持一致——验证：`diff sdk/proto/fileworker.pb.go vendor/xuantong/sdk/proto/fileworker.pb.go` 等逐字节一致且 `go build -mod=vendor ./...` 通过

## 6. 前端

- [x] 6.1 把 `web-client/src/api/files.js` 的下载与上传改为用 `X-VB-Cred` 请求头携带凭据，并把字段名由 `token` 改为 `credential`——验证：`cd web-client && npm run lint && npm run test` 通过
- [x] 6.2 同步前端其余引用直传凭据的地方（文件管理页、插件上传、产物下载）——验证：`cd web-client && npm run lint` 通过且 grep 不到旧字段名
- [x] 6.3 更新前端 curl 临时上传面板的凭据展示口径（32 位）与状态列表——验证：`cd web-client && npm run test` 通过
- [x] 6.4 跑前端 e2e（`npm run test:e2e`）确认文件管理页的下载与上传流程未被破坏——验证：e2e 全部通过

## 7. 文档与收尾

- [x] 7.1 更新 `CLAUDE.md`：删除 dp_secret / 0xB6 / 数据面声明头相关描述，补凭据模型与握手流程，修正 `keys.key` 的部署约定为三者同值——验证：文档中 grep 不到 `dp_secret` 与 `0xB6`
- [x] 7.2 更新 `docs/architecture.md` 的数据面章节——验证：与 `docs/rpc-spec.md` 的数据面描述一致
- [x] 7.3 跑 `go build ./...`、`go test ./...` 与 `cd sdk && go test ./...`——验证：全部通过
- [ ] 7.4 端到端联调：起 master + http_bind_worker + fileworker，用新模板编译载荷并上线一台主机，跑通 0xA5 投递、0xA6 回传、0xA8 插件加载、0xB4 注入四条链路——验证：四条链路均回报成功
  - 已完成的部分（2026-11-20 联调记录）：master + fileworker 同机起真实进程，文件节点注册为 `file/v3` + `cred_handshake_v1`；操作员凭 `X-VB-Cred` 头上传成功、无头 401；`curlkey/create` 返回 32 位凭据；**用 Linux 模板树的真实后门代码**（`core/credhandshake.go` + `core/fileopt.go`）连真实文件节点完成握手 → getfile → getstart，内容逐字节一致，中转对象取完即删、凭据握手即消费。
  - 未完成的部分：0xA6 回传 / 0xA8 插件加载 / 0xB4 注入三条链路需要一台真实上线的主机，本机无被控端，待用户在有主机时补验。
- [x] 7.5 端到端联调：验证凭据复用被拒（后端回报「凭据无效或已使用」）、凭据表灌满 100 把后最早的一把被淘汰——验证：两次联调分别观察到预期结果
- [ ] 7.6 端到端联调：验证浏览器侧文件下载/上传经 `X-VB-Cred` 正常工作，MCP 的 `file.curlkey.*` 与 `file.*` 工具可用——验证：控制台与 MCP 均操作成功
  - 已完成的部分（2026-11-20 联调记录）：`/c2/filegrant` 与 `/c2/curlkey/create` 返回 32 位凭据，`X-VB-Cred` 头的上传成功、缺头 401。
  - 未完成的部分：MCP 工具面的 `file.curlkey.*` / `file.*` 调用待用户在控制台里实测。
- [x] 7.7 跑 `openspec validate --all`——验证：本次变更为 valid，且既有 strict 失败基线未扩大

## Workflow follow-up

- 评审通过后运行 `/opsx:apply file-credential-handshake` 开始实施；实施完成后运行 `/opsx:archive file-credential-handshake` 归档（`.openspec.yaml` 已置 `retire_capabilities: true`，归档时 `data-plane-session-key` 主规格文件被删除）。
