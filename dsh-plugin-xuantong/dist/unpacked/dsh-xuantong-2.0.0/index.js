/**
 * Host half of the Xuantong bundle.
 *
 * 两层能力：
 *  1. 原始 MCP 桥（xuantong 工具）：把 master 的 MCP 端点以统一 action 暴露给 Agent；
 *  2. 作战编排（xuantong_ops 工具）：预置红队场景 playbook，自动轮询任务结果、
 *     聚合输出、处理审批暂停/续跑并生成报告；同源 HTTP 路由供面板「作战编排」页使用。
 *
 * 连接凭据保存在 DSH 凭据存储，不写进 profile 配置；桥关闭时不注册工具。
 */

import { fileURLToPath } from 'node:url';

import { SKILLS } from './lib/skills.js';
import { loadPlaybooks, toDetail } from './lib/playbooks.js';
import { PlaybookEngine } from './lib/engine.js';
import { gatherReportData } from './lib/report.js';
import { formatReportPackMarkdown } from './lib/attack-map.js';
import {
  McpClient,
  McpError,
  MAX_RESULT_CHARS,
  TOOL_TIMEOUT_MS,
  VERIFY_TIMEOUT_MS,
  asRecord,
  callToolRaw,
  clip,
  maskKey,
  normalizeEndpoint,
  runToolCall,
  verifyConnection,
} from './lib/mcp.js';

const RECORD_KEY = 'xuantong/agent-bridge';
const ROUTE_PREFIX = '/xuantong-agent';
const TOOL_NAME = 'xuantong';
const OPS_TOOL_NAME = 'xuantong_ops';
const VERIFY_TIMEOUT = VERIFY_TIMEOUT_MS;
const MAX_BODY_BYTES = 16 * 1024;
const PLAYBOOK_DIR = fileURLToPath(new URL('./playbooks/', import.meta.url));

export const inject = ['tools', 'credentials', 'webServer'];

function requireString(args, key) {
  const value = args && args[key];
  if (typeof value !== 'string' || !value.trim()) throw new Error(`缺少参数：${key}`);
  return value.trim();
}

