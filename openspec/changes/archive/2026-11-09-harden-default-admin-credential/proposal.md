# 提案：默认管理员凭据加固

## Why

控制台的管理员账号在每次全新部署时都以同一个公开口令创建（`admin` / `12306.com`），这个口令写在 CLAUDE.md、README 与 build/README 里，属于任何拿到仓库或一份文档的人都知道的凭据。只要控制台端口可达，攻击者不需要任何漏洞就能直接登录：登录后可对全部受控主机下发命令、投递文件、生成并推送后门、读取执行日志，等于接管整个 C2。

上一轮加固（`harden-key-and-deployment-surface`）把默认密钥换成了随机生成，但明确把"默认管理员口令"列为 Non-Goal 留到单独变更处理——它会改动登录 UX 与运维流程，不能顺手塞进密钥提案里。现在补上这一条：初始口令不再是公开常量，取而代之的是一次性随机口令，并且已经用着公开口令的存量部署在升级后会被自动轮换。

不做的后果很直接：部署完成的那一刻，控制台就是公开的；而"部署完成到操作员想起来改口令"之间的每一个窗口都是一次完整接管。

## What Changes

- **BREAKING** 全新部署不再有可登录的固定默认口令：master 首次启动创建 `admin` 账号时，初始口令由 master 随机生成，写入一份仅授权用户可读的引导文件（权限 0600），启动输出只给文件路径，不给口令明文。
- **BREAKING** 存量部署中仍使用公开默认口令的账号（含 `admin` 与历史上被管理员重置成默认值的所有账号）在 master 启动时被替换为随机口令，新口令同样写入引导文件；旧口令立即失效。
- 管理员新建账号与重置他人口令时，不再把口令重置成公开默认值：改为随机生成并只在这次响应里一次性返回给管理员；管理员也可以显式指定口令（需通过强度校验）。
- 新增口令强度校验：过短、等于公开默认口令表、等于用户名的口令一律拒绝，拒绝时不改变已存储的口令，错误语义不回显口令内容。
- 新增命令行重置入口（`master --reset-admin-password`）与自助改密入口（已有 `POST /api/v1/user/modpwd`），重置与改密都立即吊销该账号已签发的会话；改密成功后删除引导文件里对应账号的条目。
- 控制台前端顶栏补一个"修改口令"入口（当前"个人信息/平台设置"都还是占位），让操作员能在浏览器里自助换掉引导口令。
- 文档同步：`CLAUDE.md`、`README.md`、`build/README.md`、`docs/deployment.md` 不再宣称存在可登录的默认口令，改为说明引导文件的取用方式。

不涉及控制面/数据面协议、路由下标、任务类型、token 传输位置与后门模板：**后门模板与 Beacons 源码零改动**，`pkg/proto/*.proto` 零改动。

## Capabilities

### New Capabilities

（无：初始口令的生成、交付与轮换都属于既有的操作员身份域，不另开能力。）

### Modified Capabilities

- `auth-session`: 修改"首次启动自动创建默认管理员账号"这条 requirement——账号仍然自动创建，但初始口令不再是公开常量，改为随机生成、经引导文件交付、存量默认口令启动时轮换；并新增初始口令交付/重置与口令强度校验两条 requirement。

## Impact

- **master 进程**：
  - `cmd/master/main.go`：新增 `--admin-password`、`--reset-admin-password` 参数与 `XT_ADMIN_PASSWORD` 环境变量入口；启动时打印引导文件路径与口令已轮换的提示（不含口令明文）。
  - `internal/master/server.go`：`Options` 增加配置路径（用于定位引导文件），启动流程里接入"创建管理员 / 轮换公开默认口令"的引导逻辑。
  - `internal/master/api/user.go`：`UserAdd` / `UserResetPwd` 改为随机初始口令（或管理员指定口令）并一次性返回；`UserModPwd` 接入口令强度校验并在改密后清理引导文件条目。
  - `pkg/model/init.go`：`Init_db` 拆分出"创建管理员账号"与"登记默认角色"两步，创建账号时接收口令参数。
  - 新增口令工具包（生成 / 强度校验 / 引导文件读写）：口令生成用 `crypto/rand`，引导文件用 0600 权限写盘。
- **数据与存储**：master.db 的 `userinfo` 表结构不变（口令仍以 AES 密文存储）；新增一个引导文件（默认与 master 配置同目录，容器里落在 master 数据卷）。
- **前端**：`web-client/src/layout/components/Navbar.vue` 增加"修改口令"下拉项与对话框，调用既有 `/api/v1/user/modpwd`。
- **文档**：CLAUDE.md、README.md、build/README.md、docs/deployment.md、docs/security-hardening.md。
- **不涉及**：后门模板树、Beacons 源码、`pkg/proto`、控制面路由下标、任务类型、文件桶权限。
