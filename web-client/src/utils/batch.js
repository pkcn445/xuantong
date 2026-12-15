/**
 * 批量操作的公共语义：逐项调用既有单条接口，单项失败不中断其余项。
 *
 * 平台没有后端批量路由：每个对象仍各自走原有删除/撤销接口，独立校验权限、
 * 删除存储对象并写审计。这里只负责并发收齐结果并汇总成功/失败数。
 *
 * @template T
 * @param {T[]} items 待处理条目
 * @param {(item: T) => Promise<unknown>} action 对单条执行的异步操作
 * @returns {Promise<{ total: number, done: number, failed: number, errors: unknown[] }>}
 */
export async function settleBatch(items, action) {
  const list = Array.isArray(items) ? items : []
  const results = await Promise.allSettled(list.map((item) => action(item)))
  const errors = results.filter((r) => r.status === 'rejected').map((r) => r.reason)
  return { total: list.length, done: list.length - errors.length, failed: errors.length, errors }
}

/**
 * 批量操作的结果文案。
 *
 * 全部成功时用「已批量删除 N 项」，有失败时明确区分成功与失败数。
 *
 * @param {{ done: number, failed: number }} outcome
 * @param {{ verb?: string, unit?: string }} [options]
 * @returns {string}
 */
export function batchOutcomeText(outcome, { verb = '删除', unit = '项' } = {}) {
  const done = Number((outcome && outcome.done) || 0)
  const failed = Number((outcome && outcome.failed) || 0)
  if (failed) return `已${verb} ${done} ${unit}，${failed} ${unit}失败`
  return `已批量${verb} ${done} ${unit}`
}
