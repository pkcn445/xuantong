/**
 * ATT&CK 映射与红队报告数据包。
 *
 * 报告能力由两条腿组成：
 *  1. 程序化部分（本文件）：把平台事实（主机、任务日志、执行日志、文件/产物、
 *     拓扑、调用统计）规整成「行动数据包」，并按内置规则映射到 ATT&CK 技战术矩阵；
 *  2. 叙述部分（提示词）：数据包末尾附一份 Cobalt Strike 风格的报告生成提示词，
 *     AI 只依据数据包里的证据写报告，不臆造主机/时间/技术编号。
 *
 * 规则表是「保守匹配」：宁可少标，也不把普通命令硬套成攻击技术；每条命中都带
 * 证据原文（打码后）供人工复核。
 */

/** ATT&CK Enterprise 战术顺序（报告矩阵按此排序）。 */
export const TACTICS = [
  { id: 'reconnaissance', name: '侦察', name_en: 'Reconnaissance' },
  { id: 'resource-development', name: '资源开发', name_en: 'Resource Development' },
  { id: 'initial-access', name: '初始访问', name_en: 'Initial Access' },
  { id: 'execution', name: '执行', name_en: 'Execution' },
  { id: 'persistence', name: '持久化', name_en: 'Persistence' },
  { id: 'privilege-escalation', name: '权限提升', name_en: 'Privilege Escalation' },
  { id: 'defense-evasion', name: '防御规避', name_en: 'Defense Evasion' },
  { id: 'credential-access', name: '凭据访问', name_en: 'Credential Access' },
  { id: 'discovery', name: '发现', name_en: 'Discovery' },
  { id: 'lateral-movement', name: '横向移动', name_en: 'Lateral Movement' },
  { id: 'collection', name: '收集', name_en: 'Collection' },
  { id: 'command-and-control', name: '命令与控制', name_en: 'Command and Control' },
  { id: 'exfiltration', name: '数据外泄', name_en: 'Exfiltration' },
  { id: 'impact', name: '影响', name_en: 'Impact' },
];

const TACTIC_INDEX = new Map(TACTICS.map((tactic, index) => [tactic.id, index]));

