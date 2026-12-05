---
id: package
type: project
title: 标准安装包与交付
---

# 项目提示词：标准安装包与交付（`xt-package/1`）

## 0. 使用方式（AI 必读）

- 开工前先读 [`AGENTS.md`](../../AGENTS.md)，确认开发者已有一个**能正常启动**的节点二进制（先完成对应 worker 项目）。
- 规范以 [`docs/worker-package.md`](../../docs/worker-package.md) 为准；本文件给实施路径与验收。平台**不再提供自动部署器**：安装由运维在目标机执行包内 `install.sh`，再在 master「节点管理」手工登记。
- 动手前向开发者复述：包结构、清单字段、`install.sh` 契约、systemd 要求、就绪判定与 `xt-deploy/1` 结果；确认后开始。

## 1. 目标与交付物

把一个节点打成 **`xt-package/1` 标准安装包**：运维在目标机上以 root 执行 `install.sh` 即完成安装，节点由 systemd 托管，输出末行给出 `xt-deploy/1` 部署结果（含 16 位接入密钥），随后在 master 控制台添加节点。

交付物：`<节点名>.zip` 或 `.tar.gz` 安装包，解包根含：

```
package.json              清单（必须）
install.sh                安装脚本（必须，建议 0755）
config.json               初始配置（可选但推荐；无密钥模板）
<节点目录>/<二进制>       节点二进制（推荐直接放包根）
<二进制名>.service         systemd 单元模板（必须）
install-systemd.sh        单元安装器（必须）
```

监听器节点可选附：`beacons/`（后门源码模板树）与 `tools/`（Go 工具链、garble/upx/Mangle）。

## 2. 开工前必读

1. [`docs/worker-package.md`](../../docs/worker-package.md) —— 包结构、`package.json`、`install.sh` 契约、`xt-deploy/1`。
2. [`templates/install-worker.sh`](../../templates/install-worker.sh) —— 可直接改写的安装脚本模板。
3. [`templates/install-systemd.sh`](../../templates/install-systemd.sh) —— systemd 单元安装器模板。
4. [`spec/rpc-contract.md`](../../spec/rpc-contract.md) §2（传输与鉴权边界）与 [`ai/master-contract.md`](../master-contract.md)（登记流程）。
5. 各 worker 项目的 `RunCLI` 契约（`-c`/`--config`、`--init`、`--set`、`--regen-key`）。

## 3. `package.json` 清单

```json
{
  "schema": "xt-package/1",
  "kind": "listener",
  "name": "my-tcp-listener",
  "version": "v1.0.0",
  "os": ["linux"],
  "arch": ["amd64"],
  "binary": "my-tcp-listener",
  "binary_sha256": "<64 位十六进制，可选>",
  "description": "第三方 TCP 监听器节点"
}
```

字段规则：

- `schema` 恒为 `xt-package/1`；`kind` 用**台账类别**（`listener`/`pty`/`file`/`nc`/`proxy`），不是打包短名（监听器打包短名是 `http`，台账类别却是 `listener`——填错会按错误服务路由，节点无法被调用）。
- `name` 匹配 `^[0-9A-Za-z_-]{1,32}$`；`version` 非空；`os` 必须含 `linux`；`arch` 取 `amd64`/`arm64`。
- `binary` 是包内相对路径（推荐包根即安装根）；`binary_sha256` 给出时必须匹配。
- `config.json` 模板**不得含真实密钥**（`access_key` 等一律留空），由目标机安装时生成。

## 4. `install.sh` 契约（必须实现）

master/运维以环境变量传参，执行 `sh ./install.sh`。至少支持：

| 环境变量 | 说明 |
|---|---|
| `XT_INSTALL_DIR` | 安装目录，缺省 `/opt/xuantong/<name>` |
| `XT_NAME` | 节点名，缺省清单 `name` |
| `XT_RPC_LISTEN` / `XT_RPC_ADDR` | gRPC 监听地址 / master 拨号地址 |
| `XT_LISTEN` / `XT_PUBLIC_ADDR` | 数据面监听与对外地址（按节点类型） |
| `XT_LISTEN_API` / `XT_LISTEN_BEACON` | 文件节点操作员面/数据面监听（如适用） |
| `XT_NO_AUTO_PUBLIC_ADDR` | `1` 关闭对外地址自动推导 |
| `XT_PACKAGE_ROOT` | 安装包根目录（当前工作目录） |

脚本必须：

1. **幂等**：重复执行是升级（停旧进程 → 换二进制/素材 → 保留既有配置、`key.txt` 与数据目录 → 起服务），节点身份（16 位密钥）不变。
2. **用 `--init` 引导**：`<二进制> -c <安装目录>/config.json --init` 生成/补齐配置与 `key.txt`（不监听、不建库）；部署期字段用 `--set <JSON路径>=<值>` 注入（如 `--set name=... --set rpc_listen=127.0.0.1:7970 --set public_addr=10.0.0.5:27001`）。**禁止**使用已移除的单项参数（`--name` 等）。
3. **落地初始配置**：目标机无既有 `config.json` 时落盘模板并 `0600`；已有配置**不得覆盖**。
4. **服务化**：**systemd 是唯一托管方式**。包内必须携带单元模板与单元安装器；安装器渲染到 `/etc/systemd/system/<单元名>.service`（`Restart=always`、`WorkingDirectory=`；带工具链时补 `Environment="GOROOT=…" "GOPATH=…" "GOCACHE=…" "PATH=…"`），`enable` + `start`。没有 systemd 或非 root 时**明确失败**，不得回落自管进程/看护循环。
5. **写结果**：在 `$XT_INSTALL_DIR/deploy-result.json` 写 `0600` 的 `xt-deploy/1`，并在**标准输出末行**回显同一份 JSON（master 读不到文件时从输出兜底解析）。