async function runAction(creds, args, signal) {
  const action = requireString(args, 'action');
  switch (action) {
    case 'list_tools': {
      const client = new McpClient(creds.endpoint, creds.key);
      const tools = await client.listTools(signal, TOOL_TIMEOUT_MS);
      const lines = tools.map((tool) => {
        const desc = String(tool.description || '').trim();
        return `${tool.name}${desc ? `\n  ${desc}` : ''}`;
      });
      return clip(
        `${lines.join('\n\n')}\n\n共 ${tools.length} 个工具。用 action=call、tool=<name>、arguments=<JSON 对象> 调用任意工具；危险工具会返回 approval_id，用 action=approval_status 轮询。批量/场景化操作优先用 xuantong_ops。`,
        MAX_RESULT_CHARS
      );
    }
    case 'call': {
      const name = requireString(args, 'tool');
      const rawArgs = args.arguments;
      if (rawArgs !== undefined && rawArgs !== null && !asRecord(rawArgs)) {
        throw new Error('arguments 必须是 JSON 对象');
      }
      const toolArgs = asRecord(rawArgs) || {};
      return runToolCall(creds, name, toolArgs, signal);
    }
    case 'overview':
      return runToolCall(creds, 'platform.dashboard', {}, signal);
    case 'list_hosts': {
      const worker = typeof args.worker === 'string' ? args.worker.trim() : '';
      return runToolCall(creds, 'host.list', worker ? { worker } : {}, signal);
    }
    case 'host_detail':
      return runToolCall(creds, 'host.detail', { host_id: requireString(args, 'host_id') }, signal);
    case 'tasklog': {
      const hostId = requireString(args, 'host_id');
      const limit = Number.isInteger(args.limit) && args.limit > 0 ? args.limit : 50;
      return runToolCall(creds, 'host.tasklog', { host_id: hostId, limit }, signal);
    }
    case 'cmd': {
      const out = await callToolRaw(
        creds,
        'host.cmd',
        { host_id: requireString(args, 'host_id'), command: requireString(args, 'command') },
        signal
      );
      const body = clip(out.text, MAX_RESULT_CHARS);
      if (!out.taskId) return body;
      return `task_id=${out.taskId}\n${body}`;
    }
    case 'command': {
      const out = await callToolRaw(
        creds,
        'host.command',
        { host_id: requireString(args, 'host_id'), command: requireString(args, 'command') },
        signal
      );
      const body = clip(out.text, MAX_RESULT_CHARS);
      if (!out.taskId) return body;
      return `task_id=${out.taskId}\n${body}`;
    }
    case 'command_help':
      return runToolCall(creds, 'host.command.help', { host_id: requireString(args, 'host_id') }, signal);
    case 'lateral': {
      const params = {};
      if (typeof args.worker === 'string' && args.worker.trim()) params.worker = args.worker.trim();
      if (typeof args.state === 'string' && args.state.trim()) params.state = args.state.trim();
      return runToolCall(creds, 'host.lateral.list', params, signal);
    }
    case 'topology': {
      const params = {};
      if (typeof args.worker === 'string' && args.worker.trim()) params.worker = args.worker.trim();
      return runToolCall(creds, 'host.topology', params, signal);
    }
    case 'console': {
      return runToolCall(
        creds,
        'worker.console.exec',
        { name: requireString(args, 'worker'), command: requireString(args, 'command') },
        signal
      );
    }
    case 'task_get': {
      const hostId = requireString(args, 'host_id');
      const taskId = requireString(args, 'task_id');
      const params = { host_id: hostId, task_id: taskId };
      if (Number.isInteger(args.offset) && args.offset > 0) params.offset = args.offset;
      if (Number.isInteger(args.limit) && args.limit > 0) params.limit = args.limit;
      return runToolCall(creds, 'host.task.get', params, signal);
    }
    case 'stats': {
      const days = Number.isInteger(args.days) && args.days > 0 ? args.days : 7;
      return runToolCall(creds, 'mcp.stats', { days }, signal);
    }
    case 'nc_hosts': {
      const params = { limit: Number.isInteger(args.limit) && args.limit > 0 ? args.limit : 100 };
      if (typeof args.nc_node === 'string' && args.nc_node.trim()) params.nc_node = args.nc_node.trim();
      return runToolCall(creds, 'nc.host.list', params, signal);
    }
    case 'proxy_forwards': {
      const params = { limit: Number.isInteger(args.limit) && args.limit > 0 ? args.limit : 100 };
      if (typeof args.proxy_node === 'string' && args.proxy_node.trim()) {
        params.proxy_node = args.proxy_node.trim();
      }
      return runToolCall(creds, 'proxy.forward.list', params, signal);
    }
    case 'approvals': {
      const status = typeof args.status === 'string' && args.status.trim() ? args.status.trim() : '';
      return runToolCall(creds, 'mcp.approval.list', status ? { status } : {}, signal);
    }
    case 'approval_status':
      return runToolCall(
        creds,
        'mcp.approval.status',
        { approval_id: requireString(args, 'approval_id') },
        signal
      );
    default:
      throw new Error(`不支持的 action：${action}`);
  }
}

