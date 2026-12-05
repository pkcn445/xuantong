# Design

## Context

交付物要同时满足三件事：**按节点分发**（客户只拿自己要的节点）、**平台安装器可直接消费**（上传到文件节点后一键 SSH 安装）、**装完即可用**（监听器能编译后门、数据面地址对外可达）。现有 `APP.tar.gz` 只满足第一件事的一部分（合包），`--split` 的 tar.gz 只满足安装器这一件事，两者都不满足第三件。

约束来自既有实现，不能动：

- `xt-package/1` 清单（`package.json`）字段与语义、`xt-deploy/1` 结果文件契约由 `worker-deploy` 与 `sdk/docs/worker-package.md` 固定，第三方包也要能用。
- 部署器在目标机只保证有 `tar`（`unzip` 不保证存在），安装命令是 `tar -xzf ... && sh ./install.sh`。
- 目标机的节点身份（16 位 access_key、控制面路由）必须由目标机自己生成且升级不轮换；包内绝不能带可用密钥。
- `http_bind_worker` 的编译在本机执行，工具链路径来自它自己的 `config.json`（`builder.*`），`GetStatus` 的 `builder_v1` 徽标由 `exec.LookPath` 现算。

## Goals / Non-Goals

**Goals**

- 发版产物只有一个入口：`build/dist/xuantong_release_<版本>/`，里面 6 个节点 zip + `SDK.zip` + 交付说明 + 校验和。
- worker zip 直接拖进平台安装器就能装（zip 是一等安装包格式）。
- 安装完成后，监听器节点的「编译」能力可用，其余节点的数据面地址对浏览器/受控端可达。
- 包内 `config.json` 是人可读、可编辑的模板，且**不含任何密钥**。

**Non-Goals**

- 不改 Docker 部署路径（镜像、compose、entrypoint 全部不动）。
- 不改 RPC 契约、路由下标、任务类型、后门模板树（`sdk/proto`、Beacons 源码零改动）。
- 不做在线升级/灰度/回滚编排：`install.sh` 的幂等升级语义保持原样。
- 不把 mingw 交叉工具链打进包（体积与目标库依赖不可控），改用 apt 尽力补齐。
- 不支持 Windows 目标机（安装器本来只支持 Linux）。
- 不引入新的第三方依赖（zip 读写用标准库，打包用宿主机已有的 `zip`/`python3`）。

## Decisions

### D1：交付物 = 带版本号的目录，每节点一个 zip

目录名带版本（`xuantong_release_v1.0.0`），zip 名即节点名（`http_bind_worker.zip`，与运行目录同名）。理由：交付前要整体挂给客户看，目录比单个 tar.gz 更直观；zip 在 Windows/macOS 上双击即可解开，运维不必先找 Linux 机器。版本号缺省 `v1.0.0`，可用 `--version` / `XT_RELEASE_VERSION` 覆盖。

### D2：zip 是安装包格式，tar.gz 是上传格式

安装器本地校验 zip → 从解包目录**重新打一份 tar.gz** → 上传 tar.gz 到目标机。理由：目标机不保证有 `unzip`，而 `tar` 一定有；转封装后安装命令、`install.sh` 契约、目标机依赖全部不变。反过来（让目标机 `unzip`）会把一个新依赖塞进所有目标机。

重新打包只包含**已校验通过**的条目，等于顺手把「上传内容 = 校验内容」钉死。

### D3：包内 `config.json` 是无密钥模板，密钥由 `--init` 在目标机生成

包内配置只承载部署相关取值（监听地址、对外地址、端口、存储根、端口区间、工具链路径），两个 master 密钥留空、worker 的 `access_key` 留空。目标机 `--init` 时：

- master：`Bootstrap` 发现 `session_key`/`secure_key` 为空 → 用 `crypto/rand` 生成 16 位并落盘（0600）；
- worker：`EnsureAccessKey` 生成 `key.txt`，`--init` 补齐路由前缀/端口等缺省值。

这样既满足「包里有 config.json」，又不违反「不存在跨部署共用密钥」这条硬约束，`deployment-surface` 的安全意图（不出现可用密钥）完整保留。

