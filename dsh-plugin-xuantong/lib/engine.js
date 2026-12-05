/**
 * 作战编排引擎（Host 半）。
 *
 * 把「一串 MCP 调用」变成可被 AI 或面板一键执行的 run：
 *  - 解析目标主机与平台（Windows / Linux 命令变体自动选择）；
 *  - 任务类工具（host.cmd）自动轮询 host.task.get 取回执行结果；
 *  - 遇到危险操作审批（approval_id）暂停，resume 时用 mcp.approval.status 取结果继续；
 *  - 步骤级错误策略（continue / abort）、超时、边界裁剪；
 *  - 运行结束生成 Markdown 报告。
 *
 * run 只存内存（插件重载即清空），最多保留 20 条。
 */

import { McpClient, approvalIDOf, asRecord, clip, extractTaskID } from './mcp.js';
import { toDetail, toSummary } from './playbooks.js';

const MAX_RUNS = 20;
const DEFAULT_STEP_TIMEOUT_SECONDS = 180;
const DEFAULT_POLL_INTERVAL_SECONDS = 2;
const DEFAULT_TOOL_TIMEOUT_SECONDS = 120;
const APPROVAL_POLL_TIMEOUT_MS = 120 * 60 * 1000; // 审批记录 TTL 默认 600 秒，给足余量
const MAX_STEP_OUTPUT = 6000;
const MAX_REPORT_CHARS = 48 * 1024;
const MAX_HOST_OUTPUT_IN_REPORT = 3000;

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

function nowMs() {
  return Date.now();
}

