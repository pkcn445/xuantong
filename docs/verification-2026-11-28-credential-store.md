# 凭据本（credential-store）实机验收记录

- 日期：2026-11-28
- 变更：`openspec/changes/archive/2026-11-28-credential-store`（平台级凭据资产层 + 监听器凭据本下线；已于 2026-11-28 归档）
- 类型：新增能力 / 破坏性下线（监听器侧四方法与旧路由）
- 平台：1 台 Linux 部署机（master + 五类内置 worker）、2 台 Windows 目标机
- 执行：外部 AI agent（DeepSeek Harness），按 `tasks.md` 第 9 组 runbook 逐项执行
- 结论：**13 项全部通过**。首轮发现的 9.10 MCP 审批重放缺陷与 9.13 的 pty 竞态 flaky 均已修复并复验（修复提交 `c2943fe`、`5e0324d`），详见 §1 对应小节。
- 代码基线：`2e153e7`（同事实现）+ `1986e03`（回退 gofmt 误伤的 Beacons 模板）+ `c2943fe`（MCP 审批重放修复）+ `5e0324d`（pty 能力声明竞态修复）

## 0. 环境与构建

| 角色 | 位置 | 说明 |
|---|---|---|
| master | `192.168.178.155:8080` | 控制台 `/<console_path>/#/`，明文 HTTP |
| 文件管理节点 | `192.168.178.155:7920`（gRPC） / `:27002` / `:27003` | 节点名 `xuantong-file`，七桶 |
| 监听器节点 | `:7910` / `:27001` | `xuantong-http`，`http/v1` |
| pty / nc / proxy | `:7930` / `:7940` / `:7950` | 验收期间 pty 曾被临时停用以腾出 27004 |
| Windows 父级 | `192.168.124.45`（dev-PC，SYSTEM） | 可作 psexec 父级 |
| Windows 叶子 | `192.168.124.47`（WIN-1BRV0QGD3AI，SYSTEM） | psexec 目标 |
| 第二监听器（临时） | `xuantong-http2`，`:7911` / `:27004` | 仅 9.7 用，验收后已移除 |

构建（Linux，Go 1.27.4，`CGO_ENABLED=1`，`-mod=vendor`，`-trimpath`）：

```bash
go build -trimpath -buildvcs=false -o bin-cred/xuantong-master ./cmd/master
go build -trimpath -buildvcs=false -o bin-cred/xuantong-fileworker ./cmd/fileworker
```

前端先 `npm run build` 后覆盖 `internal/master/webui/dist` 再编 master（`go:embed`）。产物摘要：

| 产物 | SHA-256 |
|---|---|
| `xuantong-master`（首轮验收） | `e8f31af258a82650d41f6b67844453095a8a1229eec08d60d6846426a43694d8` |
| `xuantong-master`（9.10 修复后，复验用） | `72b9aca9641e40a3c1152a3f7de9cc3b439a8a898b2df22f4c8008f26dbcd73f` |
| `xuantong-fileworker`（新） | `ab58c760415c86e007cfff0645f420c5567bd1e123fe12ed53493f9d33a0bedf` |
| `xuantong-fileworker`（升级前旧版，9.9 用） | `05522eaf3ab32748cdb8a04e9870a317167b36860d8beee2b3e7352b6e674759` |

> 只替换了 master 与 fileworker 两个二进制（其余四个节点与监听器保持既有版本），符合 runbook 9.1 的范围。master 手工重启，fileworker 由 systemd 单元 `xuantong-xuantong-file` 重启（注意：直接 `cp` 覆盖后必须 `systemctl restart`，否则跑的还是旧 inode）。

## 1. 逐项结果

