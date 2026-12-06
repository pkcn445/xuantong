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

describe('HostDetail 文件管理：旧目录内容不可操作与取消等待', () => {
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

  /** 进入文件页签并让 C:\ 命中缓存（含一个 Users 目录），后续导航再进入异步等待。 */
  async function enterFileTabWithListing() {
    getHostDir.mockResolvedValueOnce({ data: { path: 'C:\\', content: [[], []] } })
    parseHostDir.mockReturnValueOnce({ cached: true, dirs: [{ name: 'Users', dir: true }], files: [] })
    const wrapper = await mountDetail(['host:view', 'host:op'])
    wrapper.vm.tab = 'file'
    await flushPromises()
    return wrapper
  }

  it('等待回显期间再点同一个文件夹不会把名称重复拼进路径', async () => {
    const wrapper = await enterFileTabWithListing()
    expect(wrapper.vm.listingPath).toBe('C:\\')
    expect(wrapper.vm.entries).toHaveLength(1)

    wrapper.vm.enterDir({ name: 'Users', dir: true })
    await flushPromises()
    expect(wrapper.vm.currentPath).toBe('C:\\Users')
    expect(wrapper.vm.dirWaiting).toBe(true)
    expect(wrapper.vm.dirBusy).toBe(true)

    // 表格里仍是 C:\ 的旧内容：此时点「进入」会把 Users 再拼一次
    wrapper.vm.enterDir({ name: 'Users', dir: true })
    expect(wrapper.vm.currentPath).toBe('C:\\Users')
    wrapper.unmount()
  })

  it('等待期间「进入」按钮置灰', async () => {
    const wrapper = await enterFileTabWithListing()
    wrapper.vm.enterDir({ name: 'Users', dir: true })
    await flushPromises()
    const buttons = wrapper.findAll('button').filter((b) => b.text() === '进入')
    expect(buttons.length).toBeGreaterThan(0)
    buttons.forEach((b) => expect(b.attributes('disabled')).toBeDefined())
    wrapper.unmount()
  })

  it('等待期间点「刷新」不重复下发列举任务', async () => {
    const wrapper = await enterFileTabWithListing()
    wrapper.vm.enterDir({ name: 'Users', dir: true })
    await flushPromises()
    const calls = getHostDir.mock.calls.length

    wrapper.vm.loadDir(true)
    await flushPromises()
    expect(getHostDir.mock.calls.length).toBe(calls)
    expect(wrapper.vm.dirWaiting).toBe(true)
    wrapper.unmount()
  })

  it('超时后列表标记为过期：行操作禁用，点击旧行不会叠出重复路径', async () => {
    const wrapper = await enterFileTabWithListing()
    wrapper.vm.enterDir({ name: 'Users', dir: true })
    await flushPromises()
    await vi.advanceTimersByTimeAsync(155000)
    await flushPromises()

    expect(wrapper.vm.dirWaiting).toBe(false)
    expect(wrapper.vm.fileLoading).toBe(false)
    expect(wrapper.vm.dirStale).toBe(true)
    expect(wrapper.vm.dirBusy).toBe(true)
    expect(wrapper.vm.dirError).toContain('目录回显超时')

    // 旧列表仍在屏幕上，但点它不能把 Users 拼到已切换的路径后面
    wrapper.vm.enterDir(wrapper.vm.entries[0])
    expect(wrapper.vm.currentPath).toBe('C:\\Users')
    wrapper.unmount()
  })

  it('取消等待：停止轮询并退回已回显内容的目录', async () => {
    const wrapper = await enterFileTabWithListing()
    wrapper.vm.enterDir({ name: 'Users', dir: true })
    await flushPromises()
    expect(wrapper.vm.dirWaiting).toBe(true)

    wrapper.vm.cancelDirWait()
    expect(wrapper.vm.dirWaiting).toBe(false)
    expect(wrapper.vm.fileLoading).toBe(false)
    expect(wrapper.vm.dirTimer).toBeNull()
    expect(wrapper.vm.currentPath).toBe('C:\\')
    expect(wrapper.vm.pathInput).toBe('C:\\')
    expect(wrapper.vm.dirStale).toBe(false)
    expect(wrapper.vm.$message).toHaveBeenCalled()

    // 取消后不再轮询，也不会再报超时
    await vi.advanceTimersByTimeAsync(200000)
    expect(wrapper.vm.dirWaiting).toBe(false)
    expect(wrapper.vm.dirError).toBe('')
    wrapper.unmount()
  })

  it('取消等待后可以重新进入同一目录（只下发一次任务）', async () => {
    const wrapper = await enterFileTabWithListing()
    wrapper.vm.enterDir({ name: 'Users', dir: true })
    await flushPromises()
    wrapper.vm.cancelDirWait()
    const calls = getHostDir.mock.calls.length

    wrapper.vm.enterDir({ name: 'Users', dir: true })
    await flushPromises()
    expect(wrapper.vm.currentPath).toBe('C:\\Users')
    expect(getHostDir.mock.calls.length).toBe(calls + 1)
    wrapper.unmount()
  })

  it('进入目录走缓存优先，只有「刷新」才强制下发列举任务', async () => {
    const wrapper = await enterFileTabWithListing()
    wrapper.vm.enterDir({ name: 'Users', dir: true })
    await flushPromises()
    // getHostDir(id, path, isUpdate)：导航不得强制刷新，否则每次翻目录都要等一个休眠周期
    expect(getHostDir).toHaveBeenLastCalledWith('h1', 'C:\\Users', false)

    wrapper.vm.cancelDirWait()
    wrapper.vm.loadDir(true) // 工具栏「刷新」/重试才 force
    await flushPromises()
    expect(getHostDir).toHaveBeenLastCalledWith('h1', 'C:\\', true)
    wrapper.unmount()
  })

  it('大目录分页渲染，支持按名称过滤与仅看文件夹', async () => {
    const dirs = Array.from({ length: 150 }, (_, i) => ({ name: `dir-${i}`, dir: true }))
    const files = Array.from({ length: 100 }, (_, i) => ({ name: `f-${i}.txt`, dir: false }))
    getHostDir.mockResolvedValueOnce({ data: { path: 'C:\\', content: [[], []] } })
    parseHostDir.mockReturnValueOnce({ cached: true, dirs, files })

    const wrapper = await mountDetail(['host:view', 'host:op'])
    wrapper.vm.tab = 'file'
    await flushPromises()

    expect(wrapper.vm.dirCounts).toEqual({ total: 250, dirs: 150, files: 100 })
    expect(wrapper.vm.pagedEntries).toHaveLength(100)
    expect(wrapper.findAll('.el-table__row')).toHaveLength(100)
    expect(wrapper.find('.dir-pager').exists()).toBe(true)

    // 第 3 页只剩 50 条（250 项 / 每页 100）
    wrapper.vm.dirPage = 3
    await flushPromises()
    expect(wrapper.vm.dirPage).toBe(3)
    expect(wrapper.vm.pagedEntries).toHaveLength(50)

    // 过滤后回到第 1 页，且只命中对应条目
    wrapper.vm.dirKeyword = 'f-42'
    await flushPromises()
    expect(wrapper.vm.dirPage).toBe(1)
    expect(wrapper.vm.filteredEntries).toHaveLength(1)
    expect(wrapper.vm.filteredEntries[0].name).toBe('f-42.txt')

    wrapper.vm.dirKeyword = ''
    wrapper.vm.showFoldersOnly = true
    await flushPromises()
    expect(wrapper.vm.filteredEntries).toHaveLength(150)
    expect(wrapper.vm.pagedEntries.every((e) => e.dir)).toBe(true)
    wrapper.unmount()
  })
})
