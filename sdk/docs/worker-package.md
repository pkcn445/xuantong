# Worker 标准安装包规范（xt-package/1）

> **本文件随 SDK 分发。** 它描述 worker 标准安装包（`xt-package/1`）的格式与包内
> `install.sh` 的契约：包该长什么样、装到目标机上会发生什么。安装由运维手工执行
> （在目标机上跑 `install.sh`，节点服务由 systemd 托管），装完到控制台「添加节点」登记。
> 平台若另有同名文档，以平台主仓的同名文件为准。

## 1. 适用范围

- 目标机：**Linux**（安装脚本用 POSIX sh，不支持 Windows 目标机）。
- 一个标准安装包描述**一个** worker 节点（合包不含安装脚本）。
- 第三方自研 worker 用同一套格式接入：只要产出符合本文的包，运维在目标机上跑一次
  `install.sh` 即可完成安装，随后在 master 控制台「添加节点」登记进台账。

## 2. 包结构

安装包是 **`tar.gz` 或 `zip`**（扩展名只用于列表展示），解包根（允许最多两层「唯一目录外壳」）须含：

```
package.json          清单（必须）
install.sh            安装脚本（必须，建议 0755）
config.json           节点初始配置（可选，推荐；无密钥模板）
<节点目录>/<二进制>    节点二进制及素材（推荐直接放包根）
```

**推荐布局是「包根即安装根」**：二进制直接放包根，`package.json` 里的 `binary` 就写文件名（`xuantong-fileworker`）。这样解包目录与安装后的运行目录结构完全一致，运维手工安装时也能直接看懂。带子目录的布局同样合法——`binary` 写 `<节点目录>/<二进制>` 即可，安装脚本按清单里的相对路径落盘，不关心目录叫什么。

`config.json` 是**初始配置**：目标机没有既有配置时落盘为运行配置（`0600`），另存一份 `config.json.template`；升级时**不覆盖**既有配置。它 MUST 不含任何真实密钥（`session_key` / `secure_key` / `access_key` / `payload_secret` / `local_key` 一律留空），节点身份由目标机在安装时生成。

监听器节点（`kind=listener`）可在包内附编译素材：`beacons/`（后门源码模板树）与 `tools/`（`go.tar.gz`、`garble`、`upx`、`Mangle`）。安装脚本会把 Go 工具链摊开、把 `builder.*` 写成安装目录内的绝对路径，并在服务环境里加 `GOROOT` 与 `PATH`。

外壳规则：解包根下若没有 `package.json` 且只有一个子目录，master 会在该子目录里继续找（最多两层）。旧的分节点发版包（`build/dist/nodes/xuantong-<节点>.tar.gz`）就是单层 `./APP` 外壳，master 能直接识别。

## 3. 清单 package.json

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `schema` | string | 是 | 恒为 `"xt-package/1"` |
| `kind` | string | 是 | **台账类别**：`listener` / `pty` / `file` / `nc` / `proxy` |
| `name` | string | 是 | 节点名，`^[0-9A-Za-z_-]{1,32}$` |
| `version` | string | 是 | 非空；平台交付包用交付版本（如 `v1.0.0`），第三方可自定 |
| `os` | string[] | 是 | 非空且须含 `linux` |
| `arch` | string[] | 是 | 非空，取 `amd64` / `arm64`（对照目标机 `uname -m`） |
| `binary` | string | 是 | 包内相对路径，如 `xuantong-fileworker` 或 `fileworker/xuantong-fileworker` |
| `binary_sha256` | string | 否 | 64 位十六进制；给出则安装前必须比对一致 |
| `description` | string | 否 | 展示用描述 |

> **`kind` 填的是台账类别，不是打包短名。** 平台内置监听器节点的打包短名是
> `http`，但台账类别是 `listener`——填错会让 master 按错误的 RPC 服务路由，
> 自动登记的节点无法被调用。

示例：

```json
{
  "schema": "xt-package/1",
  "kind": "file",
  "name": "xuantong-file",
  "version": "v1.0.0",
  "os": ["linux"],
  "arch": ["amd64"],
  "binary": "xuantong-fileworker",
  "binary_sha256": "e7da5ba30b57cf3c095e8915c597dde8ad47ca5441c2ba5e978bd57743762018",
  "description": "文件节点（七桶对象存储与文件直传）"
}
```