| # | 项目 | 结果 | 证据 |
|---|---|---|---|
| 9.1 | 构建升级 + 探活 + `cred_store_v1` | ✅ | [91-build-probe.txt](verification-artifacts/2026-11-28-credential-store/evidence/91-build-probe.txt) |
| 9.2 | 「凭据本」Tab + `cred/` 目录 0700 | ✅ | [01-file-cred-tab-empty.png](verification-artifacts/2026-11-28-credential-store/01-file-cred-tab-empty.png)、[92-bucket-dir.txt](verification-artifacts/2026-11-28-credential-store/evidence/92-bucket-dir.txt) |
| 9.3 | UI 录入 pw/hash/sshkey、列表无明文 | ✅ | [03-file-cred-three-kinds.png](verification-artifacts/2026-11-28-credential-store/03-file-cred-three-kinds.png)、[02-cred-add-dialog-pw.png](verification-artifacts/2026-11-28-credential-store/02-cred-add-dialog-pw.png) |
| 9.4 | 落库核验（无密文列 / hex 对象 / 0600 / cred_secret） | ✅ | [94-db-cipher.txt](verification-artifacts/2026-11-28-credential-store/evidence/94-db-cipher.txt) |
| 9.5 | cred 桶对数据面凭证一律拒绝 | ✅ | [95-dataplane-reject.txt](verification-artifacts/2026-11-28-credential-store/evidence/95-dataplane-reject.txt) |
| 9.6 | 0xB8 引用消费（UI 投递 + 脱敏 + 计数） | ✅ | [96-wait.log](verification-artifacts/2026-11-28-credential-store/evidence/96-wait.log)、[96-tasklog-0b8.txt](verification-artifacts/2026-11-28-credential-store/evidence/96-tasklog-0b8.txt) |
| 9.7 | 跨监听器复用同一凭据 id | ✅ | [97-cross-listener.log](verification-artifacts/2026-11-28-credential-store/evidence/97-cross-listener.log) |
| 9.8 | kind 门控（hash/sshkey 拒绝且不下发） | ✅ | [98-kind-gate.txt](verification-artifacts/2026-11-28-credential-store/evidence/98-kind-gate.txt) |
| 9.9 | 降级（旧节点不探活） | ✅ | [99-downgrade.log](verification-artifacts/2026-11-28-credential-store/evidence/99-downgrade.log) |
| 9.10 | MCP（tools/list / list / put 审批） | ✅（修复后复验） | [910-mcp.log](verification-artifacts/2026-11-28-credential-store/evidence/910-mcp.log)、[910-mcp-fix.log](verification-artifacts/2026-11-28-credential-store/evidence/910-mcp-fix.log)、[09](verification-artifacts/2026-11-28-credential-store/09-mcp-approval-detail.png)/[11](verification-artifacts/2026-11-28-credential-store/11-mcp-approval-fixed.png)/[12](verification-artifacts/2026-11-28-credential-store/12-mcp-approval-failclosed.png) |
| 9.11 | 审计动作 + 泄密扫描 0 命中 | ✅ | [911-audit-leak.log](verification-artifacts/2026-11-28-credential-store/evidence/911-audit-leak.log) |
| 9.12 | 旧入口下线 | ✅（见 §3.4 说明） | [912-legacy-route.log](verification-artifacts/2026-11-28-credential-store/evidence/912-legacy-route.log) |
| 9.13 | 四项质量门禁 | ✅（修复后全绿） | [913-gates-vm4.log](verification-artifacts/2026-11-28-credential-store/evidence/913-gates-vm4.log)、[913-pty-stress.log](verification-artifacts/2026-11-28-credential-store/evidence/913-pty-stress.log) |

### 9.1 构建升级与能力探测

- 新 fileworker 启动时自动生成 `keys.cred_secret`（64 位 hex = 32 字节），写回 `config.json`（0600）。
- 探活后台账 `features`：`["cred_handshake_v1","fs_proto_v2","cred_store_v1"]`；分区用量出现第七桶 `cred`（count/bytes），`last_error` 为空、在线状态不变。
- 升级前的台账 `features` 无 `cred_store_v1`，探活后新增——符合「features 只在添加/探活时刷新」的既有约定。

### 9.2 桶落地

- `data/cred` 由本地驱动启动预创建，权限 `700`；文件页出现第 5 个桶 Tab「凭据本」。
- 该 Tab 不提供下载/上传/批量下载入口（截图中无对应按钮）。

### 9.3 三类录入

- 全程用浏览器 UI 操作（Playwright 驱动 Chrome），三次 `POST /c2/cred/put` 均只回 `{id}`：
  - `pw`：`192.168.124.47\Administrator`（备注 `lab ws2012 管理员`）
  - `hash`：`lab-hash-user`（NTLM 形状）
  - `sshkey`：`lab-ssh-user`（多行 PEM）
