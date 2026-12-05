import { describe, it, expect, vi } from 'vitest'
import { createAuthGuard } from '../guard.js'

function makeStore(overrides = {}) {
  return {
    state: { user: { name: 'admin' } },
    getters: { hasPerm: () => true },
    dispatch: vi.fn(),
    ...overrides
  }
}

describe('createAuthGuard', () => {
  it('未登录访问业务页跳登录并带 redirect', async () => {
    const next = vi.fn()
    const guard = createAuthGuard({ store: makeStore(), token: () => '' })
    await guard({ path: '/host', fullPath: '/host?page=2', meta: {} }, {}, next)
    expect(next).toHaveBeenCalledWith({ path: '/login', query: { redirect: '/host?page=2' } })
  })

  it('已登录访问登录页回仪表盘', async () => {
    const next = vi.fn()
    const guard = createAuthGuard({ store: makeStore(), token: () => 't' })
    await guard({ path: '/login', fullPath: '/login', meta: {} }, {}, next)
    expect(next).toHaveBeenCalledWith('/dashboard')
  })

  it('无令牌访问登录页放行', async () => {
    const next = vi.fn()
    const guard = createAuthGuard({ store: makeStore(), token: () => '' })
    await guard({ path: '/login', fullPath: '/login', meta: {} }, {}, next)
    expect(next).toHaveBeenCalledWith()
  })

  it('已有令牌但无用户信息时先拉取身份', async () => {
    const store = makeStore({ state: { user: { name: '' } } })
    const next = vi.fn()
    const guard = createAuthGuard({ store, token: () => 't' })
    await guard({ path: '/dashboard', fullPath: '/dashboard', meta: {} }, {}, next)
    expect(store.dispatch).toHaveBeenCalledWith('getInfo')
    expect(next).toHaveBeenCalledWith()
  })

  it('身份拉取失败时清会话并回登录页', async () => {
    const store = makeStore({
      state: { user: { name: '' } },
      dispatch: vi.fn().mockRejectedValue(new Error('401'))
    })
    const next = vi.fn()
    const guard = createAuthGuard({ store, token: () => 't' })
    await guard({ path: '/dashboard', fullPath: '/dashboard', meta: {} }, {}, next)
    expect(store.dispatch).toHaveBeenCalledWith('resetToken')
    expect(next).toHaveBeenCalledWith({ path: '/login' })
  })

  it('权限点不足时提示并回仪表盘', async () => {
    const warn = vi.fn()
    const store = makeStore({ getters: { hasPerm: () => false } })
    const next = vi.fn()
    const guard = createAuthGuard({ store, token: () => 't', warn })
    await guard({ path: '/user', fullPath: '/user', meta: { perm: 'user:manage' } }, {}, next)
    expect(warn).toHaveBeenCalledWith('没有访问该页面的权限')
    expect(next).toHaveBeenCalledWith('/dashboard')
  })

  it('权限满足时放行', async () => {
    const next = vi.fn()
    const guard = createAuthGuard({ store: makeStore(), token: () => 't' })
    await guard({ path: '/host', fullPath: '/host', meta: { perm: 'host:view' } }, {}, next)
    expect(next).toHaveBeenCalledWith()
  })
})
