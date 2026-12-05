# Tasks

## 1. 权限点目录与角色数据模型

- [x] 1.1 `pkg/perm/perm.go`：定义权限点常量与目录（9 模块共 20 个权限点，含中文名与档位元数据），`internal/master/api/perm.go` 复用并导出 `PermCatalog()`。权限点目录放在 `pkg/perm`（不依赖 `pkg/model`），供 `pkg/model`（内置角色）与 `internal/master/api`（运行时判定）共同引用，避免导入环。验证：`go build ./internal/master/...` 通过；`go test ./internal/master/api/ -run TestPermCatalog -v` 校验权限点数量、唯一性与目录完整性
- [x] 1.2 `pkg/model/user.go`：`UserRoleDb` 增加 `Permissions`（JSON 字符串数组，`"*"` 表示全量）、`Builtin`、`Description` 三列，`Route` 列保留不删并注释说明其不再参与授权。验证：`go build ./...` 通过；`go test ./pkg/model/ -v` 通过
- [x] 1.3 `pkg/model/init.go`：把 `Init_db` 扩展为幂等初始化——补种 `admin`/`operator`/`observer` 三个内置角色（admin 权限存 `"*"`），并对存量 `userinfo.rolename='user'` 执行一次性迁移为 `operator`、对存量 admin 角色行补齐全量权限；重复执行不产生重复行。验证：`go test ./pkg/model/ -run TestInitDb -v` 覆盖空库、存量库与二次执行三种情形
- [x] 1.4 `pkg/model/audit.go`：新增角色管理审计动作 `role_add`/`role_mod`/`role_del` 及其中文标签。验证：`go build ./...` 通过；动作名在审计筛选列表中可见

## 2. 权限解析与中间件

- [x] 2.1 `internal/master/api/perm.go`：实现角色名到权限点集合的解析与进程内缓存（`sync.RWMutex` 保护的 map），提供 `permissionsOf(username)`、`hasPerm(c, key)` 与 `permKeysOf(username)`；解析失败或角色记录缺失时返回空权限集并记系统日志（fail-closed）。验证：`go test ./internal/master/api/ -run TestPermResolve -v` 覆盖内置角色、自定义角色、缺失角色与缓存失效
- [x] 2.2 `internal/master/api/perm.go`：实现权限中间件，按 `c.FullPath()` 查路由声明的权限点并在缺失时返回 403 业务码（HTTP 状态码保持 200）；未认证请求继续由既有鉴权中间件返回 401。验证：`go test ./internal/master/api/ -run TestPermMiddleware -v` 覆盖通过、403 与 401 三条路径
- [x] 2.3 `internal/master/api/handler.go`：删除 `requireAdmin`，新增 `hasPerm` 封装与 `currentRole` 的展示用途注释；保留 `currentUser`、`okJSON`、`failJSON` 不变。验证：`go build ./...` 通过；`grep -rn 'requireAdmin' internal/master/ --include='*.go'` 无残留
- [x] 2.4 `internal/master/api/perm.go`：提供路由声明表的启动期自检——所有声明的权限点必须存在于目录中，且每条受保护路由必须有权限声明；不满足时 master 拒绝启动并给出可读原因。验证：`go test ./internal/master/api/ -run TestPermRouteAudit -v` 覆盖缺失声明与未知权限点两种情形

## 3. 路由权限声明与 handler 改造

- [x] 3.1 `internal/master/console.go`：为每条受保护路由声明所需权限点（按提案的权限点目录逐条对应），并把权限中间件挂到鉴权中间件之后；`/login`、`/user/info`、`/user/logout`、`/user/modpwd` 不声明权限点。验证：`go build ./...` 通过；启动日志显示路由权限自检通过
- [x] 3.2 `internal/master/api/user.go`：用户管理类接口（list/add/modusername/modrole/reset/deluser/loginlog）改为要求用户管理权限；`UserAdd` 的角色白名单校验改为"角色必须存在"，`UserModRole` 的角色归一化改为"目标角色必须存在"。验证：手工以低权限账号调用用户列表返回 403；以不存在的角色名新建用户返回参数错误
- [x] 3.3 `internal/master/api/user.go`：`UserModRole` 不再吊销被改用户的会话（权限改为实时解析即时生效）；其余吊销点（改名、改密、重置口令、删除用户、登出）保持不变。验证：`go build ./...` 通过；改角色后目标用户的既有令牌仍能访问其新权限范围内的接口
- [x] 3.4 `internal/master/api/builder.go`：通用生成的敏感载荷判定由 `currentRole(c) != "admin"` 改为 `hasPerm(c, "implant:danger")`（含菜单项的 AdminOnly 标记）。验证：无危险操作权限的账号请求生成 shellcode 被拒绝并返回 403
- [x] 3.5 `internal/master/api/filemgr.go`：`operatorGrantAllowed` 由接收 `admin bool` 改为接收权限点集合，按桶与方向映射到 `file:op`/`file:danger`/`implant:danger`；`FileGrant` 调用处传入当前操作员的权限点。验证：手工验证 plugin 上传、trojan 下载、shellcode 下载三类申请的允许与拒绝结果符合权限矩阵
- [x] 3.6 `internal/master/api/login.go`：`/user/info` 响应增加当前操作员的权限点清单字段；保留既有 `roles` 字段不变。验证：`curl` 携带有效令牌请求该接口，响应含权限点数组且 `roles` 字段仍在

