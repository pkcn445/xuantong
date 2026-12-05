# Design

## 决策一：单元是模板，安装时渲染，不做静态硬编码

单元里必须出现绝对路径（`WorkingDirectory=`、`ExecStart=`、`StandardOutput=`），而安装目录在打包时未知、在安装时才确定（`install-worker.sh` 支持 `XT_INSTALL_DIR` 覆盖，自动部署器也让操作员填安装目录）。

三条路可选：

| 方案 | 评价 |
|---|---|
| 静态单元 + drop-in 覆盖路径 | 单元本身可评审，但目标机上同时存在「基础单元 + 覆盖 drop-in」两份真相，drop-in 漏写就静默跑错目录 |
| 安装器整段生成单元 | 单元内容不入库、不可评审、不会随版本走 |
| **模板 + 安装时渲染成单一单元**（选定） | 目标机上只有一份 `/etc/systemd/system/<单元名>.service`，内容可预测；模板本身入库可评审 |

**渲染方式**：POSIX sh 的 `while IFS= read -r` + `case` 逐行替换，不用 `sed` 也不用 `awk`。

- `sed` 的替换串里 `&` 表示「整个匹配」，`\` 有转义规则——路径里出现这些字符就会静默出错；
- `awk` 的多行 `gsub` 替换串在不同实现（gawk / mawk / busybox awk）上行为不一致。

`while read` + `case` 是纯字符串拼接，没有这两类坑。

**占位符一律是「值」形态**：指令名写死在模板里（`WorkingDirectory=@WORKDIR@`），渲染时只替换值。值为空即删掉整行（渲染器用 `[ -n "$line" ]` 过滤），因此可选段落（`ExecStartPre=`、`User=`、`Environment=`）不需要条件语法。

## 决策二：worker 的单元不做 `ExecStartPre=--init`，master 的做

`deployment-bootstrap` 要求「引导 MUST NOT 把密钥写入任何数据库、日志文件或审计日志；密钥只出现在终端输出与权限为 `0600` 的配置/密钥文件中」。

- **worker** 的 `--init` 会把 16 位接入密钥打到 stdout。放进 `ExecStartPre=` 就等于把它写进 systemd 的 journal 或日志文件——每次重启都写一次，直接违反该要求。而且 worker 首启本来就会自建 `config.json` 与 `key.txt`（`localcfg.LoadOrCreate`），根本不需要引导。
- **master** 不自建 `config.json`（`pkg/config/config.go` 读不到文件即 fatal），必须先 `--init`；而 master 的 `--init` 是幂等的（配置已存在且完整就原样不动）且不打印任何密钥（`Bootstrap` 只 log 路径与提示）。因此 master 的单元带 `ExecStartPre=<bin> --init -c <config>`，每次启动跑一次，天然幂等。

## 决策三：运行身份默认 root

容器编排里六个容器统一用 UID 10001 的 `xt` 用户（`cap_drop: ALL` + `no-new-privileges`），但裸机部署的既有现实是 root：存量目录的属主、数据库与密钥文件的权限都是 root 建的。

安装器默认以 root 写入单元（不声明 `User=`，等价于 root），**不改动既有文件的属主**——升级时 chown 一棵已有数据目录风险大于收益。同时保留 `--user <用户>` 开关：指定后单元写 `User=`/`Group=`，由操作员自行完成 chown。文档里点名这条差异。

## 决策四：单元之间不设依赖

六进程的启动顺序无关：worker 启动时不注册 master、没有周期心跳，master 是按需拨号调用 worker。所以单元之间**不写** `Requires=`/`After=` 互相引用，只保留 `After=network-online.target` 与 `Wants=network-online.target`（等网络就绪，避免刚开机时绑定失败）。

## 决策五：日志落文件而不是 journal

`StandardOutput=append:<安装目录>/logs/<节点名>.log`（systemd ≥ 240；Ubuntu 22.04 是 249）。选文件而不是 journal 的理由：旧形态的运维习惯是 `tail -f` 那个日志文件，文件路径在单元里一目了然，且不依赖 journald 的持久化配置。安装器负责 `mkdir -p <安装目录>/logs`。文档标注 systemd 版本要求，并给出 journal 回退写法。

`UMask=0077` 对齐旧 `start.sh` 的 `umask 077`：配置、数据库、`key.txt`、`admin_bootstrap.txt` 都是 0600 的私密文件，新建文件继承同一权限。

## 决策六：单元名按实例命名，允许同机装多个同类节点

单元名取 `xuantong-<节点名>`（节点名来自节点配置的 `name` 字段，操作员可在自动部署对话框里指定）。同机装第二个文件节点时用不同的节点名即得到不同的单元名，与既有 `install-worker.sh` 的 `UNIT_NAME` 规则一致。包内的模板文件名固定（`xuantong-fileworker.service`），安装时复制并渲染成实例名。

## 单元模板

`deploy/systemd/xuantong-fileworker.service`（其余五份同构，只差描述、是否带 `ExecStartPre`、是否带工具链环境）：

```ini
[Unit]
Description=Xuantong @DESC@
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=@WORKDIR@
@EXECPRE@
ExecStart=@EXECSTART@
Restart=always
RestartSec=5
KillSignal=SIGTERM
TimeoutStopSec=30
LimitNOFILE=65535
UMask=0077
StandardOutput=@STDOUT@
StandardError=@STDERR@
User=@USER@
Group=@GROUP@
Environment=@ENV@

