import { describe, it, expect } from 'vitest'
import { settleBatch, batchOutcomeText } from '../batch'

describe('batch', () => {
  it('逐项执行并汇总成功/失败，单项失败不中断其余项', async () => {
    const calls = []
    const result = await settleBatch([1, 2, 3], async (n) => {
      calls.push(n)
      if (n === 2) throw new Error('boom')
      return n * 2
    })
    expect(calls).toEqual([1, 2, 3])
    expect(result.total).toBe(3)
    expect(result.done).toBe(2)
    expect(result.failed).toBe(1)
    expect(result.errors).toHaveLength(1)
  })

  it('空列表与非法输入返回零计数', async () => {
    expect(await settleBatch([], async () => {})).toEqual({ total: 0, done: 0, failed: 0, errors: [] })
    expect(await settleBatch(null, async () => {})).toEqual({ total: 0, done: 0, failed: 0, errors: [] })
  })

  it('结果文案区分全部成功与部分失败', () => {
    expect(batchOutcomeText({ done: 2, failed: 0 })).toBe('已批量删除 2 项')
    expect(batchOutcomeText({ done: 1, failed: 1 })).toBe('已删除 1 项，1 项失败')
    expect(batchOutcomeText({ done: 2, failed: 0 }, { verb: '撤销', unit: '把' })).toBe('已批量撤销 2 把')
    expect(batchOutcomeText({ done: 1, failed: 1 }, { verb: '删除', unit: '条' })).toBe('已删除 1 条，1 条失败')
  })
})
