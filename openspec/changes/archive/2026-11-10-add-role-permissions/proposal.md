# Proposal

## Why

master 控制台的角色模型是写死的两个字符串。权限判断以 `requireAdmin`（`internal/master/api/handler.go:71`）的形式散布在 20 多处调用点上，语义只有"是管理员"和"是操作员"两档，任何介于两者之间的需求都表达不出来——比如"允许操作员下发命令但不允许注入 Shellcode""允许只读审计人员查看主机但不能碰文件"。要加这种角色只能继续加 `if` 分支。

更具体的问题有三个：

1. **粒度与实际风险不匹配**。`/c2/hostremove`（移除受控主机）、`/c2/createtrojan`（编译后门）、`/c2/modserverip`、`/c2/updateyunfunc`、`/c2/proxy/close` 这些会改变目标环境状态或产出攻击载荷的接口，目前只要求登录；而 `/c2/getalltrojan`（读取后门产物列表）反而要求 admin。权限分配既不严格也不成体系。
2. **后台缺管理入口**。后端的用户 CRUD 接口（`internal/master/api/user.go` 的 list/add/modusername/modrole/reset/deluser）全都在，但前端一个都没接——`web-client/src` 里搜不到 `user/list`、`user/add`、`modrole` 的任何调用。改角色、删用户只能直接打接口，前端的 `isAdmin` 判断（散布在 7 个组件里）也只是硬编码的 `role === 'admin'` 字符串比较。
3. **`userrole` 表是空壳**。表建了、有种子数据（`pkg/model/init.go` 写入 `admin`/`route="all"`），但全仓库没有任何代码读它的 `Route` 字段做授权，角色实际载体是 `userinfo.rolename` 里的字符串。表的存在会误导后续维护者以为有角色-权限模型。

不做的后果：多操作员协同的红队场景下，权限只能靠"给管理员"或"全给操作员"两个极端二选一，没法给一个新人只读观察、给一个高级操作员开放命令但屏蔽注入；任何越权风险只能靠人工核对，无法在控制台里收敛。

## What Changes

- **BREAKING（权限语义）** 引入权限点目录，权限点按"模块 × 档位"定义：`dashboard/worker/host/implant/file/proxy/log/user/role` 九个模块。业务模块分 `view`（查看）、`op`（操作）、`danger`（危险操作）三档，用户管理与角色管理是管理面、用单档 `manage`（`user:manage` / `role:manage`），全目录共 20 个权限点。控制台路由注册处声明所需权限点，越权请求返回 403 业务码。
- **BREAKING（角色模型）** 角色从硬编码的 `admin`/`user` 两值改为数据库驱动的自定义角色。预置三个内置角色：`admin`（全量，不可修改不可删除）、`operator`（等价于现"操作员"行为）、`observer`（仅全部查看档）。管理员可在控制台创建自定义角色并逐项勾选权限点。
- **BREAKING（数据迁移）** `userinfo.rolename` 的 `user` 值一次性迁移为 `operator`；`userrole` 表升级为真正的权限载体（新增 `permissions`/`builtin`/`description` 列），既有 `admin` 角色行补齐为全量权限。迁移幂等，重复启动不重复改写。
- **BREAKING（权限生效时机）** 权限变更即时生效，不再要求"下次登录"。角色调整后目标用户当前会话立刻按新权限判定；令牌结构不变，其内的角色字段退化为展示用途。
- 权限判定收敛为路由级声明 + 统一的权限中间件，删除 20 多处散落的 `requireAdmin` 判断；`fileworker` 侧的操作员直传复核由"判断角色是否为 admin"改为"按 master 下发的能力清单判定"。
- **BREAKING（越权语义）** 权限不足统一返回 HTTP 200 + 业务码 **403**（区别于未认证的 401）；现有 `requireAdmin` 返回的 400 统一改为 403。
- 新增角色管理接口（列表/新建/改权限/删除/权限点目录）与用户角色下拉接口；`/user/info` 响应增加当前用户的权限点清单。
- 新增前端「用户管理」与「角色管理」两个页面；侧边栏按权限过滤菜单；路由守卫按权限拦截；现有的 `isAdmin` 硬编码判断统一改为按权限点判定。
- 控制台 / 数据面 / 后门模板协议面不变：仅 `pkg/proto/fileworker.proto` 的 `GrantOperatorAccessReq` 增加两个 additive 字段（能力清单与启用标志），不改路由下标、任务类型、token 传输位置与 Beacons 源码。

