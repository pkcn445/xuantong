// 同步守卫：插件里跟着玄同项目走的内容（工具风险档、监听器 kind、Agent 便捷 action）
// 必须与 master 的注册代码/台账口径一致。
//
// 项目更新后跑 node --test dsh-plugin-xuantong/test/，不一致时这里会点名差集，
// 而不是等面板上出现错误的风险档才被发现。
//
// 测试只在仓库内运行（能读到 internal/master 的 Go 源码）；插件单独分发时跳过。

import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import test from 'node:test';

const pluginDir = path.resolve(import.meta.dirname, '..');
const repoRoot = path.resolve(pluginDir, '..');

const clientSource = fs.readFileSync(path.join(pluginDir, 'client.js'), 'utf8');
const indexSource = fs.readFileSync(path.join(pluginDir, 'index.js'), 'utf8');
const readme = fs.readFileSync(path.join(pluginDir, 'README.md'), 'utf8');

// pluginRiskMap 从 client.js 的 TOOL_RISK 常量里取「工具 id → 风险档」。
function pluginRiskMap() {
  const start = clientSource.indexOf('const TOOL_RISK = {');
  assert.ok(start > 0, 'client.js 里应有 TOOL_RISK 常量');
  const end = clientSource.indexOf('\n    };', start);
  assert.ok(end > start, 'TOOL_RISK 常量应以缩进的 }; 结束');
  const block = clientSource.slice(start, end);
  const map = new Map();
  for (const match of block.matchAll(/'([a-z0-9]+(?:[._][a-z0-9]+)+)': '(safe|normal|dangerous)'/g)) {
    map.set(match[1], match[2]);
  }
  return map;
}

// masterRiskMap 从 master 的 MCP 工具注册代码里取「工具 id → 风险档」。
// 返回 null 表示当前目录不是完整仓库（插件单独分发）。
function masterRiskMap() {
  const apiDir = path.join(repoRoot, 'internal', 'master', 'api');
  const serverFile = path.join(repoRoot, 'internal', 'master', 'mcp', 'server.go');
  if (!fs.existsSync(apiDir) || !fs.existsSync(serverFile)) return null;
  const files = fs
    .readdirSync(apiDir)
    .filter((name) => /^mcp_tools_.*\.go$/.test(name) && !name.endsWith('_test.go'))
    .map((name) => path.join(apiDir, name));
  files.push(serverFile);
  const map = new Map();
  for (const file of files) {
    const source = fs.readFileSync(file, 'utf8');
    const hits = [...source.matchAll(/ID:\s+"([a-z0-9._]+)"/g)].map((m) => ({ id: m[1], index: m.index }));
    for (let i = 0; i < hits.length; i += 1) {
      const start = hits[i].index;
      const end = i + 1 < hits.length ? hits[i + 1].index : Math.min(source.length, start + 4000);
      const risk = source.slice(start, end).match(/Risk:\s*(?:workersdk|mcp)\.Risk(\w+)/);
      assert.ok(risk, `${path.basename(file)} 的工具 ${hits[i].id} 缺少 Risk 字段`);
      map.set(hits[i].id, risk[1].toLowerCase());
    }
  }
  return map;
}

test('TOOL_RISK 与 master 注册表逐项一致', (t) => {
  const expected = masterRiskMap();
  if (!expected) {
    t.skip('当前目录不是完整仓库，跳过与 master 注册代码的比对');
    return;
  }
  const actual = pluginRiskMap();
  const missing = [...expected.keys()].filter((id) => !actual.has(id)).sort();
  const stale = [...actual.keys()].filter((id) => !expected.has(id)).sort();
  assert.deepEqual(missing, [], `插件风险表缺少工具：${missing.join(', ')}`);
  assert.deepEqual(stale, [], `插件风险表残留已不存在的工具：${stale.join(', ')}`);
  const changed = [...expected.entries()]
    .filter(([id, risk]) => actual.get(id) !== risk)
    .map(([id, risk]) => `${id}: 插件=${actual.get(id)} master=${risk}`)
    .sort();
  assert.deepEqual(changed, [], `风险档不一致：${changed.join('; ')}`);
  assert.ok(expected.size >= 100, `master 工具数异常：${expected.size}`);
});

test('README 的工具总数与风险表一致', () => {
  const declared = readme.match(/工具目录共 \*\*(\d+) 个\*\*/);
  assert.ok(declared, 'README 应以「工具目录共 **N 个**」声明工具总数');
  assert.equal(Number(declared[1]), pluginRiskMap().size);
});

test('会话页按 listener 识别监听器节点并兼容旧 http', () => {
  assert.match(clientSource, /function isListenerKind\(kind\)/);
  assert.match(clientSource, /kind === 'listener' \|\| kind === 'http'/);
  assert.doesNotMatch(clientSource, /worker\.kind === 'http'/, '不得再用旧 kind=http 过滤监听器节点');
  assert.match(clientSource, /'kind\.listener'/, '需要 kind.listener 的本地化标签');
});

test('会话页使用当前 master 主机接口的分页与横向字段', () => {
  for (const pattern of [/page_size/, /payload\.total/, /entry_addr/, /host\.lateral_parent/, /hostEntry\(host\)/]) {
    assert.match(clientSource, pattern);
  }
  assert.match(clientSource, /'host\.command'/, '命令下发需支持 host.command');
  assert.match(clientSource, /'host\.command\.help'/, '指令帮助需走 host.command.help');
});

test('Agent 桥暴露新增的便捷 action 并写入 README', () => {
  for (const action of ['command', 'command_help', 'lateral', 'topology', 'console']) {
    assert.match(indexSource, new RegExp(`'${action}'`), `index.js 的 action 枚举缺少 ${action}`);
    assert.match(readme, new RegExp('`' + action + '`'), `README 的 action 表缺少 ${action}`);
  }
  assert.match(indexSource, /'host\.command'/);
  assert.match(indexSource, /'host\.command\.help'/);
  assert.match(indexSource, /'host\.lateral\.list'/);
  assert.match(indexSource, /'host\.topology'/);
  assert.match(indexSource, /'worker\.console\.exec'/);
});
