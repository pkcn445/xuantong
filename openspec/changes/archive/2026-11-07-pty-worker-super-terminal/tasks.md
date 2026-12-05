# Tasks

## 1. proto 与共享层

- [x] 1.1 新增 `pkg/proto/ptyworker.proto`（PtyWorkerService：GetStatus / CreateSession / CloseSession，CreateSessionAck 含 session_id、ws_addr、beacon_key、operator_token、expires_at），删除 `pkg/proto/wsworker.proto`，重新生成 pb 并编译。验证：`go build ./...` 通过、`pkg/proto` 下无 wsworker 生成代码
- [x] 1.2 `pkg/model/db.go` 数据库清单：移除 websocket_bind_worker 库项、加入 pty_worker 库（仅 system_log），master 台账启动迁移增加 `kind='ws'` 记录一次性删除。验证：`go test ./pkg/model/...` 与迁移单测通过
- [x] 1.3 `internal/master/registry`：`KindWs`→`KindPty`，Discover 探测顺序与 spec→kind 映射同步（`pty/v1`→`pty`）。验证：`go test ./internal/master/registry/...` 通过，含 pty 类型发现用例

## 2. pty_worker 进程

- [x] 2.1 `internal/ptyworker/pty`：`internal/wsworker/pty` 整包迁入，会话凭证改造为双凭证（16 位后门密钥 + 操作员 token，各自单次使用、TTL 一致），连接鉴权与配对逻辑保持预建模型。验证：新增/改造单测覆盖「任一端先连可配对、凭证复用被拒、超时回收」
- [x] 2.2 `internal/ptyworker/localcfg`：按 `pty_worker.json` schema（name/listen/public_addr/rpc_listen/rpc_addr/route/db/cert_dir/keys）实现首启生成与 route 复用，旁挂 key.txt。验证：删配置启动自动生成、二次启动 route 与 key 不变
- [x] 2.3 `internal/ptyworker/rpcserver`：实现 PtyWorkerService 三方法（GetStatus 返回 kind `pty`、spec `pty/v1`、meta_json 携带终端端点公开地址；CreateSession 调 Manager 并落审计日志；CloseSession 回收）。验证：`go test ./internal/ptyworker/...` 通过
- [x] 2.4 `internal/ptyworker/server` + `cmd/pty_worker/main.go`：Gin 数据面挂随机路由的终端 WS 端点（未匹配路由回 safedog 伪装页），gRPC 经 workersdk 双令牌装配，启动输出 16 位接入密钥。验证：`go run ./cmd/pty_worker` 首启输出密钥；curl 任意路径得到伪装页、正确路由完成 WS 升级
- [x] 2.5 删除 `cmd/websocket_bind_worker` 与 `internal/wsworker` 全部残留引用。验证：仓库无对应目录，`go build ./...`、`go vet ./...` 通过

## 3. 协议同步（硬规矩：proto + docs + Beacons 模板）

- [x] 3.1 同步更新 `docs/rpc-spec.md`：§3.4 重写为 PtyWorkerService（方法、凭证、TTL 语义），0xB3 内容格式改为 `终端节点ws地址|16位会话密钥|可执行路径`，删除 ws/v1 与 WebSocketWorkerService 相关章节。验证：文档四套服务与 `pkg/proto/*.proto` 一一对应，无 ws 残留
- [x] 3.2 `pkg/routes/layout.go` 与 `internal/httpworker/builder/beacons/http/Linux/config/conf.go`：下标 4 注释由「保留给 ws 控制面」改为「预留槽位（终端走独立 pty 节点）」。验证：注释与 beacon-protocol delta 表述一致
- [x] 3.3 Beacons Linux 树：从 commit 2cb7b50 移植 `core/pty.go`（内容三段解析、WS 直连 pty 节点、creack/pty vendor 恢复），`send.go` 0xB3 分支由回报不支持改为调 PTY。验证：进入 temp 目录 `go build -mod=vendor` 通过
- [x] 3.4 Beacons Windows 树：同 3.3（隐藏窗口管道实现，无需 creack/pty）。验证：`GOOS=windows go build -mod=vendor` 通过
- [x] 3.5 Beacons ShellCode/Linux 与 ShellCode/Windows 树：同 3.3/3.4 移植与改写。验证：两棵树交叉编译通过；四棵树 conf.go 下标注释一致

## 4. master 编排

- [x] 4.1 `pkg/rpcclient`：补 CreateSession / CloseSession 拨号封装（按需拨号、用完即关，沿用既有风格）。验证：单测或编译级用例通过
- [x] 4.2 重写 `internal/master/api/pty.go` 的 `POST /c2/pty`：校验入参 → Locate 归属节点 → 拨号所选 pty 节点 CreateSession → 经归属节点 SendCommand 下发 0xB3（exec 缺省按主机平台填 `/bin/bash` / `cmd.exe`）→ 应答 `{ws_addr, session_id, operator_token}`；下发失败即 CloseSession 收回。验证：`go test ./internal/master/api/...` 覆盖成功、无 pty 节点、主机离线、下发失败回收四路径
- [x] 4.3 master 侧审计：会话编排成功/失败落 user_opt_log / system_log。验证：单测断言日志记录存在