- 列表只显示用户名/类型/备注/使用次数/最近使用/创建人；页面 DOM 中四个测试秘密串 **0 命中**（`ui-cred-report.json`）。
- 弹窗按 kind 切换输入形态：pw/hash 为「凭据材料」文本域，sshkey 为 8 行「私钥」文本域（见 02 截图与 `ui-cred-report.json`）。

### 9.4 落库核验

- `file_cred` 表列：`id, username, kind, remark, created_by, created_at, last_used_at, use_count`，**无任何 secret/cipher/password/pem 列**；全库 schema 无类似列。
- `data/cred/<id>`：hex 文本（`^[0-9a-f]+$`）、权限 `600`、不含 PEM/口令明文；三条对象大小分别 80/186/716 字节（AES-GCM：12B nonce + 明文 + 16B tag 的 hex）。
- `keys.cred_secret` 64 位 hex 合法；`data/cred` 与 `data` 均为 `700`。

### 9.5 数据面拒绝

直连文件节点 gRPC（与 grpcurl 等价，使用节点接入密钥）逐项验证：

```
grant_transfer_pull_cred: ok=false msg="该分区不开放被控端拉取"
grant_transfer_push_cred: ok=false msg="该分区不开放推送"
control_grant_transfer_push_temp: ok=true msg="授权成功"
grant_operator_pull_cred: ok=false msg="无权访问该分区"
grant_operator_push_cred: ok=false msg="无权访问该分区"
control_grant_operator_pull_file: ok=false msg="文件不存在或已删除！"
```

两个对照组证明通道/鉴权正常：temp 推送可授权；file 拉取通过了策略校验、只因对象不存在而失败。cred 桶对两个入口、两个方向、管理员角色一律拒绝。

### 9.6 0xB8 引用消费

- 浏览器 UI 的横向链路弹窗完成投递：父级 dev-PC（`.45`，SYSTEM）→ psexec → `.47`，凭据来源选凭据本 pw 条目，受理成功（`link_id=52af03a063e510943878382fc37406e6`）。
- 投递台账 `state=succeeded`（accepted→finished 约 10 秒）；0xB8 `task_content`：

  ```
  xtle1|psexec|192.168.124.47|***|192.168.124.2:27003|...|***|1795854723705134999.exe|...|full|52af03a0...|22
  ```

  凭据段与 PULL 凭据段均为 `***`。
- 叶子以 `NT AUTHORITY\SYSTEM` 上线（新主机 `8d35260c...`，lateral `state=active`，`parent_addr=\\192.168.124.47\pipe\xtcred04959fd8`）。
- `file_cred.use_count` 0→1、`last_used_at` 更新；fileworker `system_log` 出现「读取凭据 675b9c… 操作员 admin」（只有 id 与操作员）。

### 9.7 跨监听器复用

为验证「凭据不绑监听器」，临时起第二台监听器（`xuantong-http2`，`:7911`/`:27004`，接入密钥独立），并把一份用该节点生成的载荷投到 `.45`，得到第二监听器下独立的父级（`231252a8...`，dev-PC）。

- 用**同一凭据 id** `675b9c37...` 从该父级 psexec 投递 `.47`：受理成功，`link_id=786c3906...`，台账 `worker=xuantong-http2`、`state=succeeded`。
- listener2 链路 `state=active`、child `c4477197...`（SYSTEM 上线），`parent_host_id=231252a8...`。
- `file_cred.use_count` 1→2，fileworker 读取日志两条；0xB8 内容同样 `***`。

> 说明：第二监听器必须使用独立的 `profile.crypto.beacon_salt`，否则同一台 Windows 机器算出的 beacon_id 与第一监听器完全相同，master 的主机归属解析会落回第一监听器，"跨监听器"不成立。另外该机的 NAT 只转发既定端口，第二监听器临时占用了 pty 的 27004（验收后已恢复）。这两点属于验收环境搭建细节，不是产品行为。

### 9.8 kind 门控

引用 hash / sshkey 条目投递：

```
code 400 msg 该凭据类型暂不支持投递消费（当前仅支持口令形态）
```

