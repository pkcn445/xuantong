# Spec Delta

## MODIFIED Requirements

### Requirement: 主机详情提供 BOF 插件加载入口

主机详情 MUST 提供一个“加载插件”入口，并按目标主机平台分派：在线、操作系统为 Windows 且架构为 amd64 的主机 MUST 可加载 BOF 插件；在线 Linux 主机 MUST 可加载 `filetype=elf` 插件；其它主机 MUST 展示不可用原因且 MUST NOT 提交加载请求。Windows 对话框 MUST 支持选择文件节点、列出 BOF 插件，并按插件 manifest 动态渲染 `i/s/z/Z/b` 参数表单；Linux 对话框 MUST 支持选择文件节点、列出 `filetype=elf` 插件，并接收单个字符串参数；提交 MUST 调用插件加载接口，Windows 携带对象形式参数、Linux 携带字符串参数，并携带所选文件节点。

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

#### Scenario: 校验失败原因可见

- **WHEN** master 因节点不可用、主机离线、平台不符、参数非法或插件对象不存在拒绝加载
- **THEN** 页面 MUST 展示 master 返回的可读原因
- **AND** MUST NOT 把该次请求显示为已下发

#### Scenario: 旧后门提示

- **WHEN** 目标主机由不支持 BOF 的旧 Windows 后门上线
- **THEN** 页面 MUST 在对话框中提示需要重新生成 Windows 后门
- **AND** 任务失败时 MUST 展示 master 返回的可读原因
