# 仓库与裸机发版包不再携带 master 密钥（P0-2）验收记录

- 日期：2026-11-20
- 问题：`Config/master.json` 被 git 跟踪，含真实的 `session_key` / `secure_key` / `rpc_token`；
  `build/scripts/package.sh` 把它原样拷进裸机发版包，`deploy/start.sh` 不走 `--init`，
  于是所有裸机部署共享同一把密钥。文件在存量部署里实测 `0664`，`master.db` 实测 `0644`；
  口令是可逆 AES 密文，拿到 `secure_key` 即可离线还原明文。
- 变更：仓库删除 `Config/master.json` 与 `Config/admin_bootstrap.txt`，只保留
  `Config/master.json.example` 占位模板；裸机 `start.sh` 首启调 `--init` 生成逐部署随机配置；
  `package.sh` 不再复制真实配置并在打包结束前拦截运行时密钥/库文件；master 加载配置时把
  `0600` 之外的权限收紧、收不紧则拒绝启动；六进程打开 SQLite 库时把库文件与 `-wal`/`-shm`
  收紧为 `0600`。口令哈希（P1-3）按用户要求本次不做。
- 平台：Ubuntu 26.04.1 LTS 测试虚拟机 `192.168.178.155`（hostname `dev`），
  Go 1.27.4 / CGO_ENABLED=1；生产六进程运行在 `/APP/xuantong`。
- 验收产物：全量包 `APP.tar.gz` 141 MB（sha256
  `f9293f289fb2a9e3ece404032d303d9df104711217966efb4985b34f5c6d9dd7`）、
  master 单节点包 `APP-master.tar.gz` 28 MB（sha256
  `80f106fcd6b3957869103782c16f2499b095c293a22225fd2125ae629b3375dd`）。
- 验收方式：master 包解到 `/opt/xt-p02/{A,B}`，用私有挂载命名空间把 `APP/` 挂到 `/APP`
  后执行**未修改的**包内 `start.sh`；只在与生产 master 争 8080/7900 期间临时停它，
  worker 全程未停。

## 1. 发版包内容

`tar -tzf` 检查两份包，以下文件**均为 0 条**：

`master.json`、`master.json.bak`、`admin_bootstrap.txt`、`key.txt`、`*.db`、
`*.db-wal`、`*.db-shm`。

`Config/` 下只有占位模板，目录权限 `0700`：

```
drwx------ root/root  ./APP/xuantong/Config/
-rw-r--r-- root/root  ./APP/xuantong/Config/master.json.example
```

模板里 `session_key` / `secure_key` 为空。把它复制成 `master.json` 直接启动会被拒绝：

```
$ ./xuantong-master --config /tmp/placeholder.json
2026/11/20 14:50:42 session_key 必须为 16 位
EXIT=1
```

包内 `start.sh` 为 LF 行尾，十个 `start_node ...` 二进制名完整（曾经在打包时被
`sed 's/\r$//'` 吃掉行尾 `r`，见 §10）。

## 2. 部署 A：全新首启

解包时**没有** `Config/master.json`，`start.sh` 首启执行 `--init` 后正常启动：

```
master 配置不存在，生成含随机密钥的配置：./Config/master.json
... 配置已生成：/APP/xuantong/Config/master.json
... 控制台监听 :8080 · gRPC :7900 · 库 master.db
... 管理员初始口令：首次启动时随机生成，写入 Config/admin_bootstrap.txt（仅授权用户可读），不在此打印
... rpc_token（部署共享，worker --init 需同值）：已配置，27 位，见配置文件
start xuantong-master
```

| 检查项 | 实测 |
|---|---|
| `Config/master.json` | `600` |
| `Config/` 目录 | `700` |
| `master.db` / `master.db-wal` / `master.db-shm` | `600` / `600` / `600` |
| `Config/admin_bootstrap.txt` | `600` |
| `keys.session_key` / `keys.secure_key` 长度 | 16 / 16 |
| `master.listen` / `static_dir` / `ssl.enabled` | `:8080` / `./build/dist/frontend` / `false` |
| `admin` 登录（取引导文件里的随机口令） | HTTP 200，返回 token |
| 用生成的 `secure_key` 解本库 `userinfo.password` | `decrypt_ok=true plaintext_match_expected=true` |

## 3. 存量 0644 配置与库的自愈

把 A 的 `Config/master.json` 与 `master.db` 改回 `0644` 后重启：

```
after restart: config=600 db=600
A login: HTTP 200, token issued
```

master 日志同时出现两条：

```
配置文件权限已从 644 收紧为 0600：Config/master.json
库文件权限已从 644 收紧为 0600：master.db
```

另用 `umask 022`、不经 `start.sh` 直接启动新 master 复核：`master.db`、`master.db-wal`、
`master.db-shm` 均为 `600`（WAL/SHM 继承收紧后的主库权限），不依赖启动脚本的 umask。

## 4. 覆盖升级不覆盖配置

按裸机升级方式把同一个包重新解包覆盖到 A 的根目录：

```
config before=263f2f8b401b948abba164ade974e7c5c72f49a51d47c298032e3f902d57cf2e
config after =263f2f8b401b948abba164ade974e7c5c72f49a51d47c298032e3f902d57cf2e
mtime_same=yes
A login: HTTP 200, token issued
```

包内没有 `master.json`，解包不会覆盖；`start.sh` 发现配置已存在，不再执行 `--init`。

## 5. 两次独立部署的密钥隔离

部署 B 在另一个目录重新解包并首启，与 A 对比（只记 SHA-256，不记录密钥明文）：