- `lateral_delivery` 行数 2→2，0xB8 任务日志中不含这两个 id（0 条），确认**未铸凭据、未下发任务**。
- 顺带观察（符合 spec 但值得知道）：master 先 `GetCredential` 拿到明文、再按 kind 拒绝，因此这两次被拒引用同样把 hash/sshkey 的 `use_count` 加 1（`use_count` 的语义是 Get 读取次数，见 spec §credential-store 第 76 行）。

### 9.9 降级

- 换回旧版 fileworker（不探活）：`POST /c2/cred/list` 与带 `cred_ref` 的 `/c2/lateral/exec` 均返回 `400 文件节点未升级，不支持凭据本`；`lateral_delivery` 行数不变。
- 台账 `online=true`、`last_error` 仍为空串（未写离线原因），`features` 保持探活时的 `cred_store_v1`（未刷新，符合预期）。
- 恢复新版并探活后列表恢复正常，`last_error` 仍为空。

### 9.10 MCP — ✅（首轮发现缺陷，修复后复验通过）

**首轮结果（缺陷）**

- `tools/list`：111 个工具（总数不变），含 `file.cred.{list,put,del}`，不含 `host.lateral.cred.*`。
- `file.cred.list` 正常返回元数据；`file.cred.put` 作为 dangerous 工具被拦截，返回 `approval_id=9da1d8b1...`。
- 审批详情（控制台 `#/mcp`）中 `args` 与 `args_exec` 的 `secret` 均为 `<已掩码>`，明文没有进审批表；批准后记录状态 `approved`、结果 `凭据已保存`。
- 但批准后按 `args_exec_json` 重放，`secret` 已被掩码，实际写入凭据本的明文就是字符串 `<已掩码>`，不是调用方提交的 `McpCred#2026`。直连文件节点核对（只输出摘要）：

  ```
  ok=true username="mcp-cred-user" kind="pw" secret_len=11
  secret_sha256=bb7527ac8485fe805c58c1e67815ac224919793678801eaa8f9c7e1ddf12c60b   # "<已掩码>"
  expected real   sha256=ef0833d1bdd4e01456f6cc9e050e185018c589eb140f7f636c9b6e96c7493719   # "McpCred#2026"
  ```

  即 MCP 路径「成功」保存了一条永远无法使用的假凭据；截图 09 同时展示「完整参数（批准后按此执行）」为 `<已掩码>` 与执行结果「凭据已保存」。

**修复（提交 `c2943fe`，方案 A）**

- 审批表仍只存掩码：`args` / `args_exec_json` 的凭证类字段一律 `<已掩码>`，明文不落库。
- `internal/master/mcp/server.go` 新增进程内 `pendingExec`（按 approval_id 索引，只存被掩码的凭证类参数）：创建审批时暂存，批准时用它替换掩码后忠实重放；拒绝 / 超时 / 执行后立即删除；超过审批 TTL 由清扫流程清理；条目数上限 256。
- master 重启导致内存值缺失时 fail-closed：不执行、审批记录写「审批参数中的凭据明文已随 master 重启丢失，未执行；请重新发起该操作」，绝不用占位符顶替。
- 审批详情展示、审批 TTL / CAS / 权限复核等既有语义不变；`host.lateral.exec` 内联 `password` 走同一条补齐路径。
- 新增单测 `internal/master/mcp/approval_secret_test.go`：真实值重放、重启丢失 fail-closed、拒绝清理、过期清理 4 个用例。

**复验结果（同一台实机，替换修复后的 master）**

- `tools/list` 仍 111 个，`file.cred.*` 在、`host.lateral.cred.*` 不在。
- 新建 `mcp-cred-fixed`（secret `McpCred#2026FIX`）→ 审批记录 `bd80ebc0...`：`args` / `args_exec` 的 secret 仍是 `<已掩码>`；批准后凭据本新增一条，直连核对：

  ```
  ok=true username="mcp-cred-fixed" kind="pw" secret_len=15
  secret_sha256=0bf4e28349a1509608101e53e971cf58715efbaa296eb56ead693f0185957f8c   # 与真实值一致
  ```

  截图 11：掩码的完整参数 + 执行结果「凭据已保存」。