function buildTool(state) {
  return {
    name: TOOL_NAME,
    description:
      '玄同 C2 的 MCP 桥。先用 action=list_tools 查看当前 key 可见的 MCP 工具，再用 action=call、tool=<工具名>、arguments=<JSON 对象> 调用任意工具；也可直接用便捷 action：overview、list_hosts、host_detail、tasklog、cmd、command、command_help、task_get、lateral、topology、console、stats、nc_hosts、proxy_forwards、approvals、approval_status。cmd 走 host.cmd（内部拼 shell），command 走 host.command（整行后门指令：shell / execute / help 或节点扩展指令），两者都会回带任务标识 task_id，用 task_get 按标识精确取回结果；command_help 列出当前监听器支持的后门指令。console 是监听器节点控制台命令。危险操作不会直接执行，会返回 approval_id，需在玄同控制台人工审批后用 approval_status 轮询。场景化的多步操作优先用 xuantong_ops。仅用于授权的安全测试。',
    parameters: {
      type: 'object',
      properties: {
        action: {
          type: 'string',
          enum: [
            'list_tools',
            'call',
            'overview',
            'list_hosts',
            'host_detail',
            'tasklog',
            'cmd',
            'command',
            'command_help',
            'task_get',
            'lateral',
            'topology',
            'console',
            'stats',
            'nc_hosts',
            'proxy_forwards',
            'approvals',
            'approval_status',
          ],
          description:
            'list_tools 发现工具；call 调用任意 MCP 工具；其余为常用便捷操作。',
        },
        tool: { type: 'string', description: 'action=call 时的 MCP 工具名，例如 host.list。' },
        arguments: {
          type: 'object',
          properties: {},
          description: 'action=call 时传给 MCP 工具的 JSON 参数对象。',
        },
        host_id: {
          type: 'string',
          description: '主机标识，用于 host_detail/tasklog/cmd/command/command_help/task_get。',
        },
        worker: {
          type: 'string',
          description:
            'list_hosts/lateral/topology 时可选的监听器节点名；console 必填——控制台命令的目标节点。',
        },
        nc_node: { type: 'string', description: 'nc_hosts 时可选的 NC 节点名。' },
        proxy_node: { type: 'string', description: 'proxy_forwards 时可选的代理节点名。' },
        command: {
          type: 'string',
          description: 'cmd 的 shell 命令（不带 shell 前缀）；command 的整行后门指令；console 的节点控制台命令。',
        },
        state: {
          type: 'string',
          description: 'lateral 的链路状态过滤（pending/active/offline/closed/expired/orphaned）。',
        },
        days: { type: 'integer', description: 'stats 的统计窗口天数，缺省 7、上限 30。' },
        limit: {
          type: 'integer',
          description: 'tasklog 返回条数（缺省 50）；task_get 的结果分片长度；nc_hosts/proxy_forwards 的每页条数（缺省 100）。',
        },
        offset: { type: 'integer', description: 'task_get 时结果文本的分片偏移。' },
        task_id: { type: 'string', description: 'task_get 的任务标识（cmd 返回的 task_id）。' },
        approval_id: { type: 'string', description: 'approval_status 的审批标识。' },
        status: {
          type: 'string',
          enum: ['pending', 'approved', 'rejected', 'expired'],
          description: 'approvals 的状态过滤。',
        },
      },
      required: ['action'],
    },
    output: {
      schema: { type: 'string' },
      render(_args, value) {
        return [{ type: 'text', text: String(value == null ? '' : value) }];
      },
    },
    timeoutMs: TOOL_TIMEOUT_MS,
    async execute(args, exec) {
      const creds = state.current;
      if (!creds || !creds.enabled) throw new Error('玄同 Agent 接入未开启，请先在「玄同会话 → MCP 工具」中打开开关。');
      const values = asRecord(args) || {};
      return runAction(creds, values, exec && exec.signal);
    },
  };
}

// ---------- 作战编排：工具 ----------

function riskTag(risk) {
  if (risk === 'dangerous') return '危险';
  if (risk === 'normal') return '常规';
  return '只读';
}

function formatCatalog(playbooks) {
  const lines = [];
  const groups = new Map();
  for (const playbook of playbooks) {
    const list = groups.get(playbook.category) || [];
    list.push(playbook);
    groups.set(playbook.category, list);
  }
  for (const [category, list] of groups.entries()) {
    lines.push(`## ${list[0].category_label || category}（${category}）`);
    for (const playbook of list) {
      const params = playbook.params
        .map((param) => `${param.name}${param.required ? '*' : ''}`)
        .join(', ');
      lines.push(
        `- ${playbook.id} · ${playbook.name} · ${riskTag(playbook.risk)} · 目标=${playbook.targets} · ${playbook.step_count} 步` +
          `${params ? ` · 参数: ${params}` : ''}`
      );
      lines.push(`  ${playbook.description}`);
    }
    lines.push('');
  }
  lines.push('用 action=show playbook=<id> 看步骤与参数；action=recommend 看当前平台建议；action=run 执行。');
  return lines.join('\n');
}

function formatRun(run, options = {}) {
  const lines = [];
  const elapsed = run.elapsed_ms >= 1000 ? `${(run.elapsed_ms / 1000).toFixed(1)}s` : `${run.elapsed_ms}ms`;
  lines.push(
    `run ${run.run_id} · ${run.title}（${run.playbook}） · status=${run.status} · ${run.progress.done}/${run.progress.total} · ${elapsed}`
  );
  if (run.targets && run.targets.length > 0) {
    lines.push(
      `目标：${run.targets
        .map((target) => `${target.hostname || target.host_id}（${target.host_id}${target.os_type ? ` · ${target.os_type}` : ''}）`)
        .join('、')}`
    );
  }
  if (run.note) lines.push(`说明：${run.note}`);
  lines.push('步骤：');
  run.steps.forEach((step, index) => {
    lines.push(`  [${step.status}] ${index + 1}. ${step.title}${step.summary ? ` — ${step.summary}` : ''}`);
    if (step.error) lines.push(`     错误：${clip(step.error, 240)}`);
    if (options.showOutput) {
      for (const host of step.hosts || []) {
        const label = host.hostname || host.host_id || '';
        const body = String(host.output || '').trim();
        if (!body) continue;
        lines.push(`     - ${label}${host.status === 'failed' ? '（失败）' : ''}: ${clip(body, options.outputLimit || 600)}`);
      }
    }
  });
  if (run.awaiting) {
    lines.push(
      `等待审批：approval_id=${run.awaiting.approval_id}（${run.awaiting.op_id || ''}）—— 请操作员在玄同控制台 #/mcp 批准后执行 action=resume run_id=${run.run_id}。`
    );
  }
  if (run.status === 'running' || run.status === 'awaiting_approval') {
    lines.push(`用 action=status run_id=${run.run_id} 轮询进度；action=report 取完整报告；action=abort 中止。`);
  }
  if (options.includeReport && run.report && (run.status === 'completed' || run.status === 'failed')) {
    lines.push('', '--- 报告 ---', clip(run.report, options.reportLimit || 12000));
  }
  return clip(lines.join('\n'), MAX_RESULT_CHARS);
}

