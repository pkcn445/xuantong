# 玄同（Xuantong）master 部署指南

本包是玄同控制台的 **master（服务中心）** 节点。

- 版本：{{VERSION}}
- 构建日期：{{BUILD_DATE}}
- 代码提交：{{GIT_COMMIT}}
- 目标平台：Linux x86_64

> 玄同是授权红队 / 渗透测试工具，**只能**在取得明确书面授权的资产与隔离实验环境中使用。

---

## 1. 包内容

| 文件 | 说明 |
|---|---|
| `xuantong-master` | master 二进制（控制台 API + 内嵌前端 + 用户库 + worker 台账） |
| `config.json` | **初始配置模板**：两个密钥留空，首次启动由 systemd 单元补齐为逐部署不同的随机值 |
| `xuantong-master.service` | systemd 单元模板：安装器渲染成 `/etc/systemd/system/xuantong-master.service` |
| `install-systemd.sh` | 单元安装器：渲染并安装单元、启用服务 |
| `README.md` | 本文件 |

master 不需要 `install.sh`，也不由平台安装器部署：它由运维在控制台服务器上手工安装并交给 systemd 托管（systemd 是节点服务的唯一托管方式）。

**运行期会生成**（都在本目录，升级时要保留）：`master.db`、`admin_bootstrap.txt`、`console-certs/`、`logs/`。

---

## 2. 环境要求

- Linux x86_64（Ubuntu 22.04 / Debian 12 等），建议 ≥ 2 核 / 2 GB，磁盘 ≥ 10 GB。
- **无需** Go / Node / 数据库 / 反向代理：控制台前端已内嵌进二进制，登录会话存在 master 进程内存里。
- 主机时间同步（NTP）：后门会做时间校验，时钟漂移过大会导致异常。
- 防火墙放行 `8080`（操作员浏览器访问控制台）。**master 不监听进程间 gRPC**，只有这一个对外端口。

---

## 3. 首次部署

### 3.1 解包

```bash
sudo mkdir -p /opt/xuantong/master
sudo unzip master.zip -d /opt/xuantong/master
cd /opt/xuantong/master
sudo chmod 755 xuantong-master install-systemd.sh
```

目标机没有 `unzip` 时可用：`python3 -m zipfile -e master.zip /opt/xuantong/master/`。

### 3.2 按需修改 `config.json`

模板已经可以开箱使用，只有这几件事通常需要确认：

| 字段 | 缺省 | 说明 |
|---|---|---|
| `master.listen` | `:8080` | 控制台监听地址；只监听内网时写 `内网IP:8080` |
| `master.console_path` | `app` | 控制台路径前缀，访问地址是 `http://<IP>:8080/app/` |
| `master.db` | `master.db` | 用户/日志/台账库，相对本目录 |
| `master.rpc_timeout_seconds` | 30 | master 调 worker 的超时（秒），可省略 |
| `ssl.enabled` | `false` | 控制台是否走 https。**开启后浏览器直连的终端与文件数据面会按混合内容拦截**，除非数据面也上 TLS |
| `ssl.public_host` | 空 | 操作员实际访问用的域名/IP，写进自签证书 SAN |
| `keys.session_key` / `keys.secure_key` | **空** | 保持留空：首次启动会补齐 16 位随机值并写成 `0600` |

> **不要**跳过单元直接用 `./xuantong-master -c config.json` 启动：模板里的密钥是空的，master 会拒绝启动并提示 `session_key 必须为 16 位`。单元的 `ExecStartPre=` 会先执行一次幂等的 `--init` 补齐密钥。

### 3.3 安装 systemd 单元并启动

```bash
sudo ./install-systemd.sh
```

安装器会：把包内的单元模板渲染成 `/etc/systemd/system/xuantong-master.service`（`WorkingDirectory` 指向本目录、`ExecStartPre=` 先跑一次 `--init`、`Restart=always`）→ `daemon-reload` → `enable` → `start` → 等到单元进入 `active`。

`--init` 是幂等的：配置不存在就生成，密钥留空就补齐随机值，配置已完整则原样不动（**绝不轮换密钥**）。

安装到别的目录时，单元模板按实际路径渲染：

```bash
sudo ./install-systemd.sh --dir /opt/xt/master --bin /opt/xt/master/xuantong-master \
    --config /opt/xt/master/config.json
```

常用参数：`--user <用户>`（默认 root 运行）、`--no-start`（只装不启）、`--render-only <路径>`（只渲染单元预览，不碰 systemd）。

查看状态与日志：

```bash
sudo systemctl status xuantong-master
sudo journalctl -u xuantong-master -f     # 单元日志同时写在 logs/xuantong-master.log
```

### 3.4 取初始口令并登录

管理员账号固定为 `admin`，**没有公开默认口令**：首次启动随机生成，写在同目录的 `admin_bootstrap.txt`（`0600`）。

```bash
sudo cat admin_bootstrap.txt
```