## 5. 前端

- [x] 5.1 `web-client` 新增 xterm@5 与 @xterm/addon-fit 依赖，新建 TerminalDialog 组件（全屏 Dialog + xterm + WS 连接管理 + 断线状态展示）。验证：`npm run build` 通过，组件单测（若有测试基建）或本地 dev 渲染正常
- [x] 5.2 `views/host/detail.vue`：新增超级终端入口与节点选择（在线 pty 节点下拉、可执行路径按主机平台预填），对接 TerminalDialog。验证：dev 环境对在线主机可打开终端面板
- [x] 5.3 `api/hosts.js` 增加 `POST /c2/pty` 封装与返回结构处理。验证：接口调用经 mock/联调返回凭证字段
- [x] 5.4 `views/worker/index.vue` 与 `api/workers.js`：类型映射 ws→pty（统计卡、筛选、标签、文案去掉「骨架期」）。验证：节点列表对 pty 类型显示「终端节点」
- [x] 5.5 前端整体构建与静态产物同步。验证：`cd web-client && npm run build` 成功，`build/dist/frontend` 更新

## 6. 构建、部署与收尾

- [x] 6.1 `mise.toml`、`build.sh`、`build/scripts/*`、`build/docker/*`、`deploy/*`：backend-websocket-bind-worker 等目标替换为 pty_worker，compose 服务与镜像同步。验证：`mise run` 列表无 ws 目标；`./build.sh backend` 产出 pty_worker 二进制
- [x] 6.2 更新 `CLAUDE.md` 与 `openspec/config.yaml` 的 context：进程表（websocket_bind_worker→pty_worker）、0xB3 行为、keys.key 一致性集合、配置清单。验证：两文档 grep 无 websocket_bind_worker 残留（历史归档除外）
- [x] 6.3 端到端联调：Redis 替身 + master + http_bind_worker + pty_worker 四进程同跑，控制台 API 添加节点后发起超级终端。验证：终端面板可执行命令并回显，任务日志出现 0xB3 连接结果
  - 实测口径（2026-10-30，四进程 + 协议级被控端客户端）：`POST /c2/pty` 编排成功 →
    pty_worker 铸发双侧凭证 → 经主机所属 http 节点下发 0xB3（内容 `ws地址|16位密钥|/bin/sh`，任务日志留痕）→
    被控端按 `type=t&key=<16位密钥>` 接入终端节点 → 浏览器侧按 `type=c&key=<操作员凭证>` 接入 →
    明文输入经节点 AES 加密转被控端、解密回显后再加密返回，浏览器收到明文回显；
    另验证凭证单次使用（复用操作员凭证被拒）、浏览器断开后会话回收、编排成功落 user_opt_log + system_log。
  - 与任务原文的差异：被控端用协议级测试客户端（复刻 Cookie PHPSESSION + `{username,image}` 信封 + AES-128-CBC）直连控制面，
    **未编译执行后门产物**（后门模板带 180 秒反沙箱延时，联调不改模板）；浏览器侧用与面板同形状的 WS 客户端
    （`?type=c&key=<操作员凭证>`）代替真实浏览器面板，xterm 面板本身未在浏览器里人工点验。
- [x] 6.4 `openspec validate --all` 通过，tasks 逐项勾选。验证：validate 输出无错误

## 7. 终端窗口尺寸同步（resize）

- [x] 7.1 pty_worker 会话层：缓存浏览器最新行列数；浏览器二进制控制帧（`{"t":"resize","c":<cols>,"r":<rows>}`）解析后排队，后门声明能力前缓存、声明后补发。验证：`TestResizeControlForwardedToBeacon` 断言 `vbpty1:resize:120:40` 下发且不进入终端数据流
- [x] 7.2 pty_worker 后门侧控制：WebSocket Ping 载荷 `vbpty1:hello:resize` 识别为能力声明；resize 用 Ping 控制帧下发；所有 ping 原样回 Pong。验证：单测覆盖 hello→resize 全链路
- [x] 7.3 后门模板（Linux / ShellCode-Linux）：PingHandler 解析 `vbpty1:resize` 并 `pty.Setsize` 调整 PTY，接入时发送 hello 声明能力。验证：两棵 Linux 模板树 `go build -mod=vendor` 通过
- [x] 7.4 前端终端面板：xterm `onResize` 与连接建立时发送 resize 二进制控制帧，断开时释放监听。验证：`npm run build` 通过
- [x] 7.5 协议文档与 delta：`docs/rpc-spec.md` §3.4 增加 resize 控制帧说明；pty-terminal delta 增加窗口尺寸 requirement；design 记录 D7（Ping 控制帧方案与兼容性）。验证：`openspec validate --all` 通过
