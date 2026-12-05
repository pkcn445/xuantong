# shellcode 注入 / 进程克隆「选文件节点 + 现场生成」链路（inject-pick-fileworker-inline-build）Windows 实机验收清单

- 日期：2026-11-22
- 变更：`openspec/changes/2026-11-22-inject-pick-fileworker-inline-build`
  （注入与克隆改为：操作员选文件管理节点 → 监听器现场生成载荷并推到该节点 → 确认存在 → 下发；
  产物落中转分区独立 key；接口改为异步受理）
- 平台形态：master + http_bind_worker + fileworker 跑在测试机，被控端跑在 Windows
- 本机（Linux）已验证：Go 单测（master 编排 / 文件节点桶权限 / 监听器落地 key）、
  前端单测（弹窗选节点）、e2e（Playwright）、`openspec validate --all`、`cd sdk && make check`
- **本文件的第 2 节需在 Windows 实机上执行**（Linux 上无法跑 Windows 后门）

## 1. 前置条件

| 项 | 要求 |
|---|---|
| 监听器节点 | 已添加、`features` 含 `builder_v1`（能现场编译）；升级后须在「节点管理」**探活一次** |
| 文件管理节点 | 已添加、`features` 含 `cred_handshake_v1`（数据面路由条数 ≥ 7） |
| 目标主机 | 在线、Windows x64、后门 `caps` 含 `proc_inject_v1`（克隆还需 `proc_clone_v1`） |
| 编译工具链 | 监听器节点本机可用 `go`（`garble`/`upx` 可选，本次注入固定用默认编译，不加混淆） |

> 注入载荷是**现场编译**的，耗时从数十秒到数分钟（首次构建还要编依赖）。
> 浏览器不会卡住：接口同步校验后立刻返回「已受理」，编排在后台跑。

## 2. 验收步骤

### 2.1 界面路径（主用例）

1. 控制台 → 主机详情 → 「进程浏览器」→ 刷新快照 → 在某个目标进程行点「注入」。
2. **断言弹出「注入 Shellcode · 选择载荷落点」对话框**，内含文件管理节点下拉：
   - 列表里只有 `kind=file` 的节点；
   - 离线节点**不可选**；
   - 默认选中第一个在线文件节点。
3. 选一个文件节点 → 点「生成并下发」。
4. **断言**：toast 提示「已受理…结果请在主机执行日志与主机任务日志查看」，
   **不是**「注入成功」。
5. **断言（文件节点侧）**：该文件节点的 `data/temp/` 下出现一个
   `vb-inject-<uuid>` 文件（hex 文本，大小与 windows 载荷相当）。
   同一时刻 `data/shellcode/windows`（stager 的常驻全量载荷）**内容不变**。
6. **断言（执行日志）**：全局执行日志页出现两条 `inject_shellcode` 记录：
   - 受理条目：`PID <pid> @ <文件节点名>`；
   - 终态条目：`PID <pid> @ <文件节点名> → 已下发`。
   两条都**不得**出现数据面地址、HTTP 拉取路由、一次性 token 或 sha256。
7. **断言（主机任务日志）**：主机详情 → 执行日志里出现一条 `0xB4`，
   摘要为「注入 Shellcode / PID <pid>」，结果为「已向 PID <pid> 进程内注入 Shellcode」。
   任务内容回显**只剩 PID**（路由/凭据/摘要被脱敏）。
8. **断言（落地效果）**：目标进程内出现新的 beacon 线程/内存，
   该实例在「主机管理」里作为**新主机**上线（`beacon_id` 与原后门不同——
   每次生成用构建级独立 BeaconSalt）。
9. **断言（中转对象回收）**：后端取回后，文件节点 `data/temp/vb-inject-<uuid>`
   **被自动删除**（中转分区「取完即删」）。

### 2.2 进程克隆（0xA3）

1. 进程浏览器里对同一个 PID 点「克隆」→ 同样先弹文件节点选择框，文案与注入**可区分**
   （说明「以该 PID 的映像克隆出新进程并注入」）。
