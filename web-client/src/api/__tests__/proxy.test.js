import { it, expect, vi, beforeEach } from 'vitest'

// mock 请求层：断言代理转发的路径、请求体与响应归一
const post = vi.fn()
vi.mock('../request', () => ({
  default: { post: (...args) => post(...args) }
}))

import { createProxyForward, getProxyClientKey, probeProxyForward } from '../proxy'

beforeEach(() => {
  post.mockReset()
})

it('创建响应归一出换票地址，原始字段保留', async () => {
  post.mockResolvedValue({
    code: 200,
    data: { forward_id: 'f1', client_key: 'k', client_key_auth_url: 'http://n/auth?forward_id=f1' }
  })
  const res = await createProxyForward({ worker: 'proxy-a' })
  expect(post).toHaveBeenCalledWith('/c2/proxy/create', { worker: 'proxy-a' })
  expect(res.forward_id).toBe('f1')
  expect(res.clientKeyAuthUrl).toBe('http://n/auth?forward_id=f1')
})

it('创建响应没有换票地址时归一为空串', async () => {
  post.mockResolvedValue({ code: 200, data: { forward_id: 'f1' } })
  const res = await createProxyForward({})
  expect(res.clientKeyAuthUrl).toBe('')
})

it('取回凭据归一出换票地址', async () => {
  post.mockResolvedValue({
    code: 200,
    message: '已取回',
    data: { forward_id: 'f1', client_key: 'k', client_key_hint: 'h', client_key_auth_url: 'u' }
  })
  const res = await getProxyClientKey('proxy-a', 'f1')
  expect(post).toHaveBeenCalledWith('/c2/proxy/clientkey', { worker: 'proxy-a', forward_id: 'f1' })
  expect(res).toEqual({ forwardId: 'f1', clientKey: 'k', hint: 'h', authUrl: 'u', message: '已取回' })
})

it('连通性探测静默发起并归一时延', async () => {
  post.mockResolvedValue({ code: 200, data: { forward_id: 'f1', target: '10.1.2.3:445', rtt_ms: 12 } })
  const res = await probeProxyForward('proxy-a', 'f1', '10.1.2.3:445')
  expect(post).toHaveBeenCalledWith(
    '/c2/proxy/probe',
    { worker: 'proxy-a', forward_id: 'f1', target: '10.1.2.3:445' },
    { silent: true }
  )
  expect(res).toEqual({ forwardId: 'f1', target: '10.1.2.3:445', rttMs: 12 })
})
