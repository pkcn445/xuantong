# 玄同作战台 DSH 插件 2.0.0 — 安装说明

1. 解压本目录到任意位置（例如 C:\\dsh-plugins\\dsh-xuantong-2.0.0）。
2. 安装到 DSH 当前 profile，二选一：
   - 打开 DSH 的 Plugins 页面 → Add plugin → 选择本目录；
   - 或执行：plugin_manager action=install_bundle target=<本目录绝对路径>。
3. 刷新 DSH 页面，左侧栏出现「玄同作战台」。
4. 打开面板，填写玄同 master 的 MCP 端点（缺省 http://127.0.0.1:8080/mcp）与 16 位 MCP key
   （在玄同控制台「MCP 服务管理」创建，明文只显示一次）。
5. 在「MCP 工具」页打开「允许 Agent 调用」，Agent 即可用 xuantong / xuantong_ops / xuantong_report。

依赖：DSH（Web GUI 或 Desktop）+ 可访问的玄同 master（MCP 服务已开启）。
安全：仅用于授权的红队演练/教学/受控评估；危险操作仍需在玄同控制台人工审批。

README 见同目录 README.md。
