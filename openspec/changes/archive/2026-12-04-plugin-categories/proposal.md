# Proposal

## Why

插件库已经从「几个 BOF」长成覆盖多条攻击链的资产库，但平台只有一个**平铺列表**：文件管理页按登记时间排、加载插件弹窗只有一个下拉框。操作员在几十个插件里靠名字猜用途，容易把「凭据获取」的插件当「权限维持」用，也无法回答「这条攻击链上我有哪些牌」。

分类不是展示层的装饰，而是**插件开发契约的一部分**：

- 类型由插件作者最清楚。分类写在插件包里，上传后自动归档，操作员不用二次维护，也不会因为文件名改动而丢失归类。
- 没有统一分类时，master、文件节点、MCP 与前端会各写一套标签，必然漂移；分类必须只有一份事实来源（插件 SDK）。
- Cobalt Strike 的插件/脚本选择是「左侧分类树 + 右侧清单 + 搜索」的操作习惯。我们要让操作员按同样的肌肉记忆选插件，而不是在长下拉框里翻找。
- 不做的后果：插件越多，选择成本越高；MCP 侧 AI 也无法按攻击阶段检索插件，只能把整份列表拉回去自己猜。

## What Changes

1. **SDK 成为分类的事实来源**：`sdk/pluginsdk` 新增 `category` 声明、六个标准分类（权限提升、横向移动、凭据获取、权限维持、代理、其他）、别名归一化与分类目录；`pluginbuild` 的作者侧严格校验要求显式声明分类；示例与 `sdk/spec/plugin-development.md` 同步。
2. **文件节点登记分类**：`plugin` 表新增分类列；插件元数据 `extra` **追加第 8 段**（前 7 段位置不变）回传分类；存量记录缺省为 `other`。
3. **master 暴露分类**：插件列表返回 `category` / `category_label`；新增控制台只读接口 `POST /api/v1/c2/plugin/categories` 返回 SDK 的权威分类目录（含中文名、英文名、MITRE 战术编号与说明）；MCP `plugin.list` 支持按分类过滤。
4. **控制台按 CS 习惯选插件**：文件管理页插件分区新增分类列与分类筛选；主机详情「加载插件」弹窗改为**左侧分类栏（含数量）+ 右侧插件清单 + 搜索 + 分组/选中详情**，参数表单留在下方。加载请求体与 0xA8 内容格式不变。
5. **兼容口径**：平台仍宽松受理存量插件包（缺分类/未知分类按 `other`）；旧文件节点不返回第 8 段时 master 按 `other` 展示；旧 master 会忽略新增段。分类不进入 0xA8，不影响后门。

## Capabilities

### New Capabilities

- `plugin-category`: 插件分类声明与目录、分类元数据的登记/回传/API 契约、控制台分类选择与 MCP 按分类检索。

### Modified Capabilities

- `plugin-sdk`: 统一 `config.json` 模型新增 `category` 字段；新增分类目录与别名归一化要求；作者侧严格校验要求声明分类。
- `object-storage`: 插件记录新增分类列；元数据 `extra` 追加第 8 段回传分类，第 7 段架构与既有段位不变。
- `console-webui`: 文件管理页插件分区增加分类列与筛选；「加载插件」弹窗改为分类栏 + 清单的选取方式。
- `mcp-service`: `plugin.list` 返回分类元数据并支持 `category` 过滤参数。

## Impact

- **受影响进程**：文件节点（Plugin 表加列、`extra` 加第 8 段）、master（插件列表、分类目录接口、MCP 工具）、控制台前端（选择器与列表）。后门、监听器、PTY、NC、代理节点均不受影响。
- **数据兼容**：SQLite `AutoMigrate` 为 `plugin` 表补列，存量行分类为空；API 与 UI 统一落 `other`。`extra` 仅追加尾部段位，旧消费方按位取前 7 段不受影响。
- **不涉及**：`sdk/proto`、RPC 方法集、路由下标、任务类型、0xA8 五段格式、桶权限、token 传输位置。无需重新编译部署后门。
- **接口面**：新增 1 条控制台只读路由（`/c2/plugin/categories`，`file:view`），不新增 MCP 工具；`plugin.list` 仅扩参数与返回字段。`docs/mcp-tools.md` 的路由计数同步。
- **SDK 契约同步**：`sdk/spec/plugin-development.md`、`sdk/CHANGELOG.md`、插件示例与 `pluginbuild` 校验；`cd sdk && make check` 保持通过。作者侧新增必填字段属于**出包校验的收紧**，平台受理口径不变；存量插件包不重新出包即可继续使用，重新出包时需补 `category`。
- **与进行中变更的重叠**：本变更的 `console-webui`「加载插件」requirement 与进行中的 `plugin-pe-load` 改同一段；`mcp-service` 的「MCP 暴露插件、日志、用户与角色管理」与进行中的 `2026-11-29-host-command-dispatch` 改同一段。归档前需按较新口径合并（PE/BOF 文案与主机指令工具），MUST NOT 直接用本 delta 覆盖这些进行中能力。`object-storage` 的 `extra` 段位与 `plugin-pe-load` 不冲突。