async function buildRecommendation(engine, creds) {
  const client = new McpClient(creds.endpoint, creds.key);
  const [tools, workersPayload] = await Promise.all([
    client.listTools(undefined, TOOL_TIMEOUT_MS).catch(() => []),
    client.call('platform.worker.list', {}).catch(() => ({ payload: null })),
  ]);
  const names = new Set(tools.map((tool) => tool.name));
  const workers = asRecord(workersPayload.payload) && Array.isArray(workersPayload.payload.data)
    ? workersPayload.payload.data
    : [];
  const kinds = new Set(workers.map((worker) => worker.kind));
  let hosts = [];
  try {
    hosts = await engine.listAllHosts(client);
  } catch (err) {
    hosts = [];
  }
  const online = hosts.filter((host) => host.online === true);
  const lines = [];
  lines.push('## 平台就绪度');
  lines.push(`- 节点：${workers.length} 个（${Array.from(kinds).join(' / ') || '无'}）`);
  lines.push(`- 受控主机：${hosts.length} 台，在线 ${online.length} 台`);
  const missingKinds = ['listener', 'file', 'pty', 'nc', 'proxy'].filter((kind) => !kinds.has(kind));
  if (missingKinds.length > 0) lines.push(`- 缺少节点类型：${missingKinds.join('、')}（相关场景会不可用）`);
  if (online.length > 0) {
    lines.push('');
    lines.push('## 在线主机');
    for (const host of online.slice(0, 20)) {
      lines.push(
        `- ${host.hostname || '(未命名)'} · ${host.id} · ${host.os_type || '未知平台'} · ${host.username || ''} · caps=${clip(host.caps || '无', 120)}`
      );
    }
    if (online.length > 20) lines.push(`- …另有 ${online.length - 20} 台`);
  }
  lines.push('');
  lines.push('## 建议场景');
  const primary = online[0];
  for (const playbook of engine.playbooks) {
    const missingTools = playbook.requires.filter((name) => !names.has(name));
    if (missingTools.length > 0) {
      lines.push(`- ${playbook.id}：不可用（缺工具 ${missingTools.join('、')}）`);
      continue;
    }
    if (playbook.targets !== 'none' && !primary) {
      lines.push(`- ${playbook.id}：可用，但当前没有在线主机`);
      continue;
    }
    let hint = '';
    if (playbook.targets === 'host' && primary) hint = `，例如 params={"host_id":"${primary.id}"}`;
    if (playbook.targets === 'hosts') hint = '，例如 params={"targets":"online"}';
    lines.push(`- ${playbook.id} · ${playbook.name} · ${riskTag(playbook.risk)}${hint}`);
  }
  lines.push('');
  lines.push('下一步：action=run playbook=<id> params=<JSON>；或 action=catalog 查看全部场景。');
  return clip(lines.join('\n'), MAX_RESULT_CHARS);
}

