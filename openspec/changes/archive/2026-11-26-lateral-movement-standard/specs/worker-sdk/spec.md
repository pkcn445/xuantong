# Spec Delta

## ADDED Requirements

### Requirement: 监听器 SDK 提供横向链路可选接口

`listenerworker` MUST 提供可选接口 `LateralProvider`，方法与 `ListenerWorkerService` 的四个可选 RPC 逐字对应：

```go
type LateralProvider interface {
    CreateLateralLink(ctx context.Context, req *pb.CreateLateralLinkReq) (*pb.CreateLateralLinkRsp, error)
    RevokeLateralLink(ctx context.Context, req *pb.LateralLinkReq) (*pb.Ack, error)
    ListLateralLinks(ctx context.Context, req *pb.ListLateralLinksReq) (*pb.LateralLinkList, error)
    GetLateralTask(ctx context.Context, req *pb.LateralLinkReq) (*pb.LateralTaskRsp, error)
}
```

实现它 MUST 在 `Options.Features` 声明 `workersdk.FeatureLateralV1`（`lateral_v1`）；声明与实现不一致时 SDK MUST 拒绝启动并给出可读原因。未实现时四个 RPC MUST 由 SDK 回 `codes.Unimplemented`，master 走既有可选能力降级。实现 `lateral_v1` 的节点 MUST 同时实现 `Builder`（叶子载荷由本节点编译）；SDK SHOULD 在启动期校验 `lateral_v1 ⇒ builder_v1`，不满足时拒绝启动。

`LateralProvider` MUST NOT 承担 master 侧编排（payload 下载、权限、审计、MCP）；它只实现节点本地的链路铸造、载荷编译、链路会话与台账。

#### Scenario: 实现并声明

- **WHEN** 第三方 listener 实现 `LateralProvider` 并在 `Features` 中声明 `lateral_v1`
- **THEN** SDK MUST 正常启动并注册四个 RPC
- **AND** `GetStatus.meta_json.features` MUST 含 `lateral_v1`

#### Scenario: 声明但未实现

- **WHEN** 节点声明 `lateral_v1` 但服务类型没有实现 `LateralProvider`
- **THEN** SDK MUST 拒绝启动
- **AND** MUST NOT 留到运行期再回 `UNIMPLEMENTED`

#### Scenario: 未声明但实现

- **WHEN** 节点实现了 `LateralProvider` 但未声明 `lateral_v1`
- **THEN** SDK MUST 拒绝启动或要求显式声明（二者取其一并保持一致）
- **AND** MUST NOT 出现「能力可用但 master 看不到特征」的状态

#### Scenario: 未实现时降级

- **WHEN** 旧节点未实现 `LateralProvider`
- **THEN** 四个 RPC MUST 回 `UNIMPLEMENTED`
- **AND** 其余必需方法与可选方法（分页/Builder/控制台）MUST 不受影响

### Requirement: SDK 提供 xt-lateral/v1 链路实现包

SDK MUST 新增 `sdk/lateral` 包，作为链路协议的可复用实现，至少包含：

- `Config`：`LinkID`、`LinkKey`、`Transport`、`Direction`、`Address`、`ConnectTimeout`、`RetryInterval`、`MaxFrameBytes`；
- `Dial(ctx, cfg) (*Link, error)`：建立传输、完成 `xt-lateral/v1` 握手；
- `Link.OpenStream(purpose) (net.Conn, error)`：打开控制面/数据面 stream；
- `Link.Close()`、`Link.State()`；
- `Transport` 接口与内置 TCP 传输；SMB 传输由 Windows 构建标签的实现者提供，MUST NOT 破坏非 Windows 构建。

`Link` 的 stream MUST 实现 `net.Conn`，使叶子可以把它直接交给既有 HTTP 客户端或任意控制面协议。`sdk/lateral` MUST NOT 包含主机台账、任务队列、master RPC、链路编排、载荷编译或 UI；MUST NOT 读取 worker 的 `node_secret`。`sdk/lateral/task` MAY 提供 `0xB6`/`0xB7` 内容编解码，但 MUST 仅用于测试、诊断与工具，MUST NOT 进入 worker 的原样转发路径。

#### Scenario: 叶子用 TCP bind 建立链路

- **WHEN** 叶子使用 `sdk/lateral` 的 TCP bind 配置启动
- **THEN** 它 MUST 在 `Address` 上监听并接受父级连接
- **AND** 在连接上完成握手后返回可用 `Link`
- **AND** `OpenStream(control)` MUST 返回一个可读写的 `net.Conn`

#### Scenario: 多 stream 复用

- **WHEN** 叶子需要第二条控制连接
- **THEN** 它 MUST 调用 `OpenStream(control)` 而不是重新 `Dial`
- **AND** 两条 stream MUST 复用同一条链路握手与密钥

#### Scenario: 非 Windows 构建

- **WHEN** 在 Linux 上编译 `sdk/lateral`
- **THEN** SMB 相关代码 MUST 被构建标签排除
- **AND** TCP 传输与协议核心 MUST 正常编译、测试通过

### Requirement: 横向标准随 SDK 规范交付并纳入合规检查

SDK MUST 新增 `sdk/spec/lateral-movement.md` 作为 `xt-lateral/v1` 的规范正文，并同步更新：

- `sdk/spec/README.md` 的阅读顺序与文档关系；
- `sdk/spec/rpc/listenerworker.md` 的方法表（4 个可选方法）与语义；
- `sdk/spec/rpc-manifest.json`（`cd sdk && make spec` 重新生成）；
- `sdk/CHANGELOG.md`（版本与变更条目）；
- `sdk/docs/rpc-spec.md`（主仓规范副本）。

`sdk/conformance` MUST 把四个方法列为可选方法并校验：实现 `lateral_v1` 的节点必须四个方法都存在；未实现的节点必须回 `UNIMPLEMENTED`。`sdk/cmd/workercheck` SHOULD 对声明 `lateral_v1` 的节点调用 `ListLateralLinks`（空列表通过），方法缺失判不合规；MUST NOT 在检查中创建/撤销真实链路。

#### Scenario: 规范与实现同步

- **WHEN** 修改 `sdk/proto/listenerworker.proto` 的横向方法或字段
- **THEN** `sdk/spec/rpc-manifest.json` MUST 由 `make spec` 重新生成且无漂移
- **AND** `sdk/spec/rpc/listenerworker.md` 与 `sdk/spec/lateral-movement.md` MUST 同步更新
- **AND** `sdk/CHANGELOG.md` MUST 记录该变更

#### Scenario: 合规节点通过检查

- **WHEN** 对声明 `lateral_v1` 的节点运行 `workercheck`
- **THEN** 检查 MUST 调通 `ListLateralLinks`
- **AND** 四个方法缺失任一 MUST 判不合规

#### Scenario: 未实现节点不被误判

- **WHEN** 节点未声明 `lateral_v1`
- **THEN** `workercheck` MUST NOT 要求四个方法存在
- **AND** MUST NOT 因可选方法缺失判不合规
