# plugin-category Specification

## Purpose
定义插件分类的单一事实来源与跨进程契约：插件作者在 `config.json` 声明分类，文件节点登记并随元数据回传，master 以 SDK 目录对外提供分类与筛选，控制台按分类选取插件，MCP 可按分类检索。分类只用于归档、展示与检索，不改变插件加载协议与后门行为。

## Requirements

### Requirement: 插件分类目录固定为六个互斥主分类

平台 MUST 使用且仅使用以下六个分类，顺序 MUST 固定为：`privilege_escalation`（权限提升）、`lateral_movement`（横向移动）、`credential_access`（凭据获取）、`persistence`（权限维持）、`proxy`（代理）、`other`（其他）。分类目录 MUST 由插件 SDK 提供唯一实现，MUST NOT 由文件节点、master 或前端各自维护第二份规范 ID 与中文名映射。

分类目录项 MUST 至少包含规范 ID、中文名、英文名与说明；MITRE 战术编号 MAY 作为附加展示字段。`other` MUST 作为兜底分类存在，用于显式声明「其他」以及无法识别的存量/未知分类，平台 MUST NOT 产生「未分类」这一额外分类。

#### Scenario: 分类目录顺序稳定

- **WHEN** 控制台或调用方请求分类目录
- **THEN** 返回的六个分类 MUST 按权限提升、横向移动、凭据获取、权限维持、代理、其他的顺序排列
- **AND** 每个分类 MUST 带规范 ID 与中文名

#### Scenario: 不产生第七类

- **WHEN** 一个插件既没有声明分类，或声明的分类不在目录内
- **THEN** 平台 MUST 将其归入 `other`
- **AND** MUST NOT 在列表、筛选或统计中出现「未分类」等目录之外的分类项

### Requirement: 插件作者必须声明分类

插件包的 `config.json` MUST 支持 `category` 字段，取值 MUST 为分类目录中的规范 ID 或 SDK 认可的别名。SDK 的作者侧严格校验（`pluginbuild` 出包前）MUST 要求显式声明合法分类；缺失或无法识别时 MUST 拒绝出包并给出包含六个规范 ID 的可读错误，MUST NOT 产出分类不合规的插件包。

平台侧（文件节点加工）MUST 保持宽松口径：缺分类或未知分类的插件包 MUST 仍被受理并登记为 `other`，MUST NOT 因分类缺失或未知而拒绝存量插件包。

#### Scenario: 作者侧缺分类拒绝出包

- **WHEN** 插件作者对一个未声明 `category` 的源码目录执行 `pluginbuild build`
- **THEN** 构建 MUST 失败并提示必须声明分类
- **AND** MUST NOT 生成插件包

#### Scenario: 平台侧受理无分类的存量包

- **WHEN** 一个没有 `category` 字段的存量插件包被上传到文件节点加工
- **THEN** 文件节点 MUST 受理并登记该插件
- **AND** 该插件 MUST 以 `other` 出现在插件列表与分类筛选中

#### Scenario: 别名归一为规范 ID

- **WHEN** 插件声明 `category` 为 `privesc`、`privilege-escalation`、`提权` 或 `权限提升`
- **THEN** SDK MUST 将其归一为 `privilege_escalation`
- **AND** 落库、接口与界面 MUST 显示该规范 ID 与对应中文名

### Requirement: 分类随插件元数据登记并回传

文件节点 MUST 在插件登记时持久化归一后的分类，并在插件元数据列举中回传该分类。回传 MUST 使用既有 `extra` 分段格式的**追加段位**：`pluginname|filetype|executor|version|author|descript|arch|category`，前 7 段的位置与语义 MUST 保持不变，分类 MUST 位于第 8 段。

master MUST 兼容少于 8 段的存量元数据：第 8 段缺失或为空时 MUST 按 `other` 处理，MUST NOT 把整条记录判为格式错误。分类值 MUST NOT 包含 `|` 等分段分隔符。

#### Scenario: 新记录回传第 8 段

- **WHEN** 文件节点列出一个已登记分类 `credential_access` 的插件
- **THEN** 该条 `extra` MUST 为 8 段，第 8 段 MUST 为 `credential_access`
- **AND** 前 7 段 MUST 与既有格式逐位一致

#### Scenario: 旧记录缺第 8 段

- **WHEN** master 读取一个只有 7 段的旧插件元数据
- **THEN** master MUST 把该插件分类视为 `other`
- **AND** MUST 正常返回插件列表，MUST NOT 报错或丢弃该条记录