/** 常用技术清单：id → {名称, 战术}。只收录规则会用到的。 */
const TECHNIQUES = {
  T1592: { name: 'Gather Victim Host Information', tactic: 'reconnaissance' },
  T1590: { name: 'Gather Victim Network Information', tactic: 'reconnaissance' },
  T1595: { name: 'Active Scanning', tactic: 'reconnaissance' },
  T1587: { name: 'Develop Capabilities', tactic: 'resource-development' },
  T1608: { name: 'Stage Capabilities', tactic: 'resource-development' },
  T1078: { name: 'Valid Accounts', tactic: 'initial-access' },
  T1133: { name: 'External Remote Services', tactic: 'initial-access' },
  T1059: { name: 'Command and Scripting Interpreter', tactic: 'execution' },
  'T1059.001': { name: 'PowerShell', tactic: 'execution' },
  'T1059.003': { name: 'Windows Command Shell', tactic: 'execution' },
  'T1059.004': { name: 'Unix Shell', tactic: 'execution' },
  T1047: { name: 'Windows Management Instrumentation', tactic: 'execution' },
  T1106: { name: 'Native API', tactic: 'execution' },
  T1053: { name: 'Scheduled Task/Job', tactic: 'persistence' },
  'T1053.003': { name: 'Cron', tactic: 'persistence' },
  'T1053.005': { name: 'Scheduled Task', tactic: 'persistence' },
  'T1543.003': { name: 'Windows Service', tactic: 'persistence' },
  T1136: { name: 'Create Account', tactic: 'persistence' },
  'T1547.001': { name: 'Registry Run Keys / Startup Folder', tactic: 'persistence' },
  'T1548.001': { name: 'Setuid and Setgid', tactic: 'privilege-escalation' },
  'T1548.003': { name: 'Sudo and Sudo Caching', tactic: 'privilege-escalation' },
  T1068: { name: 'Exploitation for Privilege Escalation', tactic: 'privilege-escalation' },
  'T1134.001': { name: 'Token Impersonation/Theft', tactic: 'privilege-escalation' },
  T1055: { name: 'Process Injection', tactic: 'defense-evasion' },
  T1620: { name: 'Reflective Code Loading', tactic: 'defense-evasion' },
  T1027: { name: 'Obfuscated Files or Information', tactic: 'defense-evasion' },
  'T1070.004': { name: 'File Deletion', tactic: 'defense-evasion' },
  'T1070.001': { name: 'Clear Windows Event Logs', tactic: 'defense-evasion' },
  T1070: { name: 'Indicator Removal', tactic: 'defense-evasion' },
  'T1562.001': { name: 'Disable or Modify Tools', tactic: 'defense-evasion' },
  T1112: { name: 'Modify Registry', tactic: 'defense-evasion' },
  T1140: { name: 'Deobfuscate/Decode Files or Information', tactic: 'defense-evasion' },
  T1036: { name: 'Masquerading', tactic: 'defense-evasion' },
  T1003: { name: 'OS Credential Dumping', tactic: 'credential-access' },
  'T1003.001': { name: 'LSASS Memory', tactic: 'credential-access' },
  'T1003.008': { name: '/etc/passwd and /etc/shadow', tactic: 'credential-access' },
  'T1555.004': { name: 'Windows Credential Manager', tactic: 'credential-access' },
  'T1555.001': { name: 'Keychain', tactic: 'credential-access' },
  'T1552.001': { name: 'Credentials In Files', tactic: 'credential-access' },
  'T1552.003': { name: 'Bash History', tactic: 'credential-access' },
  'T1552.004': { name: 'Private Keys', tactic: 'credential-access' },
  T1110: { name: 'Brute Force', tactic: 'credential-access' },
  T1082: { name: 'System Information Discovery', tactic: 'discovery' },
  T1033: { name: 'System Owner/User Discovery', tactic: 'discovery' },
  'T1087.001': { name: 'Local Account Discovery', tactic: 'discovery' },
  'T1087.002': { name: 'Domain Account Discovery', tactic: 'discovery' },
  T1016: { name: 'System Network Configuration Discovery', tactic: 'discovery' },
  T1049: { name: 'System Network Connections Discovery', tactic: 'discovery' },
  T1057: { name: 'Process Discovery', tactic: 'discovery' },
  T1007: { name: 'System Service Discovery', tactic: 'discovery' },
  T1012: { name: 'Query Registry', tactic: 'discovery' },
  T1083: { name: 'File and Directory Discovery', tactic: 'discovery' },
  T1046: { name: 'Network Service Discovery', tactic: 'discovery' },
  T1069: { name: 'Permission Groups Discovery', tactic: 'discovery' },
  'T1069.001': { name: 'Local Groups', tactic: 'discovery' },
  T1518: { name: 'Software Discovery', tactic: 'discovery' },
  'T1518.001': { name: 'Security Software Discovery', tactic: 'discovery' },
  T1135: { name: 'Network Share Discovery', tactic: 'discovery' },
  'T1021.001': { name: 'Remote Desktop Protocol', tactic: 'lateral-movement' },
  'T1021.002': { name: 'SMB/Windows Admin Shares', tactic: 'lateral-movement' },
  'T1021.004': { name: 'SSH', tactic: 'lateral-movement' },
  T1021: { name: 'Remote Services', tactic: 'lateral-movement' },
  'T1021.006': { name: 'Windows Remote Management', tactic: 'lateral-movement' },
  T1570: { name: 'Lateral Tool Transfer', tactic: 'lateral-movement' },
  T1005: { name: 'Data from Local System', tactic: 'collection' },
  T1560: { name: 'Archive Collected Data', tactic: 'collection' },
  'T1560.001': { name: 'Archive via Utility', tactic: 'collection' },
  T1074: { name: 'Data Staged', tactic: 'collection' },
  T1113: { name: 'Screen Capture', tactic: 'collection' },
  T1071: { name: 'Application Layer Protocol', tactic: 'command-and-control' },
  'T1071.001': { name: 'Web Protocols', tactic: 'command-and-control' },
  T1090: { name: 'Proxy', tactic: 'command-and-control' },
  T1095: { name: 'Non-Application Layer Protocol', tactic: 'command-and-control' },
  T1571: { name: 'Non-Standard Port', tactic: 'command-and-control' },
  T1105: { name: 'Ingress Tool Transfer', tactic: 'command-and-control' },
  T1041: { name: 'Exfiltration Over C2 Channel', tactic: 'exfiltration' },
  T1048: { name: 'Exfiltration Over Alternative Protocol', tactic: 'exfiltration' },
  T1485: { name: 'Data Destruction', tactic: 'impact' },
  T1489: { name: 'Service Stop', tactic: 'impact' },
  T1529: { name: 'System Shutdown/Reboot', tactic: 'impact' },
  T1531: { name: 'Account Access Removal', tactic: 'impact' },
};

