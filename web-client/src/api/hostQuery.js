/* ============================================================
 * 主机列表的查询参数与分页响应
 * 服务端分页后，前端不再自己过滤与切页，只负责把条件传下去、
 * 把服务端给的统计显示出来。
 * 本文件保持纯函数，便于用 Node 内置 test runner 覆盖。
 * ============================================================ */

/**
 * 构造主机列表的查询参数。
 *
 * @param {string} workerName 监听器节点名；空表示不限定
 * @param {object} params { page, pageSize, keyword, status, via }
 * @returns {object} 后端 query 参数（snake_case）
 */
export function buildHostQuery(workerName, params) {
  const p = params || {}
  const query = {}
  if (workerName) query.worker = workerName
  if (p.page > 0) query.page = p.page
  if (p.pageSize > 0) query.page_size = p.pageSize
  if (p.keyword) query.keyword = p.keyword
  if (p.status) query.status = p.status
  if (p.via === 'direct' || p.via === 'lateral') query.via = p.via
  return query
}

/**
 * 从主机列表 / 会话树响应里取出分页与统计。
 *
 * total 是分页器总数：平铺视图为命中主机数，会话树为命中入口根数；
 * all / online / offline 是命中主机口径的台数；
 * direct / lateral / maxDepth 只会在会话树响应里出现（平铺视图为 0）。
 *
 * @param {object} res 后端响应体 { data, total, all, online, offline, direct, lateral, ... }
 * @returns {object} 统一的分页与统计视图
 */
export function readHostPage(res) {
  const r = res || {}
  const num = (v) => Number(v) || 0
  return {
    total: num(r.total),
    all: num(r.all),
    online: num(r.online),
    offline: num(r.offline),
    direct: num(r.direct),
    lateral: num(r.lateral),
    maxDepth: num(r.max_depth),
    pageHosts: num(r.page_hosts),
    truncated: !!r.truncated,
    degraded: !!r.degraded,
    page: num(r.page) || 1,
    pageSize: num(r.page_size)
  }
}
