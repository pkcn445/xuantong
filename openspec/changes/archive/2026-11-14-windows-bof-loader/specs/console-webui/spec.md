# Spec Delta

## ADDED Requirements

### Requirement: 主机详情提供 BOF 插件加载入口

主机详情 MUST 提供一个“加载插件”入口，仅对在线、操作系统为 Windows 且架构为 amd64 的主机可用；其它主机 MUST 展示不可用原因。对话框 MUST 支持选择文件节点、列出 BOF 插件，并按插件 manifest 动态渲染 `i/s/z/Z/b` 参数表单；提交 MUST 调用插件加载接口并携带对象形式的参数与所选文件节点。

#### Scenario: Windows x64 主机显示入口

- **WHEN** 操作员打开一台在线 Windows x64 主机的详情页
- **THEN** 页面 MUST 展示可点击的“加载插件”入口
- **AND** 打开后 MUST 能选择文件节点与 BOF 插件

#### Scenario: 非 Windows 或非 x64 主机

- **WHEN** 主机为 Linux 或架构不是 amd64
- **THEN** 入口 MUST 不可用或展示“仅支持 Windows x64 主机加载 BOF”的提示
- **AND** MUST NOT 提交加载请求

#### Scenario: 按 manifest 渲染表单并提交

- **WHEN** 操作员选择一个声明了 `i/s/z/Z/b` 参数的 BOF 插件
- **THEN** 页面 MUST 按参数顺序渲染输入控件并校验必填、范围与长度
- **AND** 提交请求 MUST 携带 `{hostid, pluginid, params:{name:value}}` 与所选文件节点

#### Scenario: 旧后门提示

- **WHEN** 目标主机由不支持 BOF 的旧后门上线
- **THEN** 页面 MUST 在对话框中提示需要重新生成 Windows 后门
- **AND** 任务失败时 MUST 展示 master 返回的可读原因

### Requirement: 主机详情对 BOF 任务提供完整回显

主机详情的任务日志 MUST 把 0xA8 的 BOF 任务按命令类方式渲染完整多行结果，而不是仅显示前四行摘要；页面 MUST 对超长结果设置渲染上限并提示截断。任务摘要与响应 MUST NOT 展示 BOF 参数的 base64 原文。

#### Scenario: 展示 BOF 输出

- **WHEN** 一条 0xA8 任务的内容文件类型为 bof 且结果包含多行输出
- **THEN** 页面 MUST 按行完整展示结果
- **AND** MUST 标记任务为已完成

#### Scenario: 超长结果截断

- **WHEN** BOF 结果超过前端渲染上限
- **THEN** 页面 MUST 只渲染上限内的内容并显示“已截断”提示
- **AND** MUST NOT 阻塞任务日志其余行

#### Scenario: 参数不展示原文

- **WHEN** 页面展示 BOF 任务摘要或从接口读取任务内容
- **THEN** 摘要 MUST 只显示插件 key、bof/入口与参数长度
- **AND** MUST NOT 展示 base64 参数原文

### Requirement: 文件管理页展示 BOF 插件清单摘要

文件管理页的插件分区 MUST 在 BOF 插件行展示架构、入口与参数数量（例如 `x64 · go · 2 参数`）；非 BOF 插件 MUST 保持原有类型/执行器展示。页面 MUST NOT 因插件新增 manifest 而改变上传、下载或删除流程。

#### Scenario: 展示 BOF 摘要

- **WHEN** 操作员在文件管理页查看一个含 manifest 的 BOF 插件
- **THEN** 该行 MUST 展示架构、入口与参数数量
- **AND** 下载与删除操作 MUST 与普通插件一致

#### Scenario: 普通插件不受影响

- **WHEN** 操作员查看非 BOF 插件
- **THEN** 页面 MUST 按原有的类型/执行器方式展示
- **AND** 上传插件包流程 MUST 保持不变
