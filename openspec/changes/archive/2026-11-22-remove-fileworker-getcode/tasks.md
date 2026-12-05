# Tasks

## 1. 删除 fileworker 固定路径端点

- [x] 1.1 `internal/fileworker/server.go`：删除 `v1.GET("/getcode", h.GetCode)`，把路由装配抽成 `newBeaconRouter`（行为不变），注释说明数据面只挂随机路由。验证：`go build ./internal/fileworker/...` 通过。
- [x] 1.2 删除 `internal/fileworker/beaconapi/getcode.go` 与 `getcode_test.go`；`ResidentPayloadKey` 常量迁到 `common.go`，`stage.go` / `stage_test.go` 继续编译。验证：`go test ./internal/fileworker/beaconapi/` 通过，且 `grep -rn "GetCode" internal/` 无残留。
- [x] 1.3 新增 `internal/fileworker/server_test.go`：断言路由表不含 `/api/v1/getcode`，且 stage 路由与 curl 上传端点仍在。验证：`go test ./internal/fileworker/ -run TestDataPlane -v` 通过。

## 2. 收敛 C stager 拉取通道

- [x] 2.1 `internal/httpworker/builder/beacons/http/ShellCode/C/shellcode.c`：删除 `LEGACY_PATH`、`LEGACY_RESP_MAX`、`hex_to_bin`/`extract_data_field`/`legacy_download`，`http_get` 只走 stage 查询串，`main` 拉取失败直接退出。验证：`grep -n "getcode\|LEGACY_PATH" 该文件` 无匹配；VM 上用 `x86_64-w64-mingw32-gcc` 交叉编译通过。
- [x] 2.2 `internal/httpworker/builder/stager_test.go`：改为断言源码含 stage 协议关键字且不含固定拉取路径。验证：`go test ./internal/httpworker/builder/ -run TestStager -v` 通过。

## 3. 文档同步

- [x] 3.1 `docs/rpc-spec.md` §4.5 / §4.7 / §5.1：删除「旧 stager 走 `/getcode`，RAPI[5] 不可用时回退」的表述，改为「固定免凭据端点不存在，stager 只走 RAPI[5]，拉取失败即退出」。验证：`grep -n "getcode" docs/rpc-spec.md` 只剩「已删除」的说明。
- [x] 3.2 `sdk/docs/rpc-spec.md` 同步同样三处。验证：`grep -n "getcode" sdk/docs/rpc-spec.md`。
- [x] 3.3 `CLAUDE.md`：常驻 key 职责与 stager 段落同步。验证：`grep -n "getcode" CLAUDE.md`。

## 4. 重建与部署验证

- [x] 4.1 在测试 VM（192.168.178.155）的 `/opt/xt-build` 同步改动，重建六个节点二进制。验证：`go build` 六个节点全部成功、`fileworker`/`builder` 测试通过。
- [x] 4.2 用 `/root/xt-deploy.sh` 就地升级 `/APP/xuantong` 并重启。验证：六个进程与全部端口正常。
- [x] 4.3 从外部主机请求 `GET /api/v1/getcode`（含 `Host: 360.net`）。验证：返回 5295 字节伪装拦截页，不再是 16 MiB 载荷 JSON。
- [x] 4.4 用文件节点 RAPI[5] 路由分段拉取 `shellcode/windows`。验证：16 个分片总计 8,059,472 字节，CRC32 与 `X-Stage-CRC32` 及对象一致（文件节点仍承担载荷下发）。
- [x] 4.5 在监听器节点生成一次 `stager`。验证：生成成功（C 源码经 mingw 编译）、产物落到 `shellcode/stager` 与 `trojan` 分区；解包产物只含 RAPI[5] 路由，不含 `getcode`。
- [x] 4.6 删除后的路由表自检：文件节点启动日志中 `/api/v1/getcode` 已不再注册。验证：`awk` 取最后一次启动块，只剩 7 条随机路由与 curl 上传端点。
