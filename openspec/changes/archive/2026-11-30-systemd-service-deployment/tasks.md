## 1. systemd 单元模板

- [x] 1.1 新增 `deploy/systemd/xuantong-fileworker.service`、`xuantong-pty-worker.service`、`xuantong-nc-worker.service`、`xuantong-proxy-worker.service`（四份同构：占位符形态的 `Description`/`WorkingDirectory`/`ExecStart`/`StandardOutput`/`StandardError`/`User`/`Group`/`Environment`，`Restart=always`、`RestartSec=5`、`KillSignal=SIGTERM`、`TimeoutStopSec=30`、`UMask=0077`、`LimitNOFILE=65535`）。验证：逐份 `grep -c '@'` 确认占位符齐备且无硬编码安装路径
- [x] 1.2 新增 `deploy/systemd/xuantong-master.service`：在 1.1 的形态上多一条 `ExecStartPre=@EXECPRE@`（值形如 `<bin> --init -c <config>`），其余同构。验证：与 1.1 的四份 diff 只差 `ExecStartPre` 一行
- [x] 1.3 新增 `deploy/systemd/xuantong-http-bind-worker.service`：在 1.1 的形态上多一条 `Environment=@ENV@`（值形如 `"GOROOT=…" "GOPATH=…" "GOCACHE=…" "PATH=…"`），其余同构。验证：`grep '@ENV@'` 命中且模板内无硬编码路径
- [x] 1.4 `.gitattributes` 补 `*.service text eol=lf`（现有 `*.sh text eol=lf` 不覆盖单元文件，CRLF 会让 systemd 解析失败）。验证：`git check-attr text eol -- deploy/systemd/xuantong-master.service` 返回 `lf`

> 单元模板文件名统一取**二进制名 + `.service`**（`xuantong-http-bind-worker.service`），单元安装器据此从模板名反推二进制路径，无需维护映射表。

## 2. 单元安装器

- [x] 2.1 新增 `deploy/install-systemd.sh`（POSIX sh）：参数解析（`--unit`/`--name`/`--desc`/`--dir`/`--bin`/`--config`/`--log`/`--toolchain`/`--user`/`--no-start`/`--render-only`）+ 前置校验（必须 root、必须 `systemctl` 且 `/run/systemd/system` 存在，否则可读报错退出）。验证：`sh -n` / `dash -n` 通过；非 root 运行时报错文本含「systemd」并以非 0 退出
- [x] 2.2 同一脚本：渲染器（`while IFS= read -r` + `case` 逐行替换 `@…@`，值为空则删整行；注释行原样保留）写入 `/etc/systemd/system/<单元名>.service`。验证：渲染 master / fileworker / http（带 `--toolchain` 与 `--user`）三份，路径/环境/日志行正确、无值的行被删、注释里的占位符未被替换
- [x] 2.3 同一脚本：`mkdir -p <dir>/logs` → `daemon-reload` → `enable` → `restart` → 就绪等待（比对 `systemctl is-active` 输出文本为 `active`，不只看退出码）。验证：真机上 `systemctl status <单元名>` 为 active 且日志文件已创建
- [x] 2.4 新增 `sdk/templates/install-systemd.sh`（与 `deploy/install-systemd.sh` 逐字节一致）。验证：`diff` 无差异

## 3. worker 安装器改造

- [x] 3.1 改 `build/scripts/install-worker.sh`：服务化段改为把包内单元模板与 `install-systemd.sh` 先 `cp -a` 进安装目录（包根是自动部署器的临时目录，装完即删），再调 `install-systemd.sh` 渲染安装；删掉内联 heredoc 生成 unit 的代码。验证：`grep -n 'cat > "/etc/systemd/system' build/scripts/install-worker.sh` 无命中
- [x] 3.2 同一脚本：删掉无 systemd 时的 `monitor.sh` 看护循环与 nohup 自管分支，改为在**预检阶段**明确报错退出（文案含「systemd 是玄同节点唯一的服务托管方式」）。验证：`grep -n 'monitor.sh' build/scripts/install-worker.sh` 只剩「跳过复制」与「升级时清掉」两处；非 root 实跑返回 `step=preflight` 的失败 JSON
- [x] 3.3 同一脚本：工具链环境（`GOROOT`/`GOPATH`/`GOCACHE`/`PATH`）改由传给 `install-systemd.sh` 的 `--toolchain` 参数承载；`service` 字段只写 `systemd:<单元名>`。验证：`grep -n 'nohup:' build/scripts/install-worker.sh` 无命中
- [x] 3.4 同步 `sdk/templates/install-worker.sh` 与主仓副本（仅保留既有 3 行头注释差异），并把 `sdk/templates/install-systemd.sh` 一并纳入。验证：`diff build/scripts/install-worker.sh sdk/templates/install-worker.sh` 只差头注释
- [x] 3.5 保留既有的 `_port_listening()`/`_wait_ready()` 就绪判定逻辑不变。验证：`grep -n '_wait_ready' build/scripts/install-worker.sh` 命中且调用点仍在服务化段之后

## 4. 打包脚本