### D4：模板是**部分** JSON，构建期用 `--init` 反证

模板只写运维真正会调的那几个字段，其余交给 `applyDefaults`。为避免字段名写错（`encoding/json` 会静默忽略未知字段），打包时对每份模板做一次「复制到临时目录 → 用对应二进制 `--init` → 断言成功且关键字段落盘」的校验；master 模板另外断言补齐后的两个密钥长度为 16。

### D5：编译工具链以「压缩包 + 摊开」的方式进包

- `tools/go.tar.gz` 是单个文件（Go 发行版本身有一万多个文件，直接摊进 zip 会同时撑爆安装器的文件数上限与 zip 体积）。
- `garble`/`upx`/`Mangle` 是单个可执行文件，直接放 `tools/`。
- `install.sh` 把 `go.tar.gz` 解到 `<安装目录>/tools/go`，删掉压缩包，建 `tools/bin/go` 符号链接（供 garble 从 `PATH` 找 `go`），并把 `builder.go/garble/upx/mangle/beacons_dir` 写成绝对路径。
- 服务环境里加 `GOROOT` 与 `PATH`，因为 `go` 发行版的 `GOROOT` 编译期固定为 `/usr/local/go`，装在别处必须显式给。
- mingw：缺 `x86_64-w64-mingw32-gcc` 且是 root + 有 `apt-get` 时，`install.sh` 尽力 `apt-get install -y --no-install-recommends mingw-w64`（`XT_SKIP_MINGW=1` 关）。失败只降级 stager 生成能力，不阻断安装。

### D6：对外地址按「默认路由源地址」自动推导

`public_addr` 是部署期才知道的字段，安装器 UI 又不采集它。`install.sh` 在包内模板的 `public_addr` 为空时，用 `ip route get 1.1.1.1` 的 `src`（回退 `hostname -I` 的第一个非回环 IPv4）加上该节点的监听端口写进配置：

| 节点 | 字段 | 端口来源 |
|---|---|---|
| http_bind_worker | `public_addr` | `listen` |
| pty_worker | `public_addr` | `listen` |
| nc_worker | `public_addr` | `listen` |
| proxy_worker | `public_addr` | `listen` |
| fileworker | `public_addr_api` / `public_addr_beacon` | `listen_api` / `listen_beacon` |

用默认路由的源地址而不是 `hostname -I` 的第一个地址，是因为后者常被 docker/虚拟网桥抢占。推导值会写进安装输出与部署结果，`XT_NO_AUTO_PUBLIC_ADDR=1` 可关，`XT_PUBLIC_ADDR` 可显式指定。

### D7：旧形态保留为显式模式

`package.sh --combined` 产原 `APP.tar.gz`，`--split` 产原每节点 tar.gz。缺省行为换成交付目录。理由：容器化的运维流程与「单机拉齐六进程」的演练场景还在用合包，直接删掉会在无提示的情况下打断存量流程；但**缺省必须是新形态**，否则这次改动没有落地。

## Risks / Trade-offs

- **包体变大**：`http_bind_worker.zip` 因为带 Go 工具链约 70–80 MB（其余节点几 MB）。取舍：宁可下载大一点，也不要运维在目标机上手装 Go。若目标机已有 Go，可用配置里的 `builder.go=/usr/local/go/bin/go` 覆盖。
- **自动推导 `public_addr` 可能推错**（NAT、多网卡、反代）。取舍：装完可用的默认值比恒为 `127.0.0.1` 好；README 明确写了怎么改，且 `XT_PUBLIC_ADDR` 可覆盖。
- **`--init` 补齐空密钥放宽了一条启动校验**：以前密钥留空直接拒绝，现在 `--init` 会补。风险是「误把模板当真实配置」的场景从报错变成静默生成新密钥——但那条路径本来就没有既有密钥可保护；`Load`（直接启动）仍然拒绝空密钥。
- **zip 转封装**多一次磁盘写入（几十 MB 级别），换来目标机零新依赖。
- **构建宿主机需要 `zip` 或 `python3`**：打包脚本已按「`zip` → `python3 -m zipfile` → 报错」降级，与 `backend.sh` 依赖 Go 同级。
