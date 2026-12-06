import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createStore } from 'vuex'

// mock 接口层：详情页只关心主机读取与任务日志，其余写接口给空实现
const getHost = vi.fn()
const getTaskLog = vi.fn()
const getHostDir = vi.fn()
const parseHostDir = vi.fn()

vi.mock('@/api/hosts', () => ({
  getHost: (...a) => getHost(...a),
  getTaskLog: (...a) => getTaskLog(...a),
  exitHost: vi.fn(),
  removeHost: vi.fn(),
  setRemark: vi.fn(),
  setSleep: vi.fn(),
  clearTaskLog: vi.fn(),
  runCommand: vi.fn(),
  getHostDir: (...a) => getHostDir(...a),
  parseHostDir: (...a) => parseHostDir(...a),
  deleteHostFile: vi.fn(),
  createHostDir: vi.fn(),
  uploadToHost: vi.fn(),
  downloadFromHost: vi.fn()
}))

vi.mock('@/api/files', () => ({
  listSync: vi.fn(async () => []),
  download: vi.fn()
}))

import HostDetail from '../detail.vue'

function makeStore(permissions = []) {
  return createStore({
    state: { mobile: false, tablet: false, user: { name: 'admin', permissions }, workers: [] },
    getters: {
      hasPerm: (s) => (key) => !key || s.user.permissions.includes(key),
      workerByName: () => () => null,
      fileNodes: () => []
    },
    actions: { ensureWorkers: (ctx) => ctx.state.workers }
  })
}

function messageMock() {
  const fn = vi.fn()
  fn.error = vi.fn()
  fn.success = vi.fn()
  fn.warning = vi.fn()
  fn.info = vi.fn()
  return fn
}

async function mountDetail(permissions) {
  const wrapper = mount(HostDetail, {
    global: {
      plugins: [makeStore(permissions)],
      mocks: {
        $message: messageMock(),
        $confirm: vi.fn(() => Promise.resolve()),
        $route: { params: { id: 'h1' }, query: {} },
        $router: { push: vi.fn(), replace: vi.fn() }
      },
      stubs: {
        NodeSelect: true,
        CountDown: true,
        TerminalDialog: true,
        FilePickDialog: true,
        BofLoadDialog: true,
        ProcessBrowserDialog: true,
        PluginRuntimeDialog: true,
        NcReverseDialog: true,
        LateralDialog: true,
        TokenDialog: true
      }
    }
  })
  await flushPromises()
  return wrapper
}

describe('HostDetail 建立代理入口', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getHost.mockResolvedValue({ id: 'h1', hostname: 'WIN7', online: true, remark: '', sleepSeconds: 60 })
    getTaskLog.mockResolvedValue([])
    getHostDir.mockResolvedValue({})
    parseHostDir.mockReturnValue({ cached: false, dirs: [], files: [] })
  })

  it('持 proxy:danger 时展示入口，点击带主机标识跳转代理管理', async () => {
    const wrapper = await mountDetail(['host:view', 'proxy:danger'])
    const button = wrapper.findAll('button').find((b) => b.text() === '建立代理')
    expect(button).toBeTruthy()

    await button.trigger('click')
    expect(wrapper.vm.$router.push).toHaveBeenCalledWith({
      path: '/proxy',
      query: { host: 'h1', create: '1' }
    })
  })

  it('缺少 proxy:danger 时不展示入口', async () => {
    const wrapper = await mountDetail(['host:view', 'host:op'])
    expect(wrapper.findAll('button').some((b) => b.text() === '建立代理')).toBe(false)
  })

  it('主机离线时仍可跳转，由代理页给出不可创建提示', async () => {
    getHost.mockResolvedValue({ id: 'h1', hostname: 'WIN7', online: false, remark: '', sleepSeconds: 60 })
    const wrapper = await mountDetail(['proxy:danger'])
    const button = wrapper.findAll('button').find((b) => b.text() === '建立代理')
    expect(button.attributes('disabled')).toBeUndefined()
    await button.trigger('click')
    expect(wrapper.vm.$router.push).toHaveBeenCalled()
  })
})

