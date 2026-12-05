# Proposal

## Why

裸机部署目前由**三处互不相干的自管看门狗**撑着，彼此行为还不一致：

1. `deploy/Monitor.sh` —— 每 10 秒 `pgrep` 一次六个进程，掉了就重拉。按进程名匹配（同名进程即误判）、无 pidfile 互斥（多实例会互相打架）、**没有开机自启**（机器重启后没人拉起它，除非人工再跑一次）。
2. `deploy/start.sh` —— 硬编码 `/APP`，按节点子目录 `nohup` 拉起六个进程，末尾拉起 Monitor.sh。它只服务已被取代的 `--combined`（`APP.tar.gz` 六节点合包）与 `--split` 形态。
3. `build/scripts/install-worker.sh` —— 新交付形态（按节点切分的 zip）的 worker 安装器，它**自己内联生成了一份 systemd unit**，同时**另带一套 `monitor.sh` 看护循环**作无 systemd 时的回退。

结果是：全仓有两份 systemd unit 内容来源（`install-worker.sh` 的 heredoc 与 `build/release/master-README.md` 里手写的示例，字段并不一致），三份看门狗逻辑，运维动作没有统一入口——升级要 `pkill -f '/APP/Monitor.sh'` 再 `sudo /APP/start.sh`（`docs/deployment.md` §9.3），密钥轮换要「先停 Monitor，再停 master」（§9.4），全是针对看门狗脚本的手工动作。

操作方已确定后续统一用 systemd 托管。继续保留这套自管看门狗的代价是：机器重启后节点不会自愈、进程名误判导致重复拉起、unit 内容在两处漂移，以及每次部署形态调整都要在三处同步看门狗逻辑。

## What Changes

- **BREAKING**：删除 `deploy/start.sh` 与 `deploy/Monitor.sh`。发版脚本不再支持 `--combined`（`APP.tar.gz` 六节点合包）与 `--split`（每节点 tar.gz），只产出按节点切分的交付目录。
- **BREAKING**：删除 `build/release/master-start.sh`。master 的离线引导（`--init`）与启动都改由 systemd 单元承担，单元的 `ExecStartPre=` 先跑一次幂等的 `--init`，`ExecStart=` 再拉起主进程。
- **新增**：六份 systemd 单元模板入库到 `deploy/systemd/`（`xuantong-master.service`、`xuantong-http-bind-worker.service`、`xuantong-pty-worker.service`、`xuantong-fileworker.service`、`xuantong-nc-worker.service`、`xuantong-proxy-worker.service`），打包时随各节点 zip 分发，成为 unit 内容的**唯一来源**。
- **新增**：`deploy/install-systemd.sh` —— 把包内的单元模板渲染成 `/etc/systemd/system/<单元名>.service` 并安装、启停、等就绪。随每个节点 zip 分发；master 的手工安装入口也是它。
- **BREAKING**：`build/scripts/install-worker.sh`（及 `sdk/templates/install-worker.sh`）的服务化段改为「渲染并安装包内单元」，删掉内联 heredoc 生成 unit 与 `monitor.sh` 看护回退。目标机无 systemd 或 SSH 用户非 root 时**明确报错退出**，不再有自管回退。
- **BREAKING**：`install.sh` 的对外契约收窄——xt-deploy/1 的 `service` 字段不再有 `nohup:<日志路径>` 取值。
- 文档同步：`docs/deployment.md`、`build/README.md`、`README.md`、`CLAUDE.md`、`Config/config.json.example`、`sdk/docs/worker-package.md`、`sdk/CHANGELOG.md`。

## Capabilities

### Modified Capabilities

- `deployment-surface`：交付物形态去掉旧合包（`--combined`/`--split` 不再产出）；master 的离线引导改由 systemd 单元的 `ExecStartPre=` 承担；新增「节点服务由 systemd 单元托管」的要求。
- `node-config-layout`：补齐 systemd 单元与节点运行目录的绑定关系（`WorkingDirectory` 必须是该目录、相对路径基准不变）。
- `worker-deploy`：安装环节的服务化段改为安装包内随带的 systemd 单元；非 root / 无 systemd 目标机从「回退自管进程」改为「明确失败」。

## Impact

**受影响的进程**：六个全部（master 走新的单元与安装入口；五类 worker 的安装器服务化段改写，安装器脚本本身无进程内逻辑变化）。

**受影响的代码/文件**：
- 新增 `deploy/systemd/*.service`（六份单元模板）、`deploy/install-systemd.sh`（单元安装器，随包分发）、`sdk/templates/install-systemd.sh`（SDK 侧副本）。
- 改 `build/scripts/install-worker.sh` 与 `sdk/templates/install-worker.sh`（服务化段重写，两份保持一致）。
- 改 `build/scripts/package.sh`（删旧形态函数与参数分支；各节点 zip 增加单元与安装器）、`build/scripts/release.sh`、`build/scripts/build.sh`（摘掉 `--combined`/`--split`）。
- 改 `build/release/master-README.md`、`build/release/README-release.md`（交付说明改口径）、`.gitattributes`（`.service` 固定 LF）。
- 删 `deploy/start.sh`、`deploy/Monitor.sh`、`build/release/master-start.sh`。

**协议面**：不涉及 RPC、路由下标、任务类型与后门模板树——`sdk/proto`、Beacons 模板、`docs/rpc-spec.md` 均不需要改动。配置 schema 不变（仍只有 `-c config.json` 与 `--set`）。

**兼容性**：存量 `/APP` 布局的部署不受影响（本变更不生成覆盖它们的单元）；但这些部署的运维指引改为 systemd 口径时需先迁到 `/opt/xuantong/<节点名>` 或自建单元。`install.sh` 的契约变更属破坏性（无 systemd 环境的自管回退被移除），需在 SDK CHANGELOG 中记录。