- 重启 fail-closed 实机验证：先创建 `mcp-cred-lost` 的待审批记录，重启 master 后再批准 → 返回 `400 审批参数中的凭据明文已随 master 重启丢失，未执行；请重新发起该操作`，凭据本中没有 `mcp-cred-lost` 条目。截图 12。
- 单测：`go test ./internal/master/mcp/` 全绿（含 4 个新用例）。
- 首轮写入的假凭据 `mcp-cred-user`（id `4dd551c4...`）已在复验后删除；`mcp-cred-fixed` 保留作为有效凭据证据。

### 9.11 审计与泄密扫描

- `user_opt_log` 出现 `cred_put` / `cred_del`，content 形如「保存凭据 `<id>`（`username`）」「删除凭据 `<id>`」，target 为 `worker/xuantong-file`，不含任何秘密材料。
- `fileworker.system_log` 凭据相关行只有「新增/读取/删除凭据 `<id>`（username）操作员 `<operator>`」。
- 0xB8 `task_content` 的凭据段为 `***`。
- 对 master.db（含 WAL）、fileworker.db（含 WAL）、http_bind_worker.db、四个节点日志、syslog/journal 扫描 6 个测试秘密串（口令、NTLM 哈希、PEM 正文、MCP 口令、临时删除口令）：**全部 0 命中**；再按 SQLite 全表逐单元格扫描，`secret_cells=0`。
- 扫描范围说明：测试脚本自身（`/opt/xtrel/verify/*.sh`）为构造请求必然含测试口令，不属于平台数据，未计入；生产数据面（库、节点日志、审计表）0 命中。

### 9.12 旧入口下线

- `POST /api/v1/c2/lateral/cred/{list,put,del}` 均已注销。注意控制面对**所有未匹配路由**返回 HTTP 200 + 「拦截页面」伪装页（`pkg/controlgin` 的既有全平台约定），不是字面 404；语义上旧入口不可用，新 `/c2/cred/*` 正常响应业务校验错误。
- 前端横向弹窗的「凭据本（按文件管理节点）」区块数据源为文件节点；非 pw 条目带「暂不支持投递消费」标注（截图 04）。页面内无监听器凭据本子面板。

### 9.13 质量门禁 — ✅（修复 pty 竞态后四项全绿）

| 门禁 | 结果 | 说明 |
|---|---|---|
| `go test ./...` | ✅ | 修复后 VM 上 `GO_TEST_ALL_EXIT=0`，59 个包全绿（[913-gates-vm4.log](verification-artifacts/2026-11-28-credential-store/evidence/913-gates-vm4.log)）。首轮仅 `internal/ptyworker/pty` 的两个 CipherV3 能力帧测试失败，见下方修复说明。 |
| `cd sdk && make check` | ✅ | fmtcheck / vet / test / 契约漂移全绿（首轮失败是本机 `git archive` 在 Windows 侧按 `text=auto` 导出了 CRLF，使按字节比对的 manifest 漂移测试误报；把源码树规范为 LF 后通过，与产品代码无关）。 |
| `cd web-client && npm run lint && npm run test` | ✅ | ESLint 0 错；27 个测试文件 163 项全通过。 |
| `openspec validate --all` | ✅ | 40 passed / 0 failed（仅有既有的「requirement 文本过长」warning）。 |

**pty 竞态修复（提交 `5e0324d`）**

- 根因：`serveTrojan` 在独立协程里读后门消息并应用能力声明，`serveOperator` 侧加密首帧时可能还没应用声明——后门刚连上就输入时，首帧会按旧格式发出，已声明 v3 的后门按格式不匹配拒收。原测试没有同步点，10 次复跑约 3 次失败。
- 修复：后门侧连接建立后设 `capabilityProbeWait=300ms` 探测窗口；窗口内收到能力声明（或确认第一条不是声明帧）即定稿格式，操作员首帧在定稿前等待（上限即窗口）。旧后门只在「连上后立刻输入」时多等一次，探测到数据帧立即放行；能力帧先应用再放行，顺序不再有竞态。
- 回归：`go test ./internal/ptyworker/pty/ -count=30` 与 `-count=10` 均全过（[913-pty-stress.log](verification-artifacts/2026-11-28-credential-store/evidence/913-pty-stress.log)），本机 `-race -count=5` 也通过。
- 范围说明：pty 修复以单元/压力/竞态检测覆盖（测试使用真实 WebSocket 对连），未替换实机正在运行的 `pty_worker` 二进制、也未做一次真人终端会话；该改动只调整首帧定格式时序，协议与凭证语义不变。

