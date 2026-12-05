import request from './request'
import { optLogView } from './normalize'

/**
 * 分页查询全局执行日志。
 *
 * @param {Object} query {page, pageSize, username, action, keyword, start, end}
 * @returns {{total:number, items:Array, actions:Array}} start/end 为 Unix 秒
 */
export async function listOptLogs(query, silent) {
  const q = query || {}
  const res = await request.post(
    '/user/optlog',
    {
      page: q.page || 1,
      page_size: q.pageSize || 50,
      username: q.username || '',
      action: q.action || '',
      keyword: q.keyword || '',
      start: q.start || 0,
      end: q.end || 0
    },
    silent ? { silent: true } : {}
  )
  const data = res.data || {}
  return {
    total: Number(data.total) || 0,
    items: (data.items || []).map(optLogView),
    actions: data.actions || []
  }
}

/** 清空执行日志（仅管理员；清空动作会留痕）。 */
export function clearOptLogs() {
  return request.post('/user/optlog/clear')
}
