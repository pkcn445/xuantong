# Verification

## 本地质量门禁

| 项目 | 命令 | 结果 |
|---|---|---|
| SDK 格式/静态检查/单测 | `cd sdk && make check` | 通过（gofmt、vet、全部包单测） |
| 主仓编译 | `go build ./...` | 通过 |
| 主仓相关单测 | `go test ./internal/master/api/ ./internal/fileworker/... -count=1` | 通过 |
| 前端 lint | `cd web-client && npm run lint` | 通过 |
| 前端单测 | `cd web-client && npm run test` | 229 个用例全部通过 |
| 前端生产构建 | `cd web-client && npm run build` | 通过（需把 `TEMP` 指到工作区，规避本机 esbuild 临时目录权限问题） |
| MCP 工具快照 | `UPDATE_SNAPSHOT=1 go test ./internal/master/api/ -run TestMcpToolsListSnapshot` | 已更新并复核通过 |

> Windows 上 `pkg/model` 的既有用例 `TestCheckpointTruncatesWAL` 在测试结束清理临时库时被文件锁阻塞（`TempDir RemoveAll cleanup`），与本次改动无关；跳过该用例后 `go test ./pkg/model/ -skip TestCheckpointTruncatesWAL` 通过。

## 测试平台部署

- 目标：`root@192.168.178.155`，部署目录 `/opt/xt-final/deploy/{master,fileworker}`。
- 因项目使用 `mattn/go-sqlite3`，部署二进制必须在目标机构建（`CGO_ENABLED=1`）；已在 VM 上用 `/opt/go1.27.4/bin/go` 从仓库源码构建并替换 master / fileworker，原有二进制备份为 `*.bak-cat-<时间戳>`。
- 启动后 `xuantong-master` 与 `xuantong-fileworker` 均为 `active`；master 日志出现「路由权限声明自检通过」。
- `plugin` 表自动补 `category` 列：存量 26 个插件全部按 `other` 展示，加工新包未报错。

## 端到端验证

1. **分类目录接口**：`POST /api/v1/c2/plugin/categories` 返回六个分类，顺序为权限提升、横向移动、凭据获取、权限维持、代理、其他，字段含 `id/label/en/mitre/description`。
2. **插件登记**：
   - 上传声明 `category=credential_access` 的 ELF 包 `hostinfo-cred` → 列表返回 `category=credential_access`、`category_label=凭据获取`、`arch=amd64`。
   - 上传声明 `category=credential_access` 的 BOF 包 `msgbox-cred` → 列表同样返回分类；26 个未声明分类的存量 BOF 全部返回 `other` / 其他。
3. **文件管理页**（Playwright 连接真实部署）：
   - 插件分区出现「分类」列，`msgbox-cred` / `hostinfo-cred` 显示「凭据获取」徽标，存量插件显示「其他」。
   - 分类筛选选择「凭据获取」后仅剩 2 条，标题计数为「共 2 项」，切回全部恢复 28 条。
4. **加载插件弹窗**（Playwright 将主机详情接口临时置为在线，仅用于 UI 验证）：
   - 分类栏计数为：全部 27、权限提升 0、横向移动 0、凭据获取 1、权限维持 0、代理 0、其他 26。
   - 点击「凭据获取」后清单只剩 `msgbox-cred`；选中后显示分类、`bof · x64 · go · 1 参数` 与参数表单；切换分类会清空不一致选择（单测覆盖）。
5. **MCP `plugin.list`**（临时开启 MCP 并创建测试 key，验证后已删除 key 并关闭服务）：
   - `category=credential_access` 只返回 1 条 `hostinfo-cred`，带 `category` / `category_label`。
   - `category=mystery` 返回可读错误并列出六个合法分类，不返回未过滤列表。
6. **作者侧严格校验**：未声明 `category` 的源码目录执行 `pluginbuild build` 退出码 1，提示六个规范 ID，且不产出 zip。

## 已知说明

- 测试平台保留了 `msgbox-cred` 与 `hostinfo-cred` 两个验证用插件（分类均为「凭据获取」），便于在控制台直接查看分类效果；不需要时可在文件页删除。
- MCP 服务验证后已恢复为关闭状态，测试 key 已删除。
