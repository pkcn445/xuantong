# 去掉节点的证书认证（移除 master↔worker 的 SPKI 指纹固定与校验）

## Why

节点证书指纹校验由已归档变更 `2026-11-09-harden-grpc-peer-verification` 引入：master 把每个 worker 节点自签证书的 SPKI SHA-256 指纹固定在台账里，此后每次拨号都比对，指纹不一致即拒绝调用。该机制的初衷是给"操作员第一次接触一个节点"提供带外的信任锚，抵御处在中间的主机替换节点证书。

在当前的部署模型下，它的运维成本是确定且持续的，收益却有限：

- **每次加节点都要人工跨机器抄 64 位十六进制**。worker 在启动终端打印指纹行，操作员必须把它逐字符抄到前端"证书指纹"输入框；一旦抄错就是"添加失败"且不留台账记录，排障方向只有一条。
- **节点换证书即节点离线**。指纹被固定后永不自动更新：删除证书目录、换机器、重签证书都会让该节点在校验阶段被拒，台账离线原因显示"证书指纹不匹配"，处理方式只能是重新添加节点（CLAUDE.md 里已把它写成一条专门的排障条目）。而节点证书本来就是每个进程自己签、自己轮换的自签证书，重签是常规运维动作。
- **成本外溢到 worker 之间的数据面**。http_bind_worker 向 fileworker 推送后门产物时，为了做对等校验，fileworker 必须把自己的指纹塞进 `meta_json` 传给 master，再由 master 透传给 http_bind_worker；推送侧多了一个字段、一条"目标节点未提供指纹则本次推送不校验对端身份"的降级分支和一条降级日志。这条链路本身已经是"master 铸发一次性 token 授权"，指纹校验并没有覆盖到数据面真正敏感的传输（终端 WebSocket、nc 裸 TCP、代理隧道都不在 SPKI pin 的保护范围内）。
- **台账与前端各多两处**：`worker` 表多 `cert_pin` / `cert_pin_verified` 两列，节点列表多一列展示、添加表单多一个输入框和一条 64 位正则校验。

不做的后果是：这套指纹机制继续以"加节点要抄指纹、换证书要重加节点"的形式消耗操作员的时间，并在真正的中间人场景下只保护 master→worker 一段链路，而节点本身又是操作员按 IP+端口+密钥手工添加的。

本次变更**保留进程间 TLS 加密**，只去掉对端证书指纹的固定与比对：通道仍然全程加密，节点准入仍然由 16 位接入密钥 / 部署级 `rpc_token` 承担（缺令牌或令牌错误一律拒绝），只是不再声称通道提供了对端身份保证。

## What Changes

### RPC 传输面（本次唯一的行为面变更）

- **内部客户端不再校验对端证书链、不再固定或比对 SPKI 指纹**：`pkg/rpc` 移除 `PinnedClientCreds` / `PinVerifier` / `PinOptions` / `ErrPinMismatch` / `IsPinMismatch`，内部调用统一走不校验证书链的 TLS 客户端凭据；`pkg/rpcclient` 移除 `Target` 结构与全部 `XxxTo`（携带指纹的）双 API，只保留单一调用形态。
- **节点台账不再保存指纹**：`pkg/model/worker.go` 去掉 `CertPin` / `CertPinVerified`；`internal/master/registry` 去掉 `PinInfo`、`DiscoverResult.Pin`、`pinCaptured` 与"指纹不匹配"分支；`internal/master/api/host.go` 的添加节点接口不再接受 `cert_pin`，节点列表不再返回 `cert_pin` / `cert_pin_verified`。

### 控制台前端

- 节点列表去掉"证书指纹"列，添加节点表单去掉"证书指纹"输入框与其格式校验，节点详情去掉"证书指纹/指纹核对"条目（`web-client/src/views/worker/index.vue`）；`web-client/src/api/workers.js` 不再提交 `cert_pin`；`web-client/src/api/normalize.js` 不再映射 `cert_pin` / `cert_pin_verified`。**注意**：节点详情里 http 监听器节点 profile 摘要中的 `pin_sha256` 属后门控制面的 SPKI pinning（`http-beacon-profile` 能力），必须保留。

### Worker 侧

- 五类 worker 的启动输出不再打印"证书指纹（SHA-256/SPKI）"行（`cmd/{http_bind_worker,pty_worker,fileworker,nc_worker,proxy_worker}/main.go` 与 `internal/{httpworker,ptyworker,fileworker,ncworker,proxyworker}/server.go`）；`pkg/workersdk/certpin.go` 整文件删除（其内容只服务于这行输出与 fileworker 的 meta 透传）。
- **fileworker 的 `meta_json` 不再携带 `cert_pin`**：`pkg/workersdk/meta.go` 去掉 `FileMeta.CertPin`，`internal/fileworker/rpcserver/server.go` 去掉 `Server.CertPin` 字段与 `GetStatus` 里的填值。
- **http_bind_worker 的产物推送不再做对端指纹校验**：`internal/httpworker/rpcserver/payload.go` 的推送目标去掉指纹字段与"未提供指纹则不校验"的降级分支。

