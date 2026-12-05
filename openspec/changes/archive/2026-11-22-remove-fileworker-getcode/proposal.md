# Proposal

## Why

文件节点数据面上有一条固定路径 `GET /api/v1/getcode`，不做任何鉴权——唯一的"认证"是检查请求头 `Host` 是否为 `360.net`，而该头由请求方自己填。它把 `shellcode` 分区的常驻 key `windows`（整份 Windows 全量载荷）以 JSON hex 原样返回。这条路径挂在数据面 `:27003`，而数据面按设计必须对目标机可达（compose 里发布到公网）。

该载荷是完整的植入端：编译期把监听器的 RSA 公钥、`BEACON_SALT`、`PAYLOAD_SALT` 与 `PAYLOAD_KEY` 明文写进后门配置（`genConfigHTTP` → 模板 `config/conf.go`）。控制面的载荷证明是 `HMAC-SHA256(PAYLOAD_KEY, "vb2-payload"‖ts‖nonce‖beacon_id‖session_key)`，其中 `ts/nonce/session_key/beacon_id` 全部由客户端自选。拿到载荷的一方可以自选这四个量算出合法证明，再用载荷里的公钥把会话密钥加密，监听器侧除证明与绑定外没有别的判据。绑定策略缺省为 `loose`（同一载荷标识可对应多个主机标识，只记日志不拒绝），因此可以无限注入假主机；如果能枚举某台真机的 hostname/user/MAC，还能用 `BEACON_SALT` 复算它的 `beacon_id`，顶替真机身份接管任务与回显。

不修的话，等同于把"任何人不带凭据就能读的固定 URL"变成"任何人都能伪造的合法控制面客户端"。仅靠改口令或换路由前缀无法消除：固定路径不参与路由随机化。

## What Changes

- **fileworker 数据面**（`internal/fileworker/server.go`）：删除 `GET /api/v1/getcode` 路由。数据面只保留 `routes[7]` 里的随机路由（含 RAPI[5] stage 分段拉取）。`internal/fileworker/beaconapi/getcode.go` 与其测试一并删除；`ResidentPayloadKey` 常量迁到 `common.go`。
- **C stager**（`internal/httpworker/builder/beacons/http/ShellCode/C/shellcode.c`）：删除 `LEGACY_PATH`、legacy 下载函数与 `main` 里的回退分支。stager 只经文件节点 RAPI[5] 分段拉取；拉不到合法分片即失败退出（原本就没有第二条通道可退）。
- **测试**：`internal/httpworker/builder/stager_test.go` 改为断言 stager 源码不含任何固定拉取路径；新增 `internal/fileworker/server_test.go` 守护数据面路由表（不得出现 `/api/v1/getcode`，且 stage 路由仍在）。
- **文档**：同步 `docs/rpc-spec.md`、`sdk/docs/rpc-spec.md`、`CLAUDE.md` 中 `/getcode` 的表述。
- **不改**：`sdk/proto`、RPC 方法、控制面 API[6]、数据面 RAPI[7] 下标、任务类型、桶权限；`shellcode/windows` 常驻 key 的生成与推送链路（监听器仍凭一次性推送凭据写入）。

## Capabilities

### Modified Capabilities

- `beacon-protocol`: 删除「固定免凭据 `/api/v1/getcode` 下发常驻载荷」要求，改为「数据面 MUST NOT 暴露任何固定路径的载荷入口，stager MUST 只走 RAPI[5]」。
- `trojan-builder`: `windows` 常驻 key 只供 RAPI[5] 分段拉取取用；stager 生成不再承诺固定路径回退。
- `http-beacon-profile`: C stager 的拉取路径收敛为「仅 RAPI[5]」。

## Impact

- **进程**：fileworker（数据面路由与 handler）、http_bind_worker（C stager 模板编译）。
- **协议面**：删除数据面固定路径 `/api/v1/getcode`（破坏性）；RAPI[5] 的请求/响应语义不变。
- **后门模板与 Beacons 源码**：`ShellCode/C/shellcode.c` 删除 legacy 通道；四棵 Go 模板树、控制面 API[6] 与 RAPI[7] 数组形状不变。
- **兼容性**：已投放的旧 stager 在文件节点 RAPI[5] 正常时不受影响。若目标文件节点未挂载 RAPI[5]（旧节点或路由错配），旧 stager 原本靠 `/getcode` 兜底，升级后会失败退出——这是被删除的攻击面本身，必须接受；文件节点与监听器应同批升级。
- **数据**：无数据库迁移，无 proto 变更；`shellcode/windows` 对象内容不变。
- **范围外**：`payload_bind` 缺省策略（loose/strict）、RAPI[5] 的凭据化改造、载荷内密钥材料的派生方式（载荷自身要完成握手就必须携带这些材料，属于产品设计层面的后续议题）。