| 项 | 部署 A | 部署 B |
|---|---|---|
| `session_key` SHA-256 | `5e44a3aa486e50a199e255c9e94e9ba0281232d8cdf67f4c8a26489442aaec7e` | `c2a6cb92a7a1fcb03ce8fd01ed51b1c193dc79ae0976c28352f7c9997011baf6` |
| `secure_key` SHA-256 | `c4303f16419163c88887e7479c1d34a6fc0bb1446636f434214a99da4083ab35` | `2f3e5f9aa13f98761d6aeaf4d88ab9884295231050a6ac33bc4b66de0d984417` |
| `admin` 登录 | HTTP 200 | HTTP 200 |
| 配置 / 库权限 | `600` / `600` | `600` / `600` |

用 A 的 `secure_key` 解 B 的口令密文：

```
B ciphertext decrypted with A secure_key: decrypt_ok=false plaintext_match_expected=false
```

## 6. 已泄露的仓库旧密钥解不开新库

用旧版仓库里那把 `secure_key`（不在本文回显）分别尝试 A、B 的 `userinfo.password`：

```
A ciphertext decrypted with leaked repo secure_key: decrypt_ok=false plaintext_match_expected=false
B ciphertext decrypted with leaked repo secure_key: decrypt_ok=false plaintext_match_expected=false
```

## 7. 生产环境影响与恢复

- 验收期间停生产 master（仅 8080/7900 端口冲突），五个 worker 未停；验收结束已恢复，
  `curl /app/` 返回 `200`。
- 恢复时发现：在临时 systemd unit 里由 `trap` 拉起的进程会随 unit 的 cgroup 一起被回收，
  改为独立的 `xt-master-prod` transient unit 运行生产 master（pid 283592）。这是验收脚本的
  环境问题，不是产品缺陷。
- 生产目录仍是旧包 + 旧配置：`Config/master.json` 为 `600`、`master.db` 仍为 `644`。
  部署新包并重启后库权限会自愈；但旧 `secure_key` 已泄露，**必须按
  `docs/deployment.md` §9.4 轮换**，否则换包不解决问题。

## 8. 测试与校验

- VM（Linux）`go test ./... -count=1`：
  - 主模块：除 `internal/master/deploy` 的 `TestUploadDetectsChecksumMismatch`
    （“上传安装包失败：EOF”）外全部通过。该包本次零改动，属 `add-worker-deployer`
    的既有测试问题，与上一份验收记录一致；
  - `pkg/config`、`pkg/model` 通过（新增的配置权限与库文件权限用例在 Linux 上实际执行）；
  - `sdk/` 模块全部通过。
- `openspec validate --all`：31 passed / 0 failed。
- 本机（Windows）`go build ./...`、`go vet ./pkg/config ./pkg/model` 通过；
  `pkg/config` 单测通过（权限用例在 Windows 跳过）。

## 9. 验收中发现并修复的问题

1. **包内 `Config/` 目录是 0755**：`package.sh` 用默认 umask 建目录，`--init` 的
   `MkdirAll(0700)` 不会收紧已存在目录。已改为打包时 `chmod 700`，并在 `start.sh` 里对
   存量目录补一刀 `chmod 700 ./Config`。
2. **`package.sh` 的 CRLF 清理会删掉行尾字母**：`sed 's/\r$//'` 把 `\r` 当普通字符 `r`，
   把 `start_node xuantong-master` 变成 `start_node xuantong-maste`，包内 `start.sh`
   因此跳过所有二进制。已改为 bash 内建处理（`${line%$'\r'}`），并覆盖
   `install.sh` / `start.sh` / `Monitor.sh` 三处。
3. **验收脚本的 systemd cgroup 问题**（见 §7）。不影响产品代码。

## 10. 残留风险与后续

- **git 历史里仍有旧密钥**：删除文件不等于撤销密钥。所有用过旧发版包的部署都必须轮换
  `session_key` / `secure_key`（步骤见 `docs/deployment.md` §9.4），否则拿到历史副本的人
  仍能解开其 `master.db` 口令密文。
- **口令仍是可逆 AES（P1-3）**：本次按用户要求暂缓。在完成加盐哈希迁移前，`master.db`
  与备份文件仍须按敏感数据保管。
- **`rpc_token` 缺省仍是公开常量**：容器与裸机都一致，开箱即用；生产部署应显式换成随机值
  并六进程同步。
- 旧的备份包、运维手里的 `master.json` 副本不在本修复覆盖范围内，按同一轮换流程处理。

## 11. 复现（节选）

```bash
# VM：构建与打包（源码 /opt/xt-p02/src）
CGO_ENABLED=1 bash build/scripts/backend.sh --trimpath
bash build/scripts/package.sh -o /opt/xt-p02/out/APP.tar.gz
bash build/scripts/package.sh -n master -o /opt/xt-p02/out/APP-master.tar.gz

# 包内容检查
tar -tzf out/APP.tar.gz | grep -E '(^|/)(master\.json|admin_bootstrap\.txt|.*\.db)$'   # 无输出
tar -tvzf out/APP.tar.gz | grep Config                                                  # drwx------

# 首启（私有挂载命名空间，start.sh 不改）
unshare -m --propagation private bash -c 'mount --bind /opt/xt-p02/A/APP /APP; exec /APP/start.sh'
stat -c '%a %n' /opt/xt-p02/A/APP/xuantong/Config/master.json \
                /opt/xt-p02/A/APP/xuantong/master.db
```

密钥值、引导口令与旧 `secure_key` 均未写入本记录。
