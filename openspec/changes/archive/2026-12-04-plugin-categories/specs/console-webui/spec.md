# Spec Delta

## MODIFIED Requirements

### Requirement: 文件管理页展示 BOF 插件清单摘要

文件管理页的插件分区 MUST 在 BOF 插件行展示架构、入口与参数数量（例如 `x64 · go · 2 参数`）；非 BOF 插件 MUST 保持原有类型/执行器展示。页面 MUST NOT 因插件新增 manifest 而改变上传、下载或删除流程。

插件分区 MUST 展示分类列：以中文名与规范 ID 标注每条插件的分类；分类 MUST 来自 master 返回的 `category` / `category_label`，缺失时 MUST 显示「其他」而不是空白。插件分区 MUST 提供分类筛选，筛选项 MUST 覆盖「全部」与六个标准分类并显示数量；分类筛选 MUST 与关键字过滤叠加生效，列表标题的计数 MUST 反映叠加后的结果。切换文件节点、切换分区或刷新列表时，分类筛选 MUST NOT 丢弃或错配到其它节点的插件集合。

#### Scenario: 展示 BOF 摘要

- **WHEN** 操作员在文件管理页查看一个含 manifest 的 BOF 插件
- **THEN** 该行 MUST 展示架构、入口与参数数量
- **AND** 下载与删除操作 MUST 与普通插件一致

#### Scenario: 普通插件不受影响

- **WHEN** 操作员查看非 BOF 插件
- **THEN** 页面 MUST 按原有的类型/执行器方式展示
- **AND** 上传插件包流程 MUST 保持不变

#### Scenario: 按分类筛选插件

- **WHEN** 操作员在插件分区选择「凭据获取」
- **THEN** 列表 MUST 只显示 `category=credential_access` 的插件
- **AND** 标题计数 MUST 显示过滤后的条数
- **AND** 切换回「全部」MUST 恢复显示所有分类

#### Scenario: 旧插件显示其他

- **WHEN** master 对一条缺分类的存量插件返回 `category=other`
- **THEN** 该行分类列 MUST 显示「其他」
- **AND** MUST NOT 显示空白或「未分类」

### Requirement: 主机详情提供 BOF 插件加载入口

主机详情 MUST 提供一个“加载插件”入口，并按目标主机平台分派：在线、操作系统为 Windows 且架构为 amd64 的主机 MUST 可加载 BOF 插件；在线 Linux 主机 MUST 可加载 `filetype=elf` 插件；其它主机 MUST 展示不可用原因且 MUST NOT 提交加载请求。Windows 对话框 MUST 支持选择文件节点、列出 BOF 插件，并按插件 manifest 动态渲染 `i/s/z/Z/b` 参数表单；Linux 对话框 MUST 支持选择文件节点、列出 `filetype=elf` 插件，并接收单个字符串参数；提交 MUST 调用插件加载接口，Windows 携带对象形式参数、Linux 携带字符串参数，并携带所选文件节点。

插件选择区 MUST 采用「分类栏 + 插件清单」的交互：左栏 MUST 依次提供「全部」与六个标准分类，并显示当前目标平台过滤后的数量；右栏 MUST 显示当前分类的插件，MUST 支持按插件名、说明或作者搜索；选择「全部」时 MUST 按分类分组展示，选择某一分类时 MUST 只显示该分类。选择插件后 MUST 展示已选插件的分类、类型与版本摘要，并继续渲染参数表单。

分类栏计数 MUST 只统计当前平台可加载的插件（Windows 为 BOF/PE，Linux 为 ELF）。切换分类后若已选插件不属于当前分类，页面 MUST 清空已选插件与参数，MUST NOT 在分类视图与已选插件不一致时提交。分类目录请求失败时页面 MUST 使用内置的六个分类中文名兜底，MUST NOT 阻断插件列表与加载。

