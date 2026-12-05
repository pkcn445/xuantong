# Spec Delta

## MODIFIED Requirements

### Requirement: 主机详情提供 BOF 插件加载入口

主机详情 MUST 提供一个“加载插件”入口，并按目标主机平台分派：在线、操作系统为 Windows 且架构为 amd64 的主机 MUST 可加载 BOF 插件；在线 Linux 主机 MUST 可加载 `filetype=elf` 插件；其它主机 MUST 展示不可用原因且 MUST NOT 提交加载请求。Windows 对话框 MUST 支持选择文件节点、列出 BOF 插件，并按插件 manifest 动态渲染 `i/s/z/Z/b` 参数表单；Linux 对话框 MUST 支持选择文件节点、列出 `filetype=elf` 插件，并接收单个字符串参数；提交 MUST 调用插件加载接口，Windows 携带对象形式参数、Linux 携带字符串参数，并携带所选文件节点。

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

#### Scenario: 按 manifest 渲染表单并提交

- **WHEN** 操作员选择一个声明了 `i/s/z/Z/b` 参数的 BOF 插件
- **THEN** 页面 MUST 按参数顺序渲染输入控件并校验必填、范围与长度
- **AND** 提交请求 MUST 携带 `{hostid, pluginid, params:{name:value}}` 与所选文件节点

#### Scenario: Linux 插件以字符串参数提交

- **WHEN** 操作员在 Linux 主机选择一个 elf 插件并填写参数字符串
- **THEN** 提交请求 MUST 携带 `{hostid, pluginid, params:"<字符串>"}` 与所选文件节点
- **AND** 页面 MUST NOT 要求填写 BOF manifest 表单

#### Scenario: 旧后门提示

- **WHEN** 目标主机由不支持 BOF 的旧 Windows 后门上线
- **THEN** 页面 MUST 在对话框中提示需要重新生成 Windows 后门
- **AND** 任务失败时 MUST 展示 master 返回的可读原因


### Requirement: 主机详情对 BOF 任务提供完整回显

主机详情的任务日志 MUST 把 0xA8 的 BOF 任务按命令类方式渲染完整多行结果，而不是仅显示前四行摘要；页面 MUST 对超长结果设置渲染上限并提示截断。任务摘要与响应 MUST NOT 展示 BOF 参数的 base64 原文。Linux 主机的 0xA8 插件任务 MUST 同样按完整多行结果渲染，且 MUST 正常展示插件参数字符串（该参数不是敏感凭证）。

#### Scenario: 展示 BOF 输出

- **WHEN** 一条 0xA8 任务的内容文件类型为 bof 且结果包含多行输出
- **THEN** 页面 MUST 按行完整展示结果
- **AND** MUST 标记任务为已完成

#### Scenario: 展示 Linux 插件输出

- **WHEN** 一条 0xA8 任务的文件类型不是 bof 且结果包含多行输出
- **THEN** 页面 MUST 按命令类方式完整展示结果
- **AND** MUST 在摘要中展示文件类型、执行方式与参数字符串

#### Scenario: 超长结果截断

- **WHEN** BOF 或 Linux 插件结果超过前端渲染上限
- **THEN** 页面 MUST 只渲染上限内的内容并显示“已截断”提示
- **AND** MUST NOT 阻塞任务日志其余行

#### Scenario: 参数不展示原文

- **WHEN** 页面展示 BOF 任务摘要或从接口读取任务内容
- **THEN** 摘要 MUST 只显示插件 key、bof/入口与参数长度
- **AND** MUST NOT 展示 base64 参数原文