master 的本地校验（部署前必过）：归档能被魔数识别为 tar.gz / zip → 清单可解析且字段齐 → `install.sh` 存在 → `binary` 存在 → 声明了 `binary_sha256` 则比对一致。`install.sh` 缺执行位只是**警告**（远端会以 `sh install.sh` 调用）；路径穿越、绝对路径、符号/硬链接条目、体积/文件数超限、未知归档格式一律拒绝。

## 4. install.sh 契约

master 解包后进入清单所在目录，以环境变量传参并执行 `sh ./install.sh`：

| 环境变量 | 说明 |
|---|---|
| `XT_INSTALL_DIR` | 安装目录，缺省 `/opt/xuantong/<清单里的 name>` |
| `XT_NAME` | 节点名，缺省用清单里的 `name` |
| `XT_RPC_LISTEN` | gRPC 监听地址，如 `:7920` |
| `XT_RPC_ADDR` | master 拨号本节点的地址，如 `10.0.0.5:7920` |
| `XT_LISTEN_API` | 操作员面监听地址（留空用缺省，如 `:27002`） |
| `XT_LISTEN_BEACON` | 数据面监听地址（留空用缺省，如 `:27003`） |
| `XT_PUBLIC_ADDR` | 对外地址 `IP[:端口]`；不给则安装脚本按目标机默认路由地址推导 |
| `XT_NO_AUTO_PUBLIC_ADDR` | 设为 `1` 关闭对外地址自动推导 |
| `XT_SKIP_MINGW` | 设为 `1` 不尝试 apt 安装 mingw（监听器节点） |
| `XT_SKIP_TOOLCHAIN` | 设为 `1` 不处理包内 `tools/` 编译工具链（监听器节点） |
| `XT_PACKAGE_ROOT` | 安装包根目录（当前工作目录） |

> **不需要下发任何部署级令牌。** 每个节点只认自己 `key.txt` 里的 16 位接入密钥；
> 安装脚本用 `--init` 生成配置与密钥，master 从部署结果里读取该密钥完成自动登记。
> 跨机部署时 `XT_RPC_ADDR` 必须填目标机可达地址。

> **同机装多个同类节点**：三个监听端口（gRPC / 操作员面 / 数据面）都要分别指定，
> 否则后一个会撞上前一个的端口。安装脚本会在落盘前做端口占用预检，占用时直接
> 失败并给出可读原因，不会留下反复重启的僵尸服务。

脚本必须：

1. **幂等**：重复执行是升级（停旧进程 → 换二进制与素材 → 保留既有配置、
   `key.txt` 与数据目录 → 起服务），节点身份（16 位接入密钥）不变。
2. **用 `--init` 引导**：执行 `<二进制> -c <安装目录>/config.json --init`
   生成/补齐配置与接入密钥（各 worker 的 `--init` 是幂等引导，不监听、不建库）。
   配置文件名统一为 `config.json`；配置路径参数 `-c` 与 `--config` 等价。
   部署期要改的字段用通用覆盖参数 `--set <JSON路径>=<值>` 注入（如
   `--set name=<节点名> --set rpc_listen=127.0.0.1:7920 --set rpc_addr=10.0.0.5:7920`），
   文件节点还可用 `--set listen_api=:27002 --set listen_beacon=:27003`
   （同机装多个同类节点时必须换端口）。覆盖值会被写回配置文件。
   **SDK 五类包的 `RunCLI` 已实现上述契约**；自定义 main 也必须实现，
   否则安装脚本会在 `--init` 阶段挂起或失败。
   单项覆盖参数（`--name` / `--rpc-listen` / `--rpc-addr` 等）已移除，
   传入会让进程以非 0 退出。
3. **落地包内初始配置**：目标机没有既有 `config.json`（也没有可认领的旧名配置）
   时把包内模板落盘并 `0600`；已有配置时不得覆盖。
4. **服务化**：**systemd 是节点服务的唯一托管方式**。安装包 MUST 携带该节点的单元
   模板（`<二进制名>.service`）与单元安装器（`install-systemd.sh`）；安装器把模板
   渲染成 `/etc/systemd/system/<单元名>.service`（`Restart=always`、`WorkingDirectory`
   指向应用目录；带工具链时补 `Environment="GOROOT=…" "GOPATH=…" "GOCACHE=…" "PATH=…"`）
   并 `enable` + `start`。
   目标机没有 systemd，或安装身份不是 root（写 `/etc/systemd/system` 需要 root）时
   MUST 以可读原因**明确失败**——不提供自管进程或看护循环回退。
   单元内容 MUST NOT 由安装脚本临时拼装：模板入库、随包分发，渲染逻辑在单元安装器里。