function iso(ms) {
  if (!ms) return '';
  const date = new Date(ms);
  const pad = (n) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(
    date.getMinutes()
  )}:${pad(date.getSeconds())}`;
}

function newRunID() {
  const stamp = Date.now().toString(36);
  const rand = Math.random().toString(36).slice(2, 6);
  return `run_${stamp}_${rand}`;
}

/** 去重并截断长输出。 */
function cutOutput(value) {
  const text = String(value == null ? '' : value);
  if (text.length <= MAX_STEP_OUTPUT) return { output: text, truncated: false };
  return { output: `${text.slice(0, MAX_STEP_OUTPUT)}\n…（已截断，原文 ${text.length} 字符）`, truncated: true };
}

function formatPayload(payload, text) {
  if (payload === null || payload === undefined) return clip(String(text || ''), MAX_STEP_OUTPUT);
  try {
    return clip(JSON.stringify(payload, null, 2), MAX_STEP_OUTPUT);
  } catch (err) {
    return clip(String(text || ''), MAX_STEP_OUTPUT);
  }
}

/** 读取 payload 里的点分路径（用于 poll.until_field）。 */
function readPath(value, path) {
  if (!path) return undefined;
  let current = value;
  for (const part of String(path).split('.')) {
    if (current == null) return undefined;
    current = current[part];
  }
  return current;
}

/** 模板替换：$target / $host_id / 参数名 / $steps.<id>.<字段> / $last.<字段>。 */
export function resolveTemplate(value, context) {
  if (typeof value === 'string') {
    // 整个字符串就是一个参数引用时保留原始类型（数字/布尔/数组），
    // 否则 mcp.stats{days:"$days"} 这类整数参数会被当成字符串拒绝。
    const direct = /^\$([a-z][a-z0-9_]*)$/i.exec(value);
    if (direct) {
      const name = direct[1];
      if (name === 'target') return String(context.host_id || '');
      if (context.params && Object.prototype.hasOwnProperty.call(context.params, name)) {
        return context.params[name];
      }
      return '';
    }
    return value.replace(/\$([a-z][a-z0-9_]*(?:\.[a-z0-9_]+)*)/gi, (whole, name) => {
      if (name === 'target') return String(context.host_id || '');
      const parts = name.split('.');
      const vars = context.vars || {};
      if (parts[0] === 'steps' && parts.length >= 3) {
        const key = `steps.${parts[1]}.${parts.slice(2).join('.')}`;
        const valueOfVar = vars[key];
        return valueOfVar === undefined || valueOfVar === null ? '' : String(valueOfVar);
      }
      if (parts[0] === 'last' && parts.length >= 2) {
        const valueOfVar = vars[`last.${parts.slice(1).join('.')}`];
        return valueOfVar === undefined || valueOfVar === null ? '' : String(valueOfVar);
      }
      if (name === 'host_id' && context.params && context.params.host_id !== undefined) {
        return String(context.params.host_id);
      }
      const raw = context.params ? context.params[name] : undefined;
      if (raw === undefined || raw === null) return '';
      if (Array.isArray(raw)) return raw.join(',');
      return String(raw);
    });
  }
  if (Array.isArray(value)) return value.map((item) => resolveTemplate(item, context));
  if (value && typeof value === 'object') {
    const out = {};
    for (const [key, item] of Object.entries(value)) out[key] = resolveTemplate(item, context);
    return out;
  }
  return value;
}

/** 去掉解析后为空的参数：可选参数未传时不把空串塞给工具（避免误判成非法值）。 */
function compactArgs(args) {
  const out = {};
  for (const [key, value] of Object.entries(args || {})) {
    if (value === null || value === undefined) continue;
    if (typeof value === 'string' && value === '') continue;
    out[key] = value;
  }
  return out;
}

/** 记录步骤产物里的任务标识等变量，供后续步骤以 $steps.<id>.<字段> 引用。 */
function recordStepVars(run, stepID, payload, hostID) {
  const record = asRecord(payload);
  if (!record) return;
  if (typeof record.task_id === 'string' && record.task_id.trim()) {
    run._vars[`steps.${stepID}.task_id`] = record.task_id.trim();
    run._vars['last.task_id'] = record.task_id.trim();
    if (hostID) run._vars['last.host_id'] = hostID;
  }
  if (typeof record.output === 'string') {
    run._vars[`steps.${stepID}.output`] = record.output;
  }
}

/** 快照里对凭据类参数做掩码（执行仍用内存里的真实值）。 */
function maskParams(params) {
  const out = {};
  for (const [key, value] of Object.entries(params || {})) {
    if (/pass|secret|token|key|cred/i.test(key) && typeof value === 'string' && value) {
      out[key] = '***';
      continue;
    }
    out[key] = value;
  }
  return out;
}

function isListenerKind(kind) {
  return kind === 'listener' || kind === 'http';
}

/** 参数校验：必填、枚举、类型转换；返回 { params, error }。 */
export function validateParams(playbook, input) {
  const raw = asRecord(input) || {};
  const params = {};
  for (const [name, schema] of Object.entries(playbook.params)) {
    let value = raw[name];
    if (value === undefined && schema.default !== undefined) value = schema.default;
    if (value === undefined || value === null || value === '') {
      if (schema.required) return { params, error: `缺少参数 ${name}（${schema.description}）` };
      continue;
    }
    // targets 支持数组或字符串 online：不能按普通 string 参数强转。
    if (name === 'targets' && (Array.isArray(value) || value === 'online')) {
      params.targets = Array.isArray(value) ? value.map((item) => String(item)) : 'online';
      continue;
    }
    if (schema.type === 'integer') {
      const num = Number(value);
      if (!Number.isFinite(num)) return { params, error: `参数 ${name} 必须是整数` };
      params[name] = Math.trunc(num);
      continue;
    }
    if (schema.type === 'boolean') {
      params[name] = value === true || value === 'true' || value === 1 || value === '1';
      continue;
    }
    if (schema.type === 'enum') {
      const text = String(value);
      if (Array.isArray(schema.enum) && !schema.enum.includes(text)) {
        return { params, error: `参数 ${name} 只能是 ${schema.enum.join(' / ')}` };
      }
      params[name] = text;
      continue;
    }
    params[name] = String(value);
  }
  // 允许调用方传额外参数（作为 $xxx 模板变量），但要求是基本类型。
  for (const [name, value] of Object.entries(raw)) {
    if (params[name] !== undefined || name in playbook.params) continue;
    if (typeof value === 'string' || typeof value === 'number' || typeof value === 'boolean') {
      params[name] = value;
    }
  }
  if (playbook.targets === 'hosts') {
    const targets = params.targets;
    if (targets !== undefined && targets !== 'online' && typeof targets !== 'string') {
      if (!Array.isArray(targets) || targets.some((item) => typeof item !== 'string')) {
        return { params, error: 'targets 必须是主机标识数组或 "online"' };
      }
    }
  }
  return { params, error: '' };
}

export class PlaybookEngine {
  constructor(options) {
    this.playbooks = options.playbooks || [];
    this.byID = new Map(this.playbooks.map((item) => [item.id, item]));
    this.getCreds = options.getCreds;
    this.logger = options.logger || (() => {});
    this.runs = new Map();
  }

  client() {
    const creds = this.getCreds();
    if (!creds || !creds.enabled || !creds.endpoint || !creds.key) {
      const err = new Error('Agent 接入未开启：请先在玄同会话面板「MCP 工具」页打开开关。');
      err.code = 'AGENT_DISABLED';
      throw err;
    }
    return new McpClient(creds.endpoint, creds.key);
  }

  catalog(locale) {
    return this.playbooks.map((item) => {
      const summary = toSummary(item);
      if (locale === 'en') summary.category_label = summary.category;
      return summary;
    });
  }

  get(id) {
    const playbook = this.byID.get(String(id || ''));
    return playbook || null;
  }

  detail(id) {
    const playbook = this.get(id);
    return playbook ? toDetail(playbook) : null;
  }

  listRuns() {
    return Array.from(this.runs.values())
      .sort((a, b) => b.started_at - a.started_at)
      .slice(0, MAX_RUNS)
      .map((run) => this.snapshot(run));
  }

  getRun(runID) {
    const run = this.runs.get(String(runID || ''));
    return run ? this.snapshot(run) : null;
  }

  /** 启动一次运行；返回快照（可能仍在 running）。 */
  async start(playbookID, inputParams, options = {}) {
    const playbook = this.get(playbookID);
    if (!playbook) {
      const err = new Error(`未找到 playbook：${playbookID}`);
      err.code = 'NOT_FOUND';
      throw err;
    }
    const { params, error } = validateParams(playbook, inputParams);
    if (error) {
      const err = new Error(error);
      err.code = 'BAD_REQUEST';
      throw err;
    }
    const client = this.client();
    const run = {
      run_id: newRunID(),
      playbook: playbook.id,
      title: playbook.name,
      status: 'running',
      started_at: nowMs(),
      finished_at: 0,
      params,
      targets: [],
      progress: { done: 0, total: playbook.steps.length },
      awaiting: null,
      steps: playbook.steps.map((step) => ({
        id: step.id,
        title: step.title,
        type: step.type,
        risk: step.risk,
        status: 'pending',
        started_at: 0,
        finished_at: 0,
        summary: '',
        hosts: [],
        error: '',
      })),
      report: '',
      note: '',
      _definition: playbook,
      _client: client,
      _tools: new Set(),
      _vars: {},
      _aborted: false,
      _resume: null,
    };
    this.runs.set(run.run_id, run);
    this.prune();
    const execution = this.execute(run).catch((err) => {
      run.status = 'failed';
      run.finished_at = nowMs();
      run.note = `运行异常：${err && err.message ? err.message : err}`;
      this.logger(`playbook run ${run.run_id} 异常：${err && err.stack ? err.stack : err}`);
    });
    run._execution = execution;
    const waitMs = Number(options.waitMs) > 0 ? Number(options.waitMs) : 0;
    if (waitMs > 0) {
      await this.waitFor(run, waitMs);
    } else {
      await Promise.resolve();
    }
    return this.snapshot(run);
  }

  prune() {
    if (this.runs.size <= MAX_RUNS) return;
    const finished = Array.from(this.runs.values())
      .filter((run) => run.status !== 'running' && run.status !== 'awaiting_approval')
      .sort((a, b) => a.started_at - b.started_at);
    while (this.runs.size > MAX_RUNS && finished.length > 0) {
      const run = finished.shift();
      this.runs.delete(run.run_id);
    }
    // 还有超出（全在跑）时删最旧的已结束以外不再强删，避免杀掉进行中的运行。
  }

  async waitFor(run, waitMs) {
    const deadline = nowMs() + Math.max(0, Number(waitMs) || 0);
    while (nowMs() < deadline) {
      if (run.status !== 'running' && run.status !== 'awaiting_approval') break;
      await sleep(250);
    }
    return this.snapshot(run);
  }

  abort(runID) {
    const run = this.runs.get(String(runID || ''));
    if (!run) {
      const err = new Error(`未找到运行：${runID}`);
      err.code = 'NOT_FOUND';
      throw err;
    }
    if (run.status === 'running' || run.status === 'awaiting_approval') {
      run._aborted = true;
      run.note = '操作员已中止运行';
      if (run.status === 'awaiting_approval') run.status = 'aborted';
      run.awaiting = null;
      if (run._resume) {
        const resolve = run._resume;
        run._resume = null;
        resolve({ aborted: true });
      }
    }
    return this.snapshot(run);
  }

  /** 审批暂停后继续：查 mcp.approval.status，pending 时保持暂停。 */
  async resume(runID) {
    const run = this.runs.get(String(runID || ''));
    if (!run) {
      const err = new Error(`未找到运行：${runID}`);
      err.code = 'NOT_FOUND';
      throw err;
    }
    if (run.status !== 'awaiting_approval' || !run.awaiting) {
      return this.snapshot(run);
    }
    const approvalId = run.awaiting.approval_id;
    const outcome = await this.checkApproval(run, approvalId);
    if (outcome.pending) {
      run.note = '审批仍在等待操作员在玄同控制台处理。';
      return this.snapshot(run);
    }
    run.note = '';
    if (run._resume) {
      const resolve = run._resume;
      run._resume = null;
      resolve(outcome);
    }
    // 给执行协程一点时间推进。
    await sleep(200);
    return this.snapshot(run);
  }

  async checkApproval(run, approvalId) {
    try {
      const res = await run._client.call('mcp.approval.status', { approval_id: approvalId });
      const payload = asRecord(res.payload);
      if (!res.ok || !payload) {
        return { approved: false, reason: clip(res.text, 500) || '查询审批状态失败' };
      }
      const status = String(payload.status || '');
      if (status === 'pending') return { pending: true, status };
      if (status === 'approved') {
        const message = String(payload.message || '');
        if (message.startsWith('执行失败')) {
          return { approved: false, reason: message };
        }
        return { approved: true, status, result: payload.result, message };
      }
      if (status === 'rejected') return { approved: false, reason: '操作员拒绝执行' };
      if (status === 'expired') return { approved: false, reason: '审批超时自动过期' };
      return { approved: false, reason: `未知审批状态：${status}` };
    } catch (err) {
      return { approved: false, reason: err && err.message ? err.message : String(err) };
    }
  }

  async execute(run) {
    const playbook = run._definition;
    try {
      const tools = await run._client.listTools();
      run._tools = new Set(tools.map((tool) => tool.name));
      const missing = playbook.requires.filter((name) => !run._tools.has(name));
      if (missing.length > 0) {
        throw new Error(
          `缺少 MCP 工具：${missing.join('、')}。可能原因：节点未添加/未探活、账号缺权限点、节点能力未升级；` +
            '可先用 xuantong_ops action=catalog 或 xuantong action=list_tools 核对。'
        );
      }
      run.targets = await this.resolveTargets(run, playbook);
    } catch (err) {
      run.status = 'failed';
      run.note = err && err.message ? err.message : String(err);
      for (const step of run.steps) {
        if (step.status === 'pending') {
          step.status = 'skipped';
          step.error = run.note;
        }
      }
      run.finished_at = nowMs();
      run.report = this.buildReport(run);
      return;
    }

    for (let index = 0; index < playbook.steps.length; index += 1) {
      if (run._aborted) {
        run.status = 'aborted';
        break;
      }
      const definition = playbook.steps[index];
      const step = run.steps[index];
      const context = { params: run.params, host_id: '', vars: run._vars };
      step.status = 'running';
      step.started_at = nowMs();
      try {
        const outcome = await this.runStep(run, definition, step, context);
        if (outcome.aborted) {
          step.status = 'skipped';
          step.error = '运行已中止';
          run.status = 'aborted';
          break;
        }
        if (outcome.awaiting) {
          step.status = 'awaiting_approval';
          const decision = await this.pauseForApproval(run, step, outcome.awaiting);
          if (decision.aborted || run._aborted) {
            step.status = 'skipped';
            run.status = 'aborted';
            break;
          }
          if (!decision.approved) {
            step.status = 'failed';
            step.error = decision.reason || '审批未通过';
            step.finished_at = nowMs();
            if (definition.on_error === 'abort') {
              run.status = 'failed';
              break;
            }
            run.progress.done += 1;
            continue;
          }
          // 审批通过：把审批执行结果当作本次调用结果继续解析。
          await this.applyApprovedResult(run, definition, step, context, decision.result);
        } else {
          await this.applyOutcome(step, outcome);
        }
        step.finished_at = nowMs();
        step.status = step.status === 'running' ? 'ok' : step.status;
      } catch (err) {
        step.status = 'failed';
        step.finished_at = nowMs();
        step.error = err && err.message ? err.message : String(err);
        step.summary = `失败：${clip(step.error, 200)}`;
        if (definition.on_error === 'abort') {
          run.status = 'failed';
          break;
        }
      }
      run.progress.done += 1;
    }

    if (run.status === 'running') run.status = 'completed';
    if (run._aborted && run.status !== 'failed') run.status = 'aborted';
    run.finished_at = nowMs();
    run.report = this.buildReport(run);
    this.logger(`playbook run ${run.run_id} 结束：${run.status}`);
  }

  async pauseForApproval(run, step, awaiting) {
    run.status = 'awaiting_approval';
    run.awaiting = awaiting;
    const decision = await new Promise((resolve) => {
      run._resume = resolve;
    });
    run.awaiting = null;
    if (!run._aborted && run.status === 'awaiting_approval') run.status = 'running';
    return decision;
  }

  /** 审批通过后把审批执行结果回灌到步骤（命令类继续轮询任务结果）。 */
  async applyApprovedResult(run, definition, step, context, result) {
    if (definition.type === 'cmd') {
      const payload = asRecord(result) || {};
      const taskID = typeof payload.task_id === 'string' ? payload.task_id : '';
      if (taskID) {
        const output = await this.pollTask(run, context.host_id, taskID, definition);
        step.summary = output.summary;
        step.hosts = output.hosts;
        step.status = output.ok ? 'ok' : 'failed';
        step.error = output.error || '';
        return;
      }
      step.status = 'ok';
      step.summary = '审批通过并已执行';
      step.hosts = [
        { host_id: context.host_id, hostname: context.hostname || '', status: 'ok', output: clip(result ? JSON.stringify(result) : '已执行', MAX_STEP_OUTPUT), truncated: false },
      ];
      return;
    }
    step.status = 'ok';
    const text = formatPayload(result, result ? JSON.stringify(result) : '审批通过并已执行');
    step.summary = '审批通过并已执行';
    step.hosts = [{ host_id: '', hostname: '', status: 'ok', output: text, truncated: false }];
  }

  async resolveTargets(run, playbook) {
    if (playbook.targets === 'none') return [];
    const client = run._client;
    if (playbook.targets === 'host') {
      const hostID = String(run.params.host_id || '').trim();
      if (!hostID) throw new Error('缺少参数 host_id');
      const info = await this.hostInfo(client, hostID);
      return [
        {
          host_id: info.id,
          hostname: info.hostname,
          os_type: info.os_type,
          online: info.online,
        },
      ];
    }
    const wanted = run.params.targets;
    let hosts = [];
    if (wanted === 'online' || wanted === undefined || wanted === '') {
      hosts = (await this.listAllHosts(client)).filter((host) => host.online === true);
      if (hosts.length === 0) throw new Error('当前没有在线受控主机');
    } else if (Array.isArray(wanted)) {
      const all = await this.listAllHosts(client);
      const map = new Map(all.map((host) => [host.id, host]));
      for (const id of wanted) {
        const found = map.get(String(id));
        if (!found) throw new Error(`未知主机：${id}`);
        hosts.push(found);
      }
    } else {
      const info = await this.hostInfo(client, String(wanted));
      hosts = [
        {
          id: info.id,
          hostname: info.hostname,
          os_type: info.os_type,
          online: info.online,
        },
      ];
    }
    return hosts.map((host) => ({
      host_id: host.id || host.host_id,
      hostname: host.hostname || '',
      os_type: String(host.os_type || '').toLowerCase(),
      online: host.online === true,
    }));
  }

  async hostInfo(client, hostID) {
    const res = await client.call('host.detail', { host_id: hostID });
    const payload = asRecord(res.payload);
    // host.detail 底层 handler 的 data 可能是单对象，也可能是只含一条的数组（旧接口口径）。
    let data = payload && 'data' in payload ? payload.data : payload;
    if (Array.isArray(data)) data = data[0];
    data = asRecord(data);
    if (!res.ok || !data || (!data.id && !data.hostname)) {
      throw new Error(`主机 ${hostID} 不存在或查询失败：${clip(res.text, 200)}`);
    }
    return {
      id: data.id || hostID,
      hostname: data.hostname || '',
      os_type: String(data.os_type || '').toLowerCase(),
      online: data.online === true,
    };
  }

  async listAllHosts(client) {
    const collected = new Map();
    const add = (raw, workerName) => {
      const record = asRecord(raw);
      if (!record) return;
      const id = record.id || record.host_id;
      if (!id || collected.has(id)) return;
      collected.set(id, { ...record, worker: record.worker || workerName || '' });
    };
    let listeners = [];
    try {
      const workers = await client.call('platform.worker.list', {});
      const list = asRecord(workers.payload) ? workers.payload.data : null;
      if (Array.isArray(list)) listeners = list.filter((worker) => isListenerKind(worker.kind));
    } catch (err) {
      listeners = [];
    }
    const fetchFrom = async (workerName) => {
      try {
        for (let page = 1; page <= 5; page += 1) {
          const args = { page, page_size: 200 };
          if (workerName) args.worker = workerName;
          const res = await client.call('host.list', args);
          const payload = asRecord(res.payload);
          const rows = payload && Array.isArray(payload.data) ? payload.data : [];
          for (const row of rows) add(row, workerName);
          const total = Number(payload && payload.total) || 0;
          if (rows.length < 200 || (total > 0 && collected.size >= total)) break;
        }
      } catch (err) {
        // 单个监听器失败不影响其它监听器聚合。
      }
    };
    if (listeners.length === 0) {
      await fetchFrom('');
    } else {
      for (const listener of listeners) {
        if (listener && listener.name) await fetchFrom(listener.name);
      }
    }
    return Array.from(collected.values());
  }

  platformCommand(definition, osType) {
    const command = definition.command;
    if (typeof command === 'string') return command;
    if (!command || typeof command !== 'object') return '';
    const platform = String(osType || '').toLowerCase();
    if (platform && command[platform]) return command[platform];
    if (command.default) return command.default;
    if (command.windows || command.linux) return command.windows || command.linux;
    return '';
  }

  async runStep(run, definition, step, context) {
    if (run._aborted) return { aborted: true };
    if (definition.if_param && !run.params[definition.if_param]) {
      return {
        ok: true,
        skipped: true,
        summary: `未提供参数 ${definition.if_param}，已跳过`,
        text: '',
      };
    }
    if (definition.type === 'note') {
      return {
        ok: true,
        summary: definition.note || '（提示）',
        text: definition.note || '',
      };
    }
    if (definition.type === 'cmd') {
      if (run.targets.length === 0) {
        return { ok: true, summary: '无目标主机，已跳过', text: '' };
      }
      const outputs = [];
      let ok = true;
      let awaiting = null;
      for (const target of run.targets) {
        if (run._aborted) return { aborted: true };
        const command = this.platformCommand(definition, target.os_type);
        if (!command) {
          outputs.push({ ...target, status: 'skipped', output: '（该平台没有对应命令）', truncated: false });
          continue;
        }
        context.host_id = target.host_id;
        context.hostname = target.hostname;
        const resolved = resolveTemplate(command, context);
        const result = await this.executeCommand(run, target, resolved, definition);
        if (result.awaiting) {
          awaiting = { ...result.awaiting, host: target };
          break;
        }
        if (!result.ok) ok = false;
        outputs.push({
          host_id: target.host_id,
          hostname: target.hostname,
          status: result.ok ? 'ok' : 'failed',
          output: result.output,
          truncated: Boolean(result.truncated),
        });
      }
      if (awaiting) return { awaiting };
      const bytes = outputs.reduce((sum, item) => sum + String(item.output || '').length, 0);
      return {
        ok,
        summary: `${ok ? '完成' : '有失败'} · ${outputs.length} 台主机 · ${bytes} 字节`,
        hosts: outputs,
        text: outputs.map((item) => item.output).join('\n'),
      };
    }
    if (definition.type === 'tool') {
      return this.runToolStep(run, definition, context);
    }
    if (definition.type === 'poll') {
      return this.runPollStep(run, definition, context);
    }
    return { ok: true, summary: '未知步骤类型，已跳过' };
  }

  /** 解析默认文件管理节点（多 playbook 的 file_node 可选参数用）。 */
  async defaultFileNode(run) {
    if (run._vars['default.file_node']) return run._vars['default.file_node'];
    try {
      const res = await run._client.call('platform.worker.list', {});
      const list = asRecord(res.payload) && Array.isArray(res.payload.data) ? res.payload.data : [];
      const file =
        list.find((worker) => worker.kind === 'file' && worker.online === true) ||
        list.find((worker) => worker.kind === 'file');
      if (file && file.name) {
        run._vars['default.file_node'] = String(file.name);
        return String(file.name);
      }
    } catch (err) {
      /* 没有文件节点时保持空，由工具自己报错 */
    }
    return '';
  }

  async runToolStep(run, definition, context) {
    const targets = definition.per_host ? run.targets : [null];
    const outputs = [];
    let ok = true;
    for (const target of targets) {
      if (run._aborted) return { aborted: true };
      const targetCtx = { ...context, host_id: target ? target.host_id : context.host_id };
      let args = resolveTemplate(definition.args, targetCtx);
      // file_node 是常见可选参数：没传时自动取一个在线文件节点，避免工具报「请指定文件管理节点」。
      if (args && 'file_node' in args && !args.file_node) {
        const fileNode = await this.defaultFileNode(run);
        if (fileNode) args.file_node = fileNode;
      }
      args = compactArgs(args);
      const res = await run._client.call(definition.tool, args);
      const approvalID = approvalIDOf(res.payload) || approvalIDFromText(res.text);
      if (approvalID) {
        return {
          awaiting: {
            step_id: definition.id,
            approval_id: approvalID,
            op_id: definition.tool,
            hint: `「${definition.title}」需要人工审批：请在玄同控制台 #/mcp 批准后运行 resume。`,
          },
        };
      }
      if (!res.ok) {
        ok = false;
        outputs.push({
          host_id: target ? target.host_id : '',
          hostname: target ? target.hostname : '',
          status: 'failed',
          output: res.text,
          truncated: false,
        });
        continue;
      }
      const text = formatPayload(res.payload, res.text);
      recordStepVars(run, definition.id, res.payload, target ? target.host_id : '');
      outputs.push({
        host_id: target ? target.host_id : '',
        hostname: target ? target.hostname : '',
        status: 'ok',
        output: text,
        truncated: false,
      });
    }
    return {
      ok,
      summary: `${definition.tool} · ${ok ? '完成' : '有失败'} · ${outputs.length} 次调用`,
      hosts: outputs,
      text: outputs.map((item) => item.output).join('\n'),
    };
  }

  async runPollStep(run, definition, context) {
    const timeoutMs =
      (definition.timeout_seconds || DEFAULT_TOOL_TIMEOUT_SECONDS) * 1000;
    const intervalMs = (definition.interval_seconds || 5) * 1000;
    const args = resolveTemplate(definition.args, context);
    const untilContains = definition.until_contains
      ? resolveTemplate(definition.until_contains, context)
      : '';
    const untilField = definition.until_field ? resolveTemplate(definition.until_field, context) : null;
    const deadline = nowMs() + timeoutMs;
    let last = '';
    let payload = null;
    while (nowMs() < deadline) {
      if (run._aborted) return { aborted: true };
      const res = await run._client.call(definition.tool, args);
      if (!res.ok) {
        last = res.text;
        await sleep(intervalMs);
        continue;
      }
      payload = res.payload;
      const ok = this.pollMatched(definition, res.payload, res.text, untilContains, untilField);
      if (ok) {
        return {
          ok: true,
          summary: `${definition.tool} · 条件已满足`,
          hosts: [
            {
              host_id: context.host_id || '',
              hostname: context.hostname || '',
              status: 'ok',
              output: formatPayload(res.payload, res.text),
              truncated: false,
            },
          ],
          text: res.text,
        };
      }
      last = res.text;
      await sleep(intervalMs);
    }
    return {
      ok: false,
      summary: `等待超时（${Math.round(timeoutMs / 1000)} 秒）`,
      hosts: [
        {
          host_id: context.host_id || '',
          hostname: context.hostname || '',
          status: 'failed',
          output: last || formatPayload(payload, ''),
          truncated: false,
        },
      ],
      text: last,
      error: '条件未在超时前满足',
    };
  }

  pollMatched(definition, payload, text, untilContains, untilField) {
    if (untilContains) {
      const haystack = `${text || ''}\n${payload ? JSON.stringify(payload) : ''}`;
      if (!haystack.includes(untilContains)) return false;
    }
    if (untilField && untilField.path) {
      const value = readPath(payload, untilField.path);
      if (!('equals' in untilField)) return value !== undefined && value !== null && value !== '';
      return value === untilField.equals || String(value) === String(untilField.equals);
    }
    return true;
  }

  async executeCommand(run, target, command, definition) {
    const send = await run._client.call('host.cmd', { host_id: target.host_id, command });
    const approvalID = approvalIDOf(send.payload) || approvalIDFromText(send.text);
    if (approvalID) {
      return {
        awaiting: {
          step_id: definition.id,
          approval_id: approvalID,
          op_id: 'host.cmd',
          hint: `命令被危险命令策略拦截：请在玄同控制台 #/mcp 批准后运行 resume。`,
        },
      };
    }
    if (!send.ok) return { ok: false, output: send.text, truncated: false };
    const payload = asRecord(send.payload) || {};
    const taskID = String(payload.task_id || extractTaskID(send.text) || '').trim();
    if (!taskID) {
      return {
        ok: true,
        output: send.text || '（命令已受理，节点未回传任务标识）',
        truncated: false,
      };
    }
    run._vars[`steps.${definition.id}.task_id`] = taskID;
    run._vars['last.task_id'] = taskID;
    run._vars['last.host_id'] = target.host_id;
    const result = await this.pollTask(run, target.host_id, taskID, definition);
    if (result.output) run._vars[`steps.${definition.id}.output`] = result.output;
    recordStepVars(run, definition.id, { task_id: taskID }, target.host_id);
    return result;
  }

  /** 轮询 host.task.get 直到任务结果非空或超时。 */
  async pollTask(run, hostID, taskID, definition) {
    const timeoutMs = (definition.timeout_seconds || DEFAULT_STEP_TIMEOUT_SECONDS) * 1000;
    const intervalMs = (definition.interval_seconds || DEFAULT_POLL_INTERVAL_SECONDS) * 1000;
    const deadline = nowMs() + timeoutMs;
    let emptySince = 0;
    let lastText = '';
    let lastPayload = null;
    while (nowMs() < deadline) {
      if (run._aborted) return { ok: false, output: '', error: '运行已中止' };
      await sleep(intervalMs);
      let res;
      try {
        res = await run._client.call('host.task.get', { host_id: hostID, task_id: taskID });
      } catch (err) {
        lastText = err && err.message ? err.message : String(err);
        continue;
      }
      if (!res.ok) {
        lastText = res.text;
        continue;
      }
      lastPayload = asRecord(res.payload) || {};
      const resultText = lastPayload.result;
      if (typeof resultText === 'string' && resultText.length > 0) {
        const { output, truncated } = cutOutput(resultText);
        return { ok: true, output, truncated, task_id: taskID, task_type: lastPayload.type || '' };
      }
      if (!emptySince) emptySince = nowMs();
      // 任务记录已存在但结果为空：给后门一个心跳窗口；仍然为空则按空输出收尾。
      if (emptySince && nowMs() - emptySince > 45000) {
        return {
          ok: true,
          output: `（任务已执行，无输出；任务类型 ${lastPayload.type || '未知'}）`,
          truncated: false,
          task_id: taskID,
          task_type: lastPayload.type || '',
        };
      }
      lastText = res.text;
    }
    return {
      ok: false,
      output: lastText || formatPayload(lastPayload, ''),
      error: `等待任务结果超时（${Math.round(timeoutMs / 1000)} 秒）`,
      truncated: false,
      task_id: taskID,
    };
  }

  async applyOutcome(step, outcome) {
    if (outcome.summary) step.summary = outcome.summary;
    if (outcome.hosts) step.hosts = outcome.hosts;
    if (outcome.text) step.text = outcome.text;
    if (outcome.skipped) {
      step.status = 'skipped';
    } else if (outcome.ok === false) {
      step.status = 'failed';
      step.error = outcome.error || outcome.summary || '步骤执行失败';
    } else {
      step.status = 'ok';
    }
  }

  buildReport(run) {
    const definition = run._definition;
    const lines = [];
    lines.push(`# ${run.title}（${definition.id}）`);
    lines.push('');
    lines.push(`- 运行标识：${run.run_id}`);
    lines.push(`- 状态：${run.status}`);
    lines.push(`- 开始：${iso(run.started_at)}`);
    lines.push(`- 结束：${iso(run.finished_at)}（耗时 ${Math.round(((run.finished_at || nowMs()) - run.started_at) / 1000)} 秒）`);
    lines.push(`- 风险档：${definition.risk}`);
    if (run.targets.length > 0) {
      lines.push(
        `- 目标主机：${run.targets
          .map((target) => `${target.hostname || target.host_id}（${target.host_id}${target.os_type ? ` · ${target.os_type}` : ''}）`)
          .join('、')}`
      );
    }
    if (run.note) lines.push(`- 说明：${run.note}`);
    lines.push('');
    run.steps.forEach((step, index) => {
      lines.push(`## ${index + 1}. ${step.title} — ${step.status}`);
      if (step.summary) lines.push('', step.summary);
      if (step.error) lines.push('', `错误：${step.error}`);
      if (step.hosts && step.hosts.length > 0) {
        for (const host of step.hosts) {
          const label = host.hostname ? `${host.hostname}（${host.host_id || '本机'}）` : host.host_id || '输出';
          lines.push('', `### ${label}`);
          lines.push('');
          lines.push('```');
          lines.push(clip(String(host.output || ''), MAX_HOST_OUTPUT_IN_REPORT));
          lines.push('```');
        }
      }
      lines.push('');
    });
    if (definition.report_hint) {
      lines.push('## 报告提示');
      lines.push('');
      lines.push(definition.report_hint);
    }
    return clip(lines.join('\n'), MAX_REPORT_CHARS);
  }

  snapshot(run) {
    const elapsed = (run.finished_at || nowMs()) - run.started_at;
    return {
      run_id: run.run_id,
      playbook: run.playbook,
      title: run.title,
      status: run.status,
      started_at: run.started_at,
      finished_at: run.finished_at,
      elapsed_ms: Math.max(0, elapsed),
      params: maskParams(run.params),
      targets: run.targets,
      progress: run.progress,
      awaiting: run.awaiting,
      steps: run.steps.map((step) => ({
        id: step.id,
        title: step.title,
        type: step.type,
        risk: step.risk,
        status: step.status,
        started_at: step.started_at,
        finished_at: step.finished_at,
        summary: step.summary,
        hosts: step.hosts,
        error: step.error,
      })),
      report: run.report,
      note: run.note,
    };
  }
}

/** 审批拦截结果不是 JSON（master 返回纯文本），从拦截文本里取 approval_id。
 *
 * 只有明确带「已拦截」的文本才算待审批：普通工具结果（例如执行日志列表本身
 * 记录了历史 approval_id）不能被误判成新的拦截。
 */
export function approvalIDFromText(text) {
  const value = String(text || '');
  // master 的拦截响应是一段以「已拦截：」开头的纯文本；JSON 结果里出现
  // 历史 approval_id（执行日志、审批列表）不算拦截。
  if (!/^\s*已拦截/.test(value)) return '';
  const match = /approval_id[=：:]\s*([A-Za-z0-9_-]{6,})/.exec(value);
  return match ? match[1] : '';
}

export { MAX_RUNS };