### Requirement: 分类目录由 master 以只读接口暴露

master MUST 提供只读接口 `POST /api/v1/c2/plugin/categories`，权限点 MUST 为 `file:view`，返回插件 SDK 的分类目录（规范 ID、中文名、英文名、说明与可选 MITRE 编号）。该接口 MUST 不依赖任何 worker 节点、MUST NOT 写执行日志、MUST NOT 注册 MCP 工具。

插件列表接口 `POST /api/v1/c2/getallplugin` MUST 为每条插件返回 `category` 与 `category_label`；对旧文件节点缺失的分类 MUST 返回 `other` 与「其他」。分类字段 MUST NOT 改变既有字段的含义或位置。

#### Scenario: 拉取分类目录

- **WHEN** 持有 `file:view` 的操作员请求分类目录
- **THEN** master MUST 返回六个分类及其中文名与说明
- **AND** 顺序 MUST 与 SDK 目录一致

#### Scenario: 插件列表带分类

- **WHEN** 操作员列出某个文件节点的插件
- **THEN** 每条记录 MUST 带 `category` 与 `category_label`
- **AND** 缺分类的旧记录 MUST 显示为 `other` / 「其他」

### Requirement: 控制台按分类选取插件

文件管理页的插件分区 MUST 展示分类列与分类筛选；分类筛选与关键字过滤 MUST 可叠加，筛选后的计数 MUST 反映过滤结果。

主机详情「加载插件」弹窗 MUST 提供与 Cobalt Strike 插件选择一致的**分类栏 + 清单**交互：左侧 MUST 列出「全部」与六个分类（含数量），右侧 MUST 列出当前分类的插件并支持按插件名、说明或作者搜索；「全部」视图 MUST 按分类分组展示，选中分类后 MUST 只显示该分类。选择插件后 MUST 展示已选插件的分类、类型与版本等摘要，并继续按 manifest 渲染参数表单。

分类栏计数 MUST 基于当前目标平台过滤后的插件集合（Windows 为 BOF/PE，Linux 为 ELF）。切换分类后若已选插件不属于当前分类，页面 MUST 清空已选插件与参数，MUST NOT 允许在分类视图与已选插件不一致时提交。分类目录请求失败时页面 MUST 使用内置同 ID 中文名兜底，MUST NOT 阻断插件列表与加载。

#### Scenario: 按分类找到插件

- **WHEN** 操作员在加载插件弹窗点击「凭据获取」
- **THEN** 右侧 MUST 只显示分类为 `credential_access` 的插件
- **AND** 分类栏 MUST 显示该分类的插件数量

#### Scenario: 全部视图按分类分组

- **WHEN** 操作员在加载插件弹窗选择「全部」
- **THEN** 右侧 MUST 按六个分类分组展示插件，空分类 MAY 不显示组
- **AND** 搜索 MUST 跨分组过滤

#### Scenario: 切换分类清空不一致选择

- **WHEN** 操作员已选中一个「权限提升」插件，随后切换到「凭据获取」
- **THEN** 页面 MUST 清空已选插件与参数
- **AND** 提交按钮 MUST 保持不可用，直到重新选择当前分类的插件

#### Scenario: 分类接口失败仍可选取

- **WHEN** 分类目录接口失败或旧后端不返回分类目录
- **THEN** 页面 MUST 用内置的六个分类中文名兜底
- **AND** MUST 仍能按插件的 `category` 字段分组与选择

### Requirement: MCP 插件列表支持按分类检索

MCP 工具 `plugin.list` MUST 在每条结果中返回 `category` 与 `category_label`，并 MUST 支持可选参数 `category`（规范 ID 或 SDK 认可的别名）。传入合法分类时，master MUST 先按分类过滤再分页，并在结果中保持过滤后的总数与分页语义；传入无法识别的分类时 MUST 返回可读错误，MUST NOT 静默返回未过滤列表。

#### Scenario: 按分类过滤插件

- **WHEN** AI 调用 `plugin.list` 并传入 `category=credential_access`
- **THEN** 结果 MUST 只包含分类为 `credential_access` 的插件
- **AND** 每条结果 MUST 带分类元数据

#### Scenario: 非法分类报错

- **WHEN** AI 调用 `plugin.list` 并传入目录之外的分类
- **THEN** 工具 MUST 返回可读错误并列出合法分类
- **AND** MUST NOT 返回未过滤的完整列表
