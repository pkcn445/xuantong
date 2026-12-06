/**
 * 主机文件浏览器的目录回显等待参数。
 *
 * 目录列举是 0xA4 异步任务：任务下发后要等被控端下一次心跳（间隔 ≈ 后门
 * sleep_time）才会被取走执行，再由任务日志回传。因此前端等待上限不能写死，
 * 必须按主机上报的休眠间隔放大，否则长睡眠后门会被误判成"回显超时"。
 */

/** 等待预算缺省值（毫秒）：主机没有上报休眠间隔时按 60s 计 */
const DEFAULT_SLEEP_SECONDS = 60
/** 等待预算上限（毫秒）：再长的睡眠也不无限等，30 分钟后提示重试 */
const MAX_WAIT_MS = 30 * 60 * 1000
/** 等待预算下限（毫秒）：极短睡眠也至少等 1 分钟，覆盖心跳+执行+回传 */
const MIN_WAIT_MS = 60 * 1000
/** 心跳周期之外额外留的余量（毫秒）：任务执行与日志回传耗时 */
const BUFFER_MS = 30 * 1000

/**
 * 按后门休眠间隔计算目录回显等待预算（毫秒）。
 *
 * 公式：2 × 休眠间隔 + 30s 余量，再夹到 [1 分钟, 30 分钟]。
 * 2 个周期覆盖"任务刚下发就错过本次心跳"的最坏情况。
 *
 * @param {number} sleepSeconds 主机休眠间隔（秒）
 * @returns {number} 等待预算（毫秒）
 */
export function dirWaitBudgetMs(sleepSeconds) {
  const sleep = Number(sleepSeconds) > 0 ? Number(sleepSeconds) : DEFAULT_SLEEP_SECONDS
  return Math.min(MAX_WAIT_MS, Math.max(MIN_WAIT_MS, sleep * 2 * 1000 + BUFFER_MS))
}

/**
 * 轮询任务日志的间隔（毫秒）。
 *
 * 等待预算越长，单次轮询间隔越大，避免长睡眠场景把大量日志请求打到 master：
 * 预算超过 2 分钟时用 5s，否则 2.5s。
 *
 * @param {number} budgetMs 本次等待预算（毫秒）
 * @returns {number} 轮询间隔（毫秒）
 */
export function dirPollIntervalMs(budgetMs) {
  return Number(budgetMs) > 2 * 60 * 1000 ? 5000 : 2500
}
