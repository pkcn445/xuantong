# Proposal

## Why

**老系统仍在役，但平台默认构建产不出能跑的后门。** Go 1.21 起链接器把 PE
`MajorSubsystemVersion` 钉到 10.0，Windows 7（6.1）/Server 2008R2/2012（6.3）
的加载器直接拒绝（"不是有效的 Win32 应用程序"）。实测：默认构建的载荷在两台
老系统上 `Start-Process` 立即失败，而生成页没有任何提示——操作员只会看到
「生成成功」，然后在目标机上怀疑人生。横向叶子与父级共用同一套构建，叶子不会
自动降级，于是「投递成功、接入失败」。

**握手失败没有可读原因。** 目标机时钟漂移会让握手在时间戳校验处被拒，
后门只会静默重试，节点也不写日志、探活详情里什么都没有。实测中一台 Server 2012
离线近十分钟，唯一线索是「节点在线、主机不上线」；把目标机时间校正后立刻恢复。
这类问题在虚拟机批量克隆/挂起恢复的场景里非常常见，但没有可观测性就只能靠猜。

不做这件事的后果：老系统目标需要人工替换编译工具链（改配置、装 Go、重启节点），
且横向必须两边都改；时钟/证明类握手失败仍然无法自证，排障成本全部落在操作员身上。

## What Changes

- **旧系统构建通道**：构建器新增 `builder.go_legacy`（旧版 Go 路径）与
  `builder.legacy_windows`（Windows 载荷默认走旧工具链）；生成页新增编译选项
  `legacy_windows`（"兼容 Win7/2008R2/2012"），未配置旧工具链时置灰并说明原因。
- **叶子跟随父级策略**：`legacy_windows=true` 时后门与横向叶子都走旧工具链；
  横向叶子没有逐次选项，必须继承节点默认值。
- **语义约定**：编译选项未勾选 = 按节点默认（不写 `no`），只有显式勾选才强制开启；
  旧工具链下忽略 garble（garble 绑定当前工具链，混用会失败）。
- **兜底校验**：产物 PE 子系统 > 6.1 时编译直接失败并提示检查 `go_legacy`，
  不产出「生成成功但跑不起来」的载荷。
- **握手拒绝诊断**：控制面记录最近 20 次被拒握手（原因、来源 IP、主机标识、
  偏差秒数、可读说明），写节点系统日志；`GetStatus.detail_json` 增加
  `handshake_rejects`（最近 10 条，新的在前），探活即可看到。
- 同步 `docs/rpc-spec.md`（detail_json 新增字段）与 `docs/plugin.md` 无需改动。

## Capabilities

### Added Capabilities

（无新增能力）

### Modified Capabilities

- `trojan-builder`：编译工具链选择、旧系统产物校验。
- `builder-menu`：编译选项新增旧系统兼容项及其可用性规则。
- `beacon-protocol`：握手拒绝的可读诊断与上报。

## Impact

**受影响进程**：只有 http_bind_worker（`internal/httpworker/builder`、
`rpcserver`、`httplisten`）与两棵 Windows 模板树（`beacons/http/Windows`、
`beacons/http/ShellCode/Windows`）。master 与前端不改代码：编译选项本来就走
「菜单键」通用契约，`detail_json` 是自由结构。

**协议面**：**不涉及** RPC 方法、`sdk/proto`、路由下标、任务类型码与 Beacons
控制面协议；`http/v1` 规范标识与能力清单不变。旧 master/旧前端可正常使用新节点
（只是看不到新增编译选项与拒绝详情）。

**兼容性**：`legacy_windows` 未配置时行为与现状完全一致；握手窗口、载荷证明、
绑定策略的判定逻辑不变，只增加留痕。

**受影响文件**：

- `internal/httpworker/builder/builder.go`（工具链选择、PE 校验）
- `internal/httpworker/localcfg/localcfg.go`、`internal/httpworker/server.go`（配置）
- `internal/httpworker/rpcserver/menu.go`、`payload.go`（菜单与选项透传）
- `internal/httpworker/httplisten/{v2.go,codec.go,rejects.go}`（拒绝诊断）
- `internal/httpworker/rpcserver/server.go`（detail_json）
- `internal/httpworker/builder/beacons/http/{Windows,ShellCode/Windows}/core/*`（管道/命令/服务名）
