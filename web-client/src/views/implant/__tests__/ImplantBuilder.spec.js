import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { createStore } from 'vuex'

// mock 接口层：只关心调用与页面状态，不碰真实后端
const listTrojans = vi.fn()
const deleteTrojan = vi.fn()
const serverAddr = vi.fn()
const download = vi.fn()
const builderMenu = vi.fn()
const generatePayload = vi.fn()

vi.mock('@/api/files', () => ({
  listTrojans: (...a) => listTrojans(...a),
  deleteTrojan: (...a) => deleteTrojan(...a),
  serverAddr: (...a) => serverAddr(...a),
  download: (...a) => download(...a)
}))

vi.mock('@/api/implant', () => ({
  builderMenu: (...a) => builderMenu(...a),
  generatePayload: (...a) => generatePayload(...a)
}))

import ImplantBuilder from '../index.vue'

const trojanView = (name, extra = {}) => ({
  id: name,
  kind: 'trojan',
  name,
  filename: name,
  downloadKey: name,
  sizeText: '1.2 MB',
  size: 1200000,
  user: 'admin',
  arch: 'amd64',
  time: 1700000000,
  timeText: '2023-11-15 06:13:20',
  ...extra
})

const menuView = {
  available: true,
  legacyWorker: false,
  message: '',
  targetOs: { options: [{ value: 'linux', label: 'Linux', enabled: true }] },
  targetArch: { options: [{ value: 'amd64', label: 'amd64', enabled: true }] },
  compileOptions: { options: [] },
  payloadGeneration: { options: [] },
  specialParams: { enabled: false, options: [] }
}

function makeStore(permissions = ['implant:danger', 'file:danger']) {
  return createStore({
    state: {
      mobile: false,
      tablet: false,
      user: { name: 'admin', permissions },
      workers: [
        { id: 'w1', kind: 'listener', name: 'listener-1', online: true, status: 'online', addr: '10.0.0.1:7910', spec: 'http/v1', features: ['builder_v1'] },
        { id: 'f1', kind: 'file', name: 'file-1', online: true, status: 'online', addr: '10.0.0.2:7920', spec: 'file/v1' }
      ]
    },
    getters: {
      listeners: (s) => s.workers.filter((w) => w.kind === 'listener'),
      fileNodes: (s) => s.workers.filter((w) => w.kind === 'file'),
      hasPerm: (s) => (key) => !key || s.user.permissions.includes(key)
    },
    actions: {
      ensureWorkers: (ctx) => ctx.state.workers
    }
  })
}

async function mountPage(permissions) {
  const wrapper = mount(ImplantBuilder, {
    global: {
      plugins: [makeStore(permissions)],
      mocks: { $message: vi.fn(), $confirm: vi.fn() }
    }
  })
  await flush(wrapper)
  return wrapper
}

async function flush(wrapper) {
  await wrapper.vm.$nextTick()
  await new Promise((resolve) => setTimeout(resolve, 0))
  await wrapper.vm.$nextTick()
}

// openHistory 切到生成历史页签并等待表格渲染
async function openHistory(wrapper) {
  wrapper.vm.activeTab = 'history'
  await flush(wrapper)
}

describe('ImplantBuilder 页面分页签', () => {
  beforeEach(() => {
    listTrojans.mockReset()
    deleteTrojan.mockReset()
    serverAddr.mockReset()
    download.mockReset()
    builderMenu.mockReset()
    generatePayload.mockReset()
    listTrojans.mockResolvedValue([trojanView('linux-amd64.bin'), trojanView('win-amd64.exe')])
    serverAddr.mockResolvedValue({ server_addr: '10.0.0.1', server_port: 443 })
    builderMenu.mockResolvedValue(menuView)
    generatePayload.mockResolvedValue({})
  })

  it('按「载荷生成 / 生成历史」两个页签分区', async () => {
    const wrapper = await mountPage()
    const labels = wrapper.findAll('.el-tabs__item').map((t) => t.text())
    expect(labels).toEqual(['载荷生成', '生成历史'])
  })

  it('生成历史在第二个页签，切换后才渲染表格', async () => {
    const wrapper = await mountPage()
    // 首屏只有生成表单，历史表格不在 DOM 里
    expect(wrapper.find('.el-table').exists()).toBe(false)

    await openHistory(wrapper)
    expect(wrapper.find('.el-table').exists()).toBe(true)
    const html = wrapper.html()
    expect(html).toContain('linux-amd64.bin')
    expect(html).toContain('win-amd64.exe')
  })

  it('文件管理节点是两个页签共用的上下文，放在页头工具条', async () => {
    const wrapper = await mountPage()
    const head = wrapper.find('.page-head')
    expect(head.find('.node-select').exists()).toBe(true)
    expect(head.text()).toContain('文件管理节点')

    await openHistory(wrapper)
    // 页签切换后控件仍在页头，且仍指向同一个节点
    expect(wrapper.find('.page-head .node-select').exists()).toBe(true)
    expect(wrapper.vm.form.fileworkerId).toBe('f1')
  })

  it('页头按钮随页签切换：生成页刷新菜单，历史页刷新记录', async () => {
    const wrapper = await mountPage()
    const head = wrapper.find('.page-head')
    expect(head.text()).toContain('刷新菜单')
    expect(head.text()).not.toContain('刷新记录')

    await openHistory(wrapper)
    const head2 = wrapper.find('.page-head')
    expect(head2.text()).toContain('刷新记录')
    expect(head2.text()).not.toContain('刷新菜单')
  })

  it('历史列表按样本名称过滤', async () => {
    const wrapper = await mountPage()
    await openHistory(wrapper)

    wrapper.vm.keyword = 'win'
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.filteredTrojans.map((t) => t.name)).toEqual(['win-amd64.exe'])

    wrapper.vm.keyword = '不存在的名字'
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.filteredTrojans).toHaveLength(0)
    expect(wrapper.vm.emptyText).toBe('没有匹配的样本')
  })

  it('切换文件管理节点会重新拉取该节点的历史列表', async () => {
    const wrapper = await mountPage()
    expect(listTrojans).toHaveBeenCalledWith('f1')

    wrapper.vm.form.fileworkerId = 'f2'
    await wrapper.vm.onFileworkerChange()
    await flush(wrapper)
    expect(listTrojans).toHaveBeenCalledWith('f2')
  })
})
