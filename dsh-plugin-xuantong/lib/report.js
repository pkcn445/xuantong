/**
 * 报告数据采集：把平台事实抽成 ATT&CK 数据包。
 *
 * 与 attack-map（纯函数映射）分开，便于单测映射逻辑、单独替换采集范围。
 */

import { McpClient, TOOL_TIMEOUT_MS, dataOf } from './mcp.js';
import { buildReportPack } from './attack-map.js';

async function safeToolData(client, tools, name, args) {
  if (tools && !tools.has(name)) return null;
  try {
    const res = await client.call(name, args);
    if (!res.ok || !res.payload) return null;
    return dataOf(res.payload);
  } catch (err) {
    return null;
  }
}

/**
 * 从平台采集报告所需事实（主机、任务、审计、文件、产物、拓扑、统计、运行）。
 * 返回 buildReportPack 的数据包（含 ATT&CK 矩阵与报告提示词）。
 */
export async function gatherReportData(creds, engine, options = {}) {
  const client = new McpClient(creds.endpoint, creds.key);
  const toolList = await client.listTools(undefined, TOOL_TIMEOUT_MS);
  const tools = new Set(toolList.map((tool) => tool.name));
  const days = Math.min(Math.max(Number(options.days) || 7, 1), 30);
  const now = Math.floor(Date.now() / 1000);
  const start = now - days * 86400;

  let workers = (await safeToolData(client, tools, 'platform.worker.list', {})) || [];
  if (!Array.isArray(workers)) workers = [];

  let hosts = [];
  try {
    hosts = await engine.listAllHosts(client);
  } catch (err) {
    hosts = [];
  }
  const wanted =
    Array.isArray(options.host_ids) && options.host_ids.length > 0
      ? new Set(options.host_ids.map((id) => String(id).trim()).filter(Boolean))
      : null;
  if (wanted) hosts = hosts.filter((host) => wanted.has(String(host.id || host.host_id)));

  const topology = await safeToolData(client, tools, 'host.topology', {});
  const links = await safeToolData(client, tools, 'host.lateral.list', {});
  const files = (await safeToolData(client, tools, 'file.sync.list', {})) || [];
  const artifacts = (await safeToolData(client, tools, 'implant.artifact.list', {})) || [];
  const stats = await safeToolData(client, tools, 'mcp.stats', { days });
  let audit = [];
  // 单次 `log.audit.list` 的结果含 actions 目录，200 条会超过 64K 工具结果上限被截断；
  // 按 50 条分页取，最多 200 条，保证每页响应是完整 JSON。
  const auditPageSize = 50;
  for (let page = 1; page <= 4; page += 1) {
    const data = await safeToolData(client, tools, 'log.audit.list', {
      page,
      page_size: auditPageSize,
      start,
    });
    const items = data && Array.isArray(data.items) ? data.items : [];
    audit.push(...items);
    const total = Number(data && data.total) || 0;
    if (items.length < auditPageSize || audit.length >= total || audit.length >= 200) break;
  }

  const taskLimit = Math.min(Math.max(Number(options.task_limit) || 40, 1), 200);
  const hostTasks = [];
  // 单次 host.tasklog 的响应包含命令回显，条数一多就会超过 64K 工具结果上限被截断
  // （截断后 JSON 不可解析 → 丢掉整台主机的任务）。按小页抓取再合并。
  const taskPageSize = 5;
  for (const host of hosts.slice(0, 40)) {
    const id = String(host.id || host.host_id || '');
    if (!id) continue;
    const tasks = [];
    for (let offset = 0; offset < taskLimit; offset += taskPageSize) {
      const page = await safeToolData(client, tools, 'host.tasklog', {
        host_id: id,
        offset,
        limit: taskPageSize,
      });
      if (!Array.isArray(page) || page.length === 0) break;
      tasks.push(...page);
      if (page.length < taskPageSize) break;
    }
    if (tasks.length > 0) hostTasks.push({ host_id: id, tasks });
  }

  const pack = buildReportPack({
    days,
    nodes: workers,
    hosts,
    topology,
    links,
    files: Array.isArray(files) ? files : [],
    artifacts: Array.isArray(artifacts) ? artifacts : [],
    audit,
    hostTasks,
    runs: engine.listRuns().slice(0, 10),
    stats,
  });
  pack.stats.links = Array.isArray(links) ? links.length : 0;
  pack.links = Array.isArray(links) ? links.slice(0, 100) : [];
  return pack;
}