`xt-deploy/1` 关键字段：`schema`、`status`（success/failed/partial）、`step`（preflight/material/init/service/result）、`message`、`kind`/`name`/`binary`、`install_dir`/`config_path`、`access_key`、`rpc_listen`、`service`（`systemd:<单元名>`）、时间戳。

**就绪判定不能只看进程活着**：systemd 重启循环里的 `activating` 对 `systemctl is-active` 也返回 0；必须同时确认「状态恰为 active」与「gRPC 端口已在监听」，再输出结果。

## 5. 打包与安装流程

```bash
# 1) 构建二进制（示例：linux/amd64）
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o my-tcp-listener .

# 2) 准备包目录（包根即安装根）
pkg/
├── package.json
├── install.sh
├── install-systemd.sh
├── my-tcp-listener
├── my-tcp-listener.service
└── config.json            # 无密钥模板

# 3) 打 zip / tar.gz（顶层目录允许最多两层外壳）
cd pkg && zip -r ../my-tcp-listener.zip .

# 4) 目标机（root + systemd）
cd /tmp/my-tcp-listener && sh ./install.sh

# 5) 从输出末行取 xt-deploy/1 JSON 的 access_key 与 rpc_listen
# 6) 在 master「节点管理 → 添加节点」填 IP + gRPC 端口 + 16 位密钥，然后探活
```

要点：

- 目标机只需要 `tar`（zip 由 master/运维转换或直接使用 tar.gz 更省事）。
- 跨机部署必须用 `XT_RPC_ADDR` 指定 master 可达地址，否则节点自述 `rpc_addr` 不可拨。
- 对外地址留空时由安装脚本按目标机默认路由地址推导；不对时用 `XT_PUBLIC_ADDR` 覆盖。
- 同机装多个同类节点：gRPC/数据面端口都要分别指定，脚本应做端口占用预检。

## 6. 实施步骤（逐步验收）

1. **准备包目录**：二进制 + `config.json` 无密钥模板 + `package.json`。
   - 验收：清单字段齐全；`binary`/`binary_sha256` 与实际文件一致；`kind` 是台账类别。
2. **改写 `install.sh`**：以 `templates/install-worker.sh` 为起点，实现幂等升级、`--init` 引导、配置保留、systemd 服务化、结果写出。
   - 验收：在 Linux 测试机（systemd + root）安装成功；重复执行是升级且 `key.txt` 不变。
3. **systemd 单元**：把 `<二进制名>.service` 模板与 `install-systemd.sh` 入包；渲染逻辑只在安装器里。
   - 验收：`systemctl status` 显示 active；`systemctl is-active` 与 gRPC 端口同时就绪。
4. **结果与登记**：检查 `deploy-result.json` 与 stdout 末行 JSON；在 master 添加并探活。
   - 验收：master 台账出现节点，`spec`/`meta_json`/能力正确；能调用一次业务。
5. **异常路径**：无 systemd、非 root、端口占用、配置已存在、二进制 sha 不匹配。
   - 验收：每种情况给出可读失败并写 `status=failed`（不留下反复重启的僵尸服务）。
6. **收尾**：交付说明（安装步骤、环境变量、回滚方式、端口与地址、已知限制）。

## 7. 验收清单

- [ ] 包内 `package.json`、`install.sh`、二进制、systemd 单元模板 + 安装器齐全；
- [ ] `package.json.kind` 是台账类别，`binary` 路径正确，sha256 一致；
- [ ] `config.json` 模板无任何真实密钥；
- [ ] `install.sh` 幂等：重复安装保留配置与 `key.txt`，节点身份不变；
- [ ] systemd 托管成功，active 与 gRPC 端口同时就绪；
- [ ] `xt-deploy/1` 结果写文件并在 stdout 末行回显；
- [ ] 失败路径可读、可回滚，不遗留僵尸服务；
- [ ] master 添加节点并探活成功，完成一次业务调用。

## 8. 常见错误

- `kind` 填成打包短名（如 `http`）而不是台账类别（`listener`）→ master 按错误服务路由。
- `install.sh` 覆盖已有配置 / 重新生成密钥 → 升级后节点在 master 侧失联。
- 服务化回落到 `nohup` 或自建看护循环（规范明确禁止）。
- 只判断 `systemctl is-active` 就宣布就绪，实际 gRPC 尚未监听。
- 把 `access_key` 写进日志或结果文件之外的地方；模板里带真实密钥。
- 端口占用预检缺失，导致安装成功但服务反复重启。
