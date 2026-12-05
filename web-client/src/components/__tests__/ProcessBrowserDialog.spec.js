import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { createStore } from 'vuex'

// mock 接口层：断言注入/克隆请求带上所选文件管理节点
const injectShellcode = vi.fn()
const cloneProcess = vi.fn()
vi.mock('@/api/hosts', () => ({
  getProcessSnapshot: vi.fn(() => Promise.resolve({ data: '', format: 'legacy' })),
  getTaskLog: vi.fn(() => Promise.resolve([])),
  killProcess: vi.fn(() => Promise.resolve({ code: 200 })),
  injectShellcode: (...a) => injectShellcode(...a),
  cloneProcess: (...a) => cloneProcess(...a)
}))

import ProcessBrowserDialog from '../ProcessBrowserDialog.vue'

const fileNodes = [
  { id: 'file-offline', name: 'file-offline', kind: 'file', online: false, ip: '10.0.0.1', port: 7920 },
  { id: 'file-online', name: 'file-online', kind: 'file', online: true, ip: '10.0.0.2', port: 7920 },
  { id: 'listener-1', name: 'listener-1', kind: 'listener', online: true, ip: '10.0.0.3', port: 7910 }
]

function makeStore(permissions = [], workers = fileNodes) {
  return createStore({
    state: { mobile: false, tablet: false, user: { name: 'admin', permissions }, workers },
    getters: {
      hasPerm: (s) => (key) => !key || s.user.permissions.includes(key)
    }
  })
}

const baseHost = {
  id: 'host-1',
  hostname: 'WIN-DEV-01',
  online: true,
  osType: 'windows',
  cpu: 'amd64',
  caps: 'proc_list_v2,proc_inject_v1,proc_clone_v1,proc_kill_v1',
  pid: 4321
}

function mountDialog(host, permissions, workers) {
  return mount(ProcessBrowserDialog, {
    props: { host },
    global: {
      plugins: [makeStore(permissions, workers)],
      mocks: { $message: vi.fn() }
    }
  })
}

describe('ProcessBrowserDialog', () => {
  beforeEach(() => {
    injectShellcode.mockReset()
    cloneProcess.mockReset()
    injectShellcode.mockResolvedValue({ code: 200, message: '已受理' })
    cloneProcess.mockResolvedValue({ code: 200, message: '已受理' })
  })

  it('管理员 + 在线 Windows x64 主机开放注入、克隆与终止', () => {
    const wrapper = mountDialog(baseHost, ['host:danger'])
    expect(wrapper.vm.canInject).toBe(true)
    expect(wrapper.vm.canClone).toBe(true)
    expect(wrapper.vm.canKill).toBe(true)
    expect(wrapper.vm.hasRowActions).toBe(true)
    expect(wrapper.vm.gateText).toBe('')
  })

  it('普通操作员只能查看，不渲染行内操作列', () => {
    const wrapper = mountDialog(baseHost, ['host:view'])
    expect(wrapper.vm.canInject).toBe(false)
    expect(wrapper.vm.canKill).toBe(false)
    expect(wrapper.vm.hasRowActions).toBe(false)
  })

  it('离线主机禁用全部危险动作并给出提示', () => {
    const wrapper = mountDialog({ ...baseHost, online: false }, ['host:danger'])
    expect(wrapper.vm.canInject).toBe(false)
    expect(wrapper.vm.canKill).toBe(false)
    expect(wrapper.vm.hasNotice).toBe(true)
  })

  it('Linux 主机不提供注入与克隆，仅保留终止', () => {
    const wrapper = mountDialog({ ...baseHost, osType: 'linux', cpu: 'amd64' }, ['host:danger'])
    expect(wrapper.vm.canInject).toBe(false)
    expect(wrapper.vm.canClone).toBe(false)
    expect(wrapper.vm.canKill).toBe(true)
    expect(wrapper.vm.gateText).toContain('注入')
  })

  it('缺能力标识的动作不可用', () => {
    const wrapper = mountDialog({ ...baseHost, caps: 'proc_list_v2' }, ['host:danger'])
    expect(wrapper.vm.canInject).toBe(false)
    expect(wrapper.vm.canKill).toBe(false)
  })

  it('legacy 快照进入旧后门降级模式', async () => {
    const wrapper = mountDialog(baseHost, ['host:danger'])
    expect(wrapper.vm.legacyMode).toBe(false)
    wrapper.vm.format = 'legacy'
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.legacyMode).toBe(true)
    expect(wrapper.vm.hasNotice).toBe(true)
  })

  it('点击注入先弹出文件管理节点选择，默认选中在线节点', () => {
    const wrapper = mountDialog(baseHost, ['host:danger'])
    wrapper.vm.injectRow({ pid: 1234, name: 'explorer.exe' })
    expect(wrapper.vm.pick.visible).toBe(true)
    expect(wrapper.vm.pick.mode).toBe('inject')
    expect(wrapper.vm.pick.row.pid).toBe(1234)
    expect(wrapper.vm.pick.fileworker).toBe('file-online')
    expect(wrapper.vm.pickTitle).toContain('注入')
    expect(injectShellcode).not.toHaveBeenCalled()
  })

  it('点击克隆同样先选文件管理节点', () => {
    const wrapper = mountDialog(baseHost, ['host:danger'])
    wrapper.vm.cloneRow({ pid: 1234, name: 'explorer.exe' })
    expect(wrapper.vm.pick.visible).toBe(true)
    expect(wrapper.vm.pick.mode).toBe('clone')
    expect(wrapper.vm.pickTitle).toContain('克隆')
    expect(cloneProcess).not.toHaveBeenCalled()
  })

  it('确认后带上所选文件管理节点下发注入', async () => {
    const wrapper = mountDialog(baseHost, ['host:danger'])
    wrapper.vm.injectRow({ pid: 1234, name: 'explorer.exe' })
    wrapper.vm.pick.fileworker = 'file-offline'
    await wrapper.vm.confirmPick()
    expect(injectShellcode).toHaveBeenCalledWith('host-1', 1234, 'file-offline')
    expect(wrapper.vm.pick.visible).toBe(false)
  })

  it('确认后带上所选文件管理节点下发克隆', async () => {
    const wrapper = mountDialog(baseHost, ['host:danger'])
    wrapper.vm.cloneRow({ pid: 1234, name: 'explorer.exe' })
    wrapper.vm.pick.fileworker = 'file-online'
    await wrapper.vm.confirmPick()
    expect(cloneProcess).toHaveBeenCalledWith('host-1', 1234, 'file-online')
  })

  it('未选文件管理节点时不发请求', async () => {
    const wrapper = mountDialog(baseHost, ['host:danger'])
    wrapper.vm.injectRow({ pid: 1234, name: 'explorer.exe' })
    wrapper.vm.pick.fileworker = ''
    await wrapper.vm.confirmPick()
    expect(injectShellcode).not.toHaveBeenCalled()
    expect(wrapper.vm.pick.visible).toBe(true)
  })

  it('取消选择不发起请求', () => {
    const wrapper = mountDialog(baseHost, ['host:danger'])
    wrapper.vm.injectRow({ pid: 1234, name: 'explorer.exe' })
    wrapper.vm.pick.visible = false
    expect(injectShellcode).not.toHaveBeenCalled()
  })

  it('没有文件管理节点时默认选中为空', () => {
    const wrapper = mountDialog(baseHost, ['host:danger'], [])
    wrapper.vm.injectRow({ pid: 1234, name: 'explorer.exe' })
    expect(wrapper.vm.pick.fileworker).toBe('')
    expect(wrapper.vm.fileNodes).toEqual([])
  })
})

