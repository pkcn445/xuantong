// playbook 定义与编排引擎纯函数的守卫测试。
//
// 编排是「AI 一键跑」的入口：定义写错、参数模板拼错、命令缺平台变体，
// 都必须在安装前被这里点名，而不是等 Agent 跑到一半才失败。

import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import test from 'node:test';

import { CATEGORIES, loadPlaybooks, normalizePlaybook } from '../lib/playbooks.js';
import { approvalIDFromText, resolveTemplate, validateParams } from '../lib/engine.js';

const pluginDir = path.resolve(import.meta.dirname, '..');
const playbookDir = path.join(pluginDir, 'playbooks');
const { playbooks, errors } = loadPlaybooks(playbookDir);

test('playbook 目录加载无错误且覆盖主要场景', () => {
  assert.deepEqual(errors, [], `playbook 定义错误：${errors.join('; ')}`);
  assert.ok(playbooks.length >= 10, `playbook 数量过少：${playbooks.length}`);
  const ids = new Set(playbooks.map((item) => item.id));
  for (const wanted of [
    'engagement-ready',
    'host-triage',
    'credential-discovery',
    'privesc-check',
    'lateral-map',
    'lateral-jump',
    'persistence-setup',
    'file-collection',
    'cleanup',
    'ir-report',
    'full-chain',
  ]) {
    assert.ok(ids.has(wanted), `缺少场景 ${wanted}`);
  }
  for (const playbook of playbooks) {
    assert.ok(CATEGORIES[playbook.category], `${playbook.id} 分类非法`);
    assert.ok(['safe', 'normal', 'dangerous'].includes(playbook.risk), `${playbook.id} 风险档非法`);
    assert.ok(playbook.description.length > 8, `${playbook.id} 描述过短`);
    assert.ok(playbook.steps.length >= 1, `${playbook.id} 没有步骤`);
  }
});

test('playbook 文件名与 id 一致，id 唯一', () => {
  const files = fs
    .readdirSync(playbookDir)
    .filter((name) => name.endsWith('.json'))
    .sort();
  assert.equal(files.length, playbooks.length, '存在未注册的 playbook 文件');
  for (const file of files) {
    const raw = JSON.parse(fs.readFileSync(path.join(playbookDir, file), 'utf8'));
    assert.equal(`${raw.id}.json`, file, `文件名 ${file} 与 id ${raw.id} 不一致`);
  }
  assert.equal(new Set(playbooks.map((item) => item.id)).size, playbooks.length, 'playbook id 重复');
});

test('cmd 步骤给出平台命令，poll 步骤给出结束条件', () => {
  for (const playbook of playbooks) {
    for (const step of playbook.steps) {
      if (step.type === 'cmd') {
        assert.ok(step.command, `${playbook.id}/${step.id} 缺少 command`);
        if (typeof step.command === 'object') {
          assert.ok(
            step.command.windows && step.command.linux,
            `${playbook.id}/${step.id} 需要同时给出 windows 与 linux 命令`
          );
        }
      }
      if (step.type === 'poll') {
        assert.ok(step.tool, `${playbook.id}/${step.id} poll 缺少 tool`);
        assert.ok(
          step.until_contains || (step.until_field && step.until_field.path),
          `${playbook.id}/${step.id} poll 缺少 until 条件`
        );
      }
      if (step.type === 'tool') assert.ok(step.tool, `${playbook.id}/${step.id} tool 步骤缺少工具名`);
    }
  }
});

test('命令/参数模板只引用已声明参数或步骤变量', () => {
  for (const playbook of playbooks) {
    const names = new Set(Object.keys(playbook.params));
    const stepIDs = new Set(playbook.steps.map((step) => step.id));
    const check = (value, where) => {
      if (typeof value === 'string') {
        for (const match of value.matchAll(/\$([a-z][a-z0-9_]*(?:\.[a-z0-9_]+)*)/gi)) {
          const ref = match[1];
          if (ref === 'target' || ref === 'host_id') continue;
          const parts = ref.split('.');
          if (parts[0] === 'steps') {
            assert.ok(stepIDs.has(parts[1]), `${playbook.id}/${where} 引用了不存在的步骤 ${parts[1]}`);
            continue;
          }
          if (parts[0] === 'last') continue;
          assert.ok(names.has(ref), `${playbook.id}/${where} 引用了未声明参数 ${ref}`);
        }
      } else if (Array.isArray(value)) {
        for (const item of value) check(item, where);
      } else if (value && typeof value === 'object') {
        for (const item of Object.values(value)) check(item, where);
      }
    };
    for (const step of playbook.steps) {
      check(step.command, `${step.id}.command`);
      check(step.args, `${step.id}.args`);
      check(step.until_contains, `${step.id}.until_contains`);
      check(step.until_field, `${step.id}.until_field`);
    }
  }
});