function buildOpsTool(state, engine) {
  return {
    name: OPS_TOOL_NAME,
    description:
      '玄同红队场景编排：按预置 playbook 自动执行多步 MCP 调用（任务自动轮询、输出聚合、危险操作审批暂停/续跑、生成 Markdown 报告）。先 action=catalog 看目录、action=recommend 看当前平台可用场景；action=run playbook=<id> params=<JSON> 执行（params 里 host_id 用于单主机场景，targets="online" 或主机数组用于多主机场景）；运行中 action=status、审批后 action=resume、action=report 取报告、action=abort 中止。场景细节加载 skill xuantong-redteam-playbooks。仅用于授权的安全测试。',
    parameters: {
      type: 'object',
      properties: {
        action: {
          type: 'string',
          enum: ['catalog', 'show', 'run', 'status', 'runs', 'report', 'resume', 'abort', 'recommend'],
          description: 'catalog 目录；show 详情；run 执行；status 查运行；runs 最近运行；report 取报告；resume 审批后续跑；abort 中止；recommend 平台建议。',
        },
        playbook: { type: 'string', description: 'playbook id，例如 host-triage（catalog 返回）。' },
        params: {
          type: 'object',
          properties: {},
          description:
            'run 的参数对象：单主机场景 host_id=<32位hex>；多主机场景 targets="online" 或 ["id1","id2"]；其余参数见 action=show。',
        },
        run_id: { type: 'string', description: '运行标识：status/report/resume/abort 使用。' },
        wait_ms: {
          type: 'integer',
          description: 'run 时最多等待多少毫秒（缺省 90000，上限 300000）；到时仍在跑则返回 running 状态与 run_id。',
        },
        category: { type: 'string', description: 'catalog 可按分类过滤（recon/credential/privesc/lateral/persistence/collection/cleanup/report/chain）。' },
      },
      required: ['action'],
    },
    output: {
      schema: { type: 'string' },
      render(_args, value) {
        return [{ type: 'text', text: String(value == null ? '' : value) }];
      },
    },
    timeoutMs: TOOL_TIMEOUT_MS,
    async execute(args, exec) {
      const creds = state.current;
      if (!creds || !creds.enabled) throw new Error('玄同 Agent 接入未开启，请先在「玄同会话 → MCP 工具」中打开开关。');
      const values = asRecord(args) || {};
      const action = requireString(values, 'action');
      switch (action) {
        case 'catalog': {
          let playbooks = engine.playbooks;
          if (typeof values.category === 'string' && values.category.trim()) {
            const wanted = values.category.trim();
            playbooks = playbooks.filter((playbook) => playbook.category === wanted || playbook.category_label === wanted);
          }
          return formatCatalog(playbooks.map((playbook) => engine.detail(playbook.id) || playbook));
        }
        case 'show': {
          const detail = engine.detail(requireString(values, 'playbook'));
          if (!detail) throw new Error(`未找到 playbook：${values.playbook}`);
          return clip(JSON.stringify(detail, null, 2), MAX_RESULT_CHARS);
        }
        case 'run': {
          const playbook = requireString(values, 'playbook');
          const waitMs = Number.isInteger(values.wait_ms) && values.wait_ms > 0 ? values.wait_ms : 90000;
          const run = await engine.start(playbook, asRecord(values.params) || {}, {
            waitMs: Math.min(waitMs, 300000),
          });
          return formatRun(run, { includeReport: run.status === 'completed' || run.status === 'failed', showOutput: false });
        }
        case 'status': {
          const run = engine.getRun(requireString(values, 'run_id'));
          if (!run) throw new Error(`未找到运行：${values.run_id}`);
          return formatRun(run, { showOutput: true, outputLimit: 500 });
        }
        case 'runs': {
          const runs = engine.listRuns();
          if (runs.length === 0) return '暂无运行记录。';
          return runs
            .map(
              (run) =>
                `${run.run_id} · ${run.title} · ${run.status} · ${run.progress.done}/${run.progress.total} · ${new Date(
                  run.started_at
                ).toLocaleString()}`
            )
            .join('\n');
        }
        case 'report': {
          const run = engine.getRun(requireString(values, 'run_id'));
          if (!run) throw new Error(`未找到运行：${values.run_id}`);
          if (!run.report) return `运行 ${run.run_id} 尚未结束（status=${run.status}），暂时没有报告。`;
          return clip(run.report, MAX_RESULT_CHARS);
        }
        case 'resume': {
          const run = await engine.resume(requireString(values, 'run_id'));
          return formatRun(run, { showOutput: true, outputLimit: 500 });
        }
        case 'abort': {
          const run = engine.abort(requireString(values, 'run_id'));
          return formatRun(run, { showOutput: false });
        }
        case 'recommend':
          return buildRecommendation(engine, creds);
        default:
          throw new Error(`不支持的 action：${action}`);
      }
    },
  };
}

// ---------- 行动报告（ATT&CK 映射 + 报告提示词） ----------

