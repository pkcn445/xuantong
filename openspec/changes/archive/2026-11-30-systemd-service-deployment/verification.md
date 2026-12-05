
## 本机已验（2026-11-30，Linux x86_64，Go 1.27.4）

| 验证项 | 结果 |
|---|---|
| 单元模板占位符齐备、无硬编码安装路径 | 六份 `.service` 各 16–18 处 `@` 占位符，0 处硬编码 `/opt/` 路径 |
| `ExecStartPre` 只在 master 模板里 | `grep -l '@EXECPRE@' deploy/systemd/*.service` → 仅 `xuantong-master.service` |
| 脚本语法（`sh -n` + `dash -n`） | `deploy/install-systemd.sh`、`sdk/templates/install-systemd.sh`、`build/scripts/install-worker.sh`、`sdk/templates/install-worker.sh`、`build/scripts/{package,release,build,clean}.sh` 全部通过 |
| 渲染器 dash/bash 一致 | master / fileworker / http（带 `--toolchain` 与 `--user`）三份渲染结果 `diff` 无差异 |
| 渲染正确性 | master 单元含 `ExecStartPre=<bin> --init -c <config>`；fileworker 无 `ExecStartPre`；http 带 `Environment="GOROOT=…" "GOPATH=…" "GOCACHE=…" "PATH=…"`；`User=`/`Group=` 为空时整行不渲染；模板注释里的占位符未被替换；段落空行保留 |
| 包内模板端到端 | 解开 `fileworker.zip`，`dash ./install-systemd.sh --render-only` 渲染出路径/日志行全部正确的单元 |
| 非 root 安装的**预期失败** | `install.sh` 返回 `{"status":"failed","step":"preflight","message":"需要 root 才能安装 systemd 单元（写 /etc/systemd/system 需要 root 权限）…"}`，目标目录未被写入安装产物 |
| 交付目录内容 | `./build.sh package` 产出 6 个节点 zip + `SDK.zip`；每个节点 zip 顶层含 `config.json`、二进制、`<二进制名>.service`、`install-systemd.sh`（worker 另有 `install.sh` + `package.json`）；`master.zip` 无 `install.sh` |
| 无密钥泄漏 | 逐包检查无 `key.txt` / `admin_bootstrap.txt` / `*.db`；`sha256sum -c SHA256SUMS.txt` 7/7 OK |
| Go 质量门禁 | `go build ./...`、`go vet ./...`、`go test ./...` 全绿 |
| SDK 质量门禁 | `cd sdk && go run ./cmd/fmtcheck` 通过；`go test ./...` 全绿（`bof/` 的 unsafe.Pointer 告警是既有基线，本次未改 Go 代码） |
| OpenSpec | `openspec validate --all`：41 passed / 0 failed；本变更 strict 校验无 ERROR（仅两条超长 requirement 警告，与既有基线同型） |

## 待外部 agent 实机验证（本机无 root systemd 环境，无法覆盖）

| # | 验证项 | 命令 / 步骤 | 期望 |
|---|---|---|---|
| 1 | 单元真机起停与崩溃自愈 | 解包 `master.zip` → `sudo ./install-systemd.sh` → `systemctl status xuantong-master` → `kill -9 <master pid>` | 单元为 `active`；kill 后 systemd 按 `RestartSec=5` 重新拉起；配置与 `master.db` 不受影响 |
| 2 | 日志落位 | `ls /opt/xuantong/master/logs/`、`tail -f logs/xuantong-master.log` | 日志文件存在且有输出；`journalctl -u xuantong-master -f` 同时可见 |
| 3 | master 的 `--init` 幂等 | 连续两次 `systemctl restart xuantong-master`，中途 `md5sum config.json` | 两次 md5 相同；`admin_bootstrap.txt` 不被重复生成或改写 |
| 4 | 自定义安装目录 | `sudo ./install-systemd.sh --dir /opt/xt/master --bin /opt/xt/master/xuantong-master --config /opt/xt/master/config.json` | 渲染出的单元里 `WorkingDirectory`/`ExecStart`/`ExecStartPre`/日志路径全部指向 `/opt/xt/master` |
| 5 | worker 单元不写密钥 | 装一个 fileworker，`grep -r 'access_key\|接入密钥' /opt/xuantong/fileworker/logs/` | 日志里没有 16 位接入密钥；`key.txt` 为 0600 |
| 6 | 监听器节点在单元下真编译 | 装 http_bind_worker → 控制台 `/c2/builder/generate` 生成 Linux 后门 | 编译成功；不报「GOCACHE is not defined」；`GOROOT/GOPATH/GOCACHE/PATH` 四项都已写进单元 |
| 7 | 平台自动部署器全链路 | 控制台「Worker 节点自动部署」装一个 worker（SSH 账号填 root） | 安装成功、单元装好并启动、节点自动登记进台账、接入密钥一次性回显 |
| 8 | 非 root / 无 systemd 的预期失败 | 用非 root 账号跑 `install.sh`；在无 systemd 的机器（如 Alpine + OpenRC）上跑 | 前者按 7.x 的文案失败且目标目录无安装产物；后者报「目标机没有 systemd」并以非 0 退出 |
| 9 | 升级保留节点身份 | 对同一目录重复部署同节点 | 接入密钥与 `config.json` md5 不变；旧单元被覆盖安装而非新建第二个 |
