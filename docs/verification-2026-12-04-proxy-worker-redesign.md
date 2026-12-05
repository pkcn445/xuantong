# 验证记录：代理 worker 重构（2026-12-04）

对应 OpenSpec 变更：`openspec/changes/proxy-worker-redesign/`（proposal / design / tasks）。
本文记录在用户提供的测试环境里完成的端到端验证：**req1–req7 全部实测通过**，并给出
可复现命令、证据截图与已知限制。

## 1. 验证环境

| 角色 | 地址 / 账号 | 说明 |
|---|---|---|
| 平台节点 | `root@192.168.178.155` | 六节点二进制 + 前端在 VM 上构建并替换原部署（`/opt/xt-final/deploy`，systemd 托管）；额外起第二台代理节点 `proxy-b`（`:27106` 数据面 / `:7951` gRPC）用于互联通道验证 |
| Windows 后门 | `admin@192.168.178.162` | Windows 7（dev-PC），用**新模板**重新生成并部署后门（caps 含 `proxy_socks_v1` / `proxy_relay_v1`） |
| Linux 后门 | 192.168.178.155 本机 | 新模板生成的两个直连载荷与两级横向叶子载荷，用于 req3 中继与多级验证 |
| 目标服务 | `http://192.168.178.155:18899/` | 本机 `python3 -m http.server`，内容 `XUANTONG-PROXY-OK`，作为「经后门/中继到达的目标」 |

构建方式：本机构建前端产物（`npm run build`）后与源码打包上传到 VM；
后端在 VM 上用 Go 1.27.4 + CGO 编译六个二进制（`build/dist/bin/`），再按
`docs/deployment.md` 的目录约定替换并重启 systemd 单元。部署脚本与执行记录在
`.dsh-tmp/build-vm2.sh` / `.dsh-tmp/deploy-vm2.sh`（开发期脚本，不入交付）。

## 2. 质量门禁

| 项 | 命令 | 结果 |
|---|---|---|
| 后端全量测试 | VM：`go vet ./... && go test ./...`（/opt/xt-new） | **vet 通过；全部包 ok**（`web-client/package.json` 补齐后 `pkg/version` 亦通过） |
| SDK | `cd sdk && go build ./... && go test ./...` | 全部包 ok |
| SDK 菜单/契约 | `go run ./cmd/sdkguide -check`、`go test ./conformance/` | 通过（19→24 可选 RPC / 10→13 行为特征覆盖齐全） |
| OpenSpec | `openspec validate --all` | 通过（44 items，仅长 requirement 提示） |
| 前端 | `cd web-client && npm run lint && npm run test && npm run build` | lint 0；38 文件 / 319 用例全绿；构建成功（本机需把 TMP 指到非系统临时目录绕开环境侧 esbuild 删除限制） |

> 本机 Windows 全量测试另有两个**环境相关 flake**（与本次改动无关，Linux VM 上均通过）：
> `pkg/model TestCheckpointTruncatesWAL`（Windows `TempDir` 清理时文件句柄仍被占用）与
> `internal/ncworker/hub TestAccessCredentialTableLimit`（同秒时间戳淘汰顺序抖动）。

## 3. req1：端口动态探测 + 新建转发弹窗

- `ProbePort` 实测：`POST /c2/proxy/port/recommend {worker:"proxy-final"}` 返回
  `port=30000, port_min=30000, port_max=30100, taken_ports=[7950,27006]`；
  `port/check` 对空闲端口回 `available=true`；用 python 占用后回
  `available=false, reason="监听端口 30000 试绑失败：...address already in use"`。
- 前端弹窗：选节点自动推荐端口；把端口改成已占用的 `31000` 后失焦，行内红字
  「监听端口 31000 已被转发 005ed19e-… 占用」且「创建」按钮禁用；「重新推荐」可复位。
- 证据：`01-forward-tab.png`、`02-create-dialog-recommend.png`、`03-create-dialog-port-occupied.png`。

## 4. req2：SOCKS5 动态目标

- 在 `proxy-final` 上创建 `mode=socks5 / exit_mode=beacon`（绑定 dev-PC），控制隧道
  状态 `forwarding` 后：
  `curl -x socks5h://<forward_id>:<client_key>@192.168.178.155:30004 http://192.168.178.155:18899/`
  → `XUANTONG-PROXY-OK`；错误口令连接被拒（不触发后端拨号）。
- 前端列表出现「SOCKS5 / 节点出口」列与 SOCKS5 统计徽标（见 `01-forward-tab.png`）。

## 5. req3：不出网后门经出网后门中继（含多级）

拓扑：`leaf2(深2) → leaf1(深1) → dev-PC(Windows 直连后门) → http-final 监听器中继 → proxy-final → 目标`。

| 层级 | 链路 | 结果 |
|---|---|---|
| 一级 | tcp/bind `:4456`，父级 dev-PC | 链路 `active`，叶子主机上线（entry=lateral，remote_ip=192.168.178.162，socks5 forward `a39d2481…` relay=lateral，status=forwarding）；`curl --socks5` → `XUANTONG-PROXY-OK` |
| 二级 | tcp/bind `:4457`，父级 leaf1（本身是内网叶子） | 监听器对 0xB6 下发 **stream 形式**，链路 `active/depth=2`；leaf2 主机上线；socks5 forward `0334bbf7…` relay=lateral forwarding；`curl --socks5` → `XUANTONG-PROXY-OK` |

结论：0xB5 的 `transport=lateral`、监听器 `lateral.relay`（`OPEN(connect)` 白名单）与
`OPEN(relay)` + 0xB6 stream 形式共同工作，两级中继可用。