5. **写结果**：在 `$XT_INSTALL_DIR/deploy-result.json` 写 `0600` 的结果文件，
   并在**标准输出末行**回显同一份 JSON（master 读不到结果文件时从输出兜底解析）。

> **就绪判定不能只看进程活着**：systemd 在重启循环里的状态是 `activating`，
> 而 `systemctl is-active` 对它也返回退出码 0；master 的自动登记会立刻拨号，
> gRPC 端口没开始监听就会失败。判定要同时确认「状态恰为 active」与
> 「gRPC 端口已在监听」。

### 4.1 部署结果 xt-deploy/1

| 字段 | 说明 |
|---|---|
| `schema` | 恒为 `"xt-deploy/1"` |
| `status` | `success` / `failed` / `partial` |
| `step` | 失败所在步骤：`preflight` / `material` / `init` / `service` / `result` |
| `message` | 中文可读原因 |
| `kind` / `name` / `binary` | 节点类别、节点名、二进制名 |
| `install_dir` / `config_path` | 安装目录与配置文件路径 |
| `access_key` | 目标机 16 位接入密钥（master 只用它做自动登记，不回显到日志） |
| `rpc_listen` | 监听地址，如 `:7920`（master 据此拼 `host:port` 拨号登记） |
| `service` | `systemd:xuantong-<name>.service`（服务托管只有 systemd 一条路径） |
| `started_at` / `finished_at` | 目标机 Unix 秒 |

随 SDK 分发的参考实现见 `templates/install-worker.sh` 与 `templates/install-systemd.sh`；
平台主仓的 `build/scripts/install-worker.sh` 与 `deploy/install-systemd.sh` 是同一契约的
事实来源。

## 5. 部署流程（master 侧）

```
取包(file 桶 GetObject) → 本地校验（解包 + 清单）
  → [zip 包] 把校验通过的解包内容重新打成 tar.gz
  → SSH 连接与预检(系统/架构/磁盘)
  → 上传(cat > 临时路径 + 双端 sha256sum 比对) → 解压并执行 install.sh
  → 读回 deploy-result.json → 自动登记台账(Discover + AddNode) → 清理
```

要点：

- **目标机只需要 `tar`**：zip 包在 master 侧转封装成 tar.gz 后上传，目标机
  不需要 `unzip`；转封装只包含已校验的解包条目，上传内容与校验内容一致。
- **节点身份只由 `key.txt` 承担**：安装脚本 `--init` 生成密钥，master 从
  `deploy-result.json` 的 `access_key` 读取并写入台账；不存在需要多节点对齐的
  部署级秘密。安装脚本 MUST NOT 把 `access_key` 写入标准输出之外的日志或明文文件。
- **rpc_addr 缺省是回环地址**：跨机部署必须用 `XT_RPC_ADDR` 覆盖，否则节点
  自述的地址 master 拨不到。
- **对外地址**：`public_addr` 系列留空时，安装脚本按目标机默认路由地址 + 监听
  端口推导并写回；推导值会出现在安装输出里，不对时用 `XT_PUBLIC_ADDR` 覆盖。
- **自动登记失败不回滚**：SSH 可达但 gRPC 端口未放行时，部署仍算成功，只是
  登记失败——master 会记录原因并把接入密钥一次性回显给操作员，供手动添加。

## 6. 第三方 worker 打包清单

1. 用 SDK 装配节点进程（优先 `RunCLI`；自定义 main 必须实现同样的
   `-c/--init/--set/--regen-key` 契约，见 [`rpc-spec.md`](rpc-spec.md) 与各 SDK 包文档）。
2. 产出二进制与必要素材（监听器节点还需后门源码模板目录与编译工具链）。
3. 写 `config.json` 初始配置（**密钥字段留空**）与 `package.json`（注意 `kind`
   用台账类别）。
4. 写 `install.sh`（主仓参考实现 `build/scripts/install-worker.sh` 不随 SDK 分发；
   SDK 的 `templates/install-worker.sh` 是同一契约的随包副本），至少覆盖
   `--init` 引导、包内配置落盘、服务化与结果写出。
5. 打包成 zip 或 tar.gz（包根即安装根），传到目标机。
6. 在目标机上以 root 执行包内 `install.sh`（systemd 是节点服务的唯一托管方式），
   从输出末行的 `xt-deploy/1` JSON 里取 `access_key`。
7. 在 master 控制台「节点管理 → 添加节点」录入目标机 IP、gRPC 端口与 16 位接入密钥。