function buildReportTool(state, engine) {
  return {
    name: 'xuantong_report',
    description:
      '生成红队行动报告的「事实数据包」：从平台采集主机清单、任务日志、执行日志、回传文件、后门产物、拓扑与调用统计，按内置 ATT&CK 规则映射到技战术矩阵，并附一份 Cobalt Strike 风格报告生成提示词。AI 依据返回的数据包与提示词撰写最终报告（不得编造；凭据自动打码）。format=markdown 返回可读底稿，format=json 返回结构化数据。需要 Agent 接入已开启。',
    parameters: {
      type: 'object',
      properties: {
        days: { type: 'integer', description: '时间窗口天数（审计日志与调用统计，缺省 7，上限 30）。' },
        task_limit: { type: 'integer', description: '每台主机采集的任务日志条数（缺省 40）。' },
        host_ids: {
          type: 'array',
          items: { type: 'string' },
          description: '只统计指定主机（可空=全部受控主机）。',
        },
        include_prompt: { type: 'boolean', description: '是否在 Markdown 底稿末尾附报告生成提示词（缺省 true）。' },
        format: { type: 'string', enum: ['markdown', 'json'], description: '输出格式（缺省 markdown）。' },
      },
      required: [],
    },
    output: {
      schema: { type: 'string' },
      render(_args, value) {
        return [{ type: 'text', text: String(value == null ? '' : value) }];
      },
    },
    timeoutMs: TOOL_TIMEOUT_MS,
    async execute(args, exec) {
      const creds = state.current;
      if (!creds || !creds.enabled) throw new Error('玄同 Agent 接入未开启，请先在「玄同会话 → MCP 工具」中打开开关。');
      const values = asRecord(args) || {};
      const pack = await gatherReportData(creds, engine, values);
      if (String(values.format || 'markdown') === 'json') {
        return clip(JSON.stringify(pack, null, 2), MAX_RESULT_CHARS);
      }
      const markdown = formatReportPackMarkdown(pack, { includePrompt: values.include_prompt !== false });
      return clip(markdown, MAX_RESULT_CHARS);
    },
  };
}

// ---------- HTTP 路由 ----------

function readJsonBody(req) {
  return new Promise((resolve, reject) => {
    let size = 0;
    const chunks = [];
    req.on('data', (chunk) => {
      size += chunk.length;
      if (size > MAX_BODY_BYTES) {
        reject(new Error('请求体过大'));
        req.destroy();
        return;
      }
      chunks.push(chunk);
    });
    req.on('end', () => {
      const raw = Buffer.concat(chunks).toString('utf8');
      if (!raw.trim()) {
        resolve({});
        return;
      }
      try {
        const parsed = JSON.parse(raw);
        if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
          reject(new Error('请求体必须是 JSON 对象'));
          return;
        }
        resolve(parsed);
      } catch (err) {
        reject(new Error('请求体不是合法 JSON'));
      }
    });
    req.on('error', reject);
  });
}

function sendJson(res, status, body) {
  if (res.writableEnded) return;
  const payload = JSON.stringify(body);
  res.writeHead(status, {
    'Content-Type': 'application/json; charset=utf-8',
    'Cache-Control': 'no-store',
    'Content-Length': Buffer.byteLength(payload),
  });
  res.end(payload);
}

function requestRejection(ctx, req) {
  const connection = ctx.get('connection');
  if (!connection || typeof connection.requestRejection !== 'function') return undefined;
  try {
    return connection.requestRejection({ headers: req.headers });
  } catch (err) {
    return 403;
  }
}

function sendEngineError(res, err) {
  const code = err && err.code ? String(err.code) : '';
  sendJson(res, 200, {
    ok: false,
    code: code || 'INTERNAL',
    error: err && err.message ? err.message : String(err),
  });
}

function matchRoute(pathname) {
  if (pathname === `${ROUTE_PREFIX}/status`) return { name: 'status' };
  if (pathname === `${ROUTE_PREFIX}/enable`) return { name: 'enable' };
  if (pathname === `${ROUTE_PREFIX}/disable`) return { name: 'disable' };
  if (pathname === `${ROUTE_PREFIX}/playbooks`) return { name: 'playbooks' };
  const playbookMatch = new RegExp(`^${ROUTE_PREFIX}/playbooks/([a-z0-9-]+)$`).exec(pathname);
  if (playbookMatch) return { name: 'playbook', id: playbookMatch[1] };
  if (pathname === `${ROUTE_PREFIX}/runs`) return { name: 'runs' };
  const runMatch = new RegExp(`^${ROUTE_PREFIX}/runs/(run_[a-z0-9_]+)$`).exec(pathname);
  if (runMatch) return { name: 'run', id: runMatch[1] };
  const actionMatch = new RegExp(`^${ROUTE_PREFIX}/runs/(run_[a-z0-9_]+)/(abort|resume)$`).exec(pathname);
  if (actionMatch) return { name: `run-${actionMatch[2]}`, id: actionMatch[1] };
  return { name: 'unknown' };
}

