#!/usr/bin/env node
/**
 * 插件出包脚本：校验 → 单测 → npm pack（tgz）→ 安装包 zip。
 *
 *   node scripts/pack.mjs
 *
 * 产物在 dist/：
 *   local-dsh-xuantong-<version>.tgz   npm 打包（Plugin Manager / registry 分发）
 *   dsh-xuantong-<version>.zip         解压即用的插件目录 + INSTALL.md
 *
 * 不依赖网络；zip 优先用 PowerShell Compress-Archive（Windows），
 * 其它平台回落到 `zip` 命令（都没有时报错并提示）。
 */

import { spawnSync } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

const root = path.resolve(import.meta.dirname, '..');
const dist = path.join(root, 'dist');
const manifest = JSON.parse(fs.readFileSync(path.join(root, 'package.json'), 'utf8'));
const version = manifest.version;
const pluginName = manifest.name.replace(/^@/, '').replace(/\//g, '-').replace(/-/g, '-');
const tgzName = `${manifest.name.replace('@', '').replace('/', '-')}-${version}.tgz`;
const zipName = `dsh-xuantong-${version}.zip`;

const runtimeFiles = [
  'package.json',
  'index.js',
  'client.js',
  'result.js',
  'cordis.patch.yml',
  'icon.svg',
  'README.md',
  'lib',
  'playbooks',
  'locale',
];

function log(message) {
  process.stdout.write(`[pack] ${message}\n`);
}

function fail(message) {
  process.stderr.write(`[pack] 失败：${message}\n`);
  process.exit(1);
}

function run(command, args, options = {}) {
  const result = spawnSync(command, args, {
    cwd: options.cwd || root,
    stdio: options.capture ? 'pipe' : 'inherit',
    encoding: 'utf8',
    shell: false,
  });
  if (result.error) fail(`${command} 执行失败：${result.error.message}`);
  if (result.status !== 0) {
    if (options.capture) {
      process.stderr.write(`${result.stdout || ''}${result.stderr || ''}\n`);
    }
    fail(`${command} ${args.join(' ')} 退出码 ${result.status}`);
  }
  return result;
}

function sha256(file) {
  const hash = crypto.createHash('sha256');
  hash.update(fs.readFileSync(file));
  return hash.digest('hex');
}

function copyRecursive(source, target) {
  const stat = fs.statSync(source);
  if (stat.isDirectory()) {
    fs.mkdirSync(target, { recursive: true });
    for (const name of fs.readdirSync(source)) {
      if (name === 'node_modules' || name === 'dist' || name === '.git') continue;
      copyRecursive(path.join(source, name), path.join(target, name));
    }
    return;
  }
  fs.mkdirSync(path.dirname(target), { recursive: true });
  fs.copyFileSync(source, target);
}

function listJS(dir) {
  const out = [];
  for (const name of fs.readdirSync(dir)) {
    const full = path.join(dir, name);
    const stat = fs.statSync(full);
    if (stat.isDirectory()) out.push(...listJS(full));
    else if (name.endsWith('.js') || name.endsWith('.mjs')) out.push(full);
  }
  return out;
}

// 1) 语法检查
log('语法检查');
for (const file of listJS(root)) {
  const rel = path.relative(root, file);
  if (rel.startsWith('dist' + path.sep) || rel.startsWith('node_modules' + path.sep)) continue;
  run(process.execPath, ['--check', file], { capture: true });
}

// 2) playbook 定义校验
log('校验 playbook 定义');
const playbooksModule = await import(new URL('../lib/playbooks.js', import.meta.url));
const playbookResult = playbooksModule.loadPlaybooks(path.join(root, 'playbooks'));
if (playbookResult.errors.length > 0) fail(`playbook 定义错误：${playbookResult.errors.join('; ')}`);
if (playbookResult.playbooks.length < 10) fail(`playbook 数量过少：${playbookResult.playbooks.length}`);

// 3) 单测
log('运行单测');
const testFiles = fs
  .readdirSync(path.join(root, 'test'))
  .filter((name) => name.endsWith('.test.mjs'))
  .map((name) => path.join('test', name));
run(process.execPath, ['--test', ...testFiles]);

// 4) npm pack
fs.mkdirSync(dist, { recursive: true });
log('npm pack');
const packResult = spawnSync('npm', ['pack', '--pack-destination', dist, '--silent'], {
  cwd: root,
  stdio: 'pipe',
  encoding: 'utf8',
  shell: os.platform() === 'win32',
});
if (packResult.error || packResult.status !== 0) {
  fail(`npm pack 失败：${packResult.error ? packResult.error.message : `${packResult.stdout || ''}${packResult.stderr || ''}`}`);
}
const packed = fs
  .readdirSync(dist)
  .filter((name) => name.endsWith('.tgz'))
  .map((name) => path.join(dist, name))
  .sort((a, b) => fs.statSync(b).mtimeMs - fs.statSync(a).mtimeMs)[0];
if (!packed) fail('没有找到 npm pack 产物');
const finalTgz = path.join(dist, tgzName);
if (packed !== finalTgz) {
  fs.rmSync(finalTgz, { force: true });
  fs.renameSync(packed, finalTgz);
}

// 5) 安装包 zip（解压即用目录 + INSTALL.md）
log('组装安装包 zip');
const stageRoot = fs.mkdtempSync(path.join(os.tmpdir(), 'dsh-xuantong-pack-'));
const stageDir = path.join(stageRoot, `dsh-xuantong-${version}`);
for (const name of runtimeFiles) {
  const source = path.join(root, name);
  if (!fs.existsSync(source)) fail(`缺少文件：${name}`);
  copyRecursive(source, path.join(stageDir, name));
}
for (const name of ['test', 'scripts']) {
  if (fs.existsSync(path.join(root, name))) {
    copyRecursive(path.join(root, name), path.join(stageDir, name));
  }
}
fs.writeFileSync(
  path.join(stageDir, 'INSTALL.md'),
  `# 玄同作战台 DSH 插件 ${version} — 安装说明

1. 解压本目录到任意位置（例如 C:\\\\dsh-plugins\\\\dsh-xuantong-${version}）。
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
`,
  'utf8'
);
const zipPath = path.join(dist, zipName);
fs.rmSync(zipPath, { force: true });
if (os.platform() === 'win32') {
  run('powershell', [
    '-NoProfile',
    '-Command',
    `Compress-Archive -Path '${stageDir}' -DestinationPath '${zipPath}' -Force`,
  ]);
} else {
  const zipCheck = spawnSync('zip', ['-v'], { stdio: 'ignore' });
  if (zipCheck.status !== 0) fail('缺少 zip 命令，无法生成安装包 zip');
  run('zip', ['-qr', zipPath, path.basename(stageDir)], { cwd: stageRoot });
}
fs.rmSync(stageRoot, { recursive: true, force: true });

// 6) 汇总
const summary = {
  version,
  tgz: { file: path.relative(root, finalTgz), bytes: fs.statSync(finalTgz).size, sha256: sha256(finalTgz) },
  zip: { file: path.relative(root, zipPath), bytes: fs.statSync(zipPath).size, sha256: sha256(zipPath) },
  playbooks: playbookResult.playbooks.length,
};
fs.writeFileSync(path.join(dist, 'pack-summary.json'), `${JSON.stringify(summary, null, 2)}\n`, 'utf8');
log(`完成：${tgzName}（${summary.tgz.bytes} 字节）、${zipName}（${summary.zip.bytes} 字节）、${summary.playbooks} 个 playbook`);
log(`sha256：tgz ${summary.tgz.sha256}`);
log(`sha256：zip ${summary.zip.sha256}`);