- [x] 4.1 改 `build/scripts/package.sh`：`populate_release_node()` 给每个节点 zip 增加该节点的 `.service`（从 `deploy/systemd/` 拷）与 `install-systemd.sh`；master 分支不再拷 `master-start.sh`。验证：`./build.sh package` 后 `unzip -l build/dist/xuantong_release_v1.0.0/master.zip` 里有 `xuantong-master.service` 与 `install-systemd.sh`、没有 `start.sh`
- [x] 4.2 同一脚本：worker zip 里 install.sh 之外多带 `install-systemd.sh` 与该节点的 `.service`。验证：`unzip -l .../fileworker.zip` 三件齐全
- [x] 4.3 同一脚本：删掉 `populate_combined()`/`archive_combined()`/`archive_split()`/`write_split_installer()` 与 `--combined`/`--split` 参数解析、`MODE` 分支。验证：`grep -n 'combined\|split' build/scripts/package.sh` 无命中
- [x] 4.4 改 `build/scripts/release.sh` 与 `build/scripts/build.sh`：摘掉 `--combined`/`--split` 的参数解析与帮助文本。验证：`./build.sh release --help` 与 `./build.sh package --help` 里不再出现这两个参数
- [x] 4.5 删 `build/release/master-start.sh`；改 `build/release/master-README.md` 的 systemd 章节（改为「包内自带单元与安装器，`sudo ./install-systemd.sh`」）与 `build/release/README-release.md` 的交付说明。验证：交付目录里 `master.zip` 的 README 不再提 `start.sh`

## 5. 文档同步

- [x] 5.1 `docs/deployment.md`：§6.1 交付物形态、§6.2 部署 master、§6.3.2/§6.3.3 worker 手工安装与工具链、§8 配置参考里的启动脚本描述、§9.1 状态与日志、§9.3 升级、§9.4 密钥轮换、§9.5 重置/迁移节点、§10 故障排查、§11 命令速查，全部改成 systemd 口径。验证：`grep -n 'Monitor.sh\|/APP/start.sh\|--combined\|--split' docs/deployment.md` 无命中
- [x] 5.2 同一文件：删掉 §6.5「旧形态：合包 APP.tar.gz」整节。验证：`grep -n '6.5 旧形态' docs/deployment.md` 无命中
- [x] 5.3 `docs/deployment.md` §2.2 补一条裸机 gRPC 管理端口的收口说明（进程侧默认绑全网卡，`rpc_listen` 可收口到回环）。验证：文中同时出现「7910」与「rpc_listen」
- [x] 5.4 `build/README.md`（产物结构、§2.4 旧形态整节删除）、`README.md`（打包命令与 `deploy/` 说明）、`CLAUDE.md`（构建发版说明、目录约定、交付包说明）同步。验证：`grep -rn 'Monitor.sh\|master-start.sh\|--combined' build/README.md README.md CLAUDE.md` 只剩「已删除」的说明句
- [x] 5.5 `Config/config.json.example` 的 `_comment` 去掉「start.sh」提法，改为 systemd 单元的 `ExecStartPre` 或手工 `--init`。验证：`grep -c 'start.sh' Config/config.json.example` 为 0
- [x] 5.6 `sdk/docs/worker-package.md`（install.sh 的服务化契约、`service` 字段取值收窄）、`sdk/README.md`、`sdk/spec/conformance.md` 与 `sdk/CHANGELOG.md`（新增一条 Changed）同步。验证：`grep -n '看护循环' sdk/docs/worker-package.md` 只剩「不提供回退」的说明句
- [x] 5.7 `openspec/config.yaml` 的 context 里「`./build.sh` 产出 `build/dist/APP.tar.gz`」改成现行交付目录形态。验证：`grep -c 'APP.tar.gz' openspec/config.yaml` 为 0

## 6. 删除旧物

- [x] 6.1 删 `deploy/start.sh`、`deploy/Monitor.sh`、`build/release/master-start.sh`。验证：`ls deploy/` 只剩 `systemd/` 与 `install-systemd.sh`
- [x] 6.2 全仓扫一遍旧形态的残留引用（脚本、文档、spec）。验证：`grep -rn 'Monitor\.sh\|master-start\.sh\|--combined\|--split' --include='*.sh' --include='*.md' --include='*.go' .` 只剩历史归档目录、本变更的 spec delta 与「已删除」的说明句

## 7. 验证

- [x] 7.1 脚本语法与方言：`sh -n` / `dash -n` 全部新增与改动的脚本；渲染器在 `dash` 下跑一遍结果与 `bash` 一致。验证：两条 shell 的渲染输出 `diff` 无差异
- [x] 7.2 `go build ./... && go vet ./... && go test ./...` 全绿（`internal/master/deploy/` 的 runner 测试用假 SSH，不受影响）。验证：三条命令退出码均为 0
- [x] 7.3 前端未改动（部署路径变更不涉及前端页面），无需跑前端质量门禁
- [x] 7.4 `openspec validate --all` 通过。验证：退出码为 0（41 passed / 0 failed）
- [x] 7.5 产出交付目录并逐包核对内容与权限（含「无密钥」断言）。验证：`sha256sum -c SHA256SUMS.txt` 全 OK；每个 zip 内无 `key.txt`/`*.db`/`admin_bootstrap.txt`
- [x] 7.6 实机验证项已交外部 agent 跑，结果见 `verification.md` 的待验清单