function attachRoutes(ctx, state, syncTool, engine, playbooks) {
  const webServer = ctx.get('webServer');
  if (!webServer || typeof webServer.register !== 'function') return;

  async function handle(req, res) {
    const rejection = requestRejection(ctx, req);
    if (rejection) {
      sendJson(res, rejection, { ok: false, error: '未授权访问' });
      return;
    }
    let url;
    try {
      url = new URL(req.url || '/', 'http://localhost');
    } catch (err) {
      sendJson(res, 400, { ok: false, error: '非法请求路径' });
      return;
    }
    const route = matchRoute(url.pathname);

    if (route.name === 'status' && req.method === 'GET') {
      const record = await ctx.credentials.readRecord(RECORD_KEY);
      const payload = record && record.kind === 'grant' ? asRecord(record.payload) : null;
      const enabled = Boolean(payload && payload.enabled && payload.endpoint && payload.key);
      sendJson(res, 200, {
        ok: true,
        enabled,
        endpoint: enabled ? String(payload.endpoint) : '',
        key_mask: enabled ? maskKey(payload.key) : '',
        updated_at: enabled && Number(payload.updated_at) ? Number(payload.updated_at) : 0,
        tool: TOOL_NAME,
        ops_tool: OPS_TOOL_NAME,
        playbook_count: playbooks.length,
      });
      return;
    }

    if (route.name === 'enable' && req.method === 'POST') {
      let body;
      try {
        body = await readJsonBody(req);
      } catch (err) {
        sendJson(res, 400, { ok: false, error: err.message });
        return;
      }
      const endpoint = normalizeEndpoint(body.endpoint);
      const key = String(body.key || '').trim();
      if (!endpoint) {
        sendJson(res, 200, { ok: false, error: '端点地址无效' });
        return;
      }
      if (!key) {
        sendJson(res, 200, { ok: false, error: 'MCP key 不能为空' });
        return;
      }
      const creds = { enabled: true, endpoint, key, updated_at: Date.now() };
      try {
        await verifyConnection(creds);
      } catch (err) {
        sendJson(res, 200, { ok: false, error: err && err.message ? err.message : String(err) });
        return;
      }
      try {
        syncTool(creds);
      } catch (err) {
        sendJson(res, 200, { ok: false, error: err && err.message ? err.message : String(err) });
        return;
      }
      try {
        await ctx.credentials.modifyRecord(RECORD_KEY, async () => ({
          kind: 'grant',
          payload: { enabled: true, endpoint, key, updated_at: creds.updated_at },
        }));
      } catch (err) {
        syncTool(null);
        sendJson(res, 200, { ok: false, error: `保存凭据失败：${err && err.message ? err.message : err}` });
        return;
      }
      sendJson(res, 200, {
        ok: true,
        enabled: true,
        endpoint,
        key_mask: maskKey(key),
        updated_at: creds.updated_at,
        tool: TOOL_NAME,
        ops_tool: OPS_TOOL_NAME,
        playbook_count: playbooks.length,
      });
      return;
    }

    if (route.name === 'disable' && req.method === 'POST') {
      syncTool(null);
      try {
        await ctx.credentials.deleteRecord(RECORD_KEY);
      } catch (err) {
        sendJson(res, 200, { ok: false, error: `清除凭据失败：${err && err.message ? err.message : err}` });
        return;
      }
      sendJson(res, 200, { ok: true, enabled: false, tool: TOOL_NAME, ops_tool: OPS_TOOL_NAME });
      return;
    }

    if (route.name === 'playbooks' && req.method === 'GET') {
      const locale = url.searchParams.get('locale') === 'en' ? 'en' : 'zh';
      sendJson(res, 200, { ok: true, playbooks: engine.catalog(locale) });
      return;
    }

    if (route.name === 'playbook' && req.method === 'GET') {
      const detail = engine.detail(route.id);
      if (!detail) {
        sendJson(res, 200, { ok: false, code: 'NOT_FOUND', error: `未找到 playbook：${route.id}` });
        return;
      }
      sendJson(res, 200, { ok: true, playbook: detail });
      return;
    }

    if (route.name === 'runs' && req.method === 'GET') {
      sendJson(res, 200, { ok: true, runs: engine.listRuns() });
      return;
    }

    if (route.name === 'runs' && req.method === 'POST') {
      let body;
      try {
        body = await readJsonBody(req);
      } catch (err) {
        sendJson(res, 400, { ok: false, error: err.message });
        return;
      }
      try {
        const playbook = String(body.playbook || '').trim();
        if (!playbook) throw Object.assign(new Error('缺少参数：playbook'), { code: 'BAD_REQUEST' });
        const params = asRecord(body.params) || {};
        const waitMs = Number.isInteger(body.wait_ms) && body.wait_ms > 0 ? Math.min(body.wait_ms, 120000) : 0;
        const run = await engine.start(playbook, params, { waitMs });
        sendJson(res, 200, { ok: true, run });
      } catch (err) {
        sendEngineError(res, err);
      }
      return;
    }

    if (route.name === 'run' && req.method === 'GET') {
      const run = engine.getRun(route.id);
      if (!run) {
        sendJson(res, 200, { ok: false, code: 'NOT_FOUND', error: `未找到运行：${route.id}` });
        return;
      }
      sendJson(res, 200, { ok: true, run });
      return;
    }

    if (route.name === 'run-abort' && req.method === 'POST') {
      try {
        sendJson(res, 200, { ok: true, run: engine.abort(route.id) });
      } catch (err) {
        sendEngineError(res, err);
      }
      return;
    }

    if (route.name === 'run-resume' && req.method === 'POST') {
      try {
        sendJson(res, 200, { ok: true, run: await engine.resume(route.id) });
      } catch (err) {
        sendEngineError(res, err);
      }
      return;
    }

    sendJson(res, 404, { ok: false, error: '未知的作战编排接口' });
  }

  ctx.effect(
    () =>
      webServer.register({
        kind: 'prefix',
        path: ROUTE_PREFIX,
        handler: (req, res) => {
          Promise.resolve(handle(req, res)).catch((err) => {
            try {
              sendJson(res, 500, { ok: false, error: err && err.message ? err.message : String(err) });
            } catch (ignored) {
              /* response already finished */
            }
          });
        },
      }),
    'xuantong: agent bridge route'
  );
}

