# Tasks

## 1. 旧系统构建通道

- [x] 1.1 `localcfg.Builder` 增加 `go_legacy`、`legacy_windows`，并在 `server.go` 装配到 Builder
      验证：`go test ./internal/httpworker/localcfg/`
- [x] 1.2 `builder.Options` 增加 `LegacyWin`，`compile()` 按「显式选择 > 节点默认」选择工具链
      验证：`go test ./internal/httpworker/builder/`
- [x] 1.3 旧工具链下忽略 garble，并显式设置 `GOTOOLCHAIN=local`
      验证：生成请求同时带 `legacy_windows` 与 `garble`，产物正常且未走 garble
- [x] 1.4 `checkLegacyPE()` 在编译后、UPX 前校验子系统版本 ≤ 6.1，超限删除产物并报错
      验证：把 `go_legacy` 指向 1.27 时生成失败（见 verification.md）
- [x] 1.5 菜单新增 `legacy_windows` 选项与置灰原因，默认选中跟随节点配置
      验证：`GET /c2/builder/menu`（windows/amd64）返回 enabled=true、default_selected=true
- [x] 1.6 `compileOptionValues` 对未勾选不写 `no`（继承节点默认）
      验证：请求只带 nocgo+upx 时仍产出 6.1 子系统（2.42 MB）

## 2. 老系统运行时缺陷（横向可用性前置）

- [x] 2.1 命名管道中继改用显式 overlapped 读写（`core/pipe_windows.go`），两棵 Windows 树同步
      验证：跨主机 psexec 双向接入，叶子以 SYSTEM 执行命令
- [x] 2.2 `0xA1` 命令改用 `SysProcAttr.CmdLine` 原样传递并 `CombinedOutput` 收 stderr
      验证：`echo "hello world"`、`findstr "S-1-5-32-544"`、失败命令带 stderr
- [x] 2.3 服务名 1072 冲突时随机后缀重试，清理逻辑用实际服务名
      验证：连续投递不再卡在「marked for deletion」

## 3. 握手拒绝诊断

- [x] 3.1 `httplisten` 增加拒绝记录环形缓冲与 `rejectHandshake()`，覆盖全部握手拒绝分支
      验证：`go test ./internal/httpworker/httplisten/`
- [x] 3.2 时间戳越界记录偏差秒数并写可读日志
      验证：目标机时钟调慢 10 分钟后系统日志出现「目标机比监听器慢 601 秒」
- [x] 3.3 `GetStatus.detail_json` 增加 `handshake_rejects`（最近 10 条，无则不出现）
      验证：探活接口返回 2 条 stale handshake 记录
- [x] 3.4 新增单测：时钟偏移被记录、环形缓冲容量与顺序
      验证：`go test -run 'TestStaleHandshakeRecorded|TestRejectRingKeepsNewest'`

## 4. 回归与文档

- [x] 4.1 `go test ./internal/httpworker/{builder,rpcserver,localcfg,httplisten}`
- [x] 4.2 实机回归：两台老系统上线、BOF 矩阵、双向横向、命令引号
- [x] 4.3 更新 `docs/rpc-spec.md`：`GetStatus.detail_json` 的 `handshake_rejects` 字段
- [x] 4.4 归档提案并同步能力规格
