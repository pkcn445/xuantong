import { it } from 'vitest'
import assert from 'node:assert/strict'
import { WORKER_TYPE, WORKER_CATEGORY, workerCategoryKey, workerCategoryTotals } from '../../utils/format.js'

it('节点类别固定为五类且顺序稳定', () => {
  assert.deepEqual(Object.keys(WORKER_CATEGORY), ['listener', 'nc', 'terminal', 'file', 'proxy'])
  assert.deepEqual(WORKER_CATEGORY.listener.kinds, ['listener'])
  assert.deepEqual(WORKER_CATEGORY.nc.kinds, ['nc'])
})

it('workerCategoryKey 按台账 kind 归类', () => {
  assert.equal(workerCategoryKey('listener'), 'listener')
  assert.equal(workerCategoryKey('nc'), 'nc')
  assert.equal(workerCategoryKey('pty'), 'terminal')
  assert.equal(workerCategoryKey('file'), 'file')
  assert.equal(workerCategoryKey('proxy'), 'proxy')
  assert.equal(workerCategoryKey('builder'), '')
  assert.equal(workerCategoryKey(''), '')
})

it('workerCategoryTotals 按类别汇总台账 kind 计数', () => {
  const totals = workerCategoryTotals({ listener: 2, pty: 1, file: 3, nc: 4, proxy: 5 })
  assert.deepEqual(totals, { listener: 2, nc: 4, terminal: 1, file: 3, proxy: 5 })
  // 旧 kind 名（http）不参与统计，也不污染其它类别
  assert.equal(workerCategoryTotals({ http: 2 }).listener, 0)
  assert.equal(workerCategoryTotals({}).listener, 0)
  assert.equal(workerCategoryTotals(null).nc, 0)
})

it('五类节点使用规范名称', () => {
  assert.equal(WORKER_TYPE.listener.label, '监听器节点')
  assert.equal(WORKER_TYPE.listener.short, '监听器')
  assert.equal(WORKER_TYPE.nc.label, 'NC 节点')
  assert.equal(WORKER_TYPE.nc.short, 'NC')
  assert.equal(WORKER_TYPE.file.label, '文件管理节点')
  assert.equal(WORKER_CATEGORY.listener.label, '监听器节点')
  assert.equal(WORKER_CATEGORY.file.label, '文件管理节点')
  assert.notEqual(WORKER_TYPE.listener.label, WORKER_TYPE.nc.label)
})