describe('ProcessBrowserDialog 进程树', () => {
  const v2Rows = [
    { pid: 1, ppid: -1, name: 'init', user: 'root', arch: 'amd64', session: 0, path: '/sbin/init' },
    { pid: 100, ppid: 1, name: 'services', user: 'root', arch: 'amd64', session: 0, path: '/sbin/services' },
    { pid: 4321, ppid: 100, name: 'beacon.exe', user: 'root', arch: 'amd64', session: 0, path: '/tmp/b.exe' }
  ]

  function mountTree(host) {
    const wrapper = mountDialog(host || baseHost, ['host:danger'])
    wrapper.vm.format = 'v2'
    wrapper.vm.rows = v2Rows
    wrapper.vm.viewMode = 'tree'
    return wrapper
  }

  it('v2 快照可用时提供树视图', () => {
    const wrapper = mountTree()
    expect(wrapper.vm.treeAvailable).toBe(true)
    expect(wrapper.vm.treeData.length).toBe(1)
    expect(wrapper.vm.treeData[0].pid).toBe(1)
  })

  it('旧格式快照禁用树视图', () => {
    const wrapper = mountDialog(baseHost, ['host:danger'])
    wrapper.vm.format = 'legacy'
    wrapper.vm.rows = [{ pid: 1, ppid: -1, name: 'x' }]
    expect(wrapper.vm.treeAvailable).toBe(false)
  })

  it('高亮后门进程及其祖先链', () => {
    const wrapper = mountTree({ ...baseHost, pid: 4321 })
    expect(Array.from(wrapper.vm.beaconChain).sort()).toEqual(['1', '100', '4321'])
    expect(wrapper.vm.expandedKeys.length).toBe(3)
  })

  it('后门进程未知时不高亮任何节点', () => {
    const wrapper = mountTree({ ...baseHost, pid: '-' })
    expect(wrapper.vm.beaconChain.size).toBe(0)
    expect(wrapper.vm.expandedKeys.length).toBe(0)
  })

  it('树视图搜索保留命中项的祖先链', () => {
    const wrapper = mountTree()
    wrapper.vm.keyword = 'beacon'
    const pids = []
    const walk = (items) => items.forEach((n) => { pids.push(n.pid); walk(n.children) })
    walk(wrapper.vm.treeData)
    expect(pids.sort()).toEqual([1, 100, 4321])
  })

  it('树视图不渲染行级操作入口', async () => {
    const wrapper = mountTree()
    expect(wrapper.vm.hasRowActions).toBe(true)
    // 对话框内容 teleport 到 body：打开后树存在、表格不存在。
    wrapper.vm.visible = true
    await wrapper.vm.$nextTick()
    await wrapper.vm.$nextTick()
    const html = document.body.innerHTML
    expect(html).toContain('pb-tree')
    expect(html).not.toContain('pb-acts')
    wrapper.unmount()
  })
})
