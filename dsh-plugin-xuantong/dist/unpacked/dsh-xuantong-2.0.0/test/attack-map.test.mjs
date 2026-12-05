// 报告数据包与 ATT&CK 映射的守卫测试。
//
// 报告是交付物：映射规则、打码、矩阵聚合与提示词都必须可复现，
// 这里用固定样本锁定行为，避免改规则时悄悄改变报告口径。

import assert from 'node:assert/strict';
import test from 'node:test';

import {
  TACTICS,
  buildReportPack,
  buildReportPrompt,
  formatReportPackMarkdown,
  maskSecretText,
  techniquesForAudit,
  techniquesForCommand,
  techniquesForTask,
} from '../lib/attack-map.js';

test('命令文本映射到预期 ATT&CK 技术', () => {
  const ids = (command) => techniquesForCommand(command).map((item) => item.id);
  assert.ok(ids('whoami /priv').includes('T1033'));
  assert.ok(ids('whoami /priv').includes('T1069'));
  assert.ok(ids('systeminfo | findstr OS').includes('T1082'));
  assert.ok(ids('ipconfig /all').includes('T1016'));
  assert.ok(ids('netstat -ano').includes('T1049'));
  assert.ok(ids('tasklist').includes('T1057'));
  assert.ok(ids('net user').includes('T1087.001'));
  assert.ok(ids('cmdkey /list').includes('T1555.004'));
  assert.ok(ids('schtasks /create /tn X /tr Y').includes('T1053.005'));
  assert.ok(ids('crontab -l').includes('T1053.003'));
  assert.ok(ids('sudo -l').includes('T1548.003'));
  assert.ok(ids('find / -perm -4000 -type f').includes('T1548.001'));
  assert.ok(ids('psexec \\\\host cmd').includes('T1021.002'));
  assert.ok(ids('powershell -enc AAAA').includes('T1059.001'));
  assert.ok(ids('del /f /q C:\\\\x').includes('T1070.004'));
  // "Model /format:list" 里的 del /f 不是删除命令，不能误判为文件删除。
  const wmicOs = ids('wmic os get Caption,Version /format:list & wmic computersystem get Name,Domain,Model /format:list');
  assert.ok(!wmicOs.includes('T1070.004'));
  assert.ok(wmicOs.includes('T1047'));
  assert.deepEqual(ids('echo hello'), []);
});

test('任务类型码与执行日志动作映射', () => {
  assert.ok(techniquesForTask({ type: '0xA5', task_content: 'x' }).some((item) => item.id === 'T1105'));
  assert.ok(techniquesForTask({ type: '0xA6' }).some((item) => item.id === 'T1041'));
  assert.ok(techniquesForTask({ type: '0xB8' }).some((item) => item.id === 'T1021.002'));
  assert.ok(techniquesForTask({ type: '0xB9' }).some((item) => item.id === 'T1134.001'));
  const audit = techniquesForAudit({ action: 'host_cmd', action_label: '执行命令', content: 'net user' });
  const ids = audit.map((item) => item.id);
  assert.ok(ids.includes('T1059'));
  assert.ok(ids.includes('T1087.001'));
  // mcp_tool_call 的 JSON 参数不重复跑命令规则（主机任务日志已有更准的事件）。
  const mcpCall = techniquesForAudit({
    action: 'mcp_tool_call',
    action_label: 'MCP 工具调用',
    content: '调用工具 {"command":"whoami","host_id":"h1"}（MCP：host.cmd）',
    target_name: 'host.cmd',
  });
  assert.deepEqual(mcpCall, []);
});

test('maskSecretText 打码口令/令牌/长密钥', () => {
  assert.match(maskSecretText('net use \\\\h\\ipc$ /user:admin password=Passw0rd!'), /password=\*\*\*/i);
  assert.match(maskSecretText('cmd --token abcdef123456'), /--token \*\*\*/i);
  assert.match(maskSecretText('Authorization: Bearer abc.def.ghi'), /Bearer \*\*\*/);
  assert.match(maskSecretText('run -p S3cretPass'), /-p \*\*\*/);
  assert.doesNotMatch(maskSecretText('whoami /priv'), /\*\*\*/);
  // 命令里的路径词不能被当成口令掩码掉（历史 bug：cat /etc/passwd 被掩码成 cat /etc/passwd ***）。
  assert.doesNotMatch(maskSecretText('cat /etc/passwd | head -40'), /\*\*\*/);
  assert.match(maskSecretText('cat /etc/passwd | head -40'), /\/etc\/passwd/);
});

