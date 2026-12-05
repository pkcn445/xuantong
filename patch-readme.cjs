const fs = require('fs');
const p = 'dsh-plugin-xuantong/README.md';
let s = fs.readFileSync(p, 'utf8');
const start = s.indexOf('工具目录（以 master 注册表为准');
const end = s.indexOf('### 对接时的边界');
if (start < 0 || end < 0) throw new Error('markers not found');
const replacement = `工具目录共 **96 个**，按 master 注册表分为：平台/节点 12、受控主机 22、AI 终端中转 10、文件与插件 13、后门生成 8、NC 5、代理 6、执行日志 3、用户与角色 13、MCP 服务 8。完整路由 → 工具映射、风险档与参数见 [docs/mcp-tools.md](../docs/mcp-tools.md)。

插件直接使用的工具：

| 工具 | 用途 |
|---|---|
| \`platform.worker.list\` | 节点台账；NC/代理页签按 \`kind\` 选节点 |
| \`host.list\` / \`host.tasklog\` / \`host.cmd\` / \`host.task.get\` | 受控主机列表、任务日志、命令下发、按 \`task_id\` 取回 |
| \`nc.host.list\` | NC 反弹主机列表（在线优先） |
| \`proxy.forward.list\` | 端口转发列表 |
| \`mcp.approval.list\` / \`mcp.approval.status\` | 本 key 的审批记录与状态轮询 |
| \`mcp.stats\` | 调用统计（总量/成功率/趋势/按工具明细） |

其余工具（终端中转、文件直传、插件、后门生成、用户/角色、日志、MCP 设置等）通过「MCP 工具」页浏览，Agent 侧用 \`action=call\` 直接调用。

`;
s = s.slice(0, start) + replacement + s.slice(end);
fs.writeFileSync(p, s);
console.log('replaced tool table');
