# Design

## Context

本设计建立在已归档的 `xt-lateral/v1`（`openspec/specs/lateral-movement/`）之上；动机见 proposal.md。不改的既有约束：

- **链路层不动**：父级仍是纯字节泵（0xB6/0xB7），link/relay key 派生、中继端点、`lateral_link` 台账、级联 orphan 全部沿用。投递是链路的**前置编排**，不是链路协议的一部分。
- **任务内容由 master 拼装、监听器只排队**、结果按 `(host_id, token)` 回写；控制面 6 路由 / 数据面 7 路由不变。
- **inject 流程的成熟模式可整体复用**：`internal/master/api/inject.go` 的「trojan+temp 双推送凭据 → 现场生成 → temp 桶独立 key → GrantTransfer PULL → 后台管线轮询 → 终态审计」正是 0xB8 需要的形状，含失败清理（`discardInjectArtifact`）。
- **temp 桶语义**：PULL 取走即删。这天然适配「父级拉一次叶子」的投递场景——不需要任何桶权限变更。
- **master 只协调、密钥材料由节点持有**：凭据本必须服从这一信任模型（报告 §6.3、§15.1 明确警告不要回到 team server 集中明文模型）。
- Windows 后门模板可用的系统 API 面：`golang.org/x/sys/windows`（含 SCM 全套）；`WNetAddConnection2W` 需经 mpr.dll 懒加载（x/sys 未导出，用 `NewLazySystemDLL` 是模板内既有手法）。Linux 树 vendor 目前只有 `x/{net,sys,text}`。

## Goals / Non-Goals

**Goals:**

- 把「编译叶子 → 投递到目标 → 执行 → 起链路」收敛为控制台/MCP 的一次操作（jump 等价物），失败可读、可重试、可清理。
- 凭据可复用且密文只存监听器节点本地；master 内存经手边界与 `relay_key` 完全一致。
- 父级能以窃取/铸造的令牌身份做远程认证（steal-token → jump 作业流）。
- 全部 additive：旧 master/worker/后门不受影响；可选方法不升规范标识。

**Non-Goals:**

- WMI / WinRM / DCOM / 计划任务投递、pass-the-hash（需自研 NTLM SMB 客户端）——后续提案。
- 跨平台混合投递（Windows 父级 ssh 打 Linux 目标）：v1 不给 Windows 树引 `x/crypto/ssh`，按需再议。
- Kerberos 票据（金/银票/pass-the-ticket）与 UAC 提权编排——另立提案（提权链其余部分）。
- 平台级凭据库（跨节点共享、fileworker/pty 消费、BOF 写入凭据本）——凭据本 v1 只服务横向投递；BOF 侧对接在凭据本语义稳定后另案。
- 多跳投递（经叶子再 jump）：协议已预留 `multi_hop`，投递编排不叠加。
- 目标侧持久化（服务自启、计划任务驻留）：投递只保证「本次执行成功」，驻留另案。

## Decisions

### D1：投递技术做进后门任务（0xB8），不做进 BOF

备选是「0xA8 加载投递 BOF」。未采用：投递需要**文件节点数据面拉取**（fsproto 握手、RAPI[3] 分段、sha256 校验）——这套机器在 `core/fsclient.go`/`fileopt.go` 是后门原生代码，BOF 拿不到；走 BOF 意味着先把叶子落到父级磁盘再传，多一次落盘暴露且清理语义碎片化。后门原生的代价是四棵树新增两个文件（`lateralexec.go`/`token.go`），由 parity 测试守护——与 relay.go 的既有代价同量级。技术实现的演进（WMI/WinRM/pth）留待后续提案按需追加，不污染 v1 接口。

### D2：叶子字节二次推送 temp 桶，不改桶权限

父级拉叶子需要被控端 PULL 凭据，而 **trojan 桶不在被控端 PULL 白名单**（既有桶策略：temp/file/plugin 允许、shellcode 限 master 绑定对象）。两条路：扩 trojan 桶被控端 PULL（改桶权限 = 破坏性、评审面大），或复用 inject 的「同份字节推 temp 桶独立 key」模式。选后者：零权限变更、取走即删的清理语义恰好是投递想要的（拉一次就没了）、模式已被 0xB4 验证。代价是文件节点短暂存两份（temp 对象在父级拉取前存活），可接受。

### D3：凭据本存监听器节点、独立可选接口

- **存哪**：凭据属于「这棵横向树的操作上下文」，树的会话密钥、链路密钥都在监听器节点——凭据放同一处，加密密钥从同一 node_secret 派生（HKDF 域分离 `xt-lateral/v1/cred-key`，绝不等值于 link/relay key）。master 不落任何凭据表（对齐 D4 台账原则：谁编译叶子谁保管配套材料）。
- **接口形态**：新独立接口 `LateralCredentialProvider`，不往 `LateralProvider` 追加方法——Go 接口加方法会破坏第三方既有实现，违背「可选方法 additive」的项目惯例。
- **明文边界**：`GetLateralCredential` 返回明文仅供 0xB8 编排，与 `GetLateralTask` 返回 `relay_key` 是同一条边界（明文 gRPC 管理网络必须受信）；节点侧对每次读取审计 + 计数。
- 备选「凭据由持有它的数据面节点保管」（报告 §6.3 另一取向）未采用：投递的消费者是监听器编排域，不是文件/终端数据面；引入跨节点取凭据会多一次明文过网。

