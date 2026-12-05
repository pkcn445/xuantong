import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createStore } from 'vuex'

// mock 接口层：详情页只关心主机读取与任务日志，其余写接口给空实现
const getHost = vi.fn()
const getTaskLog = vi.fn()

vi.mock('@/api/hosts', () => ({
  getHost: (...a) => getHost(...a),
  getTaskLog: (...a) => getTaskLog(...a),
  exitHost: vi.fn(),
  removeHost: vi.fn(),
  setRemark: vi.fn(),
  setSleep: vi.fn(),
  clearTaskLog: vi.fn(),
  runCommand: vi.fn(),
  getHostDir: vi.fn(async () => ({})),
  parseHostDir: vi.fn(() => ({ dirs: [], files: [] })),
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
