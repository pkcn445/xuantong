# 玄同（Xuantong）交付包 {{VERSION}}

- 构建日期：{{BUILD_DATE}}
- 代码提交：{{GIT_COMMIT}}
- 目标平台：`linux/amd64`（worker 安装包另带 `arch` 声明，目标机架构不符会被安装器拒绝）
- 本次交付包：{{DELIVERED}}

> 交付物是一个压缩包 `xuantong_release_{{VERSION}}.zip`，解压后得到本目录
> （`xuantong_release_{{VERSION}}/`）。目录内每个 zip 的用途见下方「交付清单」。
> 玄同是授权红队 / 渗透测试工具，**只能**在取得明确书面授权的资产与隔离实验环境中使用。

## 交付清单（每个包是做什么的）

| 文件 | 装到哪 | 怎么用 |
|---|---|---|
| `master.zip` | 控制台服务器 | 解包 → `sudo ./install-systemd.sh`。含二进制、初始 `config.json`、systemd 单元模板、单元安装器与完整部署指南 `README.md`。**不含 `install.sh`**：master 的安装由单元安装器完成，不走节点安装脚本 |
| `http_bind_worker.zip` | 有编译能力的机器（≥ 4 核 / 4 GB） | 解包 → `sudo ./install.sh`。额外含 `beacons/` 模板树与 `tools/` 编译工具链（Go / garble / UPX / Mangle） |
| `fileworker.zip` | 磁盘充足的机器 | 同上。数据落在安装目录的 `data/` |
| `pty_worker.zip` | 任意内网机器 | 同上 |
| `nc_worker.zip` | 需要裸 TCP 反弹的机器 | 同上（默认放行 `4444`，可在配置里加端口） |
| `proxy_worker.zip` | 需要端口转发的机器 | 同上（默认转发区间 `30000-30099`） |
| `SDK.zip` | 第三方开发机 | 解包目录即 SDK 模块根（`go.mod` 在此层），自带 `vendor/`，可离线 `go build ./...`。**不含 `install.sh`** |
{{DSH_PLUGIN_ROW}}
| `SHA256SUMS.txt` | — | `sha256sum -c SHA256SUMS.txt` |

## 最短部署路径

1. **起 master**：在控制台服务器上解包 `master.zip`，按需改 `config.json`，`sudo ./install-systemd.sh`（渲染并安装 systemd 单元、启动服务）；用 `admin_bootstrap.txt` 里的随机初始口令登录。目标机需有 systemd 且以 root 安装。
2. **装第一个文件节点**：解包 `fileworker.zip` 到目标机、`sudo ./install.sh`，再到「节点管理」按 IP + `7920` + `install.sh` 输出里的 16 位接入密钥添加。
3. **装其余节点**：每个节点一个 zip，各自解包到目标机、`sudo ./install.sh`，再同样在「节点管理」添加。

详细步骤（端口矩阵、配置字段、升级备份、常见问题）见 **`master.zip` 内的 `README.md`**。

{{DSH_PLUGIN_SECTION}}

## 关于包内 `config.json`

- 每个 zip 都带该节点的**初始配置**：监听地址、端口、存储根、工具链路径等可以先改好再部署。
- 包内配置**不含任何密钥**：`session_key` / `secure_key` / `access_key` 一律留空，由目标机在首次引导/安装时用密码学随机源生成，逐部署不同。
- 每个包都带该节点的 systemd 单元模板与 `install-systemd.sh`：节点服务由 systemd 托管，单元内容在目标机上由安装器渲染生成。
- 安装升级时**不会覆盖**目标机已有的配置、接入密钥与数据，节点身份不变。

## 兼容 Windows 7 / Server 2008 R2 / 2012

- 包内默认 Go 工具链是 1.27，链接器把 PE 子系统版本钉在 10.0；Windows 7 / 2008 R2 / 2012
  会在加载阶段直接拒绝运行（提示“不是有效的 Win32 应用程序”）。
- 监听器节点支持并存第二套旧工具链：把 Go ≤ 1.21（建议 1.20.14）解压到节点本机，
  在 `config.json` 的 `builder` 段增加：
  ```json
  "go_legacy": "/opt/xuantong/http_bind_worker/tools/go1.20/bin/go",
  "legacy_windows": true
  ```
  然后重启监听器节点。`go_legacy` 为空时生成页的「兼容 Win7/2008R2/2012」选项置灰。
- 生成页勾选「兼容 Win7/2008R2/2012」后，产物 PE 子系统版本为 6.1；监听器在编译后
  自动校验 PE 头，超过 6.1 会直接失败并提示检查 `go_legacy`，不会产出“生成成功但跑不起来”的载荷。
- 该选项只影响 Windows 可执行后门（trojan / stager / 横向叶子）；Linux 载荷不受影响。
- 目标机时钟必须与控制台一致（允许 ±300 秒），否则握手会以“时间戳越界”被拒绝。

### 被控端最低配置（Windows）

- 逻辑 CPU ≥ 4、内存 ≥ 1 GB、C 盘 ≥ 5 GB：内置反沙箱检查不满足时后门会**静默退出**，
  控制台看不到上线。2 vCPU 的迷你虚拟机默认跑不起来，测试/生产请给足 4 vCPU。
- 后门启动后有 **180 秒**反沙箱延时，之后才首次回连；生成后请耐心等待，不要误判为失败。

## 校验

```bash
sha256sum -c SHA256SUMS.txt
```

单文件交付包本身的校验（在解压前，于包所在目录执行）：

```bash
sha256sum xuantong_release_{{VERSION}}.zip
```

逐个检查包内文件（可选）：

```bash
unzip -l master.zip
unzip -l http_bind_worker.zip
```

## 版本

- 交付包版本：`{{VERSION}}`
- SDK 版本见 `SDK.zip` 内的 `VERSION`
- 包内二进制版本与本次构建一致：提交 `{{GIT_COMMIT}}`，构建于 `{{BUILD_DATE}}`
{{DSH_PLUGIN_VERSION_LINE}}
