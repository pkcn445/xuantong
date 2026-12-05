# builder-menu Specification

## Purpose

定义监听器节点向后门生成器自描述生成参数的标准五段式菜单契约、按目标系统与架构动态计算的可用性、旧节点降级行为，以及菜单驱动的通用载荷生成与产物落库语义。

## Requirements

### Requirement: 监听器节点提供五段式标准生成参数菜单

监听器节点的生成参数菜单 MUST 有且只有五段：目标系统、系统架构、编译选项、载荷生成、特殊参数；每段 MUST 提供非空段帮助，每个选项 MUST 提供非空 value、label 与选项帮助；不可用选项 MUST 提供禁用原因。菜单 MUST 声明版本标识 `builder-menu/v1` 与本次求值采用的目标系统/架构。

#### Scenario: 内置 http 节点返回完整菜单

- **WHEN** master 向 http_bind_worker 请求 `builder-menu/v1` 菜单
- **THEN** 响应包含且只包含目标系统、系统架构、编译选项、载荷生成、特殊参数五段
- **AND** 五段段帮助与全部选项帮助均非空

#### Scenario: 菜单不合法时拒绝使用

- **WHEN** 监听器节点返回缺失段、重复选项 value 或不可用但无禁用原因的菜单
- **THEN** master MUST 拒绝该菜单并向调用方返回可读错误
- **AND** MUST NOT 用不完整菜单渲染或执行生成

### Requirement: 菜单可用性按目标系统与架构动态计算

菜单请求 MUST 携带当前选择的目标系统与架构；监听器节点 MUST 据此返回本次实际采用的值，并把不适用于该组合的编译选项与载荷标记为不可用且给出原因。前端 MUST 在监听器、目标系统或架构变化时重新拉取菜单，MUST NOT 自行硬编码跨监听器的可用性规则。

#### Scenario: Windows 启用 Windows 载荷

- **WHEN** 操作员选择 Windows + amd64 并请求菜单
- **THEN** Windows shellcode 与 stager 可用
- **AND** Linux 加载器被标记为不可用并给出原因

#### Scenario: 切换到 Linux 后重拉

- **WHEN** 操作员把目标系统从 Windows 切换为 Linux
- **THEN** 前端重新拉取菜单并只应用最后一次应答
- **AND** Windows 专属载荷被置灰并显示原因

### Requirement: 旧监听器节点返回全禁用菜单

监听器节点未实现菜单方法时，master MUST 返回五段齐全但全部禁用的菜单，并 MUST 标记该节点为旧版本；前端 MUST 禁用生成并提示升级。master MUST NOT 静默回退旧生成方法，也 MUST NOT 因该未实现错误把节点标记为离线。

#### Scenario: 旧 worker 返回 UNIMPLEMENTED

- **WHEN** master 调用旧监听器节点的菜单方法收到 `UNIMPLEMENTED`
- **THEN** master 返回五段全禁用菜单与升级提示
- **AND** 台账的离线原因 MUST NOT 被该错误写入

#### Scenario: 旧节点页面表现

- **WHEN** 操作员在生成器选择旧监听器节点
- **THEN** 页面展示升级提示并禁用全部生成入口
- **AND** 页面 MUST NOT 自动回退旧生成接口

### Requirement: 通用载荷生成由菜单键驱动

通用生成请求 MUST 携带菜单中的载荷 value、目标系统、架构、选中编译选项与特殊参数。监听器节点 MUST 二次校验 payload/os/arch/编译选项是否存在于菜单且可用，未知或禁用项 MUST 返回失败且不产生产物；特殊参数 MUST 按不可信输入处理，MUST NOT 直接拼接进命令或编译命令。

#### Scenario: 生成菜单中的载荷

- **WHEN** master 提交菜单中可用载荷、合法 os/arch 与编译选项
- **THEN** 监听器节点按对应内置能力生成产物
- **AND** 响应只含产物元信息

#### Scenario: 提交禁用或未知载荷

- **WHEN** 请求的 payload 不在菜单中或当前 os/arch 下不可用
- **THEN** 请求以失败返回并说明原因
- **AND** 不产生任何产物

### Requirement: 通用生成产物统一落后门产物分区

通用生成的所有产物 MUST 写入所选文件节点的 `trojan` 分区并登记后门产物元数据；Windows shellcode 与 stager MUST 额外写入 `shellcode` 分区的常驻 key（`windows`/`stager`）以保持注入与 stage 拉取语义。响应 MUST 只携带对象 key、文件名、大小与摘要，MUST NOT 携带下载凭证、数据面地址或产物字节。

#### Scenario: 生成可执行后门

