/**
 * playbook 定义加载与校验。
 *
 * 事实来源是插件包内 playbooks/*.json。加载时做严格校验：非法定义只打日志、
 * 不注册（避免 AI 拿到跑不起来的编排）。同 id 重复时先到先得。
 */

import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';

export const CATEGORIES = {
  recon: '侦察',
  access: '投递',
  credential: '凭据',
  privesc: '提权',
  lateral: '横向',
  persistence: '维持',
  collection: '收集',
  cleanup: '收尾',
  report: '复盘',
  chain: '综合',
};

export const RISKS = ['safe', 'normal', 'dangerous'];
const RISK_ORDER = { safe: 0, normal: 1, dangerous: 2 };
const STEP_TYPES = new Set(['cmd', 'tool', 'poll', 'note']);
const TARGET_MODES = new Set(['host', 'hosts', 'none']);
const ON_ERROR = new Set(['abort', 'continue']);

const CATEGORY_EN = {
  recon: 'Recon',
  access: 'Delivery',
  credential: 'Credentials',
  privesc: 'PrivEsc',
  lateral: 'Lateral',
  persistence: 'Persistence',
  collection: 'Collection',
  cleanup: 'Cleanup',
  report: 'Review',
  chain: 'Chain',
};

export function categoryLabel(category, locale) {
  if (locale === 'en') return CATEGORY_EN[category] || category;
  return CATEGORIES[category] || category;
}

function isPlainObject(value) {
  return Boolean(value) && typeof value === 'object' && !Array.isArray(value);
}

function text(value) {
  return typeof value === 'string' ? value.trim() : '';
}

function validateParam(name, raw) {
  if (!isPlainObject(raw)) return `${name}: 参数定义必须是对象`;
  const type = text(raw.type) || 'string';
  if (!['string', 'integer', 'boolean', 'enum'].includes(type)) {
    return `${name}: 不支持的参数类型 ${type}`;
  }
  if (type === 'enum' && (!Array.isArray(raw.enum) || raw.enum.length === 0)) {
    return `${name}: enum 参数必须给出非空 enum 数组`;
  }
  return '';
}

function validateStep(step, index) {
  const where = `steps[${index}]`;
  if (!isPlainObject(step)) return `${where}: 必须是对象`;
  if (!text(step.id)) return `${where}: 缺少 id`;
  if (!text(step.title)) return `${where}: 缺少 title`;
  const type = text(step.type);
  if (!STEP_TYPES.has(type)) return `${where}: 不支持的 type ${type || '(空)'}`;
  if (step.risk !== undefined && !RISKS.includes(step.risk)) return `${where}: 非法 risk ${step.risk}`;
  if (step.on_error !== undefined && !ON_ERROR.has(step.on_error)) {
    return `${where}: 非法 on_error ${step.on_error}`;
  }
  if (type === 'cmd') {
    const command = step.command;
    if (typeof command === 'string') {
      if (!command.trim()) return `${where}: command 为空`;
    } else if (isPlainObject(command)) {
      const keys = Object.keys(command);
      if (keys.length === 0) return `${where}: command 对象为空`;
      for (const key of keys) {
        if (!['windows', 'linux', 'darwin', 'default'].includes(key)) {
          return `${where}: command 不支持的平台键 ${key}`;
        }
        if (typeof command[key] !== 'string' || !command[key].trim()) {
          return `${where}: command.${key} 必须是字符串`;
        }
      }
    } else {
      return `${where}: command 必须是字符串或 {windows,linux} 对象`;
    }
  }
  if (type === 'tool' || type === 'poll') {
    if (!text(step.tool)) return `${where}: 缺少 tool`;
    if (step.args !== undefined && !isPlainObject(step.args)) return `${where}: args 必须是对象`;
  }
  if (type === 'poll') {
    const hasUntil =
      text(step.until_contains) || (isPlainObject(step.until_field) && text(step.until_field.path));
    if (!hasUntil) return `${where}: poll 步骤必须给出 until_contains 或 until_field`;
  }
  if (step.if_param !== undefined && typeof step.if_param !== 'string') {
    return `${where}: if_param 必须是参数名字符串`;
  }
  if (type === 'note' && !text(step.note) && !text(step.title)) return `${where}: note 缺少说明`;
  return '';
}

function stepRisk(step) {
  return RISKS.includes(step.risk) ? step.risk : 'safe';
}

/**
 * 校验一个 playbook 定义。
 * 返回 { definition, error }；error 非空表示该定义不可注册。
 */
