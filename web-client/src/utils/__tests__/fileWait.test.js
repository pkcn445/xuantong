import { describe, it, expect } from 'vitest'
import { dirWaitBudgetMs, dirPollIntervalMs } from '../fileWait'

describe('目录回显等待参数', () => {
  it('等待上限随后门休眠间隔放大', () => {
    // 2 × 休眠间隔 + 30s 余量：长睡眠后门不会再被 30s 固定等待误判超时
    expect(dirWaitBudgetMs(60)).toBe(150000)
    expect(dirWaitBudgetMs(300)).toBe(630000)
    expect(dirWaitBudgetMs(5)).toBe(60000)
  })

  it('主机未上报休眠间隔时按 60s 兜底', () => {
    expect(dirWaitBudgetMs(0)).toBe(150000)
    expect(dirWaitBudgetMs(undefined)).toBe(150000)
    expect(dirWaitBudgetMs(null)).toBe(150000)
    expect(dirWaitBudgetMs('')).toBe(150000)
  })

  it('等待上限夹在 1 分钟到 30 分钟之间', () => {
    expect(dirWaitBudgetMs(1)).toBe(60000)
    expect(dirWaitBudgetMs(86400)).toBe(30 * 60 * 1000)
  })

  it('等待预算越长轮询间隔越大', () => {
    expect(dirPollIntervalMs(dirWaitBudgetMs(10))).toBe(2500)
    expect(dirPollIntervalMs(dirWaitBudgetMs(60))).toBe(5000)
  })
})