- **WHEN** 通用生成成功产出一个可执行后门
- **THEN** 该对象写入 `trojan` 分区并登记后门元数据
- **AND** 文件管理「后门产物」可见该记录

#### Scenario: 生成 Windows shellcode

- **WHEN** 通用生成成功产出一个 Windows shellcode
- **THEN** 该对象写入 `trojan` 分区并登记后门元数据
- **AND** 同一内容同时写入 `shellcode/windows` 常驻 key
- **AND** 响应不含下载凭证

### Requirement: 自定义监听器节点复用同一菜单契约

自定义监听器节点 MUST 实现与内置节点相同的菜单与通用生成方法及五段式菜单格式；master 与前端 MUST 仅按菜单内容渲染与校验，MUST NOT 为特定监听器硬编码参数；master MUST 对菜单做结构、长度与数量校验，并保留对敏感载荷的管理员门禁基线。

#### Scenario: 接入自定义监听器

- **WHEN** 一个自定义监听器节点实现菜单方法并返回合法五段菜单
- **THEN** 生成器无需修改前端即可渲染该系统架构、编译选项与载荷按钮
- **AND** master 按菜单声明校验生成请求

#### Scenario: 自定义菜单声明的管理员门禁

- **WHEN** 自定义菜单把某载荷标记为仅管理员
- **THEN** 非管理员提交该载荷 MUST 被 master 拒绝
- **AND** master 对内置敏感载荷仍保留独立的管理员基线

### Requirement: 编译选项支持互斥单选组

生成参数菜单的编译选项 SHALL 支持互斥单选组：带同一互斥组标识的选项 MUST 至多选中一项。菜单 MUST 为每个选项声明其互斥组标识（无组者按普通复选项处理），前端 MUST 把同一组的选项渲染为单选而非复选。master 与监听器节点 MUST 在受理生成请求时双向校验所选编译选项，同组多选 MUST 被拒绝且不产生任何产物。

#### Scenario: 内置监听器提供文件传输单选组

- **WHEN** 操作员请求内置 http 监听器的生成菜单
- **THEN** 编译选项段 MUST 提供一个文件传输单选组，含 HTTP 与 WebSocket 两项
- **AND** 其中一项 MUST 标记为默认选择

#### Scenario: 同组多选被拒

- **WHEN** 生成请求同时携带同一互斥组的两个选项
- **THEN** master MUST 拒绝该请求并说明同组只能选一项
- **AND** 监听器节点 MUST 同样拒绝该请求且不产生任何产物

#### Scenario: 前端按组渲染为单选

- **WHEN** 控制台渲染带互斥组标识的编译选项
- **THEN** 同组选项 MUST 以单选形式呈现
- **AND** 选中其中一项后 MUST 自动取消同组其它项

#### Scenario: 菜单刷新后同组只保留一项

- **WHEN** 菜单刷新后此前选中的互斥组选项仍然可用
- **THEN** 前端 MUST 保留该组至多一项的选中状态
- **AND** MUST NOT 出现同组多项同时选中

### Requirement: 编译选项提供旧系统兼容项

监听器节点的生成参数菜单 MUST 在「编译选项」段提供 `legacy_windows`
（显示名「兼容 Win7/2008R2/2012」），帮助文本 MUST 说明它切换旧版 Go 工具链、
仅对 Windows 可执行后门生效、且与 garble 互斥。

该选项的可用性 MUST 按以下规则计算：目标系统非 Windows → 置灰并说明「仅 Windows
目标需要」；节点未配置 `builder.go_legacy` → 置灰并说明「未配置旧版工具链」。
可用时，若节点配置 `builder.legacy_windows=true`，该选项 MUST 默认选中。

菜单契约本身不变：MUST NOT 新增段位、MUST NOT 改变 `builder-menu/v1` 结构，
未知该选项的旧 master 仍可按菜单键透传或忽略。

#### Scenario: 已配置旧工具链的 Windows 菜单

- **WHEN** 节点配置了 `builder.go_legacy`，请求 Windows 目标的菜单
- **THEN** `legacy_windows` MUST 出现且可用
- **AND** 当 `legacy_windows=true` 时该选项 MUST 默认选中

#### Scenario: 未配置旧工具链

- **WHEN** 节点未配置 `builder.go_legacy`
- **THEN** `legacy_windows` MUST 置灰
- **AND** `disabled_reason` MUST 指明缺少旧版工具链配置

#### Scenario: Linux 目标

- **WHEN** 请求 Linux 目标的菜单
- **THEN** `legacy_windows` MUST 置灰
- **AND** 其余编译选项与载荷可用性 MUST 不受影响
