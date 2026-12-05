# 终端面与代理面密钥唯一化（remove-deployment-beacon-key）Windows 实机验收记录

- 日期：2026-11-20
- 变更：`openspec/changes/remove-deployment-beacon-key`（取消部署级 `keys.key`；终端面只接受 32 位十六进制会话密钥；代理面改由代理节点按 stream 铸发数据帧密钥；master 对旧载荷 fail-closed）
- 平台：Ubuntu 测试虚拟机 `192.168.178.155`（master + http_bind_worker + pty_worker + fileworker + nc_worker + proxy_worker 六进程同机部署于 `/APP/xuantong`）
- 被控端：本机 Windows 11 amd64（`DESKTOP-1AM242Q`，Windows 10.0.26200.7462，beacon_id `6fdae08467d3fe3b77c97a7260dcb8e0`）
- 载荷：经 master「后门生成器」在监听器节点本机编译，`garble + upx + nocgo`，3.25 MB（sha256 `f1f8e73aeeb7802a3869b5f767ab93a3040cdd33ef175b4b0199d90bfdbe2ee4`），下载后本地复核 sha256 一致

> 本次验收按“平台跑在测试虚拟机、被控端跑在本机 Windows”的部署形态执行，未在本机运行平台进程。

## 1. 环境与部署

| 项 | 值 |
|---|---|
| master 控制台 | `http://192.168.178.155:8080/app/`（明文，`ssl.enabled=false`） |
| 监听器节点 | `http_bind_worker-dev`，控制面 `192.168.178.155:27001`，`spec=http/v1`，features `["builder_v1"]` |
| 终端节点 | `pty_worker-dev`，`ws://192.168.178.155:27004`，`spec=pty/v1`，features `["dp_key_v1"]` |
| 代理节点 | `proxy_worker-dev`，`ws://192.168.178.155:27006`，`spec=proxy/v1`，features `["proxy_stream_key_v1"]` |
| 文件节点 | `file-dev`，数据面 `192.168.178.155:27003`，`spec=file/v3`，features `["cred_handshake_v1"]` |
| 构建 | 源码上传至 `/opt/xuantong-src4`，VM 本机 `Go 1.27.4` + `CGO_ENABLED=1` 编译六进程；`trimpath` + `-s -w` |
| 工具链 | 监听器 `builder.go=/usr/local/go1.27/bin/go`，`garble`/`upx`/`Mangle` 为 VM 已装的 Linux 版本 |
| 升级方式 | 停机 → 备份旧二进制到 `backup-20261120/` → 替换六进程二进制与 `beacons/http` 模板树 → 启动；保留原配置与数据库 |
| 配置修正 | `proxy_worker.json` 补齐 `public_addr=192.168.178.155:27006`、`forward_public_host=192.168.178.155`（新代理节点按此下发控制 WS 与公网端口） |

启动后六进程全部监听，五类节点在 master 台账中均为在线；探活后 features 为
`builder_v1` / `dp_key_v1` / `proxy_stream_key_v1` / `cred_handshake_v1`，与实现一致。

## 2. 验收结果

### 2.1 新载荷不再携带部署级通讯密钥

用同一监听器再生成一份**未 garble/未 UPX** 的 Windows 载荷（便于字符串检查），在 VM 上检查产物：

| 字符串 | 命中数 |
|---|---|
| `pkcnpkcnpkcnpkcn`（旧公开缺省密钥 `DefaultBeaconKey`） | 0 |
| `config.KEY` | 0 |
| `var KEY` / `var KEY=` | 0 |
| `--beacon-key` | 0 |
| `dp_key_v1` / `proxy_stream_key_v1` / `file_cred_v1`（能力声明） | 1 / 1 / 1 |

四棵模板树 `config/conf.go` 中 `var KEY` 命中数均为 0；后门编译配置生成逻辑不再写出 `KEY`。
新载荷上线后 `caps` 为
`proc_inject_v1,proc_clone_v1,proc_list_v2,proc_kill_v1,http_profile_v2,sched_v1,dp_key_v1,file_cred_v1,proxy_stream_key_v1`。

### 2.2 终端面 0xB3（Windows 后门）

从 master 申请超级终端（`POST /c2/pty`，pty 节点 `pty_worker-dev`，`exec=cmd.exe`），浏览器侧协议直连终端节点：

```
pty session=edcf8e42-816c-4bf5-84ca-600dbdaa2db5
Microsoft Windows [Version 10.0.26200.7462]
C:\Users\15277\Desktop\vermilion_bird\.verify\payload>whoami
desktop-1am242q\15277
C:\Users\15277\Desktop\vermilion_bird\.verify\payload>echo PTY-WIN-OK
PTY-WIN-OK
```