test('buildReportPack 聚合主机、事件与 ATT&CK 矩阵', () => {
  const hosts = [
    {
      id: 'h1',
      hostname: 'WIN7',
      os_type: 'windows',
      username: 'SYSTEM',
      online: true,
      entry: 'direct',
      caps: 'lateral_parent_v1',
    },
    {
      id: 'h2',
      hostname: 'LEAF',
      os_type: 'linux',
      username: 'www',
      online: true,
      entry: 'internal',
      lateral: { parent_host_id: 'h1', depth: 1 },
    },
  ];
  const hostTasks = [
    {
      host_id: 'h1',
      tasks: [
        { id: 't1', type: '0xA1', task_content: 'whoami /priv', task_time: 1700000000, result: 'ok', summary: '' },
        { id: 't2', type: '0xA1', task_content: 'schtasks /create /tn X', task_time: 1700000100, result: 'ok' },
        { id: 't3', type: '0xA6', task_content: 'C:\\secret.txt', task_time: 1700000200, result: 'done' },
      ],
    },
  ];
  const audit = [
    {
      action: 'host_cmd',
      action_label: '执行命令',
      content: 'net use \\\\h\\ipc$ password=Passw0rd!',
      target_id: 'h1',
      target_name: 'WIN7',
      username: 'admin',
      user_opt_log_time: 1700000050,
    },
  ];
  const pack = buildReportPack({ days: 7, hosts, hostTasks, audit, runs: [{ run_id: 'r1', title: 't' }] });
  assert.equal(pack.stats.hosts_total, 2);
  assert.equal(pack.stats.hosts_online, 2);
  assert.equal(pack.stats.hosts_internal, 1);
  assert.equal(pack.stats.tasks_total, 3);
  assert.equal(pack.stats.audit_total, 1);
  assert.ok(pack.stats.events_total >= 4);
  assert.ok(pack.stats.techniques_total > 0);
  assert.ok(pack.stats.tactics_covered > 0);
  assert.ok(pack.matrix.length > 0);
  assert.ok(pack.findings.some((item) => /高权限会话/.test(item.title)), 'SYSTEM 会话应产生高权限发现');
  assert.ok(pack.findings.some((item) => /内网横向节点/.test(item.title)), '内网主机应产生横移发现');
  assert.doesNotMatch(JSON.stringify(pack.events), /Passw0rd!/, '报告事件里不得出现明文口令');
  assert.ok(pack.prompt.includes('ATT&CK'));
  assert.ok(pack.prompt.includes('10. 附录'));
  assert.ok(pack.prompt.includes('打码'));
});

test('矩阵按战术顺序输出且技术去重聚合', () => {
  const hostTasks = [
    {
      host_id: 'h1',
      tasks: [
        { id: 'a', type: '0xA1', task_content: 'whoami', task_time: 1700000000 },
        { id: 'b', type: '0xA1', task_content: 'whoami /groups', task_time: 1700000001 },
      ],
    },
  ];
  const pack = buildReportPack({ hosts: [{ id: 'h1', hostname: 'H', username: 'root' }], hostTasks });
  const order = pack.matrix.map((tactic) => TACTICS.findIndex((item) => item.id === tactic.id));
  assert.deepEqual(order, [...order].sort((a, b) => a - b), '矩阵战术顺序应按 ATT&CK 顺序');
  const discovery = pack.matrix.find((tactic) => tactic.id === 'discovery');
  assert.ok(discovery, '应有发现战术');
  const t1033 = discovery.techniques.find((item) => item.id === 'T1033');
  assert.ok(t1033, 'whoami 应映射到 T1033');
  assert.ok(t1033.count >= 2);
  assert.ok(t1033.hosts.includes('H'));
});

test('Markdown 底稿与空数据包不抛异常', () => {
  const empty = buildReportPack({});
  const md = formatReportPackMarkdown(empty);
  assert.match(md, /行动数据包/);
  assert.match(md, /ATT&CK 覆盖矩阵/);
  assert.match(md, /报告生成提示词/);
  const prompt = buildReportPrompt(empty);
  assert.match(prompt, /红队行动报告/);
  assert.match(prompt, /不得编造/);
});