浏览器打开 `http://<服务器IP>:8080/app/` 登录，登录后从顶栏「修改口令」改成自己的口令（改密成功后引导文件里的条目会被删除）。

忘记口令时（需先停 master）：

```bash
sudo ./xuantong-master --config ./config.json --reset-admin-password
```

---

## 4. 端口与网络

| 端口 | 进程 | 用途 | 谁需要访问 |
|---|---|---|---|
| `8080` | master | 控制台 API + 前端 | 操作员浏览器 |
| `7910` | http_bind_worker | gRPC | master |
| `7920` | fileworker | gRPC | master |
| `7930` | pty_worker | gRPC | master |
| `7940` | nc_worker | gRPC | master |
| `7950` | proxy_worker | gRPC | master |
| `27001` / `27002` / `27003` | http / file | 后门回连、操作员文件面、被控端文件面 | 被控端、浏览器 |
| `27004` / `27005` / `27006` | pty / nc / proxy | 终端与隧道数据面 | 被控端、浏览器 |
| `4444`（可多个） | nc_worker | 裸 TCP 反弹 | 被控端 |
| `30000-30099` | proxy_worker | 端口转发区间 | 外部客户端 |

**在「节点管理」里添加节点时填的是 gRPC 端口（7910/7920/7930/7940/7950），不是数据面端口。**

进程间 gRPC 是**明文**、只认每个节点自己的 16 位接入密钥：跨机部署必须走内网 / VPN / SSH 隧道，不要把管理端口直接暴露到公网。

---

## 5. 部署 worker 节点

worker 共五类：`http_bind_worker`（监听器 + 后门编译）、`fileworker`（文件）、`pty_worker`（终端）、`nc_worker`（NC 反弹）、`proxy_worker`（端口转发）。每个节点一个 zip，包内结构相同：

```
package.json       安装包清单（xt-package/1：类型/名称/版本/架构/二进制摘要）
install.sh         安装脚本（手工执行，节点服务由 systemd 托管）
config.json        该节点的初始配置（可先改好再部署）
xuantong-<节点>     节点二进制
xuantong-<节点>.service  systemd 单元模板（安装器渲染后写入 /etc/systemd/system/）
install-systemd.sh 单元安装器（渲染并安装单元、启用服务）
beacons/ tools/    仅监听器节点：后门模板树与编译工具链
```

### 5.1 手工安装节点

节点一律手工安装：把对应节点的 zip 传到目标机，跑包内的 `install.sh`，再到控制台
「节点管理 → 添加节点」按 IP + gRPC 端口 + 16 位接入密钥登记。

1. **安装节点**（在目标机上）：

   ```bash
   sudo mkdir -p /opt/xuantong/fileworker
   sudo unzip fileworker.zip -d /opt/xuantong/fileworker
   cd /opt/xuantong/fileworker
   # 可按需先改 config.json（public_addr_api / public_addr_beacon 留空会自动推导）
   sudo ./install.sh
   ```

   安装脚本会：落盘配置 → 生成 16 位接入密钥 → 注册并启动 systemd 单元 → 输出末行 JSON（含 `access_key`）。目标机必须有 systemd，且安装身份是 root（写 `/etc/systemd/system` 需要 root）——不满足时安装会明确失败，不提供自管进程回退。

2. **添加节点**：控制台「节点管理 → 添加节点」，填目标机 IP、gRPC 端口 `7920`、`install.sh` 输出里的 16 位接入密钥。

其余节点同理（每个节点一个 zip，各装各的机器）。安装目录建议 `/opt/xuantong/<节点名>`
（同机装多个节点时各用各的目录）。监听器节点包内含 Go / garble / UPX / Mangle 工具链，
装完即有「编译」能力；缺 mingw 时安装脚本会尽力经 apt 补齐（stager 才需要它）。

### 5.2 安装脚本环境变量

安装脚本支持这些环境变量：

| 变量 | 缺省 | 说明 |
|---|---|---|
| `XT_INSTALL_DIR` | `/opt/xuantong/<节点名>` | 安装目录（二进制、配置、密钥、数据都在这里） |
| `XT_NAME` | 包内清单的 name | 节点名（台账里按名寻址，同名覆盖） |
| `XT_RPC_LISTEN` | 包内 config.json 的值 | gRPC 监听地址，如 `:7920` |
| `XT_RPC_ADDR` | 空（取 rpc_listen） | master 拨号本节点的地址；跨机部署**必须**写目标机可达地址 |
| `XT_LISTEN_API` / `XT_LISTEN_BEACON` | 包内值 | 文件节点的操作员面/数据面端口（同机装第二个同类节点时都要换） |
| `XT_PUBLIC_ADDR` | 空 | 显式指定对外地址（`IP:端口`）；不写则按目标机默认路由地址自动推导 |
| `XT_NO_AUTO_PUBLIC_ADDR` | 空 | 设为 `1` 关闭自动推导（对外地址留空，由你之后手改） |
| `XT_SKIP_MINGW` | 空 | 设为 `1` 不尝试 apt 安装 mingw（监听器节点用） |