文件节点是本次插件对象的取件来源，MUST 为必填项：未选文件节点时页面 MUST 禁止提交并提示原因；提交请求体 MUST 携带 `fileworker` 字段。对话框 MUST 提示「下发前会校验目标平台、插件对象与参数」，并 MUST NOT 展示凭据、插件对象 key 或参数 base64。master 返回的校验失败原因 MUST 原样展示；成功提示 MUST 表述为「已校验并下发」，MUST NOT 表述为插件已执行完成。

#### Scenario: Windows x64 主机显示入口

- **WHEN** 操作员打开一台在线 Windows x64 主机的详情页
- **THEN** 页面 MUST 展示可点击的“加载插件”入口
- **AND** 打开后 MUST 能选择文件节点与 BOF 插件

#### Scenario: Linux 主机显示入口

- **WHEN** 操作员打开一台在线 Linux 主机的详情页
- **THEN** 页面 MUST 展示可点击的“加载插件”入口
- **AND** 打开后 MUST 只列出 `filetype=elf` 的插件，参数输入 MUST 为字符串

#### Scenario: 非 Windows 或非 x64 主机

- **WHEN** 主机既不是 Linux，也不是 Windows amd64，或 Windows 主机架构不是 amd64
- **THEN** 入口 MUST 不可用或展示明确原因
- **AND** MUST NOT 提交加载请求

#### Scenario: 主机离线

- **WHEN** 主机离线
- **THEN** 入口 MUST 不可用或展示主机离线原因
- **AND** MUST NOT 提交加载请求

#### Scenario: 未选择文件节点

- **WHEN** 操作员尚未选择文件管理节点
- **THEN** 提交按钮 MUST 不可用或点击后 MUST 提示「请先选择文件管理节点」
- **AND** MUST NOT 发起加载请求

#### Scenario: 按 manifest 渲染表单并提交

- **WHEN** 操作员选择一个声明了 `i/s/z/Z/b` 参数的 BOF 插件
- **THEN** 页面 MUST 按参数顺序渲染输入控件并校验必填、范围与长度
- **AND** 提交请求体 MUST 携带 `{hostid, pluginid, fileworker, params:{name:value}}`

#### Scenario: Linux 插件以字符串参数提交

- **WHEN** 操作员在 Linux 主机选择一个 elf 插件并填写参数字符串
- **THEN** 提交请求体 MUST 携带 `{hostid, pluginid, fileworker, params:"<字符串>"}`
- **AND** 页面 MUST NOT 要求填写 BOF manifest 表单

#### Scenario: 按分类选取插件

- **WHEN** 操作员在加载插件弹窗点击「凭据获取」
- **THEN** 右侧清单 MUST 只显示 `category=credential_access` 的插件
- **AND** 左栏 MUST 显示该分类在当前平台的插件数量

#### Scenario: 全部视图按分类分组

- **WHEN** 操作员在加载插件弹窗选择「全部」
- **THEN** 右侧清单 MUST 按六个分类分组展示插件
- **AND** 搜索 MUST 跨分组过滤插件名、说明与作者

#### Scenario: 切换分类清空不一致选择

- **WHEN** 操作员已选中一个「权限提升」插件，随后切换到「凭据获取」
- **THEN** 页面 MUST 清空已选插件与参数
- **AND** 提交按钮 MUST 保持不可用，直到重新选择当前分类的插件

#### Scenario: 分类目录接口失败仍可选取

- **WHEN** 分类目录请求失败或后端未提供该接口
- **THEN** 页面 MUST 使用内置的六个分类中文名兜底
- **AND** MUST 仍按插件自身的分类字段分组与选择

#### Scenario: 校验失败原因可见

- **WHEN** master 因节点不可用、主机离线、平台不符、参数非法或插件对象不存在拒绝加载
- **THEN** 页面 MUST 展示 master 返回的可读原因
- **AND** MUST NOT 把该次请求显示为已下发

#### Scenario: 旧后门提示

- **WHEN** 目标主机由不支持 BOF 的旧 Windows 后门上线
- **THEN** 页面 MUST 在对话框中提示需要重新生成 Windows 后门
- **AND** 任务失败时 MUST 展示 master 返回的可读原因