// ---------- 技能 ----------

function registerSkills(ctx) {
  if (typeof ctx.inject !== 'function') return;
  ctx.inject(['skills'], (skillsCtx) => {
    for (const skill of SKILLS) {
      skillsCtx.effect(
        () =>
          skillsCtx.skills.register({
            name: skill.name,
            description: skill.description,
            whenToUse: skill.whenToUse,
            content: skill.content,
            source: 'custom',
            invocation: { modelInvocable: true, userInvocable: true },
            provider: 'xuantong',
            metadata: { plugin: '@local/dsh-xuantong', category: 'c2-operations' },
          }),
        `xuantong: skill ${skill.name}`
      );
    }
  });
}

// ---------- 插件入口 ----------

export function apply(ctx) {
  const { playbooks, errors } = loadPlaybooks(PLAYBOOK_DIR);
  for (const message of errors) console.warn(`xuantong: playbook 定义被忽略：${message}`);

  const state = { current: null };
  const engine = new PlaybookEngine({
    playbooks,
    getCreds: () => state.current,
    logger: (message) => console.log(`xuantong: ${message}`),
  });
  let toolDispose = null;
  let disposed = false;

  function syncTool(creds) {
    if (disposed) return;
    state.current = creds && creds.enabled ? creds : null;
    if (toolDispose) {
      toolDispose();
      toolDispose = null;
    }
    if (state.current) {
      const disposeRaw = ctx.tools.register(buildTool(state));
      const disposeOps = ctx.tools.register(buildOpsTool(state, engine));
      const disposeReport = ctx.tools.register(buildReportTool(state, engine));
      toolDispose = () => {
        disposeRaw();
        disposeOps();
        disposeReport();
      };
    }
  }

  ctx.effect(
    () => () => {
      disposed = true;
      state.current = null;
      if (toolDispose) {
        toolDispose();
        toolDispose = null;
      }
    },
    'xuantong: agent tool lifecycle'
  );

  attachRoutes(ctx, state, syncTool, engine, playbooks);
  registerSkills(ctx);

  void (async () => {
    try {
      const record = await ctx.credentials.readRecord(RECORD_KEY);
      const payload = record && record.kind === 'grant' ? asRecord(record.payload) : null;
      if (payload && payload.enabled && payload.endpoint && payload.key) {
        syncTool({
          enabled: true,
          endpoint: String(payload.endpoint),
          key: String(payload.key),
          updated_at: Number(payload.updated_at) || 0,
        });
      }
    } catch (err) {
      console.warn('xuantong: 读取 Agent 接入凭据失败', err);
    }
  })();
}