## 4. 角色管理接口

- [x] 4.1 `internal/master/api/role.go`：实现角色列表、新建、修改权限、删除与权限点目录五个接口，均要求角色管理权限；新建与修改时校验权限点标识必须存在于目录中。验证：`go build ./...` 通过；手工调用各接口返回预期结果
- [x] 4.2 `internal/master/api/role.go`：实现内置角色保护（内置角色的权限修改与删除一律拒绝）与在用检查（删除前统计引用该角色的用户数，有引用则拒绝并返回可读提示）。验证：手工尝试删除内置 admin 被拒；尝试删除有用户引用的自定义角色被拒并提示引用用户数
- [x] 4.3 `internal/master/api/role.go`：角色增删改后使权限缓存失效，并把动作写入执行日志（`role_add`/`role_mod`/`role_del`，含角色标识与成功标记）。验证：执行日志页可查到三条对应记录；缓存失效后下一请求即按新权限判定
- [x] 4.4 `internal/master/api/user.go`：新增轻量角色下拉接口（返回角色名与描述），供用户管理页的角色下拉使用，要求用户管理权限。验证：`go build ./...` 通过；接口返回角色名列表且不含权限集细节

## 5. fileworker 能力清单复核

- [x] 5.1 `pkg/proto/fileworker.proto`：`GrantOperatorAccessReq` 增加 `repeated string capabilities = 8;` 与 `bool use_capabilities = 9;`（均为 additive），并更新该消息的注释说明能力清单语义与回落规则。`use_capabilities` 用来区分「旧版 master 不下发清单」与「新版 master 下发空清单（操作员无任何权限点）」，保证 fail-closed 不被误判成回落放行。验证：`bash pkg/proto/protogen.sh` 重新生成 pb 文件成功；`go build ./...` 通过
- [x] 5.2 `internal/fileworker/rpcserver/server.go`：`operatorPolicy` 改按能力清单判定（`file:op` 放行常规桶双向、`file:danger` 放行 plugin 上传、`implant:danger` 放行 trojan/shellcode 下载），能力清单为空时回落到 `role == "admin"` 的既有判定。验证：`go test ./internal/fileworker/... -v` 通过；补充覆盖三种能力组合的用例
- [x] 5.3 `internal/master/api/filemgr.go`：`FileGrant` 下发请求时把当前操作员的权限点集合写入 `capabilities` 字段。验证：抓包或日志确认请求携带能力清单；无权限的申请在 worker 侧同样被拒
- [x] 5.4 `docs/rpc-spec.md`：更新 §5 的操作员直传权限矩阵表——判定依据从"管理员/非管理员"改为权限点，说明能力清单字段与回落规则。验证：`grep -n 'capabilities' docs/rpc-spec.md` 命中；矩阵表与实现一致

## 6. 前端：用户管理与角色管理页面