- 监听器库中本次 0xB3 任务内容为三段，段长 `[72, 32, 7]`，第 2 段匹配 `^[0-9a-f]{32}$`——只有 32 位十六进制会话密钥，不再有 16 字符共享密钥模式。
- 终端节点审计：`操作员侧已接入` → `后门侧已接入` → `已配对`，会话 ID 与 master 下发的一致。
- 输入按 Windows 后门约定逐字符发送、回车单独一帧（整行塞一帧不会触发执行，属既有行为）。

### 2.3 代理面 0xB5（Windows 后门）

在 Windows 本机启动 TCP echo 服务（`127.0.0.1:19090`），从 master 创建转发
`18082 → 127.0.0.1:19090`（代理节点 `proxy_worker-dev`）：

```
forward=59814044-1ec6-4f00-a129-56fc27ffde1c listen=18082 public=192.168.178.155:18082
control_connected=true status=forwarding last_error=""
stream A echo="PING-A-1795181149796872500"
stream B echo="PING-B-1795181149796872500"
after traffic: status=forwarding active=0 bytes_in=54 bytes_out=54
```

- 两个并发外部连接各自回显自己的内容，未串流；代理节点记录的 `bytes_in/bytes_out` 均增长。
- 在 VM 上对 `tcp port 27006` 抓包（`tcpdump -A`）并解析控制帧：共 2 条 `open|...` 帧，均为 **3 段**、段长 `[4, 32, 32]`，第 3 段均为 32 位十六进制且**两把互不相同**——per-stream 密钥由代理节点按连接铸发。
- 同一份抓包中 `PING-A` / `PING-B` / `PING` 明文命中数均为 0——数据通道确实是密文，回显成功说明两侧用下发的 stream 密钥解密一致。
- `proxy_worker.db` 的 `key_cipher` 长度为 64 位十六进制（落库加密），不是 16 位明文转发 key；节点系统日志只记录“控制隧道已接入 / stream 已结束”，不含密钥。

### 2.4 fail-closed：存量载荷（无新能力）被拦截

用改造前 commit `945bc2d` 的 builder 生成一份“存量载荷”，在 Windows 上上线。
它可正常完成控制面握手并上线，但 `caps` 为
`proc_inject_v1,proc_clone_v1,proc_list_v2,proc_kill_v1,http_profile_v2,sched_v1`（无 `dp_key_v1` / `proxy_stream_key_v1` / `file_cred_v1`）。

| 操作 | 结果 |
|---|---|
| `POST /c2/pty` | `code=400`，`目标后门不支持终端面会话密钥，请重新编译并部署载荷后重试` |
| `POST /c2/proxy/create` | `code=400`，`目标后门不支持代理面流密钥，请重新编译并部署载荷后重试` |

无副作用复核：

| 项 | 操作前 | 操作后 |
|---|---|---|
| `c2_task_log` 中 0xB3 条数 | 2 | 2 |
| `c2_task_log` 中 0xB5 条数 | 1 | 1 |
| `proxy_forward` 条数 | 1 | 1 |
| pty 会话数（按会话 ID 去重） | — | 与操作前一致（未新增会话） |

master 执行日志同时留下两条失败审计：`pty_open|false` 与 `proxy_forward_create|false`，内容即上述可读原因。

### 2.5 凭证脱敏与不落库

- `POST /c2/gettasklog` 返回的 0xB3 任务内容：`ws://192.168.178.155:27004/...|<***>|cmd.exe`（会话密钥段脱敏）。
- 0xB5 任务内容：`***|***|127.0.0.1:19090|59814044-...`（控制 WS 地址与 16 位转发 key 脱敏）。
- 以最近一次 0xB3 的会话密钥（32 位十六进制）为关键字检索六进程数据库与全部日志：
  - 命中仅 `http_bind_worker.db` 的 `c2_task_log` 1 处——这是把密钥交给后门所必需的任务内容，控制台接口已脱敏，属既有设计；
  - 其余库、`system_log`、`user_opt_log`、`mcp_approval` 与日志文件命中均为 0。
- 代理 stream 密钥只在控制帧中出现，未落库；转发 key 落库为密文。

## 3. 测试与构建

- VM 上六进程由同一份源码构建；`go build` 通过，启动后控制台 200、五节点在线。
- VM 全量 `go test ./... -count=1`：37 个包通过；仅 `internal/master/deploy` 的
  `TestUploadWritesAndVerifies` / `TestUploadDetectsChecksumMismatch` 报“上传安装包失败：EOF”。
  该包本次改造零改动（`git diff c2e5a14..d239801 -- internal/master/deploy` 为空），属另一变更
  `add-worker-deployer` 的既有测试问题，不影响本变更结论。
- 本机（Windows）针对性回归：
  - `go test ./internal/master/api ./internal/ptyworker/... ./internal/proxyworker/... ./internal/httpworker/builder -count=1` 全绿；
  - `cd sdk && go test ./... -count=1` 全绿（沙箱下把 `TMP`/`TEMP` 指向工作区，避免示例程序写系统临时目录被拒）；
  - `openspec validate --all`：32 passed / 0 failed。
