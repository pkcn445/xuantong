# Proposal

## Why

`/c2/stagershellcode` 生成的 stager 只做一件事：向文件节点的固定路径 `/api/v1/getcode` 拉取 Windows 全量载荷并执行。旧单进程架构下 `/getcode` 每次现场编译 Windows 载荷；重构为 master-worker 后，全量载荷与 stager 加载器分别常驻在文件节点的 shellcode 分区，但 `/getcode` 读取的是常驻 key `stager`——而该 key 存的正是 stager 加载器本身。运行 stager 会拉回自己并再次执行，形成自取循环，永远拿不到 `windows` key 里的全量载荷，stager 功能在新架构下实际不可用。

同一路径上还有第二个阻塞点：Gin 的 `c.JSON` 不设置 `Content-Length`，Go `net/http` 对超过 2048 字节的响应改用 `Transfer-Encoding: chunked`；C stager 把响应头之后的内容整体当作 hex，分块尺寸行会混进载荷导致解析失败。Windows 全量载荷的 hex 有数十 MB，必然触发分块，因此即使修正 key，载荷仍然无法投递。

不修复这两个问题，所有依赖 stager 的无指令期投递链路都无法工作。虽然根因是移植缺陷，但 `/getcode` 的读取对象与响应传输编码属于跨进程可观察行为，按项目规则走 OpenSpec 流程。

## What Changes

- **fileworker 数据面**（`internal/fileworker/beaconapi/getcode.go`）：`GET /api/v1/getcode` 改为读取 `shellcode` 分区的常驻 key `windows`，不再读取 `stager`；响应显式设置 `Content-Length`，避免大载荷被分块编码。失败路径保持现有伪装响应（HTTP 200 + `{code:401, message:"认证失效"}`）。
- **常驻 key 职责**（`internal/fileworker/beaconapi/common.go`）：明确 `windows` = Windows 全量载荷（`/getcode` 与 Windows 进程伪造按 key 取用），`stager` = stager 加载器产物本身；同步 `residentShellcode` 白名单注释。白名单内容与桶权限不变。
- **控制台**（`web-client/src/views/implant/index.vue`）：后门生成器在 stager 入口旁提示「stager 运行时会拉取 windows 常驻载荷，请先用同一监听器与文件节点生成 Windows Shellcode」；不改变接口与按钮行为。
- **测试**（新增 `internal/fileworker/beaconapi/getcode_test.go`）：覆盖正确 key、缺载荷、伪装 Host、非法 hex、大载荷不分块。
- **文档**：同步 `docs/rpc-spec.md` 与 `CLAUDE.md` 中 `/getcode` 的读取 key、响应约束与生成顺序。
- **不改**：proto、RPC 方法、控制面 API[6]、数据面 RAPI[7]、任务类型、token 传输位置、桶权限、Beacons 模板源码。

## Capabilities

### New Capabilities

（无）

### Modified Capabilities

- `beacon-protocol`: 新增「stager 拉取常驻 Windows 载荷」要求，明确 `/getcode` 读取 `shellcode/windows`、响应必须带 `Content-Length`、缺载荷保持伪装 401，`stager` key 不由 `/getcode` 提供。
- `trojan-builder`: 修改「stager 与 windows 载荷使用固定常驻对象 key」，明确两类 key 的职责与生成顺序（先生成 `windows`，再生成 stager）。
- `console-webui`: 新增「后门生成器提示 stager 载荷依赖顺序」要求。

## Impact

- **进程**：fileworker（`internal/fileworker/beaconapi/getcode.go`、`common.go`）；master 与 http_bind_worker 的业务逻辑不变（仅文档同步）。
- **协议面**：数据面固定路径 `/api/v1/getcode` 的读取对象与响应传输编码；不涉及控制面 API[6]、数据面 RAPI[7]、任务类型、token 位置与桶权限。
- **后门模板与 Beacons 源码**：无改动；C stager 仍使用固定路径与 `Host: 360.net` 伪装，不依赖 RAPI 数组。
- **前端**：`web-client/src/views/implant/index.vue` 增加一行提示。
- **文档/测试**：`docs/rpc-spec.md`、`CLAUDE.md`、新增 `internal/fileworker/beaconapi/getcode_test.go`。
- **数据与兼容性**：无数据库与 proto 变更；已有部署升级后需重新生成一次 Windows Shellcode（写入 `windows`）再生成 stager；缺少 `windows` 的部署在补充生成前 `/getcode` 返回伪装 401。
- **范围外**：shellcode 生成参数贯通、shellcode 产物列表/重复下载/删除、多监听器共用文件节点时的固定 key 隔离、stager 支持域名/IPv6 文件节点地址、Linux 加载器改用配置的 UPX 路径。