2. 确认后下发 0xA3，结果为「进程克隆成功，已向克隆进程注入 Shellcode」。
3. **断言**：目标主机上**新增一个同名进程条目**（与注入「不新增进程条目」不同）。

### 2.3 异常路径

| 场景 | 期望 |
|---|---|
| 不选文件节点直接确认 | 前端不发起请求并提示「请先选择文件管理节点」 |
| 选中离线的文件节点 | 下拉里该项不可选 |
| 所选文件节点缺少 `cred_handshake_v1` | 接口返回「所选文件管理节点不支持凭据握手，请升级节点并在节点管理执行一次探活」，**不受理** |
| 所选文件节点数据面路由不足 | 接口返回「所选文件管理节点缺少 HTTP 拉取路由…」，**不受理** |
| 目标主机是 Linux / 旧后门（无 `proc_inject_v1`） | 接口返回「仅支持 Windows x64 主机」/「该主机后门版本过旧…」，**不下发任务** |
| 目标 PID 是后门自身 / Windows PID 4 | 接口拒绝，**不下发任务** |
| 监听器不支持载荷生成（未声明 `builder_v1`、未探活） | 准备阶段失败，执行日志终态条目写「失败：监听器节点不支持载荷生成…」，目标主机**收不到任何 0xB4** |

### 2.4 命令行路径（可脚本化）

```bash
export XT_INJECT_E2E=1
export XT_MASTER_URL=http://<平台IP>:8080/app/api/v1
export XT_TOKEN=<控制台会话令牌>       # 浏览器 F12 里 Authorization 头的原值
export XT_HOST_ID=<目标主机 id>
export XT_PID=<目标进程 PID>
export XT_FILEWORKER=<文件管理节点名>
cd <仓库根>
go test ./internal/master/api/ -run TestInjectLiveE2E -v -count=1
```

该用例会触发注入并轮询主机任务日志，直到打印出 0xB4 的结果；
不带 `XT_INJECT_E2E=1` 时整条用例跳过，不影响常规单测。

### 2.5 MCP 路径

`host.inject` / `host.clone` 新增必填参数 `fileworker`：

- 不带该参数 → 工具返回可读错误，不执行任何动作；
- 带该参数 → 仍走危险档人工审批，批准后按 §2.1 的同一条链路编排。

## 3. 已知限制

- **注入产物不落目标机磁盘**：沿用后端既有的「拉取到内存」路径，目标机上不留载荷文件；
  代价是与「文件上传到主机」的形态不完全一致（无痕优先）。
- **同一台主机的第二次注入**：若用的是**同一份**产物，注入出的 beacon 与第一个实例
  `beacon_id` 相同，监听器会拒绝第二次握手（同一主机标识只允许一个活跃会话）。
  需要多注入时重新生成产物（换构建级 BeaconSalt），或先清掉旧实例。
- **准备阶段失败只落在执行日志**：接口已返回受理，编译/推送失败不会当场弹提示，
  需看「主机执行日志」页的终态条目。
- **后端始终不参与字节流**：产物在监听器与文件节点之间直传，后端再从文件节点取回。

## 4. 实机验收结果（2026-11-22）

- **环境**：平台 master + `http_bind_worker-dev` + `file-dev` 跑在 Linux 测试机 `192.168.178.155`；
  被控端跑在 Windows 11 本机 `DESKTOP-1AM242Q`（同一台机器上分别用平台生成的后门 EXE 与
  `windows_shellcode` 启动了两个实例）。
- **部署**：按 HEAD `151a925` 重新构建并升级 master、五类节点与前端；探活后
  listener `features=builder_v1`、file `features=cred_handshake_v1`、数据面路由 7 条。
- **被控端能力**：两个 Windows 主机实例的 `caps` 均含 `proc_inject_v1,proc_clone_v1`
  （另有 `proc_list_v2,proc_kill_v1,http_profile_v2,sched_v1,dp_key_v1,file_cred_v1,proxy_stream_key_v1`）。

### 4.1 注入（0xB4）

- `POST /c2/inject` 同步返回「已受理：正在生成载荷并下发任务…」，耗时 0s；后台现场生成
  `windows_shellcode`（hex 16,118,944 字节）并推到所选文件节点的中转分区。
