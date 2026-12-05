# 注入链路三项缺陷修复与实机验收（inject-failure-cleanup / panic-guard / host-not-found）

- 日期：2026-11-22
- 类型：缺陷修复（不改变协议、路由下标、任务类型与桶权限）
- 平台：master + http_bind_worker + pty_worker + fileworker + nc_worker + proxy_worker
  部署在 Linux 测试机 `192.168.178.155`（`/APP/xuantong`），本轮按 HEAD 重新构建部署

## 1. 缺陷与修复

### 1.1 注入链路失败后中转分区产物永久残留

**现象**：注入/克隆的产物先推进文件节点的中转分区（`temp/vb-inject-<uuid>`），
之后确认产物、铸发拉取凭据、下发任务任一步失败都没有清理动作。temp 桶不登记
元数据（有意为之），控制台文件列表里看不到，操作员也没有删除入口；对象只在被
成功拉取后才由数据面删除，也没有任何 TTL 清扫——几十 MB 的 Windows 载荷会永久
躺在文件节点磁盘上。

**修复（两层）**：

1. **master 编排失败即回收**（`internal/master/api/inject.go`）：
   `injectPipeline` 在铸发推送凭据之后安装 `defer`，只要没走到「已下发」就调用
   文件节点的 `DeleteObject(temp, <本次 key>)`。删除是幂等的（对象不存在也算
   成功），且使用**独立的 8 秒上下文**——编排失败常常正是 10 分钟编译超时，
   用同一个 ctx 清理会立刻失败。清理本身失败时把原因写进本次失败原因（不含
   token/路由/摘要），并记录系统日志。
2. **fileworker 保留期兜底清扫**（新增 `internal/fileworker/tempgc`）：
   按对象最后修改时间回收 temp 分区里超过保留期的对象，覆盖 master 在推送后
   崩溃、清理 RPC 失败、任务下发后目标主机再也没来取件等场景。缺省保留期
   **7200 秒**（新增配置项 `fileworker.json` 的 `temp_gc_seconds`），即拉取凭据
   有效期上限（1 小时）的两倍——凭据过期后该对象不可能再被取走。启动时先扫
   一轮，之后每 5 分钟一轮；每次回收写一条 `/fileworker/gc` 系统日志。

### 1.2 注入后台编排是裸 goroutine，一次 panic 打死整个 master

**现象**：`go h.runInjectPipeline(...)` 没有 `recover()`。HTTP 路径有
`gin.Recovery()` 兜底，但后台 goroutine 里的 panic 会终止整个 master 进程
（控制台、全部编排与节点台账一起消失）。

**修复**：`runInjectPipeline` 把编排包进 `injectPipelineSafely`，后者用
`defer recover()` 把 panic 收敛成一次失败：panic 值与堆栈写 master 系统日志
（`debug.Stack()`），执行日志只记可读结论「编排内部异常中断，请查看 master
系统日志」——堆栈可能含内部实现细节与敏感值，不落库。

### 1.3 注入链路把「主机不存在」报成 500

**现象**：`checkProcHost` 对任何取主机信息的错误都回 500「查询主机信息错误」，
而插件链路已正确区分 `ErrHostNotFound` → 400。主机被移除时注入报「服务器错误」，
排查方向被带偏。

**修复**：与 `plugin.go` 的 `checkPluginHost` 同口径——`registry.ErrHostNotFound`
或 gRPC `NotFound` 回 **400「主机不存在或已离线」**；节点不可达
（`ErrNodesUnreachable`）仍回 500「查询主机信息错误」。主机不存在时同样不铸发
推送凭据、不启动后台编排。

## 2. 代码与测试

### 2.1 改动文件

| 文件 | 改动 |
|---|---|
| `internal/master/api/inject.go` | ① `injectPipeline` 失败清理中转产物 + `discardInjectArtifact`（独立 8 秒 ctx、幂等删除）；② `runInjectPipeline` 经 `injectPipelineSafely` 收敛 panic（堆栈只进系统日志、审计只记结论）；③ `checkProcHost` 把 `ErrHostNotFound` / gRPC `NotFound` 映射为 400 |
| `internal/master/api/inject_test.go` | 假文件节点增加 `DeleteObject`；新增失败清理（确认/铸凭据/下发三个失败点）、panic 兜底、主机不存在 400 三个用例；成功路径断言不删除产物 |
| `internal/fileworker/tempgc/tempgc.go`（新增） | 中转分区保留期清扫：`Sweep`（可单测）+ `Start`（启动先扫一轮，之后 5 分钟一轮，逐对象写 `/fileworker/gc` 系统日志） |
| `internal/fileworker/tempgc/tempgc_test.go`（新增） | 只回收过期对象、不动未过期与其它分区；`ttl<=0` 取缺省；空分区不报错 |
| `internal/fileworker/localcfg/localcfg.go` | 新增 `temp_gc_seconds`（缺省 7200，<=0 取缺省） |
| `internal/fileworker/server.go` | 装配期启动 `tempgc` |
| `docs/deployment.md`、`CLAUDE.md` | 配置参考补 `temp_gc_seconds` |

不改协议、路由下标、任务类型（0xB4/0xA3 内容格式不变）、桶权限与前端。

### 2.2 单测（本机 Windows + 测试机 Linux 均通过）