- 构建标签 `e2e` 的编译检查发现一处本次改造遗留的测试缺陷：
  `internal/httpworker/httplisten/e2e_beacon_test.go` 仍给 `builder.Builder` 赋已删除的 `Key` 字段，导致 `go vet -tags e2e` 失败。已删除两处 `Key:` 赋值，`go vet -tags e2e ./internal/httpworker/httplisten/` 通过。
- 文档一致性检查发现 `docs/deployment.md` 仍把 `--beacon-key` 列为可用引导参数，已按本变更后的行为修正（详见 §4）。

## 4. 发现与修复

1. **`proxy_worker.json` 的 `public_addr` / `forward_public_host` 为空会让新代理面不可用**：0xB5 控制 WS 地址与公网端口都从这两个字段生成。本次部署补齐为 `192.168.178.155`；升级说明应提醒存量部署检查这两项。旧代理在 `public_addr` 为空时能工作，是因为旧版控制帧不含对外地址，属于本次升级的隐性配置依赖。
2. **`docs/deployment.md` 仍把 `--beacon-key` 写成有效引导参数**（示例与四张参数表），与本变更后的行为矛盾。已删除引导示例与参数表条目，并注明“传入会以非 0 退出并提示已移除”。实现上保留同名旗标作为**显式拒绝桩**，与 `deployment-bootstrap` delta 的“MUST 不再被接受并说明已移除”场景一致。
3. **`pkg/model/proxy_forward.go` 的字段注释仍写“用节点的 keys.key 加密”**：已改为 `keys.local_key`。
4. **`internal/httpworker/httplisten/e2e_beacon_test.go` 仍给已删除的 `builder.Builder.Key` 赋值**（`-tags e2e` 编译失败）：已删除两处赋值，`go vet -tags e2e` 通过。
5. **存量 `keys.key` 字段被忽略而非报错**：VM 上 `http_bind_worker.json` / `pty_worker.json` / `proxy_worker.json` 仍保留旧 `key` 字段，新进程正常启动，符合“缺失即缺省、存量配置可启动”的约定。
6. **终端输入按“一帧一击键”**：Windows 后门既有实现如此，本次未改；验收脚本已按逐字符 + 单独回车发送。
7. **会话密钥会出现在监听器本地的 `c2_task_log`**：这是 0xB3 下发通道的既有存储方式，控制台与 MCP 接口均脱敏；如需进一步收紧，应另立变更处理任务内容的静态加密。
8. **归档后复核发现三处基线规格仍描述已删除的双模式 / `data_key_mode`**：`openspec/specs/rpc-contract` 的“终端会话请求支持数据面密钥模式”、`openspec/specs/pty-terminal` 的“16 位连接密钥”与“按编码形式选模式”、`openspec/specs/console-webui` 的“16 位会话密钥”措辞。本次 delta 未覆盖这三处，已按当前实现直接修正基线（终端会话密钥唯一为 32 位十六进制、`data_key_mode` 字段号保留不用、旧 master 请求同样得到 32 位密钥）；修正后 `openspec validate --all` 31/31 通过。

## 5. 复现命令（节选）

```bash
# VM：构建与部署（源码在 /opt/xuantong-src4）
cd /opt/xuantong-src4
TMPDIR=/opt/xtbuild/tmp CGO_ENABLED=1 GOFLAGS=-mod=vendor \
  /usr/local/go1.27/bin/go build -trimpath -ldflags "-s -w" -o /opt/xtbuild/bin/ ./cmd/...
cd /APP/xuantong
for n in master http-bind-worker pty-worker fileworker nc-worker proxy-worker; do
  src=$(echo $n | tr - _); install -m 755 /opt/xtbuild/bin/$src ./xuantong-$n
done
nohup ./xuantong-master > logs/master.log 2>&1 &
# ……其余五进程同理

# 抓取代理控制帧
timeout 90 tcpdump -i any -A -s0 'tcp port 27006' > /tmp/proxy-cap.txt

# 本机（Windows）：驱动脚本在 .verify/ 下，按需复跑
e2e.exe pty   -host 6fdae08467d3fe3b77c97a7260dcb8e0 -worker pty_worker-dev -exec cmd.exe
e2e.exe proxy -host 6fdae08467d3fe3b77c97a7260dcb8e0 -worker proxy_worker-dev \
              -listen-port 18082 -target 127.0.0.1:19090
```

## 6. 收尾

- 验收完成后停止 Windows 测试载荷与本地 echo 服务，并删除测试生成的产物文件。
- 关闭并删除验收用的代理转发，移除本次上线产生的 Windows 测试主机台账记录。
- VM 上保留新版六进程运行（`/APP/xuantong`，旧二进制备份在 `backup-20261120/`）。