### 明确不涉及

- **不涉及 proto**：`pkg/proto/*.proto` 无任何字段/服务变更（指纹从来不是 proto 字段，只在 `meta_json` 文本与 master 的 HTTP 响应里）。
- **不涉及后门模板**：Beacons 四棵模板树（`internal/httpworker/builder/beacons/http/*`）不消费任何节点指纹，后门控制面的 SPKI pinning 由 `profile.tls.pin_sha256` 提供，属 `http-beacon-profile` 能力，与本次变更无关且保持不变。
- **不涉及控制台自身的证书指纹**：`internal/master/console_tls.go` 的控制台 HTTPS 证书指纹输出属 `console-transport` 能力，保留；但该 requirement 里"呈现方式与节点证书指纹一致"的交叉引用会因节点指纹消失而失效，需改写。
- **不涉及路由下标、任务类型、token 传输位置、桶权限**：无改动。

### 文档

- `docs/rpc-spec.md` §2（进程间传输与指纹固定流程）、`docs/deployment.md`（内部客户端对端身份校验的表述）、`CLAUDE.md`（节点证书指纹排障条目与 worker 启动输出说明）同步修订。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- `rpc-contract`：内部客户端不再校验对端证书链、不固定也不比对 SPKI 指纹；TLS 只提供机密性与完整性，节点准入改由 metadata 令牌承担。
- `worker-registry`：删除"节点证书指纹固定在台账并参与拨号校验"整条 requirement；添加节点入参回到 IP、端口、16 位接入密钥与可选备注。
- `console-webui`：节点添加、节点列表与节点详情不再涉及节点证书指纹。
- `console-transport`：控制台证书指纹的呈现方式不再以节点证书指纹为参照。

## Impact

### 破坏性与兼容性

- **对 RPC 对端身份校验语义是破坏性变更**：升级后 master 不再因证书变化拒绝节点，此前因"证书指纹不匹配"而离线的节点会直接恢复可用，**不需要重新添加节点**。
- **不需要重新生成后门**：后门载荷不携带也不校验节点证书指纹，`payload_salt` / `payload_key` 与 profile 的 SPKI pin 均不受影响。
- **不涉及线上协议变更**：proto 未动，路由下标、任务类型内容格式、token 位置、桶权限矩阵均未动。
- **存量数据**：master.db 的 `worker` 表遗留 `cert_pin` / `cert_pin_verified` 两列（SQLite 不会因模型变更自动删列），代码不再读写它们；新建的 master.db 不含这两列。遗留值是公开指纹，不构成敏感信息，无需迁移脚本。
- **行为变化**：节点添加失败的原因集合里不再有"证书指纹不匹配"；节点离线原因字段不再出现该文案。

### 安全姿态的诚实说明

- 保留：进程间 gRPC 全程 TLS 加密（`-insecure-rpc` 调试开关默认关闭）；节点调用必须携带正确的 16 位接入密钥或部署级 `rpc_token`，服务端 fail-closed 拒绝无令牌/错令牌调用（`pkg/rpc/auth.go`）。
- 去掉：master↔worker 之间对**中间人替换节点证书**的防护。TLS 仍会握手成功——处在中间的主机可持有任意自签证书并解密通道内的 metadata 令牌。节点准入因此退化为"持有密钥即可调用"，密钥泄露即等同于节点被冒用。
- 本次变更**不引入**新的补偿控制（不引入 mTLS 双向证书、不引入 CA 分发）。若后续需要恢复该能力，应作为独立变更走 mTLS 路线，而不是重新引入人工抄指纹。

### 同步改动清单（按 CLAUDE.md 的三处同步硬规矩逐条核对）

| 同步面 | 本次是否改动 | 说明 |
|---|---|---|
| `pkg/proto/*.proto` | **否** | 无 proto 字段或服务变更，指纹不是 proto 字段 |
| `docs/rpc-spec.md` | **是** | §2 的传输与指纹固定描述需重写 |
| Beacons 后门模板（`internal/httpworker/builder/beacons/http/*`） | **否** | 后门不消费节点证书指纹；控制面 SPKI pin 来自 profile，属另一能力 |

### 受影响的代码位置

- 后端：`pkg/rpc/tls.go`、`pkg/rpcclient/{call,fileworker,master,ptyworker}.go`、`internal/master/registry/registry.go`、`internal/master/api/host.go`、`pkg/model/worker.go`、`pkg/workersdk/{certpin.go,meta.go}`、`internal/fileworker/{server.go,rpcserver/server.go}`、`internal/httpworker/rpcserver/payload.go`、`internal/{httpworker,ptyworker,ncworker,proxyworker}/server.go`、`cmd/{http_bind_worker,pty_worker,fileworker,nc_worker,proxy_worker}/main.go`。
- 前端：`web-client/src/views/worker/index.vue`、`web-client/src/api/workers.js`、`web-client/src/api/normalize.js`。
- 测试：`pkg/rpc/tls_test.go`、`internal/master/registry/registry_test.go`、`internal/master/api/*_test.go`（`registry.PinInfo{}` 调用点）。
