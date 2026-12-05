import { it } from 'vitest'
import assert from 'node:assert/strict'
import { hostView, parseProcessList, parseProcessSnapshot } from '../normalize.js'

it('hostView 暴露 capsList', () => {
  const h = hostView({ id: 'h1', caps: 'proc_inject_v1, proc_kill_v1' }, 'worker-1')
  assert.deepEqual(h.capsList, ['proc_inject_v1', 'proc_kill_v1'])
  assert.equal(h.caps, 'proc_inject_v1, proc_kill_v1')
})

it('parseProcessSnapshot 解析 v2 process_json', () => {
  const snap = parseProcessSnapshot({
    data: '4,System 100,svchost.exe ',
    format: 'v2',
    process_at: 1760000000123,
    process_json: JSON.stringify({
      version: 2,
      total: 2,
      truncated: false,
      error: '',
      entries: [
        { pid: 4, ppid: 0, name: 'System', user: 'NT AUTHORITY\\SYSTEM', arch: 'x64', session: 0, path: 'C:\\Windows\\System32\\ntoskrnl.exe' },
        { pid: 100, ppid: 4, name: 'svchost.exe', user: '', arch: 'x86', session: -1, path: '' }
      ]
    })
  })
  assert.equal(snap.format, 'v2')
  assert.equal(snap.processAt, 1760000000123)
  assert.equal(snap.total, 2)
  assert.equal(snap.rows.length, 2)
  assert.deepEqual(snap.rows[0], {
    pid: 4,
    ppid: 0,
    name: 'System',
    user: 'NT AUTHORITY\\SYSTEM',
    arch: 'x64',
    session: 0,
    path: 'C:\\Windows\\System32\\ntoskrnl.exe'
  })
  assert.equal(snap.rows[1].session, -1)
})

it('parseProcessSnapshot 解析旧格式 data', () => {
  const snap = parseProcessSnapshot({ data: '123,foo.exe 456,bar.exe ', format: 'legacy', process_at: 0 })
  assert.equal(snap.format, 'legacy')
  assert.equal(snap.total, 2)
  assert.deepEqual(snap.rows, [
    { pid: 123, ppid: -1, name: 'foo.exe', user: '', arch: '', session: -1, path: '' },
    { pid: 456, ppid: -1, name: 'bar.exe', user: '', arch: '', session: -1, path: '' }
  ])
})

it('parseProcessSnapshot 识别旧 worker 存进 data 的 raw JSON', () => {
  const raw = JSON.stringify({ version: 2, entries: [{ pid: 7, name: 'x' }] })
  const snap = parseProcessSnapshot({ data: raw })
  assert.equal(snap.format, 'v2')
  assert.equal(snap.rows.length, 1)
  assert.equal(snap.rows[0].pid, 7)
})

it('parseProcessSnapshot 对非法 v2 回退旧格式', () => {
  const snap = parseProcessSnapshot({
    data: '9,legacy.exe ',
    process_json: '{not-json',
    format: 'v2',
    process_at: 1
  })
  assert.equal(snap.format, 'legacy')
  assert.deepEqual(snap.rows, [
    { pid: 9, ppid: -1, name: 'legacy.exe', user: '', arch: '', session: -1, path: '' }
  ])
  assert.equal(snap.processAt, 1)
})

it('parseProcessSnapshot 处理空响应与 v2 空快照', () => {
  assert.equal(parseProcessSnapshot(null).rows.length, 0)
  assert.equal(parseProcessSnapshot({}).format, 'legacy')
  const empty = parseProcessSnapshot({ format: 'v2', process_at: 10 })
  assert.equal(empty.format, 'v2')
  assert.deepEqual(empty.rows, [])
  assert.equal(empty.total, 0)
})

it('parseProcessList 兼容对象与旧字符串', () => {
  assert.deepEqual(parseProcessList('1,a.exe 2,b.exe '), [
    { pid: 1, ppid: -1, name: 'a.exe', user: '', arch: '', session: -1, path: '' },
    { pid: 2, ppid: -1, name: 'b.exe', user: '', arch: '', session: -1, path: '' }
  ])
  const rows = parseProcessList({ data: '3,c.exe ' })
  assert.deepEqual(rows, [
    { pid: 3, ppid: -1, name: 'c.exe', user: '', arch: '', session: -1, path: '' }
  ])
  assert.deepEqual(parseProcessList(''), [])
})
