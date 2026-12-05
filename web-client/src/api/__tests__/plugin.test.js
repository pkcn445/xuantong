import { it, expect, vi, beforeEach } from 'vitest'

// mock 请求层：断言插件加载的路径与请求体
const post = vi.fn()
vi.mock('../request', () => ({
  default: { post: (...args) => post(...args) }
}))

import { loadPlugin } from '../files.js'

beforeEach(() => {
  post.mockReset()
  post.mockResolvedValue({ code: 200, message: '下达任务成功' })
})

it('插件加载把文件管理节点放进请求体', async () => {
  await loadPlugin('host-1', 'plugin-1', { target: 'cmd.exe' }, 'file-a')
  expect(post).toHaveBeenCalledWith('/c2/loadplugin', {
    hostid: 'host-1',
    pluginid: 'plugin-1',
    fileworker: 'file-a',
    params: { target: 'cmd.exe' }
  })
})

it('非 BOF 插件参数仍按字符串下发', async () => {
  await loadPlugin('host-1', 'plugin-2', 'a b', 'file-a')
  expect(post).toHaveBeenCalledWith('/c2/loadplugin', {
    hostid: 'host-1',
    pluginid: 'plugin-2',
    fileworker: 'file-a',
    params: 'a b'
  })
})