export function normalizePlaybook(raw, fileName) {
  if (!isPlainObject(raw)) return { definition: null, error: '定义必须是 JSON 对象' };
  const id = text(raw.id) || String(fileName || '').replace(/\.json$/i, '');
  if (!/^[a-z0-9][a-z0-9-]*$/.test(id)) return { definition: null, error: `非法 id：${id}` };
  if (fileName && `${id}.json` !== fileName) {
    return { definition: null, error: `文件名 ${fileName} 与 id ${id} 不一致` };
  }
  const name = text(raw.name);
  const description = text(raw.description);
  const category = text(raw.category);
  if (!name) return { definition: null, error: '缺少 name' };
  if (!description) return { definition: null, error: '缺少 description' };
  if (!CATEGORIES[category]) return { definition: null, error: `非法 category：${category || '(空)'}` };
  const targets = text(raw.targets) || 'none';
  if (!TARGET_MODES.has(targets)) return { definition: null, error: `非法 targets：${targets}` };

  const params = {};
  if (raw.params !== undefined) {
    if (!isPlainObject(raw.params)) return { definition: null, error: 'params 必须是对象' };
    for (const [key, value] of Object.entries(raw.params)) {
      if (!/^[a-z][a-z0-9_]*$/.test(key)) return { definition: null, error: `非法参数名：${key}` };
      const err = validateParam(key, value);
      if (err) return { definition: null, error: err };
      params[key] = {
        type: text(value.type) || 'string',
        description: text(value.description) || key,
        required: Boolean(value.required),
        ...(Array.isArray(value.enum) ? { enum: value.enum } : {}),
        ...(value.default !== undefined ? { default: value.default } : {}),
      };
    }
  }
  // 目标模式决定隐式参数：单主机 host_id / 多主机 targets。
  if (targets === 'host' && !params.host_id) {
    params.host_id = { type: 'string', description: '受控主机标识', required: true };
  }
  if (targets === 'hosts' && !params.targets) {
    params.targets = {
      type: 'string',
      description: '主机标识数组，或字符串 online 表示全部在线主机',
      required: false,
    };
  }

  if (!Array.isArray(raw.steps) || raw.steps.length === 0) {
    return { definition: null, error: 'steps 不能为空' };
  }
  const seen = new Set();
  const steps = [];
  for (let i = 0; i < raw.steps.length; i += 1) {
    const step = raw.steps[i];
    const err = validateStep(step, i);
    if (err) return { definition: null, error: err };
    if (seen.has(step.id)) return { definition: null, error: `重复的步骤 id：${step.id}` };
    seen.add(step.id);
    steps.push({
      id: step.id,
      title: step.title,
      type: step.type,
      tool: text(step.tool),
      args: isPlainObject(step.args) ? step.args : {},
      command: step.command,
      per_host: Boolean(step.per_host),
      platforms: Array.isArray(step.platforms) ? step.platforms.filter((p) => typeof p === 'string') : [],
      timeout_seconds: Number(step.timeout_seconds) > 0 ? Number(step.timeout_seconds) : 0,
      interval_seconds: Number(step.interval_seconds) > 0 ? Number(step.interval_seconds) : 0,
      until_contains: text(step.until_contains),
      until_field: isPlainObject(step.until_field) ? step.until_field : null,
      note: text(step.note),
      if_param: text(step.if_param),
      risk: stepRisk(step),
      on_error: ON_ERROR.has(step.on_error) ? step.on_error : 'continue',
    });
  }

  const requires = Array.isArray(raw.requires)
    ? raw.requires.filter((item) => typeof item === 'string' && item.trim()).map((item) => item.trim())
    : [];
  const declaredRisk = RISKS.includes(raw.risk) ? raw.risk : 'safe';
  const maxStepRisk = steps.reduce(
    (acc, step) => (RISK_ORDER[step.risk] > RISK_ORDER[acc] ? step.risk : acc),
    'safe'
  );
  const risk = RISK_ORDER[declaredRisk] >= RISK_ORDER[maxStepRisk] ? declaredRisk : maxStepRisk;
  const definition = {
    id,
    name,
    description,
    when_to_use: text(raw.when_to_use),
    category,
    category_label: categoryLabel(category),
    risk,
    targets,
    requires,
    params,
    steps,
    report_hint: text(raw.report_hint),
  };
  return { definition, error: '' };
}

/** 从目录加载全部 playbook；返回 { playbooks, errors }。 */
export function loadPlaybooks(dir) {
  const playbooks = [];
  const errors = [];
  let files = [];
  try {
    files = readdirSync(dir)
      .filter((name) => name.toLowerCase().endsWith('.json'))
      .sort();
  } catch (err) {
    return { playbooks, errors: [`读取 playbooks 目录失败：${err && err.message ? err.message : err}`] };
  }
  const seen = new Set();
  for (const fileName of files) {
    let raw;
    try {
      raw = JSON.parse(readFileSync(join(dir, fileName), 'utf8'));
    } catch (err) {
      errors.push(`${fileName}: JSON 解析失败（${err && err.message ? err.message : err}）`);
      continue;
    }
    const { definition, error } = normalizePlaybook(raw, fileName);
    if (error) {
      errors.push(`${fileName}: ${error}`);
      continue;
    }
    if (seen.has(definition.id)) {
      errors.push(`${fileName}: 重复的 playbook id ${definition.id}`);
      continue;
    }
    seen.add(definition.id);
    playbooks.push(definition);
  }
  playbooks.sort((a, b) => a.id.localeCompare(b.id));
  return { playbooks, errors };
}

/** 摘要（给工具 catalog 与面板列表）。 */
export function toSummary(playbook) {
  return {
    id: playbook.id,
    name: playbook.name,
    category: playbook.category,
    category_label: playbook.category_label,
    risk: playbook.risk,
    description: playbook.description,
    when_to_use: playbook.when_to_use,
    targets: playbook.targets,
    requires: playbook.requires,
    step_count: playbook.steps.length,
    params: Object.entries(playbook.params).map(([name, value]) => ({ name, ...value })),
  };
}

/** 详情（给面板展开与工具 show）。 */
export function toDetail(playbook) {
  return {
    ...toSummary(playbook),
    report_hint: playbook.report_hint,
    steps: playbook.steps.map((step) => ({
      id: step.id,
      title: step.title,
      type: step.type,
      tool: step.tool,
      per_host: step.per_host,
      risk: step.risk,
      timeout_seconds: step.timeout_seconds,
      command: step.type === 'cmd' ? step.command : undefined,
      note: step.note || undefined,
    })),
  };
}
