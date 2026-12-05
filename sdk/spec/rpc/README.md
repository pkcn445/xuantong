# RPC 服务规范

五套固定服务的逐方法规范。共同约束（服务名、鉴权、错误语义、GetStatus、禁止事项）见 [`../rpc-contract.md`](../rpc-contract.md)。

| 服务 | 节点类别 | 文档 | 方法数 | 可选方法 |
|---|---|---|---|---|
| `ListenerWorkerService` | `listener` | [listenerworker.md](listenerworker.md) | 19 | `ListHostsPaged`、`GetBuilderMenu`、`GeneratePayload`、`ConsoleExec`、`HostExec`、`CreateLateralLink`、`RevokeLateralLink`、`ListLateralLinks`、`GetLateralTask` |
| `PtyWorkerService` | `pty` | [ptyworker.md](ptyworker.md) | 3 | — |
| `FileWorkerService` | `file` | [fileworker.md](fileworker.md) | 20 | `GrantCurlUpload`、`ListCurlUploads`、`RevokeCurlUpload`、`PutCredential`、`ListCredentials`、`GetCredential`、`DelCredential` |
| `NcWorkerService` | `nc` | [ncworker.md](ncworker.md) | 8 | `ReleaseOperatorSession`、`CreateAccessCredential` |
| `ProxyWorkerService` | `proxy` | [proxyworker.md](proxyworker.md) | 13 | `GetClientKey`、`ProbePort`、`ProbeForwardTarget`、`CreateUpstreamLink`、`ListUpstreamLinks`、`RemoveUpstreamLink` |

监听器的插件加载与载荷生成另有专门标准：

- [`../listener-plugin-loading.md`](../listener-plugin-loading.md) —— `0xA8` 不透明中转；
- [`../listener-builder.md`](../listener-builder.md) —— `builder-menu/v1` 载荷生成。