## 6. req4：代理节点互联通道

- `POST /c2/proxy/link/create {worker:"proxy-final", upstream_worker:"proxy-b"}`：
  master 在 proxy-b 上建 `socks5/exit=worker` 出口转发（端口 31000），在 proxy-final
  上建互联通道（`peer_addr=192.168.178.155:31000`，创建时即完成 SOCKS5 握手校验）。
- 经通道的转发：
  - `mode=port/exit=upstream`（`b0efdddc…`, 30001）与
  - `mode=socks5/exit=upstream`（`0e3e5b03…`, 30002）
  均 `forwarding`；`curl --socks5` 经 30002 → `XUANTONG-PROXY-OK`。
- 多级接力语义由同一机制递归（上游转发本身可再配 `exit_mode=upstream`）。
- 列表接口不回显口令；凭据只在创建时短暂出现在 master↔worker 之间。

## 7. req5/req6/req7：代理 TOP、编排任务与可视化

- **TOP 图**（`POST /c2/proxy/top/graph`）：聚合 2 个代理节点、4 台已代理主机（含两级横向
  下级：`lateral_parent` / `lateral_depth` / 出口 IP / 本地 IP / 监听口 / SOCKS5 徽标）、
  左侧 1 台未代理在线主机；`stats={workers:2,hosts:4,proxied:4,unproxied:1,socks5:4,links:8}`。
- **编排成功用例**：保存草稿（worker+2 台 planned 主机+probe 边）→ 执行：节点串行建
  SOCKS5 转发/等待隧道（复用已存在转发）→ probe 边经源节点 SOCKS5 出口探测目标
  `rtt=2ms` → 状态 `success`；执行后 graph 里 planned 节点按主机去重合并为真实
  `h:<host_id>` 节点、attach 边 `active`、proxied 统计正确。
- **执行期锁定**：running 时 `top/plan/save` 返回
  「编排任务执行中，不可修改（请先终止任务）」；前端画布显示锁定横幅、保存/执行按钮禁用、
  节点加锁角标、边为流动虚线（`05-top-running-locked.png`）。
- **失败用例**：probe 目标 `10.255.255.1:80` 超时/拒绝 → 该边 `failed` + 可读原因、
  任务 `failed` 并立即终止剩余步骤；前端弹「编排执行结果」面板（失败边条目 +
  修改编排/恢复改动前 TOP），画布失败边变**红色**（`06-top-failed.png`）。
- **中止**：慢探测执行中点「终止任务」→ 状态 `aborted`、剩余步骤 `skipped`、本次新建
  资源清理、图恢复；之后 `restore` → `draft`。
- **恢复**：`top/restore` 删除本轮创建资源并把图回滚到执行前快照（状态 `draft`）。
- **可视化**：内联 SVG 等距 3D 图标（代理节点机柜+信号、主机显示器/服务器、SOCKS5 出口、
  横向下级、失败节点）、活性/执行中/成功/失败/横向五类边动画、缩放/平移/适配视图、
  底部图例与统计徽标；页面见 `04-top-graph.png`。
- **互联通道弹窗**：TOP 工具条「互联通道」可列出/创建/删除上游通道，凭据零展示。

## 8. 兼容性与回归

- 存量四段 0xB5 与旧转发：新后门按缺省 `port/direct` 解析；新 master 仍可对旧后门下发
  （旧后门 SplitN(4) 兼容）。
- 旧 worker/旧后门缺新能力时：master 在创建前 fail-closed 拦截（`proxy_socks_v1` /
  `proxy_relay_v1` / `socks5_v1` 等特征门控），不静默回落；新 RPC 缺失回
  `UNIMPLEMENTED` 且不写节点离线原因。
- 所有变更在替换部署后，原有主机台账、转发台账、执行日志均保留（数据库仅 additive 迁移）。

## 9. 已知限制 / 测试期临时处理

- **反沙箱启动延时临时调低**：为缩短联调时间，测试期曾把四棵模板树的
  `sandboxDelaySeconds` 临时从 180 改为 1（用户授权）。**源码与部署模板已恢复 180**；
  当前运行中的测试后门是快速版载荷，不等同于交付默认行为。
- Windows 7 测试机的后门通过计划任务运行（SSH 会话启动的进程会被 OpenSSH 作业对象回收）；
  仅为测试环境限制，与平台实现无关。
- TOP 的节点自动布局是「worker 左、host 按横向深度右移」的稳定布局，暂不支持保存画布
  缩放/平移视口；极端密集图下边标签可能重叠。
- 编排执行是串行状态机（design Non-Goals 明示不做 DAG 并行调度），节点较多时耗时为
  各步骤超时之和。

## 10. 复现要点

```bash
# 端口探测
curl -s -X POST http://192.168.178.155:8080/api/v1/c2/proxy/port/recommend \
  -H "Authorization: <token>" -H 'Content-Type: application/json' \
  -d '{"worker":"proxy-final"}'

# 经后门 SOCKS5
curl -x socks5h://<forward_id>:<client_key>@192.168.178.155:<listen_port> \
  http://192.168.178.155:18899/

# TOP 图 / 保存 / 执行 / 状态 / 中止 / 恢复
#   POST /c2/proxy/top/{graph,plan/save,run,status,abort,restore}
```

（完整 curl 脚本见开发期 `.dsh-tmp/e2e-req1-req4.sh`、`e2e-req2.sh`、`e2e-lateral-create2.sh`、
`e2e-req3.sh`、`e2e-req3-multi.sh`、`e2e-top-api.sh`；部署脚本同目录。）