[Install]
WantedBy=multi-user.target
```

`@EXECPRE@`、`@USER@`、`@GROUP@`、`@ENV@` 为空时整行删掉。

监听器节点额外一行工具链环境（工具链装在安装目录里，systemd 单元没有 `HOME`，`go build` 会以 `GOCACHE is not defined` 直接失败）：

```ini
Environment="GOROOT=<安装目录>/tools/go" "GOPATH=<安装目录>/tools/gopath" "GOCACHE=<安装目录>/tools/gocache" "PATH=<安装目录>/tools/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
```

## 安装器接口

`deploy/install-systemd.sh`（POSIX sh，随每个节点 zip 分发）：

```
install-systemd.sh --unit <模板路径> --name <单元名> --dir <安装目录> \
                   --bin <二进制路径> --config <配置路径> --log <日志文件> \
                   [--env <环境行>] [--user <用户>] [--no-start]
```

- **前置校验**：必须 root（写 `/etc/systemd/system` 要 root）、必须有 `systemctl` 且 `/run/systemd/system` 存在。不满足即报错退出——systemd 是唯一托管路径，不做自管回退。
- **渲染**：按上文规则生成 `/etc/systemd/system/<单元名>.service`，覆盖写（幂等）。
- **安装**：`daemon-reload` → `enable` → `start`。
- **就绪等待**：比对 `systemctl is-active` 的**输出文本**是否为 `active`（`activating` 在重启循环里也返回退出码 0，只看退出码会把反复起不来的服务误判成就绪），再确认端口已在监听——gRPC 端口未就绪时 master 的自动登记会立刻拨号失败。

`install-worker.sh` 的服务化段改为调用包内这份脚本：先把单元模板与安装器一起 `cp -a` 进安装目录（**不能依赖包根**——自动部署器给的包根是 `mktemp -d` 的临时目录，安装结束即删），再从安装目录读模板渲染。

## 旧形态的删除边界

删除 `--combined`/`--split` 后，`build/scripts/package.sh` 里 `populate_combined()`、`archive_combined()`、`archive_split()`、`write_split_installer()` 与 `MODE` 分支整体移除，`build/scripts/{release,build}.sh` 摘掉对应参数与帮助文本。

存量 `/APP` 布局的部署**不受影响**（本变更不生成覆盖它们的单元），但文档的升级与轮换指引改为 systemd 口径，并注明旧布局需先迁到 `/opt/xuantong/<节点名>` 或自建单元。

## Non-Goals

- 不改容器编排（Docker Compose 仍是另一条部署路径，本次不动 `build/docker/`）。
- 不改配置 schema：仍只有 `-c config.json` 与通用 `--set`，不新增任何配置字段。
- 不改 RPC 协议、路由下标、任务类型与后门模板树（`sdk/proto`、Beacons、`docs/rpc-spec.md` 均不涉及）。
- 不引入任何部署级共享秘密：单元与安装器都不传递跨进程凭据。
- 不做节点间的启动依赖编排（见决策四）。
- 不改 gRPC 管理端口的默认绑定。裸机部署下 7910–7950 仍监听全网卡（进程侧默认 `net.Listen("tcp", ":7910")`）——「默认只绑回环」是 Docker compose 的端口映射口径。本次只在文档里点名并给出用 `rpc_listen` 收口的写法，不改默认值：跨机部署时 master 本来就要拨号过来。
- 不做无 systemd 环境（如 OpenRC）的适配。