/** 命令文本 → 技术编号的匹配规则（保守、按证据可解释）。 */
const COMMAND_RULES = [
  { re: /whoami\s*\/priv/i, ids: ['T1033', 'T1069'] },
  { re: /whoami/i, ids: ['T1033'] },
  { re: /systeminfo/i, ids: ['T1082'] },
  { re: /\b(uname|hostnamectl|cat \/proc\/version)\b/i, ids: ['T1082'] },
  { re: /wmic\s+os\s+get/i, ids: ['T1082'] },
  { re: /wmic\s+qfe/i, ids: ['T1082', 'T1518'] },
  { re: /net\s+user\s+\S+\s+\/delete/i, ids: ['T1531'] },
  { re: /net\s+user/i, ids: ['T1087.001'] },
  { re: /net\s+localgroup/i, ids: ['T1069.001'] },
  { re: /net\s+group/i, ids: ['T1069', 'T1087.002'] },
  { re: /net\s+session|net\s+share/i, ids: ['T1135'] },
  { re: /\bnet\s+use\b/i, ids: ['T1021.002'] },
  { re: /ipconfig|\bip\s+a\b|ifconfig/i, ids: ['T1016'] },
  { re: /ip\s+route|route\s+print|arp\s+-a/i, ids: ['T1016'] },
  { re: /netstat|\bss\s+-/i, ids: ['T1049'] },
  { re: /tasklist|\bps\s+(aux|-ef|ax)\b/i, ids: ['T1057'] },
  { re: /sc\s+query|systemctl\s+list-units|service\s+--status/i, ids: ['T1007'] },
  { re: /schtasks/i, ids: ['T1053.005'] },
  { re: /crontab|cat \/etc\/cron|\/etc\/cron\./i, ids: ['T1053.003'] },
  { re: /cmdkey/i, ids: ['T1555.004'] },
  { re: /reg\s+query/i, ids: ['T1012'] },
  { re: /reg\s+add|regedit/i, ids: ['T1112'] },
  { re: /sudo\s+-l|sudo\s+-n/i, ids: ['T1548.003', 'T1069'] },
  { re: /find\s+\/.*-perm\s+-4000|getcap/i, ids: ['T1548.001'] },
  { re: /cat\s+\/etc\/passwd|getent\s+passwd/i, ids: ['T1087.001'] },
  { re: /cat\s+\/etc\/shadow/i, ids: ['T1003.008'] },
  { re: /bash_history|zsh_history|history\b/i, ids: ['T1552.003'] },
  { re: /id_rsa|\.ssh|private key/i, ids: ['T1552.004'] },
  { re: /\benv\b|set\s*\|\s*findstr/i, ids: ['T1552.001'] },
  { re: /mimikatz|lsass|procdump|sekurlsa/i, ids: ['T1003.001'] },
  { re: /psexec|ADMIN\$|IPC\$/i, ids: ['T1021.002', 'T1570'] },
  { re: /\bssh\s+/i, ids: ['T1021.004'] },
  { re: /winrm|wmic\s+\/node/i, ids: ['T1021.006'] },
  { re: /powershell/i, ids: ['T1059.001'] },
  { re: /cmd(\.exe)?\s+\/c/i, ids: ['T1059.003'] },
  { re: /bash\s+-c|sh\s+-c/i, ids: ['T1059.004'] },
  { re: /\bwmic\b/i, ids: ['T1047'] },
  { re: /sc\s+(create|config|start|stop)/i, ids: ['T1543.003'] },
  { re: /taskkill|kill\s+-9|killall/i, ids: ['T1489'] },
  { re: /shutdown|reboot|init\s+[06]/i, ids: ['T1529'] },
  { re: /certutil|bitsadmin|\bcurl\b|\bwget\b/i, ids: ['T1105'] },
  { re: /base64\s+-d|certutil\s+-decode/i, ids: ['T1140'] },
  { re: /upx|garble|mangle/i, ids: ['T1027'] },
  { re: /\bnmap\b|masscan/i, ids: ['T1046'] },
  { re: /wmic\s+\/namespace:.*SecurityCenter2|tasklist.*(MsMpEng|csagent)/i, ids: ['T1518.001'] },
  { re: /icacls|chmod|chown/i, ids: ['T1083'] },
  { re: /schtasks\s+\/delete|(?:^|[&|;]\s*)(?:del|erase)\s+\/f\b|(?:^|[&|;]\s*)rm\s+-[a-z]*f\b|(?:^|[&|;]\s*)rmdir\b/i, ids: ['T1070.004'] },
  { re: /rm\s+-rf\s+\/|format\s+[a-z]:|diskpart/i, ids: ['T1485'] },
  { re: /dir\s+\/|^dir\b|\bls\s+-|\bfind\s+\//i, ids: ['T1083'] },
  { re: /type\s+%|cat\s+~/i, ids: ['T1083'] },
  { re: /whoami\s+\/groups/i, ids: ['T1069.001'] },
  { re: /query\s+user|\bw\b|who\s+-a/i, ids: ['T1033'] },
  { re: /wevtutil|Clear-EventLog|auditpol/i, ids: ['T1070.001'] },
  { re: /netsh|firewall/i, ids: ['T1562.001'] },
];

/** 任务类型码 → 技术编号（与后门任务类型对齐）。 */
const TASK_TYPE_RULES = {
  '0xA1': ['T1059'],
  '0xA2': ['T1057'],
  '0xA3': ['T1055'],
  '0xA4': ['T1083'],
  '0xA5': ['T1105'],
  '0xA6': ['T1005', 'T1041'],
  '0xA7': ['T1070.004'],
  '0xA8': ['T1620', 'T1105'],
  '0xA9': ['T1560.001'],
  '0xAA': ['T1489'],
  '0xAB': ['T1055', 'T1562.001'],
  '0xB0': ['T1036'],
  '0xB1': ['T1074'],
  '0xB2': ['T1106'],
  '0xB3': ['T1059'],
  '0xB4': ['T1055'],
  '0xB5': ['T1090'],
  '0xB6': ['T1021.002', 'T1570'],
  '0xB7': ['T1021.002'],
  '0xB8': ['T1021.002', 'T1570'],
  '0xB9': ['T1134.001'],
  '0x001': ['T1070'],
};

/** 执行日志动作 → 技术编号（未知动作按标签关键字兜底）。 */
const AUDIT_ACTION_RULES = {
  host_cmd: ['T1059'],
  host_command: ['T1059'],
  plugin_load: ['T1620', 'T1105'],
  plugin_kill: ['T1489'],
  inject: ['T1055'],
  clone: ['T1055'],
  upload: ['T1105'],
  download: ['T1005', 'T1041'],
  file_upload: ['T1105'],
  file_download: ['T1041'],
  file_del: ['T1070.004'],
  lateral_create: ['T1021', 'T1570'],
  lateral_exec: ['T1021.002', 'T1570'],
  lateral_start: ['T1021'],
  token_steal: ['T1134.001'],
  token_make: ['T1134.001'],
  proxy_create: ['T1090'],
  pty: ['T1059'],
  nc_session: ['T1059'],
  implant_generate: ['T1587'],
  user_add: ['T1136'],
  user_del: ['T1531'],
  log_clear: ['T1070'],
  mcp_tool_call: [],
  worker_add: [],
  worker_remove: [],
  login: [],
  logout: [],
};

/** 打码：报告里不能出现口令、token、key（保留可读性）。 */
export function maskSecretText(input) {
  let text = String(input == null ? '' : input);
  // 赋值形态：password=xxx / token: xxx
  text = text.replace(/((?:pass(?:word)?|passwd|pwd|token|secret|api[_-]?key|access[_-]?key)\s*[=:]\s*)(\S+)/gi, '$1***');
  // 选项形态：--password xxx / --token xxx（只处理带前缀的开关，避免把 /etc/passwd 之类路径误伤）
  text = text.replace(
    /((?:^|\s)--?(?:pass(?:word)?|passwd|pwd|token|secret|api[_-]?key|access[_-]?key)\s+)(?![=:])(\S+)/gi,
    '$1***'
  );
  text = text.replace(/(\s-p\s+)(?!-)\S+/g, '$1***');
  text = text.replace(/(Authorization:\s*Bearer\s+)\S+/gi, '$1***');
  text = text.replace(/\b([A-Za-z0-9+/]{24,}={0,2})\b/g, (match) => (match.length > 32 ? '***' : match));
  return text;
}

function clip(text, limit) {
  const value = String(text == null ? '' : text);
  return value.length > limit ? `${value.slice(0, limit)}…` : value;
}

/** 把技术编号数组变成 {id, name, tactic} 对象数组（去重、保持战术顺序）。 */
export function techniqueObjects(ids) {
  const seen = new Set();
  const out = [];
  for (const id of ids || []) {
    if (seen.has(id)) continue;
    const record = TECHNIQUES[id];
    if (!record) continue;
    seen.add(id);
    out.push({ id, name: record.name, tactic: record.tactic });
  }
  out.sort((a, b) => (TACTIC_INDEX.get(a.tactic) || 0) - (TACTIC_INDEX.get(b.tactic) || 0));
  return out;
}

/** 命令文本 → 技术对象数组。 */
export function techniquesForCommand(command) {
  const text = String(command || '');
  const ids = [];
  for (const rule of COMMAND_RULES) {
    if (rule.re.test(text)) ids.push(...rule.ids);
  }
  return techniqueObjects(ids);
}

/** 任务日志一条 → 技术对象数组（类型码规则 + 命令文本规则）。 */
export function techniquesForTask(task) {
  const ids = [];
  const type = String(task.type || '').trim();
  if (TASK_TYPE_RULES[type]) ids.push(...TASK_TYPE_RULES[type]);
  const content = String(task.task_content || '');
  if (type === '0xA1' || type === '0xB2' || type === '0xB3' || !type) {
    ids.push(...techniquesForCommand(content).map((item) => item.id));
  } else if (content) {
    ids.push(...techniquesForCommand(content).map((item) => item.id));
  }
  return techniqueObjects(ids);
}

/** 执行日志一条 → 技术对象数组。
 *
 * mcp_tool_call 只按动作映射，不把 JSON 参数里的命令再跑一遍命令规则：
 * 同一次操作在主机任务日志里已有更准确的事件，重复映射会让矩阵次数虚高。
 */
export function techniquesForAudit(item) {
  const action = String(item.action || '').trim();
  const ids = [];
  if (AUDIT_ACTION_RULES[action]) ids.push(...AUDIT_ACTION_RULES[action]);
  if (action !== 'mcp_tool_call') {
    const content = `${item.action_label || ''} ${item.content || ''} ${item.target_name || ''}`;
    ids.push(...techniquesForCommand(content).map((entry) => entry.id));
    if (ids.length === 0) {
      if (/命令|command/i.test(content)) ids.push('T1059');
      if (/插件|plugin|bof/i.test(content)) ids.push('T1620');
      if (/文件|file/i.test(content)) ids.push('T1105');
    }
  }
  return techniqueObjects(ids);
}

function eventTimeSeconds(value) {
  const num = Number(value) || 0;
  if (num <= 0) return 0;
  // 任务时间与审计时间都是 Unix 秒；毫秒值做一次归一。
  return num > 100000000000 ? Math.floor(num / 1000) : num;
}

function isoTime(seconds) {
  if (!seconds) return '';
  const date = new Date(seconds * 1000);
  const pad = (n) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(
    date.getMinutes()
  )}:${pad(date.getSeconds())}`;
}

/**
 * 构造行动数据包。
 *
 * 输入全部来自 MCP 工具结果；缺失字段按「未采集」处理，不臆造。
 */
export function buildReportPack(input) {
  const now = new Date();
  const hosts = Array.isArray(input.hosts) ? input.hosts : [];
  const hostByID = new Map();
  for (const host of hosts) {
    const id = String(host.id || host.host_id || '');
    if (!id) continue;
    hostByID.set(id, {
      host_id: id,
      hostname: String(host.hostname || ''),
      os_type: String(host.os_type || ''),
      os_version: String(host.os_version || ''),
      username: String(host.username || ''),
      local_ip: String(host.local_ip || ''),
      remote_ip: String(host.remote_ip || ''),
      online: host.online === true,
      alive_time: Number(host.alive_time) || 0,
      entry: String(host.entry || 'direct'),
      worker: String(host.worker || ''),
      caps: String(host.caps || ''),
      lateral: host.lateral || null,
    });
  }

  const events = [];
  const taskEvents = Array.isArray(input.hostTasks) ? input.hostTasks : [];
  for (const entry of taskEvents) {
    const host = hostByID.get(String(entry.host_id || '')) || null;
    for (const task of Array.isArray(entry.tasks) ? entry.tasks : []) {
      const techniques = techniquesForTask(task);
      events.push({
        source: 'host_task',
        time: eventTimeSeconds(task.task_time || task.task_time_ms),
        host_id: String(entry.host_id || host?.host_id || ''),
        hostname: host ? host.hostname : '',
        type: String(task.type || ''),
        action: String(task.action || task.summary || ''),
        detail: maskSecretText(clip(String(task.task_content || task.summary || ''), 240)),
        result: maskSecretText(clip(String(task.result || ''), 240)),
        operator: String(task.username || ''),
        techniques,
      });
    }
  }
  const audit = Array.isArray(input.audit) ? input.audit : [];
  for (const item of audit) {
    const techniques = techniquesForAudit(item);
    // target_type=mcp_tool 时 target_name 是工具名，不是主机名，不能当主机统计。
    const hostLike = item.target_type !== 'mcp_tool' ? String(item.target_name || '') : '';
    events.push({
      source: 'audit',
      time: eventTimeSeconds(item.user_opt_log_time),
      host_id: hostLike ? String(item.target_id || '') : '',
      hostname: hostLike,
      type: '',
      action: String(item.action_label || item.action || ''),
      detail: maskSecretText(clip(`${item.content || ''} ${item.result || ''}`.trim(), 240)),
      result: String(item.result || ''),
      operator: String(item.username || ''),
      techniques,
    });
  }
  events.sort((a, b) => a.time - b.time);

  // ATT&CK 矩阵：按战术分组，技术聚合次数、主机与证据。
  const matrix = new Map(TACTICS.map((tactic) => [tactic.id, { ...tactic, techniques: new Map() }]));
  for (const event of events) {
    for (const technique of event.techniques) {
      const tactic = matrix.get(technique.tactic);
      if (!tactic) continue;
      const entry = tactic.techniques.get(technique.id) || {
        id: technique.id,
        name: technique.name,
        tactic: technique.tactic,
        count: 0,
        hosts: new Set(),
        samples: [],
      };
      entry.count += 1;
      if (event.hostname || event.host_id) entry.hosts.add(event.hostname || event.host_id);
      if (entry.samples.length < 3 && (event.detail || event.action)) {
        entry.samples.push({
          time: event.time,
          host: event.hostname || event.host_id,
          text: clip(event.detail || event.action, 160),
        });
      }
      tactic.techniques.set(technique.id, entry);
    }
  }
  const matrixOut = Array.from(matrix.values())
    .map((tactic) => ({
      id: tactic.id,
      name: tactic.name,
      name_en: tactic.name_en,
      techniques: Array.from(tactic.techniques.values())
        .sort((a, b) => b.count - a.count || a.id.localeCompare(b.id))
        .map((entry) => ({
          ...entry,
          hosts: Array.from(entry.hosts),
        })),
    }))
    .filter((tactic) => tactic.techniques.length > 0);

  const techniqueIDs = new Set();
  for (const tactic of matrixOut) for (const technique of tactic.techniques) techniqueIDs.add(technique.id);

  const findings = [];
  for (const host of hostByID.values()) {
    const privileged = /system|root|admin/i.test(host.username);
    if (privileged) {
      findings.push({
        severity: 'high',
        host: host.hostname || host.host_id,
        title: `高权限会话（${host.username}）`,
        evidence: `host_id=${host.host_id}，平台 ${host.os_type || '未知'}，入口 ${host.entry}`,
        suggestion: '收敛该会话来源、轮换其凭据，并复核该主机上的持久化项。',
      });
    }
    if (host.entry === 'internal') {
      findings.push({
        severity: 'medium',
        host: host.hostname || host.host_id,
        title: '内网横向节点',
        evidence: `经父级链路接入（${host.lateral?.parent_host_id || '父级未知'}，深度 ${host.lateral?.depth ?? '?'}）`,
        suggestion: '复核内网分段与 SMB/SSH 横向通道，限制管理共享。',
      });
    }
  }
  if (techniqueIDs.size === 0) {
    findings.push({
      severity: 'info',
      title: '未映射到 ATT&CK 技术',
      evidence: '当前窗口内的任务/审计日志没有命中内置规则，可能尚未产生可观测动作。',
      suggestion: '先跑 host-triage / full-chain 场景或检查任务日志时间窗口。',
    });
  }

  const stats = {
    hosts_total: hostByID.size,
    hosts_online: Array.from(hostByID.values()).filter((host) => host.online).length,
    hosts_internal: Array.from(hostByID.values()).filter((host) => host.entry === 'internal').length,
    tasks_total: taskEvents.reduce((sum, item) => sum + (Array.isArray(item.tasks) ? item.tasks.length : 0), 0),
    audit_total: audit.length,
    events_total: events.length,
    techniques_total: techniqueIDs.size,
    tactics_covered: matrixOut.length,
    files: Array.isArray(input.files) ? input.files.length : 0,
    artifacts: Array.isArray(input.artifacts) ? input.artifacts.length : 0,
    runs: Array.isArray(input.runs) ? input.runs.length : 0,
  };

  const pack = {
    generated_at: isoTime(Math.floor(now.getTime() / 1000)),
    window_days: Number(input.days) || 7,
    stats,
    hosts: Array.from(hostByID.values()),
    nodes: Array.isArray(input.nodes) ? input.nodes : [],
    topology: input.topology || null,
    files: (Array.isArray(input.files) ? input.files : []).map((file) => ({
      filename: String(file.filename || file.name || ''),
      size: Number(file.size || file.size_bytes || 0) || 0,
      sha256: String(file.sha256 || ''),
    })),
    artifacts: (Array.isArray(input.artifacts) ? input.artifacts : []).map((item) => ({
      filename: String(item.filename || ''),
      os: String(item.os || ''),
      size: Number(item.size_bytes || item.size || 0) || 0,
    })),
    runs: (Array.isArray(input.runs) ? input.runs : []).map((run) => ({
      run_id: run.run_id,
      playbook: run.playbook,
      title: run.title,
      status: run.status,
      started_at: run.started_at,
      elapsed_ms: run.elapsed_ms,
    })),
    events,
    matrix: matrixOut,
    findings,
  };
  pack.prompt = buildReportPrompt(pack);
  return pack;
}

/** 报告生成提示词：交给 AI 按 ATT&CK 矩阵写 CS 风格报告。 */
export function buildReportPrompt(pack) {
  const stats = (pack && pack.stats) || {};
  return `你是红队行动的指挥/报告撰写者。请只依据本数据包生成一份 Cobalt Strike 风格的《红队行动报告》（Markdown，中文），不得编造主机、时间、技术编号或执行结果；数据缺失处标注「未采集/不可用」。

## 报告结构（必须按顺序）
1. 行动摘要（Executive Summary）：作战目标、时间窗（最近 ${pack?.window_days || 7} 天）、涉及主机与最高影响，3-6 条要点。
2. 授权与范围：说明这是授权演练；列出本次数据包覆盖的主机、节点与数据来源（任务日志/执行日志/文件/产物/拓扑）。
3. 攻击路径：用「入口 → 执行 → 提权/凭据 → 横向 → 持久化 → 收集/外传」的链式描述，每一步注明证据来源（主机名 + 任务/事件）。
4. 资产与战果清单：表格列 hostname / IP / OS / 账户权限 / 入口（直连/内网）/ 关键 caps / 在线状态。
5. ATT&CK 技战术矩阵：严格使用数据包 matrix 里的 tactic/technique（ID + 英文名 + 中文说明可自行补充），每行给出：技术 ID、名称、命中次数、涉及主机、证据摘要。按战术顺序排列，不要新增未出现的技术。
6. 关键发现（Findings）：每条给严重度（高/中/低）、主机、现象、证据（打码后的命令/输出摘要）、影响、修复建议。至少覆盖：高权限会话、内网横向节点、凭据暴露面、持久化面、防护缺口。
7. 时间线：按时间正序列出关键动作（时间、主机、动作、操作者、结果），长日志只保留关键节点。
8. 防御建议：按 ATT&CK 覆盖矩阵给出检测/阻断优先级（例如对 T1059/T1021.002/T1053.005 的日志与规则），并与数据包里未覆盖的战术做差距分析。
9. 清理与遗留：列出已清理/未清理项、仍在的转发/链路/持久化/回传文件，给出收尾清单。
10. 附录：任务 ID、playbook run_id、回传文件清单、数据来源说明。

## 硬性要求
- 凭据、口令、哈希、token、key 一律打码（如 ad***n:Abc***、Bearer ***）；报告任何位置都不得出现明文。
- ATT&CK 编号只能来自数据包 matrix，若某技术证据不足则降级为「疑似」或删除。
- 用量化数据：在线主机 ${stats.hosts_online ?? '?'}/${stats.hosts_total ?? '?'}、事件 ${stats.events_total ?? '?'} 条、覆盖战术 ${stats.tactics_covered ?? '?'} 个、技术 ${stats.techniques_total ?? '?'} 个。
- 语言专业、克制；不夸大成果，未成功/未验证的动作明确标注。
- 输出为完整 Markdown 报告正文（含标题、目录、表格），不要输出解释性前后缀。`;
}

/** 数据包 → 给 AI 阅读的 Markdown 底稿（含矩阵与提示词）。 */
export function formatReportPackMarkdown(pack, options = {}) {
  const lines = [];
  lines.push(`# 行动数据包（${pack.generated_at}）`);
  lines.push('');
  lines.push(
    `- 时间窗：最近 ${pack.window_days} 天\n- 主机：${pack.stats.hosts_total} 台（在线 ${pack.stats.hosts_online}，内网 ${pack.stats.hosts_internal}）` +
      `\n- 事件：${pack.stats.events_total} 条（主机任务 ${pack.stats.tasks_total} / 执行日志 ${pack.stats.audit_total}）` +
      `\n- ATT&CK：覆盖 ${pack.stats.tactics_covered} 个战术、${pack.stats.techniques_total} 个技术` +
      `\n- 回传文件：${pack.stats.files}；产物：${pack.stats.artifacts}；playbook 运行：${pack.stats.runs}`
  );
  lines.push('');
  lines.push('## 主机清单');
  lines.push('');
  if (pack.hosts.length === 0) {
    lines.push('（未采集到主机）');
  } else {
    lines.push('| 主机 | host_id | 平台 | 账户 | 入口 | 在线 |');
    lines.push('|---|---|---|---|---|---|');
    for (const host of pack.hosts) {
      lines.push(
        `| ${host.hostname || '-'} | ${host.host_id} | ${host.os_type || '-'} | ${host.username || '-'} | ${
          host.entry === 'internal' ? '内网' : '直连'
        } | ${host.online ? '是' : '否'} |`
      );
    }
  }
  lines.push('');
  lines.push('## ATT&CK 覆盖矩阵');
  lines.push('');
  if (pack.matrix.length === 0) {
    lines.push('（当前窗口内没有映射到 ATT&CK 技术的动作）');
  } else {
    for (const tactic of pack.matrix) {
      lines.push(`### ${tactic.name}（${tactic.name_en}）`);
      lines.push('');
      lines.push('| Technique | 名称 | 次数 | 主机 | 证据 |');
      lines.push('|---|---|---|---|---|');
      for (const technique of tactic.techniques) {
        const sample = technique.samples[0] ? technique.samples[0].text.replace(/\|/g, '\\|') : '';
        lines.push(
          `| ${technique.id} | ${technique.name} | ${technique.count} | ${technique.hosts.join(', ') || '-'} | ${clip(sample, 120)} |`
        );
      }
      lines.push('');
    }
  }
  lines.push('## 时间线（最近 200 条）');
  lines.push('');
  const timeline = pack.events.slice(-200);
  if (timeline.length === 0) {
    lines.push('（无事件）');
  } else {
    lines.push('| 时间 | 主机 | 来源 | 动作 | 证据 |');
    lines.push('|---|---|---|---|---|');
    for (const event of timeline) {
      lines.push(
        `| ${isoTime(event.time) || '-'} | ${event.hostname || event.host_id || '-'} | ${event.source} | ${String(
          event.action || ''
        ).replace(/\|/g, '\\|')} | ${String(event.detail || '').replace(/\|/g, '\\|')} |`
      );
    }
  }
  lines.push('');
  lines.push('## 关键发现');
  lines.push('');
  if (pack.findings.length === 0) {
    lines.push('（无自动发现，请人工复核）');
  } else {
    for (const finding of pack.findings) {
      lines.push(`- [${finding.severity}] ${finding.title}${finding.host ? `（${finding.host}）` : ''}：${finding.evidence}；建议：${finding.suggestion}`);
    }
  }
  if (options.includePrompt !== false) {
    lines.push('');
    lines.push('## 报告生成提示词（交给 AI）');
    lines.push('');
    lines.push('```text');
    lines.push(pack.prompt);
    lines.push('```');
  }
  return lines.join('\n');
}