- 文件节点 `data/temp/` 观测到对象 `vb-inject-24fb40dc-a36f-48b0-88c1-dbafcd6d49a5`：
  从 1,048,576 字节持续写入到 16,118,944 字节，数秒后消失（后端取走即删，目录最终为空）。
- 后端任务日志：`summary=PID 15080`、`result=已向 PID 15080 进程内注入 Shellcode`，
  `task_content` 回显仅 `PID 15080`（路由/凭据/摘要被脱敏）。
- 目标进程以**新主机**上线：`pid=15080` 的主机 `9448316bd3c841f80466beb2198e82ee`
  `online=true`（另两次注入分别在 PID 10652 / 15080 上各产生一个新主机）。
- 执行日志两条 `inject_shellcode`：`PID 15080 @ file-dev`（受理）与
  `PID 15080 @ file-dev → 已下发`（终态），均不含数据面地址、拉取路由、一次性 token 或 sha256。
- 常驻载荷 `data/shellcode/windows` 的 sha256 在注入前后保持
  `92629337b807b38b6c4f26d82d8c80c7151cc6fa6c20c0a04de84c0bddd9572e` 不变。
- 后门产物分区新增两条 `windows_shellcode` 元数据，`payload_salt` 分别为
  `9fd338384cd25d78bf5def693a73998c`（注入）与 `951fc07afc9f41c89f01076e4ff7eecd`（克隆），
  可用于反查「这台主机跑的是哪份产物」。

### 4.2 进程克隆（0xA3）

- 以 PID 10652 为克隆模板下发，返回「已受理」；后端任务日志
  `result=进程克隆成功，已向克隆进程注入 Shellcode`，`task_content` 仅 `PID 10652`。
- 本机新增同名进程 `sleeper.exe`（PID 14156），该实例以新主机
  `f99884fbd3f7ef61c5763a4f982a7011`（`pid=14156`）上线。
- 执行日志两条 `clone_process`：`PID 10652 @ file-dev` 与 `PID 10652 @ file-dev → 已下发`。

### 4.3 异常路径

| 场景 | 实测结果 |
|---|---|
| 不选文件节点 | `400 请先选择文件管理节点`，不受理 |
| 目标 PID 不在最近一次进程快照 | `400 目标 PID 不在最近一次进程列表中，请刷新后重试` |
| 目标 PID 是后门自身 | `400 不能对后门自身进程操作` |
| 主机离线（Linux `dev`） | `400 主机不在线` |
| 未知 / 类别不符的文件节点 | `400 所选文件管理节点不可用：未添加的 fileworker：…` |
| MCP `host.inject` 缺 `fileworker` | 可读错误「缺少必填参数：fileworker」，不创建审批 |

其余「文件节点缺 `cred_handshake_v1` / 路由不足 / 监听器未声明 `builder_v1`」路径在现网只有一台合规
文件节点与一台合规监听器，无法实机构造，由 `internal/master/api/inject_test.go` 的单测覆盖；
界面弹窗（选择节点、离线不可选、受理提示）由 `web-client` 组件测试覆盖。

### 4.4 命令行用例

`XT_INJECT_E2E=1` + `XT_MASTER_URL/XT_TOKEN/XT_HOST_ID/XT_PID/XT_FILEWORKER`
运行 `go test ./internal/master/api/ -run TestInjectLiveE2E -v -count=1`，通过：

```
--- PASS: TestInjectLiveE2E (15.04s)
    注入接口响应：code=200 message=已受理：正在生成载荷并下发任务…
    0xB4 结果：已向 PID 15080 进程内注入 Shellcode（摘要：PID 15080）
--- PASS: TestInjectLiveE2ERejectsMissingFileNode
```

实测中发现并修正了用例自身的缺陷：`inject_e2e_test.go` 原本把 `pid` 以 JSON 数字下发，
而后端 `injectParams.Pid` 是字符串（控制台与 MCP 也都按字符串下发），绑定失败会返回
「参数错误」；改为字符串下发后用例通过，产品代码无需改动。
