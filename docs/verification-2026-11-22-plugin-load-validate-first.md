# 插件加载「先校验后下发」链路实机验收（plugin-load-validate-first）

- 日期：2026-11-22
- 变更：`openspec/changes/2026-11-22-plugin-load-validate-first`
  （0xA8 插件加载改为：显式指定文件管理节点 → 先完成全部前置校验 → 确认插件对象存在 →
  铸发单次 PULL 凭据 → 下发；0xA8 五段内容与后门/文件节点实现均不变）
- 平台形态：master + http_bind_worker + fileworker 跑在 Linux 测试机 `192.168.178.155`；
  被控端跑在 Windows 本机 `DESKTOP-1AM242Q`（延续 2026-11-22 注入验收的 6 个在线实例）

## 1. 前置条件

| 项 | 要求 / 实测 |
|---|---|
| 监听器节点 | `http_bind_worker-dev`，已添加、在线，`cred_handshake_v1` 数据面可用 |
| 文件管理节点 | `file-dev`，已添加、在线，`spec=file/v3`、`features=["cred_handshake_v1"]` |
| 插件 | `hello`（`id=abf14be2-c7ea-4044-8604-fcc2e91c7f86`，`filetype=bof`，`entry=go`，无参数，667 字节） |
| 目标主机 | `104bdc7232c768da5854a717aa9a205a`（Windows amd64，在线，`caps` 含 `file_cred_v1`） |
| 部署 | 只替换 master 二进制与前端；fileworker / 监听器保持原二进制（本变更不改它们） |

> 本变更不复制插件对象到中转分区：插件对象保持 `plugin` 分区登记时的 UUID key，
> 校验通过后用单次 PULL 凭据绑定该对象下发。`data/temp` 在验收前后均为空，符合设计。

## 2. 验收步骤

### 2.1 正常加载

```bash
TOKEN=$(curl -s -X POST http://127.0.0.1:8080/api/v1/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"<口令>"}' | jq -r .data.token)
curl -s -X POST http://127.0.0.1:8080/api/v1/c2/loadplugin \
  -H "Authorization: $TOKEN" -H 'Content-Type: application/json' \
  -d '{"hostid":"104bdc7232c768da5854a717aa9a205a",
       "pluginid":"abf14be2-c7ea-4044-8604-fcc2e91c7f86",
       "fileworker":"file-dev","params":{}}'
```

**实测响应**：

```json
{"code":200,"message":"下达任务成功！请耐心等待任务执行！","task_id":"1bff944c-983f-42e0-9091-ac1004a87782"}
```

主机任务日志（按 `task_id` 精确匹配）：

```
type=0xA8  summary=插件（bof/go）
task_content=192.168.178.155:27003|***|bof|go|<已隐藏 0 字节>
result=hello-bof: 加载链路 OK（args=0）
```

### 2.2 异常路径（均不产生新 0xA8 任务）

| 场景 | 请求要点 | 实测响应 |
|---|---|---|
| 未选文件节点 | 无 `fileworker` | `400 请先选择文件管理节点` |
| 非法 BOF 参数 | `params:"x"` | `400 BOF 参数必须是对象` |
| 插件不存在 | `pluginid=nope` | `400 插件不存在或不属于所选文件节点` |
| 主机不存在/已离线 | 离线 Linux 主机 id | `400 主机不存在或已离线` |
| 未知文件节点 | `fileworker=nope` | `400 所选文件管理节点不可用：未添加的 fileworker：nope` |

异常请求前后的 0xA8 任务日志条数均为 2（历史基线 1 条 + 本次正常加载 1 条），
说明校验失败的请求没有下发任务。

### 2.3 执行日志（含所选节点）

`POST /api/v1/user/optlog` 中 `plugin_load` 记录示例：

```
加载插件 abf14be2-c7ea-4044-8604-fcc2e91c7f86 @ file-dev | true  | 下达任务成功！请耐心等待任务执行！
加载插件 abf14be2-c7ea-4044-8604-fcc2e91c7f86 @ file-dev | false | BOF 参数必须是对象
加载插件 abf14be2-c7ea-4044-8604-fcc2e91c7f86           | false | 请先选择文件管理节点
```

日志中没有出现凭据、对象 key 或参数 base64。

### 2.4 命令行实机用例

```bash
export XT_PLUGIN_E2E=1
export XT_MASTER_URL=http://192.168.178.155:8080/api/v1
export XT_TOKEN=<控制台会话令牌>
export XT_HOST_ID=104bdc7232c768da5854a717aa9a205a
export XT_PLUGIN_ID=abf14be2-c7ea-4044-8604-fcc2e91c7f86
export XT_FILEWORKER=file-dev
go test ./internal/master/api/ -run TestPluginLiveE2E -v -count=1
```

**实测输出**：

```
=== RUN   TestPluginLiveE2E
    缺文件节点响应：code=400 message=请先选择文件管理节点
    插件加载响应：code=200 message=下达任务成功！请耐心等待任务执行！ task_id=8a67af2e-f65d-4b7b-b4f7-cdcfa5d26b12
    0xA8 结果：hello-bof: 加载链路 OK（args=0）
--- PASS: TestPluginLiveE2E (3.03s)
```

## 3. 本机质量门禁

| 项 | 结果 |
|---|---|
| `go build ./...` | 通过 |
| `go test ./internal/master/... ./internal/fileworker/... ./internal/httpworker/... ./pkg/...` | 除两条与本变更无关的 Windows 环境用例（`TestInstallScriptHasUnixLineEndings` 为 checkout 行尾、`TestCheckpointTruncatesWAL` 为 Windows 文件占用清理）外全部通过 |
| `cd web-client && npm run lint && npm run test` | lint 通过；17 个测试文件 100 条用例全部通过 |
| `openspec validate --all` | 32 项通过，0 失败 |
| `cd sdk && make check` | 通过（本变更未改 proto/SDK 契约） |

## 4. 已知限制

- **不复制插件对象到中转分区**：插件对象是不可变、按 UUID key 取件、已有单次凭据的登记制品，
  复制只会增加 I/O；本次的「现场生成」部分是入口与参数包。详见 `design.md` 取舍 1。
- **同步下发**：插件加载没有编译阶段，校验与下发是毫秒级 RPC；异步受理只会把可当场告知的
  错误推迟到日志里。详见 `design.md` 取舍 2。
- **不新增 `bof_v1` 主机能力标识**：平台门禁仍是 Windows amd64；旧 Windows 后门执行时回报
  不支持 BOF，不改变既有降级语义。
- **REST 兼容**：旧控制台只传查询串 `?fileworker=` 仍可用；新控制台把节点放进请求体，
  审计内容才能带上节点名。