```
--- PASS: TestInjectPipelineCleansTransferArtifactOnFailure (0.09s)
    --- PASS: .../确认产物失败
    --- PASS: .../铸发拉取凭据失败
    --- PASS: .../下发任务失败
--- PASS: TestRunInjectPipelineRecoversPanic (0.01s)
--- PASS: TestInjectRejectsMissingHostAsBusinessError (0.02s)
--- PASS: TestSweepDeletesOnlyExpiredTempObjects (0.00s)
--- PASS: TestSweepDefaultTTL (0.00s)
--- PASS: TestSweepEmptyAndMissingBucket (0.00s)
```

`go test ./...`（测试机 Linux，go1.27.4）全包通过，唯一失败是**与本改动无关的既有
用例** `internal/master/deploy` 的 `TestUploadWritesAndVerifies` /
`TestUploadDetectsChecksumMismatch`：测试用的假 SSH 服务端在 `exec` 分支回完包即
关闭通道、不排空 stdin，Linux 上客户端写入必然拿到 EOF（Windows 上因套接字缓冲
偶发通过）。升级前的旧源码树上同样稳定失败，非本次引入；生产代码不受影响。

## 3. 实机部署与验收（192.168.178.155）

按 HEAD + 本次改动在测试机 `/opt/xt-build` 用 go1.27.4 重新构建六个节点与
（未改动的）前端，经 `/root/xt-deploy.sh` 全量替换并重启；旧二进制/配置/DB
备份在 `/APP/xuantong/backup-20261122-130407`。

部署后：六个进程全部拉起（8080 / 7910 / 7920 等端口与进程齐全），节点台账五类节点
均在线，文件节点 `file-dev` 探活返回「节点在线」，`fileworker.json` 自动补上
`"temp_gc_seconds": 7200`。

### 3.1 「主机不存在」返回 400（修复前 500）

修复前（旧二进制，2026-11-22 12:56 UTC 实测）：

```
POST /c2/inject {"id":"no-such-host","pid":"4321","fileworker":"file-dev"}
{"code":500,"message":"查询主机信息错误"}
```

部署后同一请求：

```
POST /c2/inject        -> {"code":400,"message":"主机不存在或已离线"}
POST /c2/clone         -> {"code":400,"message":"主机不存在或已离线"}
POST /c2/inject（存在但离线的主机）-> {"code":400,"message":"主机不在线"}
POST /c2/inject（未选文件节点）    -> {"code":400,"message":"请先选择文件管理节点"}
```

主机不存在时不再铸发推送凭据、不启动后台编排；节点不可达仍是 500「查询主机
信息错误」，与插件链路同口径。

### 3.2 中转分区保留期清扫（单测 + 实机）

部署重启时清扫器先扫一轮，**当场回收了一条升级前就残留的真实中转对象**
（752 KiB，最后修改时间停在当天 07:14，此后一直没人取走）：

```
/fileworker/gc 回收中转分区孤儿对象 8d09149d-50f5-486f-b620-f04aee63f194（752176 字节，最后修改 2026-11-22 07:14:40）
```

实机探针（在 `data/temp/` 造一个 3 小时前的 1 MiB 对象 + 一个刚写入的对象，
重启 fileworker）：

```
清扫前：vb-inject-gc-probe-old  1048576  2026-11-22 10:04:29
        vb-inject-gc-probe-fresh      13 2026-11-22 13:04:29
清扫后：vb-inject-gc-probe-fresh      13（保留）
        vb-inject-gc-probe-old 已被删除
/fileworker/gc 回收中转分区孤儿对象 vb-inject-gc-probe-old（1048576 字节，最后修改 2026-11-22 10:04:29）
```

清理探针对象后，节点探活的分区用量为 `temp: count=0, bytes=0`。

### 3.3 panic 兜底（单测，测试机同版本 Go）

`TestRunInjectPipelineRecoversPanic` 在编排入口注入空指针 panic（台账置空）：
用例进程存活，执行日志新增一条 `result=false`、内容含「编排内部异常中断」的
`inject_shellcode` 记录；panic 值与堆栈只进 master 系统日志，不落审计库。

### 3.4 编排失败清理（单测）

`TestInjectPipelineCleansTransferArtifactOnFailure` 覆盖确认产物失败、铸发拉取
凭据失败、下发任务失败三个失败点：每次都恰好向文件节点发一次
`DeleteObject(temp, 本次 vb-inject-<uuid>)`；成功路径断言**不**删除产物（要留给
被控端取件）。

> 说明：测试机上当前没有在线的 Windows x64 主机，注入的同步校验会先拒绝，
> 无法在现网构造「已推送产物后编排失败」的真实链路；该路径由单测覆盖，
> 保留期清扫在实机验证（见 3.2）。

## 4. 已知边界

- **成功下发但被控端始终不取件**：产物保留到保留期（缺省 2 小时）后被清扫，
  保留期可由 `temp_gc_seconds` 调整；清扫周期固定 5 分钟。
- **master 崩溃 / 节点不可达导致清理失败**：同一保留期兜底，不依赖 master 存活。
- **panic 兜底只覆盖注入编排这一条后台 goroutine**：本次不扩大到全局 goroutine
  包装，避免把 panic 变成静默失败；其它后台任务（如凭据表 janitor）不共享该边界。

