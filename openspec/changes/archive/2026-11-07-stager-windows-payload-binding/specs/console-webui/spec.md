# Spec Delta

## ADDED Requirements

### Requirement: 后门生成器提示 stager 载荷依赖顺序

后门生成器 MUST 在 stager 生成入口旁提示：stager 运行时会拉取 Windows 常驻载荷，操作员 MUST 先用同一监听器与文件节点生成 Windows Shellcode。提示 MUST NOT 改变现有生成接口、按钮权限或在前端硬阻断 stager 生成。

#### Scenario: 查看 shellcode 生成入口

- **WHEN** 管理员打开后门生成器并查看 shellcode 区域
- **THEN** 页面 MUST 展示 stager 依赖 `windows` 常驻载荷的提示
- **AND** 提示 MUST 指明应使用同一监听器与文件节点生成 Windows Shellcode

#### Scenario: 未生成 windows 直接生成 stager

- **WHEN** 管理员在未生成 Windows Shellcode 的情况下点击生成 stager
- **THEN** 页面 MUST 仍允许生成并按现有接口下载 stager
- **AND** 页面 MUST NOT 因缺少 `windows` 载荷在前端硬阻断该操作