describe('HostDetail 文件管理目录回显等待', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-01-01T00:00:00Z'))
    vi.clearAllMocks()
    getHost.mockResolvedValue({ id: 'h1', hostname: 'WIN7', osType: 'windows', online: true, remark: '', sleepSeconds: 60 })
    getTaskLog.mockResolvedValue([])
    getHostDir.mockResolvedValue({})
    parseHostDir.mockReturnValue({ cached: false, dirs: [], files: [] })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  async function enterFileTab() {
    const wrapper = await mountDetail(['host:view', 'host:op'])
    wrapper.vm.tab = 'file'
    await flushPromises()
    return wrapper
  }

  it('长睡眠后门：40s 内保持等待，不再按旧的 30s 固定上限误报超时', async () => {
    const wrapper = await enterFileTab()
    expect(wrapper.vm.dirWaiting).toBe(true)
    expect(wrapper.vm.fileLoading).toBe(true)
    // sleep=60 -> 2 × 60s + 30s = 150s，而不是写死的 30s
    expect(wrapper.vm.dirWaitBudgetSec).toBe(150)

    await vi.advanceTimersByTimeAsync(40000)
    expect(wrapper.vm.dirWaiting).toBe(true)
    expect(wrapper.vm.fileLoading).toBe(true)
    expect(wrapper.vm.$message.warning).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('任务回报后结束等待并渲染目录', async () => {
    const wrapper = await enterFileTab()
    getTaskLog.mockResolvedValue([
      { id: 't2', type: '0xA4', content: 'C:\\', result: '读取成功！', status: 'done' }
    ])
    getHostDir.mockResolvedValue({ data: { path: 'C:\\', content: [[], ['a.txt*1 B*-rw-r--r--']] } })
    parseHostDir.mockImplementation((res) =>
      res && res.data && res.data.content
        ? { cached: true, dirs: [], files: [{ name: 'a.txt', dir: false }] }
        : { cached: false, dirs: [], files: [] }
    )

    await vi.advanceTimersByTimeAsync(5000)
    await flushPromises()
    expect(wrapper.vm.dirWaiting).toBe(false)
    expect(wrapper.vm.fileLoading).toBe(false)
    expect(wrapper.vm.files.length).toBe(1)
    wrapper.unmount()
  })

  it('超过按睡眠间隔计算的等待上限后给出可读提示', async () => {
    const wrapper = await enterFileTab()
    await vi.advanceTimersByTimeAsync(155000)
    await flushPromises()
    expect(wrapper.vm.dirWaiting).toBe(false)
    expect(wrapper.vm.fileLoading).toBe(false)
    expect(wrapper.vm.dirError).toContain('目录回显超时')
    expect(wrapper.vm.dirError).toContain('休眠间隔 60s')
    wrapper.unmount()
  })

  it('等待中离开页面会静默停止，不再轮询也不再报超时', async () => {
    const wrapper = await enterFileTab()
    const calls = getTaskLog.mock.calls.length
    expect(wrapper.vm.dirWaiting).toBe(true)

    wrapper.unmount()
    await vi.advanceTimersByTimeAsync(200000)

    expect(wrapper.vm.dirWaiting).toBe(false)
    expect(wrapper.vm.dirError).toBe('')
    expect(wrapper.vm.$message.warning).not.toHaveBeenCalled()
    expect(getTaskLog.mock.calls.length).toBe(calls)
  })

  it('切到后台标签页暂停等待，回到前台继续', async () => {
    const wrapper = await enterFileTab()
    const desc = Object.getOwnPropertyDescriptor(document, 'hidden')
    try {
      Object.defineProperty(document, 'hidden', { configurable: true, get: () => true })
      document.dispatchEvent(new Event('visibilitychange'))
      expect(wrapper.vm.dirPausedAt).toBeGreaterThan(0)
      expect(wrapper.vm.dirTimer).toBeNull()

      Object.defineProperty(document, 'hidden', { configurable: true, get: () => false })
      document.dispatchEvent(new Event('visibilitychange'))
      expect(wrapper.vm.dirPausedAt).toBe(0)
      await vi.advanceTimersByTimeAsync(5000)
      expect(wrapper.vm.dirWaiting).toBe(true)
    } finally {
      if (desc) Object.defineProperty(document, 'hidden', desc)
      wrapper.unmount()
    }
  })
})