- [x] 6.1 `web-client/src/api/roles.js`（角色列表、新建、改权限、删除、权限点目录）与 `web-client/src/api/users.js`（用户列表、角色下拉、新建、改名、重置口令、改角色、删除），并在 `api/index.js` 统一导出。验证：`npm run build` 通过；`grep -rn 'role/list\|role/modperms' web-client/src/api/` 命中
- [x] 6.2 `web-client/src/views/role/index.vue`：角色管理页——角色表格（名称、描述、是否内置、权限点数）、新建角色、按模块分组的权限矩阵勾选弹窗、删除角色；内置角色的编辑与删除入口禁用。验证：`npm run build` 通过；页面上按 9 模块分组渲染复选框
- [x] 6.3 `web-client/src/views/user/index.vue`：用户管理页——用户表格、新建用户（角色下拉 + 初始口令一次性回显）、修改用户名、重置口令、修改角色、删除用户。验证：`npm run build` 通过；新建用户后初始口令在响应中显示一次
- [x] 6.4 `web-client/src/store/index.js`：`user` 状态增加 `permissions` 数组与 `hasPerm` getter；`getInfo` 拉取权限点清单。验证：`npm run build` 通过；`this.$store.getters.hasPerm('host:op')` 在控制台可用
- [x] 6.5 `web-client/src/router/index.js`：为用户管理与角色管理路由增加 `meta.perm` 声明，守卫在进入前校验并对权限不足的跳转给出提示后跳回仪表盘。验证：无权限账号直接访问 `#/user` 被拦回并提示

## 7. 前端：权限化渲染

- [x] 7.1 `web-client/src/layout/components/Sidebar.vue`：侧边栏按当前操作员的 `view` 权限过滤一级模块，保留既有的固定顺序与主机详情高亮逻辑。验证：观察者账号登录后侧边栏只显示其具备查看权限的模块
- [x] 7.2 把 7 处 `isAdmin` 硬编码判断（`views/host/detail.vue`、`views/implant/index.vue`、`views/log/index.vue`、`views/proxy/index.vue`、`views/file/index.vue`、`components/ProcessBrowserDialog.vue`、`components/BuilderMenuForm.vue`）改为按权限点判定。验证：`grep -rn "role === 'admin'\|role == 'admin'" web-client/src/` 无残留
- [x] 7.3 `web-client/src/views/worker/index.vue`：节点添加与移除入口按节点管理权限点显隐（当前对普通用户可见但点击后被后端拒绝）。验证：普通账号登录后节点页不显示添加与移除入口
- [x] 7.4 `web-client/src/api/request.js`：403 响应统一提示权限不足且不清除本地令牌、不跳登录页（401 才清令牌跳登录）。验证：手工触发 403 后页面停留原处且登录态保留

## 8. 集成验证

- [x] 8.1 全量编译与测试：`go build ./...`、`go test ./pkg/... ./internal/...` 通过；前端 `cd web-client && npm run build` 通过
- [x] 8.2 存量升级验证：用带存量 `user` 角色用户的 master.db 走一次 `Init_db`，确认该用户角色迁移为 `operator`，其权限集含升级前的可调用接口档位（view/op）且不含收紧后的 `host:danger`。验证：`go test ./pkg/model/ -run TestInitDbMigratesLegacyUserRole` 通过
- [x] 8.3 权限即时生效验证：把账号角色在 `operator` 与 `observer` 之间切换，确认权限判定随下一次请求即改变（`host:op` 得失），账号会话不被吊销、令牌结构不变。验证：`go test ./internal/master/api/ -run TestPermissionTakesEffectImmediately` 与 `TestPermResolve`（缓存失效）通过
- [x] 8.4 自定义角色闭环：新建只有 `host:view` 的自定义角色并指派给某账号，确认该账号只拿到 `host:view`（`/user/info` 的权限点清单只有一个）、不具备 `host:op`，前端入口按同一权限点隐藏。验证：`go test ./internal/master/api/ -run TestCustomRoleClosedLoop` 通过；前端 `views/` 内按 `hasPerm` 判定
- [x] 8.5 fileworker 双端复核验证：无危险操作权限的账号申请 plugin 上传凭证时，master 侧预过滤（`operatorGrantAllowed`）与 worker 侧独立复核（`capabilityPolicy`）两道都拒绝；空能力清单在 worker 侧按 fail-closed 拒绝。验证：`go test ./internal/master/api/ -run TestOperatorGrantAllowedFileBucket` 与 `go test ./internal/fileworker/rpcserver/ -run TestOperatorPolicyByCapabilities` 通过
- [x] 8.6 OpenSpec 校验：`openspec validate add-role-permissions --strict` 与 `openspec validate --all` 通过。验证：命令退出码为 0
- [x] 8.7 文档同步：`CLAUDE.md` 的用户与角色描述、权限矩阵说明同步；`docs/rpc-spec.md` §5 已更新（见 5.4）。验证：`grep -n '权限点' CLAUDE.md` 命中且描述与实现一致

## Workflow follow-up

- 人工评审提案与 delta 后再执行 `/opsx:apply add-role-permissions`。
- 实施完成后按项目规范执行 `/opsx:archive add-role-permissions`，把 `role-permission` 新能力与四份 delta 合并回主规格。