test('host 目标的 playbook 自动补 host_id 参数', () => {
  for (const playbook of playbooks.filter((item) => item.targets === 'host')) {
    assert.ok(playbook.params.host_id, `${playbook.id} 缺少 host_id 参数`);
    assert.equal(playbook.params.host_id.required, true, `${playbook.id} host_id 应为必填`);
  }
  for (const playbook of playbooks.filter((item) => item.targets === 'hosts')) {
    assert.ok(playbook.params.targets, `${playbook.id} 缺少 targets 参数`);
  }
});

test('resolveTemplate 支持参数、主机与步骤引用', () => {
  const context = {
    params: { host_id: 'h1', task_name: 'XT-Sync', days: 7, enabled: true },
    host_id: 'h2',
    vars: { 'steps.load.task_id': 't-9', 'last.task_id': 't-9' },
  };
  assert.equal(resolveTemplate('$host_id', context), 'h1');
  assert.equal(resolveTemplate('$target', context), 'h2');
  assert.equal(resolveTemplate('$task_name', context), 'XT-Sync');
  assert.equal(resolveTemplate('id=$steps.load.task_id', context), 'id=t-9');
  assert.equal(resolveTemplate('$last.task_id', context), 't-9');
  assert.equal(resolveTemplate('keep $unknown', context), 'keep ');
  // 整个字符串是参数引用时保留类型：整数/布尔参数直接交给工具。
  assert.equal(resolveTemplate('$days', context), 7);
  assert.equal(resolveTemplate('$enabled', context), true);
  assert.equal(resolveTemplate('days=$days', context), 'days=7');
  assert.deepEqual(resolveTemplate({ a: '$target', b: ['$task_name'] }, context), {
    a: 'h2',
    b: ['XT-Sync'],
  });
});

test('validateParams 校验必填、整数、枚举与 targets 数组', () => {
  const playbook = {
    id: 'demo',
    targets: 'hosts',
    params: {
      host_id: { type: 'string', description: '主机', required: true },
      count: { type: 'integer', description: '数量' },
      mode: { type: 'enum', enum: ['a', 'b'], description: '模式' },
      flag: { type: 'boolean', description: '开关' },
      targets: { type: 'string', description: '多目标' },
    },
  };
  assert.match(validateParams(playbook, {}).error, /host_id/);
  assert.match(validateParams(playbook, { host_id: 'h', count: 'x' }).error, /整数/);
  assert.match(validateParams(playbook, { host_id: 'h', mode: 'c' }).error, /只能是/);
  const ok = validateParams(playbook, { host_id: 'h', count: '3', mode: 'a', flag: 'true', targets: ['h1', 'h2'] });
  assert.equal(ok.error, '');
  assert.deepEqual(ok.params, { host_id: 'h', count: 3, mode: 'a', flag: true, targets: ['h1', 'h2'] });
  const online = validateParams(playbook, { host_id: 'h', targets: 'online' });
  assert.equal(online.error, '');
  assert.equal(online.params.targets, 'online');
});

test('normalizePlaybook 拒绝非法定义', () => {
  const base = {
    id: 'bad-demo',
    name: 'x',
    description: 'desc',
    category: 'recon',
    targets: 'none',
    steps: [{ id: 's1', title: 't', type: 'note', note: 'n' }],
  };
  assert.equal(normalizePlaybook(base, 'bad-demo.json').error, '');
  assert.match(normalizePlaybook({ ...base, category: 'nope' }, 'bad-demo.json').error, /category/);
  assert.match(normalizePlaybook({ ...base, targets: 'nope' }, 'bad-demo.json').error, /targets/);
  assert.match(
    normalizePlaybook({ ...base, steps: [{ id: 's1', title: 't', type: 'cmd' }] }, 'bad-demo.json').error,
    /command/
  );
  assert.match(normalizePlaybook({ ...base }, 'other.json').error, /文件名/);
  const computed = normalizePlaybook(
    {
      ...base,
      risk: 'safe',
      steps: [{ id: 's1', title: 't', type: 'tool', tool: 'host.file.delete', risk: 'dangerous', args: {} }],
    },
    'bad-demo.json'
  );
  assert.equal(computed.definition.risk, 'dangerous', 'playbook 风险档应取步骤最高风险');
});

test('approvalIDFromText 从拦截文本取审批标识', () => {
  const text =
    '已拦截：host.lateral.exec（危险操作）属于危险操作，需操作员在控制台人工审批。approval_id=ap_abc123，请在数秒后使用 mcp.approval.status 轮询结果（记录在 600 秒内有效）。';
  assert.equal(approvalIDFromText(text), 'ap_abc123');
  assert.equal(approvalIDFromText('没有审批标识'), '');
  // 普通结果里出现历史 approval_id（例如执行日志列表）不能被误判成拦截。
  const auditLike = '{"data":{"items":[{"content":"已拦截审批 approval_id=79267e38-1522","result":"true"}]}}';
  assert.equal(approvalIDFromText(auditLike), '');
  const historyText = '审批历史：approval_id=ap_old999 已批准';
  assert.equal(approvalIDFromText(historyText), '');
});