## Capabilities

### New Capabilities

- `role-permission`: 权限点目录与角色模型——权限点的定义与路由声明、预置内置角色、自定义角色的增删改、权限解析与即时生效、越权语义、角色变更的审计落库、控制台按权限渲染。

### Modified Capabilities

- `auth-session`: "角色区分管理员与普通操作员且敏感接口限管理员"改为"角色由数据库定义并按权限点判定"，角色变更即时生效而非下次登录；令牌载荷结构与单会话语义不变。
- `console-webui`: 一级模块由七个增至九个（新增用户管理、角色管理），侧边栏与路由按权限过滤，操作入口按权限点显隐。
- `object-storage`: 操作员直传的分区权限矩阵由"管理员/非管理员"两档改为按权限点判定。
- `file-transfer`: 操作员直传的双端复核由角色判断改为能力清单复核；元数据删除的管理员限定改为权限点限定。

## Impact

- 进程：仅 master 的鉴权与角色域，以及 fileworker 的操作员直传复核（master 侧预过滤 + worker 侧天花板）。
- 代码：
  - 新增 `pkg/perm/perm.go`（权限点目录与内置角色定义；不依赖 `pkg/model`，供两层共用）、`internal/master/api/perm.go`（权限点常量别名、权限中间件、角色解析缓存）、`internal/master/api/role.go`（角色管理接口）。
  - 修改 `pkg/model/user.go`（`UserRoleDb` 增列）、`pkg/model/init.go`（内置角色种子与一次性迁移）、`pkg/model/audit.go`（新增角色审计动作）。
  - 修改 `internal/master/api/handler.go`（删除 `requireAdmin`，新增 `hasPerm`）、`internal/master/console.go`（注册角色路由与权限声明）。
  - 修改 `internal/master/api/user.go`（角色存在性校验取代硬编码白名单、角色变更不再吊销会话）、`internal/master/api/filemgr.go`（直传预过滤按权限点）、`internal/master/api/builder.go`（敏感载荷按权限点）、`internal/master/api/login.go`（`/user/info` 增返权限点清单）。
  - 修改 `internal/fileworker/rpcserver/server.go`（`operatorPolicy` 改按能力清单）。
- 协议面：`pkg/proto/fileworker.proto` 的 `GrantOperatorAccessReq` 增加 `repeated string capabilities` 与 `bool use_capabilities`（均为 additive，旧文件节点忽略即可；后者用来区分"旧版 master 不下发清单"与"清单为空即无权限"），**同步更新 `docs/rpc-spec.md` §5 的直传权限矩阵表**。本次不涉及路由下标、任务类型、token 传输位置与 Beacons 模板——控制面/数据面/后门协议面均不变。
- 前端：`web-client/src` 新增 `views/user/index.vue` 与 `views/role/index.vue`；修改 `router/index.js`、`layout/components/Sidebar.vue`、`store/index.js` 与 7 个使用 `isAdmin` 的组件。
- 数据：master.db 的 `userrole` 表新增三列，`userinfo.rolename` 的 `user` 值迁移为 `operator`。迁移幂等，无需人工干预；回滚时旧二进制仍能读取（旧代码只按 `rolename` 字符串比较，`operator` 会被当作非管理员处理，即降权而非提权）。
- 安全：权限不足时 fail-closed——角色记录缺失或权限点无法解析时按空权限集处理。内置 `admin` 角色不可删除、不可修改权限集，避免出现无人可管理系统本身的状态。
