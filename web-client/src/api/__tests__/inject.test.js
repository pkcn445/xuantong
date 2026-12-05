import { it, expect, vi, beforeEach } from 'vitest'

// mock 请求层：断言注入/克隆的路径与请求体
const post = vi.fn()
vi.mock('../request', () => ({
  default: { post: (...args) => post(...args) }
}))

import { injectShellcode, cloneProcess } from '../hosts.js'

beforeEach(() => {
  post.mockReset()
  post.mockResolvedValue({ code: 200, message: '已受理' })
})

it('注入请求带上文件管理节点（载荷落点）', async () => {
  const res = await injectShellcode('host-1', 4321, 'file-a')
  expect(post).toHaveBeenCalledWith('/c2/inject', { id: 'host-1', pid: '4321', fileworker: 'file-a' })
  expect(res.message).toBe('已受理')
})

it('克隆请求带上文件管理节点（载荷落点）', async () => {
  const res = await cloneProcess('host-1', 4321, 'file-b')
  expect(post).toHaveBeenCalledWith('/c2/clone', { id: 'host-1', pid: '4321', fileworker: 'file-b' })
  expect(res.message).toBe('已受理')
})
