# Proposal

## Why

代理管理页把「目标模式 × 出口方式 × 传输方式」的完整矩阵、监听器/主机二级选择、画布式编排与凭据换票细节一次性摊给操作员：最常见的两个诉求（经某台已控主机进内网、把内网某个服务映射出来）要穿过七个以上术语化决策；固定目标转发创建后只拿到一句带占位符的换票说明，页面既不显示转发 ID 与隧道路由，也没有连通性测试，操作员实际上无法自己完成「连上去」这一步；「等待后门」等状态没有解释与下一步。

不改的后果：新操作员第一次用代理功能必须靠口头传授，误建、建成不会用、卡在等待态反复猜原因；支持成本落在平台维护者身上，而 master 与代理节点已有的能力（转发目标探测、主机能力门控、端口探测、任务日志）没有在控制台被用起来。

## What Changes

- **控制台前端**（`web-client/src/views/proxy/index.vue`、`ProxyTopPanel.vue`、`ProxyTopGraph.vue`、`web-client/src/components/ProxyLinkDialog.vue`、`web-client/src/api/proxy.js`、`web-client/src/api/normalize.js`、`web-client/src/views/host/detail.vue`）：
  - 「新建转发」弹窗改为场景化入口：进入主机内网（SOCKS5）、访问指定服务（固定端口转发）、代理节点直出、多节点级联；主机改为「全部在线主机按监听器分组」的一次选择，并按主机能力与内网叶子状态做前置提示；端口自动推荐与失焦校验保留，高级项折叠。
  - 新增「连接方式」面板（创建成功后自动展示，并作为行操作）：访问地址、凭据、按场景给出填好真实值的可复制命令，并说明票据的有效期、单次使用与同源 IP 约束。
  - 列表支持「全部代理节点」聚合与节点筛选，列收敛，状态带白话解释与下一步，行操作收敛为「连接方式 / 测试连通 / 更多」，页面可见时静默自动刷新，空状态按「无代理节点 / 无转发 / 筛选无结果」分别引导。
  - 新增状态诊断：前端只读组合既有接口（主机在线与能力、主机任务日志最近一条 0xB5、转发的最近错误与连接时间、代理节点在线），给出「为什么还在等待主机接入」的结论与建议动作。
  - 「代理 TOP」页签改为「拓扑编排」：左侧操作面板（选代理节点 → 勾选主机 → 可选连通性验证 → 开始建立），右侧画布作为拓扑看板，拖线与删除保留为高级编辑；术语白话化。「互联通道」更名「节点级联」并收进高级入口。
  - 主机详情新增「建立代理」入口，跳转代理管理页并预选该主机。
- **master**（`internal/master/console.go`、`internal/master/api/proxy.go`、`internal/master/api/proxy_clientkey.go`）：
  - 注册控制台路由 `POST /api/v1/c2/proxy/probe`（权限点 `proxy:view`，handler `ProxyForwardProbe` 已存在、此前只被 MCP 工具内部调用），使「测试连通」可用。
  - 创建响应与凭据展示响应新增不含凭据的换票地址 `client_key_auth_url`（由节点 `public_addr` 与 `route_path` 组成），前端不再自行拼装数据面地址。
- **proxy_worker**（阶段 B，评审时可整体砍掉，不影响阶段 A）：
  - `internal/proxyworker/forward/probe.go` 的 `ProbeForwardTarget` 扩展到 `mode=port` 的固定目标转发（节点自签票据连本机监听口，以数据通道配对成功或失败为结果），使「测试连通」对所有转发类型可用。
- **不涉及**：控制面与数据面线上协议、0xB5 任务类型/内容/段位、路由下标、token 传输位置、桶权限、`sdk/proto`、后门模板（Beacons 源码）、权限点目录（仍为 23 个）、MCP 工具目录（`proxy.forward.probe` 已存在，不新增）。票据的单次使用与 60 秒有效期、客户端凭据的铸发与展示口径均不变。

## Capabilities

### New Capabilities

无。本次变更全部落在既有能力的行为增量上。

### Modified Capabilities

- `console-webui`：修改「控制台提供代理管理模块」「控制台提供代理 TOP 只读画布与 3D 视觉」「控制台代理 TOP 提供拖拽编排与执行控制」三条要求（页签命名、场景化新建、跨监听器主机选择、聚合列表与列收敛、行操作、连接方式面板、诊断、编排操作面板、空状态）；新增「代理管理提供连接方式与连通性测试」「代理管理提供状态解释与诊断」「主机详情提供建立代理入口」三条要求。
- `proxy-forward`：新增「master 提供转发连通性探测接口与换票地址」要求（控制台 `POST /c2/proxy/probe` 的权限、只读不审计、失败口径；创建与凭据展示响应携带不含凭据的 `client_key_auth_url`）；另把列表状态标签的措辞同步为「等待主机接入」（措辞订正，行为不变）。
- `proxy-top`：页签与按钮改名后，Purpose 与场景里的操作员动作措辞同步为「拓扑编排」「开始建立」「撤销本次改动」（措辞订正，行为不变）。
- `rpc-contract`（阶段 B）：`ProbeForwardTarget` 由「仅 SOCKS5 转发」扩展为「SOCKS5 转发与固定目标转发」，原「非 SOCKS5 转发被拒绝」场景随之替换。

## Impact

- **前端**：`web-client/src/views/proxy/` 三个组件、`web-client/src/components/ProxyLinkDialog.vue`、`web-client/src/api/{proxy,normalize}.js`、`web-client/src/views/host/detail.vue`；既有单测 `web-client/src/views/proxy/__tests__/*` 需同步改写，门禁为 `npm run lint && npm run test`（涉及路由与表单交互再跑 `npm run test:e2e`）。
- **master**：`internal/master/console.go` 新增一条 `permPost` 受保护路由（`/c2/proxy/probe`），`AuditPermRoutes` 启动自检与 `internal/master/console_auth_test.go` 的回归口径不变；`CLAUDE.md` 中「126 条 `permPost` 受保护路由」与代理管理页描述、`docs/mcp-tools.md` 的路由 → 工具映射需同步。
- **proxy_worker 与 SDK 规范**（仅阶段 B）：`internal/proxyworker/forward/{probe,manager,data}.go`；方法语义变化须同步 `sdk/spec/` 中 ProxyWorkerService 的方法规范、`sdk/CHANGELOG.md`、`docs/rpc-spec.md` 与 `sdk/docs/rpc-spec.md`；`sdk/proto` 与 `sdk/spec/rpc-manifest.json` 不变，`cd sdk && make check` 与 `workercheck` 须保持通过。
- **兼容性与部署**：阶段 A 不需要升级 proxy_worker 或重新编译后门；阶段 B 需升级 proxy_worker 才支持固定目标转发探测，旧节点仍回「不是 SOCKS5 转发」的可读原因，前端按「节点未升级」降级展示，不阻断其它操作。
- **安全口径**：字节流仍不经 master；外部客户端凭据仍只在创建响应与一次性展示接口出现，列表、图数据、日志与审批记录均不含凭据；换票地址不含凭据本体；诊断与探测均为只读查询，不写执行日志。