### D4：令牌操纵用专用 LockOSThread 线程

Windows 模拟（`ImpersonateLoggedOnUser`）是**线程级**状态；Go 协程会在 OS 线程间迁移，跨线程后模拟丢失。设计为：后门启动一条 `runtime.LockOSThread` 的令牌线程，经 channel 接受闭包派发（`runAsToken(func() error)`）；0xB9 的模拟/恢复与 0xB8 `token:` 形态的 SMB/SCM 序列整体作为闭包在该线程执行。单一活跃模拟槽（steal/make 替换前一个）——CS 同款语义，避免多槽状态机。`make` 缺省 `LOGON32_LOGON_NEW_CREDENTIALS`（runas /netonly）：只影响出站认证、不改本地进程身份，是横向场景的正确默认。

### D5：0xB8 受理即返回、后台管线编排

叶子编译是分钟级操作、投递是秒到分钟级，同步等待会挂死控制台请求。复用 inject 的后台管线：接口同步做完全部校验与「下发 0xB8」后返回受理；goroutine 轮询任务结果（既有 `GetTaskResults` 通道），成功且 `auto_start` 则自动走 `GetLateralTask` + 0xB6，终态写审计。0xB8 与 0xB6 **不合并成一个任务**：两者失败域不同（投递失败 vs 中继失败）、0xB6 的重新下发语义（父级重启恢复）必须独立可用。

### D6：psexec 的清理语义诚实化

Windows 运行中的 exe 被映像锁锁定，`cleanup=full` 无法删掉刚启动的载荷文件。设计上不隐瞒：服务必删（`DeleteService` 启动后即调），文件删除为尽力（失败在结果里说明）；`cleanup=none` 留给操作员自管。备选「MoveFileEx 延迟删除」可删但留下重启痕迹，不默认启用。ssh 侧无此问题：Linux 运行中可 unlink，故 `SelfDelete` 作为叶子编译选项（仅 Linux 树写入），启动即自删。

### D7：凭据与口令的过网与落库口径

- 0xB8 的 cred 段、0xB9 make 的口令段：base64 编码进任务内容（规避 `|` 分隔符冲突，对齐 0xA8 bof_pack 手法）；`pkg/taskredact` 增加掩码规则（master 展示与节点落库共用同一张表，0xB6 relay_key 同款）。
- 凭据本永不回显明文（连创建响应都只回 id）：与 curl key 的「一次性回显」不同——凭据本是**持久资产**，任何回显通道都是泄露面；操作员输错就重建。
- 审计动作只记 id/用户名/操作人/PID。

## Risks / Trade-offs

- [psexec 需要目标本地管理员凭据 + 445 可达] → 结果回报具体 Win32 错误；文档给前置条件清单；ssh/TCP 路径作为跨平台退路。
- [令牌线程是新的并发面，误用会死锁] → 派发闭包内禁止再提交闭包；闭包全部带超时；单测覆盖「投递进行中收到 revert」的排队行为。
- [凭据本成为高价值目标：拿到节点库 + node_secret = 拿到全部横向凭据] → 库文件与配置 0600/0700 既有约束；HKDF 域分离保证 link key 泄露不解开凭据；节点失守的爆炸半径本来就是「该节点的树」，与既有信任模型一致。
- [0xB8 把口令放入任务内容，经明文 gRPC 与控制面下发链路] → 与 relay_key/0xB5 转发 key 同一既有边界；任务落库即掩码；管理网络必须受信是部署红线（docs/rpc-spec.md §2.1）。
- [Linux 树新增 x/crypto/ssh vendor 增大载荷体积] → ssh 仅 Linux 树引入（估 <2 MiB），编译选项无法裁剪（技术编译进树）；接受，换取 Linux 横向闭环。
- [投递成功但 0xB6 阶段失败（叶子起了、链路没通）] → 两阶段都有独立审计与可重试入口（0xB6 重新下发是既有语义）；叶子侧退避重连等待父级。
- [auto_start 自动化扩大误操作半径] → exec 走 `host:danger` + MCP dangerous 审批；auto_start 可关。

## Migration Plan

1. 升级 master 与 http_bind_worker（AutoMigrate 建 `lateral_credential` 表；proto/manifest 同批）。
2. 重新编译部署父级后门（新 caps：`lateral_exec_psexec_v1`/`lateral_exec_ssh_v1`/`token_ops_v1`）；Linux 父级需要重新 vendor 后的树。
3. 操作员按需录入凭据本；旧链路（manual）不受影响。
4. 回滚：旧二进制忽略新表/新字段/新任务；已投递叶子按链路既有回滚语义处理（撤销链路即可）。`node_secret` 轮换会使凭据本不可解密——文档明示，轮换前先导出重录。

## Open Questions

- Windows 树是否也引入 `x/crypto/ssh`（支持 Windows 父级打 Linux 目标）——待 v1 落地后按实际需求决定，不影响本设计接口。
- 凭据本是否需要「BOF 抓取结果直接写入」的便捷通道——等凭据本语义经实机验证稳定后另案。
