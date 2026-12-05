# console-webui 增量规格

## MODIFIED Requirements

### Requirement: 控制台构建与静态托管约束

控制台 MUST 使用 hash 路由与相对资源路径，使构建产物可在 master 的 `/<console_path>/` 子路径下直接访问；构建命令 MUST 产出包含 `index.html` 的 dist 目录；控制台前端资源 MUST 由编译期内嵌（`go:embed`）打进 master 二进制，master MUST NOT 再从磁盘目录读取前端产物；构建脚本 MUST 把前端产物同步进内嵌目录，编译 master 前内嵌目录 MUST 存在 `index.html`，否则构建 MUST 失败；内嵌资源缺失时 master MUST 在启动日志中告警，并在控制台路径返回可读的提示页（HTTP 503，写明原因与补救命令），MUST NOT 让控制台退化为无提示的 404 或伪装页。开发服务器 MUST 把 `/api/v1` 与 `/mcp` 代理到 master；构建工具链 MUST 运行在 Node 18 及以上版本，并使用 Vue 3 对应的构建插件。

#### Scenario: 部署到子路径

- **WHEN** master 以 `/<console_path>/` 提供静态资源且浏览器打开该地址
- **THEN** 前端资源按相对路径加载成功，hash 路由可直接进入各业务页

#### Scenario: 本地开发

- **WHEN** 开发者启动前端开发服务器
- **THEN** 前端的 `/api/v1` 与 `/mcp` 请求被代理到本机 master，无需额外跨域配置

#### Scenario: 生产构建

- **WHEN** 执行前端生产构建
- **THEN** dist 目录生成 `index.html` 与静态资源，供构建脚本同步进内嵌目录并由 `go:embed` 打进 master 二进制

#### Scenario: 前端资源未内嵌

- **WHEN** master 二进制里没有内嵌前端产物（编译前未构建前端）
- **THEN** 启动日志 MUST 告警说明控制台将显示提示页并给出补救命令
- **AND** 控制台路径 MUST 返回 HTTP 503 提示页，MUST NOT 返回伪装页或无提示的 404

#### Scenario: 换资源来源不改控制台行为

- **WHEN** 控制台静态资源从磁盘目录改为内嵌文件系统
- **THEN** 首页、目录跳转、静态资源、缺失资源在同一组 URL 上的状态码、缓存头与响应体 MUST 与改前一致
