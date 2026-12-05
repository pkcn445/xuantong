// 工具结果解析的单元测试：task_id 存在与缺失两种情形。
//
// 运行：node --test dsh-plugin-xuantong/test/

import assert from 'node:assert/strict';
import test from 'node:test';

import { extractTaskID, parseToolPayload } from '../result.js';

test('新节点返回 task_id 时能取到标识', () => {
  const text = JSON.stringify({ message: '下达任务成功！', task_id: '2f1c9a44-0d1e-4a0b-9c33-8f0c1b2d3e4f' });
  assert.equal(extractTaskID(text), '2f1c9a44-0d1e-4a0b-9c33-8f0c1b2d3e4f');
});

test('旧节点不返回 task_id 时取到空串（不虚构标识）', () => {
  const text = JSON.stringify({ message: '下达任务成功！', task_id: '' });
  assert.equal(extractTaskID(text), '');
});

test('旧响应没有 task_id 字段时按标识不可用处理', () => {
  const text = JSON.stringify({ message: '下达任务成功！' });
  assert.equal(extractTaskID(text), '');
  const payload = parseToolPayload(text);
  assert.ok(payload);
  assert.equal(Object.prototype.hasOwnProperty.call(payload, 'task_id'), false);
});

test('非 JSON 文本按纯文本处理，不抛错', () => {
  assert.equal(extractTaskID('执行失败：主机所在节点不可用'), '');
  assert.equal(parseToolPayload('执行失败：主机所在节点不可用'), null);
  assert.equal(parseToolPayload(''), null);
  assert.equal(parseToolPayload(null), null);
});

test('解析失败不破坏其余结果字段', () => {
  const payload = parseToolPayload(JSON.stringify({ message: 'ok', data: [1, 2] }));
  assert.deepEqual(payload, { message: 'ok', data: [1, 2] });
});
