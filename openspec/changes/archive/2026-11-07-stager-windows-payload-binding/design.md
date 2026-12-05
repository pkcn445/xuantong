# Design

## Context

`/api/v1/getcode` 是 fileworker 数据面上的固定免凭证路径，C stager 以 `Host: 360.net` 伪装请求它，并把响应头之后的全部内容当作 hex 解析。当前文件节点同时常驻两个 shellcode key：`windows`（`/c2/shellcode` 生成的全量载荷，进程伪造也按它拉取）与 `stager`（`/c2/stagershellcode` 生成的加载器本身）。

Gin 的 `c.JSON` 不设置 `Content-Length`，Go `net/http` 对超过 2048 字节的响应启用 chunked，而 C stager 不理解分块帧。约束是本变更不改 proto、路由下标、任务类型、token 位置、桶权限与 Beacons/C 模板源码。

## Goals / Non-Goals

**Goals:**

- 让 `/getcode` 返回 `shellcode/windows`，并保证任意大小的载荷都以定长响应交付。
- 让 `windows` / `stager` 两个常驻 key 的职责在注释、文档与测试中固定下来。
- 用控制台提示覆盖「先生成 windows、再生成 stager」的操作顺序。

**Non-Goals:**

- shellcode 生成参数（arch/UPX/garble/HTTP 数据面）贯通。
- shellcode 产物列表、重复下载、删除与元数据表。
- 多监听器共用同一文件节点时的固定 key 命名空间隔离。
- stager 支持域名/IPv6 文件节点地址、TLS 数据面。
- Linux 加载器改用配置的 UPX 路径、清理重复 `build.sh`。
- `buildMu` 未用 `defer` 释放等相邻健壮性问题。

## Decisions

### 复用 `windows` 常驻 key，而不是新增 `payload` key

`windows` 已经承载 `/c2/shellcode` 生成的全量 Windows 载荷，并被 Windows 进程伪造按 key 拉取；让 `/getcode` 复用它不需要扩展 `residentShellcode` 白名单、不增加第二份数十 MB 的对象，也不需要新的生成步骤。

备选：新增独立 `payload` key——职责更清晰，但要同步扩展文件节点白名单与规范，并让每次生成多写一份载荷，超出本轮范围；生成 stager 时自动预生成 windows 载荷——少一次操作，但会静默覆盖操作员已有的 windows 载荷且单次生成更慢，也改变现有接口的耗时语义。

### 用显式 `Content-Length` 解决分块，而不是改 C stager 解析分块

已编译并投放在外的 stager 无法随服务端升级，改 C 源码只能影响新生成的 stager；让服务端保证 identity 编码可以同时修复新旧 stager。实现上先把 `{code,message,data}` 一次性 marshal 成字节，再显式设置 `Content-Length` 并用 Gin 的 `c.Data` 写出，避免 `c.JSON` 直接写大响应触发 chunked。

备选：C stager 解析 chunked——需要改 C 模板且旧 stager 不受益；强制 HTTP/1.0 或改成裸 hex 响应——会改变响应形状且偏离旧协议。均不采用。

### 保留伪装行为，缺载荷不回退

`windows` 缺失或内容不是偶数长度 hex 时，继续保持 HTTP 200 + `{code:401, message:"认证失效"}`，不回退读取 `stager`。这样既维持原有的伪装语义，也避免把「加载器拉取加载器」的错误路径重新引入。

### 生成顺序由操作流程与 UI 提示保证，不在后端硬依赖

系统允许先生成 stager（写入 `stager` key），因为 stager 可以在稍后 windows 载荷就绪时再运行；后端若在生成 stager 时强制要求 `windows` 已存在，会新增跨节点依赖并破坏「预先生成 stager」的合理用法。控制台在 stager 入口旁提示先生成 Windows Shellcode，后端只在 `/getcode` 运行时按 `windows` 是否存在返回载荷或伪装 401。

## Risks / Trade-offs

- 已有部署可能只生成过 stager、从未生成 windows → 升级后 `/getcode` 返回 401。Mitigation：文档与 UI 提示操作顺序，fileworker 日志记录「stager 载荷（windows）尚未就绪」。
- 多个监听器共用同一文件节点时仍会互相覆盖 `windows` / `stager`。Mitigation：本轮在文档中明确「一个文件节点对应一份常驻载荷」，按监听器隔离 key 另开提案。
- `Content-Length` 与实际写出字节不一致会导致响应截断或挂起。Mitigation：把 marshal 与写响应收敛到单个 helper，并用超过分块阈值的大载荷测试守护。
- 服务端仍需把整个对象读入内存再返回。这是既有行为，`Content-Length` 不改变内存占用；大载荷的内存优化不在本轮范围。
- 回滚到旧 fileworker 会恢复「/getcode 读取 stager」的错误行为，因此回滚只应作为短期处置，并需同时停止使用 stager 投递链路；无数据库或对象迁移需要撤销。

## Migration Plan

1. 部署带修复的 fileworker，无需数据库或 proto 迁移。
2. 操作员先重新生成一次 Windows Shellcode（覆盖 `windows`），再生成或复用 stager。
3. 验证 `/getcode` 返回 windows 内容且响应头无 `Transfer-Encoding: chunked`。
4. 回滚仅回退二进制，不涉及数据迁移；回滚后不得继续依赖 stager 链路。
