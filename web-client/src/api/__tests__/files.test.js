import { it, expect, vi, beforeEach, afterEach } from 'vitest'

// mock 请求层：直传不走 request.js，这里只需要它能被导入。
const post = vi.fn()
vi.mock('../request', () => ({
  default: { post: (...args) => post(...args) }
}))

vi.mock('element-plus', () => ({
  ElMessage: { error: vi.fn() }
}))

const axiosPost = vi.fn()
vi.mock('axios', () => ({
  default: { post: (...args) => axiosPost(...args) }
}))

import { fetchObjectChunks, uploadChunks } from '../files.js'

/** 造一段字节。 */
function u8(text) {
  return new TextEncoder().encode(text)
}

/** 把分片拼回字符串，便于断言内容。 */
function decode(chunks) {
  return new TextDecoder().decode(new Uint8Array(chunks.flatMap((c) => Array.from(c))))
}

/**
 * 造一个 fetch 响应替身。
 *
 * failAfter 给定时，第 failAfter 次 read 抛错——模拟「连到一半断流」。
 */
function fakeResponse({ status = 200, headers = {}, chunks = [], failAfter = null }) {
  const map = new Map(Object.entries(headers).map(([k, v]) => [k.toLowerCase(), v]))
  let index = 0
  return {
    ok: status >= 200 && status < 300,
    status,
    headers: { get: (k) => (map.has(String(k).toLowerCase()) ? map.get(String(k).toLowerCase()) : null) },
    body: {
      getReader() {
        return {
          read() {
            if (failAfter !== null && index >= failAfter) {
              return Promise.reject(new Error('network down'))
            }
            if (index < chunks.length) {
              const value = chunks[index]
              index++
              return Promise.resolve({ done: false, value })
            }
            return Promise.resolve({ done: true, value: undefined })
          }
        }
      }
    }
  }
}

beforeEach(() => {
  axiosPost.mockReset()
  post.mockReset()
})

afterEach(() => {
  vi.unstubAllGlobals()
})

it('下载断流后按已收字节续传', async () => {
  const calls = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url, opts) => {
      calls.push(opts.headers)
      if (calls.length === 1) {
        // 第一段连到一半断了。
        return fakeResponse({
          status: 200,
          headers: { 'Content-Length': '6' },
          chunks: [u8('abc')],
          failAfter: 1
        })
      }
      return fakeResponse({
        status: 206,
        headers: { 'Content-Range': 'bytes 3-5/6' },
        chunks: [u8('def')]
      })
    })
  )

  const res = await fetchObjectChunks('http://node/api/v1/object', 'cred-1')

  expect(calls.length).toBe(2)
  expect(calls[0].Range).toBeUndefined()
  expect(calls[1].Range).toBe('bytes=3-')
  expect(calls[1]['X-VB-Cred']).toBe('cred-1')
  expect(decode(res.chunks)).toBe('abcdef')
  expect(res.total).toBe(6)
})

it('服务端忽略 Range 时回落为整份下载', async () => {
  const calls = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url, opts) => {
      calls.push(opts.headers)
      if (calls.length === 1) {
        return fakeResponse({
          status: 200,
          headers: { 'Content-Length': '6' },
          chunks: [u8('abc')],
          failAfter: 1
        })
      }
      // 老节点：不认 Range，直接回 200 全量。
      return fakeResponse({ status: 200, headers: { 'Content-Length': '6' }, chunks: [u8('abcdef')] })
    })
  )

  const res = await fetchObjectChunks('http://node/api/v1/object', 'cred-1')

  expect(calls[1].Range).toBe('bytes=3-')
  // 忽略 Range 的响应是整份：已收的部分必须丢弃，否则会拼出重复内容。
  expect(decode(res.chunks)).toBe('abcdef')
})

it('上传按服务端回带的已收字节续写', async () => {
  const offsets = []
  axiosPost.mockImplementation(async (url, formData) => {
    offsets.push(formData.get('offset'))
    if (offsets.length === 1) throw new Error('network down')
    return { data: { received: Number(formData.get('offset')) + 10 } }
  })
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => fakeResponse({ status: 200, headers: { 'X-VB-Received': '3' } }))
  )

  const file = new File([new Uint8Array(10)], 'a.bin')
  await uploadChunks('http://node/api/v1/object', 'cred-2', file)

  // 第一次失败后向服务端要真值，从 3 字节处续写。
  expect(offsets).toEqual(['0', '3'])
})

it('上传重试次数用尽后报错', async () => {
  axiosPost.mockRejectedValue(new Error('network down'))
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => fakeResponse({ status: 200, headers: { 'X-VB-Received': '0' } }))
  )

  const file = new File([new Uint8Array(10)], 'a.bin')
  await expect(uploadChunks('http://node/api/v1/object', 'cred-3', file)).rejects.toThrow()
})