## 2. 验收覆盖之外的观察

1. **Beacons 模板被 gofmt 误伤（已修复）**：同事提交 `2e153e7` 含 222 个 `internal/httpworker/builder/beacons/**` 文件的 gofmt 改动（`//go:build` 补行、注释/字段对齐），违反 tasks 1.8「零模板改动」。验收前已整体回退为 `2e153e7^` 版本并单独提交 `1986e03`，构建源与模板因此恢复一致；此提交未做任何功能改动。
2. **凭据本列表的表格列**：`cred` Tab 复用了通用表格，仍显示空的「文件名」列与行首多选框（批量下载按钮已隐藏）。无对象级操作，属观感问题；建议 `bucket === 'cred'` 时隐藏选择列与文件名列。
3. **横向弹窗「使用」列**：`use_count` 为 0 时 protobuf JSON 省略该字段，弹窗显示「次」而不是「0 次」（文件页用 `|| 0` 兜底，弹窗没有）。建议 `row.use_count || 0`。
4. **`use_count` 语义**：按 spec 是「GetCredential 读取次数」，不是「成功消费次数」。kind 被拒的引用也会计数；如需「消费次数」应另立字段，不要改现有语义。
5. **第二监听器的 beacon_id 冲突**：见 §9.7 说明；多监听器部署时若复制同一 `beacon_salt`，同一台主机会得到相同 beacon_id，master 的 `hostOwner` 解析会出现归属歧义。建议在部署文档里写明「每个监听器必须独立 salt」。

## 3. 结论与后续

- 凭据本主链路（存储、加密、桶权限、控制台、0xB8 消费、跨监听器复用、降级、审计与脱敏、MCP 录入）**实机通过**，第 9 组 13 项全部通过。
- 9.10 的 MCP 审批重放缺陷已按方案 A 修复（`c2943fe`）并实机复验：审批表仍无明文、批准后写真实值、重启后 fail-closed。
- 9.13 的 pty 能力声明竞态已修复（`5e0324d`）：`go test ./...` 在实机全绿，pty 包 30 次 + 10 次复跑无失败，本机 `-race` 通过。
- 归档状态：已于 2026-11-28 执行 `openspec archive 2026-11-28-credential-store -y`，变更移入 `openspec/changes/archive/2026-11-28-credential-store`，delta 合并回基线规格（新增 `credential-store`，`lateral-credential` 退役删除；`openspec validate --all` 39 passed / 0 failed，能力数由 40 降为 39 即退役一项）。归档后补删了 `worker-sdk` 基线里仍描述已下线 `LateralCredentialProvider` / `lateral_cred_v1` 的残留 requirement；基线中仅 `credential-store` 的「监听器凭据本退役」requirement 还提到这些旧标识（用于声明 MUST 移除，属预期）。`lateral_cred_v1`、`/c2/lateral/cred` 在其它基线无残留。

## 4. 清理与环境恢复

- 第二监听器进程已停止，`xuantong-http2` 已从 master 台账移除；`/opt/xtrel/deploy/http_bind_worker2/` 目录保留（含独立库与密钥），不再有进程监听 7911/27004。
- pty 节点已恢复并探活（`:27004` 正常，`xuantong-pty` 在线）。
- 为 9.7 临时投放到 Windows 的测试载荷（`xtl2/3/4/5.exe`）已通过控制台命令终止；此前 0xA5 暂存的对象已从文件桶删除，file 桶计数恢复。
- 验收期间创建的三条凭据（pw/hash/sshkey）与 MCP 审批记录作为证据保留；修复复验新增的有效凭据 `mcp-cred-fixed` 保留，首轮写入的假凭据 `mcp-cred-user` 已删除。
- master 上新版的 MCP key（备注 `cred-verify 9.10`）保留；如需回收在 `#/mcp` 移除即可。