装完在控制台「节点管理 → 添加节点」按 IP + gRPC 端口 + 终端输出的 16 位接入密钥登记。

### 5.3 各节点的 config.json 关键字段

| 节点 | 关键字段 | 说明 |
|---|---|---|
| `http_bind_worker` | `listen` / `public_addr` | 后门回连监听与对外地址（写进后门配置） |
| | `builder.go` / `garble` / `upx` / `mangle` / `beacons_dir` | 编译工具链路径；带工具链安装时会被改写成安装目录内的绝对路径 |
| | `limits.max_sessions` / `max_hosts` | 单节点可承载的会话与受控主机上限 |
| `fileworker` | `listen_api` / `public_addr_api` | 操作员文件面（浏览器直连） |
| | `listen_beacon` / `public_addr_beacon` | 被控端文件数据面 |
| | `storage.local.root` | 六个桶的对象存储根（相对工作目录） |
| | `curl_max_bytes` / `curl_key_ttl_seconds` | 临时上传（curl）凭证的单次上限与有效期 |
| `pty_worker` | `listen` / `public_addr` | 超级终端数据面（浏览器与被控端直连） |
| `nc_worker` | `listen` / `public_addr` | 操作员终端数据面 |
| | `shell_bind` / `shell_ports` | 裸 TCP 反弹监听地址与端口（可多个，需放行防火墙） |
| `proxy_worker` | `listen` / `public_addr` | 控制/数据隧道端点 |
| | `port_min` / `port_max` | 允许创建的转发端口区间（需放行防火墙） |
| | `forward_public_host` | 外部客户端访问转发端口时用的对外主机名 |

**不要手改** `keys.*`、`route` / `routes` / `route_path` / `curl_route`：这些由目标机在安装时生成，改了会让已编译后门失联或节点身份变化。模板里这些字段按约定留空。

---

## 6. 升级与备份

- **备份**：停 master，整个目录（`config.json`、`master.db`、`console-certs/`、`admin_bootstrap.txt`）一起拷走。**`config.json` 里的 `secure_key` 是台账中节点密钥与口令密文的解密钥匙**，丢了就只能重新录入全部节点。
- **升级 master**：`sudo systemctl stop xuantong-master` → 用新包的 `xuantong-master` / `xuantong-master.service` / `README.md` 覆盖同名文件（**保留** `config.json`、`master.db`、`console-certs/`）→ `sudo ./install-systemd.sh` 重新渲染并启动单元。不要加 `--force`，那会轮换密钥。
- **升级 worker**：手工解包新包到同一目标机、同一安装目录，重跑 `install.sh`。安装脚本会停旧进程、换二进制与素材，**保留配置、接入密钥与数据**，节点身份不变。
- **单节点换密钥**：`./xuantong-<节点> --regen-key -c config.json`，然后在前端删掉旧节点、用新密钥重新添加。

---

## 7. 常见问题

**「编译」徽标不亮 / 生成器菜单全灰**
：监听器节点没有可用的 Go 工具链或后门模板树。带 `tools/` 的包安装后 `builder.*` 会指向包内工具链；节点升级后到「节点管理」点一次**探活**刷新能力声明（`builder_v1` 只在添加/探活时刷新）。仍不亮就看安装输出里的工具链警告，或把 `builder.go` 改成系统 Go 的绝对路径。

**节点装好了但 master 拨不通它的 gRPC 端口**
：目标机没放行 gRPC 端口（防火墙/安全组）。放行后用「添加节点」手工登记，密钥取 `install.sh` 输出末行 JSON 里的 `access_key`。

**安装成功但终端/文件收发报错**
：`public_addr` 推导出的地址不是浏览器/被控端能访问的那个。两种改法：目标机改 `config.json` 后重启服务；或用 `XT_PUBLIC_ADDR=<IP>:<端口>` 重新安装一次。

**控制台改成 https 后终端打不开、上传下载失败**
：数据面（`ws://` / `http://`）在 https 页面里属于混合内容会被浏览器拦截。要么控制台保持明文，要么给数据面配 TLS 反向代理并把各 `public_addr` 写成 `wss://...` / `https://...`。

**后门编译失败：`x86_64-w64-mingw32-gcc: not found`**
：只有 stager 需要 mingw。安装脚本默认会尝试 `apt-get install mingw-w64`；离线环境请自行安装，或用 `XT_SKIP_MINGW=1` 跳过（其余载荷不受影响）。

---

## 8. 版本与校验

- 包版本：`{{VERSION}}`，构建于 `{{BUILD_DATE}}`（提交 `{{GIT_COMMIT}}`）。
- 交付目录里的 `SHA256SUMS.txt` 覆盖全部 zip，校验方式：`sha256sum -c SHA256SUMS.txt`。
- 更多细节：仓库 `docs/deployment.md`（部署与运维）、`docs/rpc-spec.md`（进程间契约）、`build/README.md`（构建与打包）。
