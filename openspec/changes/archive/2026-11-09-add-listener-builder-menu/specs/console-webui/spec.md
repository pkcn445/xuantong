# Spec Delta

## MODIFIED Requirements

### Requirement: 后门生成器使用真实生成参数与历史

后门生成器 MUST 先选择 http 监听器节点与文件节点，并按所选监听器及当前目标系统/架构拉取五段式参数菜单（目标系统、系统架构、编译选项、载荷生成、特殊参数）及其帮助；监听器、目标系统或架构变化时 MUST 重新拉取并只应用最后一次应答。页面 MUST 按菜单渲染下拉框、复选框、载荷按钮与特殊参数文本框；不可用项 MUST 置灰并展示原因。生成请求 MUST 携带菜单载荷 value、os、arch、选中编译选项与特殊参数。生成成功后页面 MUST 刷新后门产物历史并展示最近一次产物，MUST NOT 在生成响应中内联下载。历史 MUST 来自文件节点的后门产物元数据，展示文件名、架构、大小、提交用户与生成时间；历史下载 MUST 使用后门产物分区的操作员下载凭证且只对管理员开放。旧监听器节点 MUST 展示全禁用菜单与升级提示。

#### Scenario: 生成后门

- **WHEN** 操作员选择监听器、文件节点、目标系统与架构并点击菜单中的某个载荷按钮
- **THEN** 页面调用通用生成接口，生成期间显示进行中状态，成功后刷新产物历史
- **AND** 页面 MUST NOT 在生成响应中自动下载产物

#### Scenario: 切换目标系统或架构

- **WHEN** 操作员切换目标系统或架构
- **THEN** 页面按新组合重新拉取菜单，且只采用最后一次应答
- **AND** 不适用于新组合的选项与载荷按钮被置灰并显示原因

#### Scenario: 下载产物

- **WHEN** 管理员在后门产物历史中点击下载
- **THEN** 页面申请后门产物分区的下载凭证并直连文件节点取回文件

#### Scenario: 生成 shellcode

- **WHEN** 管理员点击菜单中的 shellcode 或加载器载荷按钮
- **THEN** 页面调用通用生成接口，产物进入后门产物历史
- **AND** 页面 MUST NOT 使用生成响应中的下载凭证

#### Scenario: 旧监听器节点

- **WHEN** 所选监听器节点未提供菜单
- **THEN** 页面展示升级提示并禁用全部生成入口

### Requirement: 后门生成器提示 stager 载荷依赖顺序

后门生成器 MUST 在菜单的 stager 载荷选项帮助中提示：stager 运行时会拉取 Windows 常驻载荷，操作员应先用同一监听器与文件节点生成 Windows Shellcode。提示 MUST NOT 在前端硬阻断 stager 生成；stager 生成后 MUST 与其他载荷一样进入后门产物历史，而不是在生成响应中直接下载。

#### Scenario: 查看 shellcode 生成入口

- **WHEN** 管理员打开后门生成器并查看 stager 载荷入口
- **THEN** 页面 MUST 展示 stager 依赖 `windows` 常驻载荷的帮助提示
- **AND** 提示 MUST 指明应使用同一监听器与文件节点生成 Windows Shellcode

#### Scenario: 未生成 windows 直接生成 stager

- **WHEN** 管理员在未生成 Windows Shellcode 的情况下点击生成 stager
- **THEN** 页面 MUST 仍允许生成
- **AND** 生成后产物 MUST 进入后门产物历史，页面 MUST NOT 内联下载 stager

## ADDED Requirements

### Requirement: 后门生成器提供独立的参数帮助面板

后门生成器 MUST 提供独立的参数说明面板，展示五段段帮助与每个选项的 label、选项帮助与禁用原因；面板内容 MUST 来自当前菜单，MUST NOT 硬编码某个监听器的参数说明。窄屏下面板 MUST 可堆叠或滚动展示。

#### Scenario: 展示五段帮助

- **WHEN** 操作员打开后门生成器并已取得菜单
- **THEN** 参数说明面板展示目标系统、系统架构、编译选项、载荷生成、特殊参数五段帮助
- **AND** 每个选项展示其 label 与帮助

#### Scenario: 展示禁用原因

- **WHEN** 菜单中某个选项或载荷不可用
- **THEN** 参数说明面板展示该选项的禁用原因
