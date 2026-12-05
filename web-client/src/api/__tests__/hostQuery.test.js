import { it } from 'vitest'
import assert from 'node:assert/strict'
import { buildHostQuery, readHostPage } from '../hostQuery.js'

it('主机列表查询参数：只传有值的条件', () => {
  const q = buildHostQuery('node-a', { page: 2, pageSize: 20, keyword: '10.0.0', status: 'online', via: 'lateral' })
  assert.deepEqual(q, {
    worker: 'node-a',
    page: 2,
    page_size: 20,
    keyword: '10.0.0',
    status: 'online',
    via: 'lateral'
  })
})

it('主机列表查询参数：缺省与空值不带出去', () => {
  assert.deepEqual(buildHostQuery('', {}), {})
  assert.deepEqual(buildHostQuery(null, null), {})
  // 页码从 1 起，非正数不传（后端按 1 处理）
  assert.deepEqual(buildHostQuery('node-a', { page: 0, pageSize: 0 }), { worker: 'node-a' })
  // 空关键字、空状态与非法入口类型不传（等于不过滤）
  assert.deepEqual(buildHostQuery('node-a', { keyword: '', status: '', via: 'unknown' }), { worker: 'node-a' })
})

it('主机列表分页响应：解析统计字段', () => {
  const page = readHostPage({
    data: [],
    total: 42,
    all: 100,
    online: 7,
    offline: 93,
    page: 3,
    page_size: 20
  })
  assert.equal(page.total, 42)
  assert.equal(page.all, 100)
  assert.equal(page.online, 7)
  assert.equal(page.offline, 93)
  assert.equal(page.page, 3)
  assert.equal(page.pageSize, 20)
})

it('会话树响应：解析入口根分页与角色统计', () => {
  const page = readHostPage({
    data: [],
    total: 3,
    all: 9,
    online: 8,
    offline: 1,
    direct: 3,
    lateral: 6,
    max_depth: 2,
    page_hosts: 5,
    truncated: false,
    degraded: true,
    page: 1,
    page_size: 5
  })
  assert.equal(page.total, 3)
  assert.equal(page.all, 9)
  assert.equal(page.direct, 3)
  assert.equal(page.lateral, 6)
  assert.equal(page.maxDepth, 2)
  assert.equal(page.pageHosts, 5)
  assert.equal(page.truncated, false)
  assert.equal(page.degraded, true)
})

it('主机列表分页响应：字段缺失时回落默认值', () => {
  const page = readHostPage({ data: [] })
  assert.equal(page.total, 0)
  assert.equal(page.all, 0)
  assert.equal(page.page, 1)
  assert.equal(page.pageSize, 0)
  assert.deepEqual(readHostPage(null).total, 0)
})
