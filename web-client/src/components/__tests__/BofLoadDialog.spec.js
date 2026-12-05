import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'

const listPlugins = vi.fn()
const listPluginCategories = vi.fn()
const loadPlugin = vi.fn()

vi.mock('@/api/files', () => ({
  listPlugins: (...a) => listPlugins(...a),
  listPluginCategories: (...a) => listPluginCategories(...a),
  loadPlugin: (...a) => loadPlugin(...a)
}))

import BofLoadDialog from '../BofLoadDialog.vue'

const windowsHost = { id: 'host-1', osType: 'windows', cpu: 'amd64' }

const plugins = [
  {
    id: 'p-cred', name: 'mimikatz', descript: '读取内存凭据', author: 'red', filename: 'mimi.zip',
    filetype: 'bof', isBof: true, isPe: false, isElf: false,
    category: 'credential_access', categoryLabel: '凭据获取', version: '1.0',
    arch: 'x64', entry: 'go', argCount: 1,
    manifest: { arch: 'x64', entry: 'go', args: [{ name: 'target', type: 'z', required: true }] }
  },
  {
    id: 'p-proxy', name: 'socks', descript: '内网 SOCKS 代理', author: 'red', filename: 'socks.zip',
    filetype: 'bof', isBof: true, isPe: false, isElf: false,
    category: 'proxy', categoryLabel: '代理', version: '2.0',
    arch: 'x64', entry: 'go', argCount: 0, manifest: { arch: 'x64', entry: 'go', args: [] }
  },
  {
    id: 'p-other', name: 'whoami', descript: '打印当前用户', author: 'blue', filename: 'whoami.zip',
    filetype: 'bof', isBof: true, isPe: false, isElf: false,
    category: 'other', categoryLabel: '其他', version: '1.0',
    arch: 'x64', entry: 'go', argCount: 0, manifest: { arch: 'x64', entry: 'go', args: [] }
  },
  {
    id: 'p-elf', name: 'recon', descript: 'Linux 信息收集', author: 'red', filename: 'recon',
    filetype: 'elf', isBof: false, isPe: false, isElf: true,
    category: 'other', categoryLabel: '其他', version: '1.0',
    arch: 'amd64', entry: '', argCount: 0, manifest: null
  }
]

function mountDialog(host = windowsHost) {
  return mount(BofLoadDialog, {
    props: { host, fileWorkerId: 'file-a' },
    global: { mocks: { $message: vi.fn() } }
  })
}

async function loadDialog(host = windowsHost, rows = plugins) {
  listPlugins.mockResolvedValue(rows)
  const wrapper = mountDialog(host)
  wrapper.vm.workerId = 'file-a'
  await wrapper.vm.load()
  await flushPromises()
  return wrapper
}

describe('BofLoadDialog 插件分类选择', () => {
  beforeEach(() => {
    listPlugins.mockReset()
    listPluginCategories.mockReset().mockResolvedValue([])
    loadPlugin.mockReset()
  })

  it('分类栏按平台过滤后的集合计数', async () => {
    const w = await loadDialog()
    // Windows 只统计 BOF/PE，ELF 不进入分类栏。
    expect(w.vm.platformPlugins).toHaveLength(3)
    const rows = w.vm.categoryRows
    expect(rows[0]).toMatchObject({ id: 'all', count: 3 })
    expect(rows.find((r) => r.id === 'credential_access').count).toBe(1)
    expect(rows.find((r) => r.id === 'proxy').count).toBe(1)
    expect(rows.find((r) => r.id === 'other').count).toBe(1)
    expect(rows.find((r) => r.id === 'persistence').count).toBe(0)
  })

  it('全部视图按分类分组，选中分类后只显示该分类', async () => {
    const w = await loadDialog()
    expect(w.vm.groups.map((g) => g.id)).toEqual(['credential_access', 'proxy', 'other'])
    w.vm.selectCategory('credential_access')
    await w.vm.$nextTick()
    expect(w.vm.groups).toHaveLength(1)
    expect(w.vm.groups[0].plugins.map((p) => p.id)).toEqual(['p-cred'])
  })

  it('切换到其它分类会清空不一致的已选插件', async () => {
    const w = await loadDialog()
    w.vm.selectPlugin(plugins[0])
    expect(w.vm.selectedId).toBe('p-cred')
    expect(w.vm.values.target).toBe('')
    w.vm.selectCategory('proxy')
    await w.vm.$nextTick()
    expect(w.vm.selectedId).toBe('')
    expect(w.vm.values).toEqual({})
    // 同一分类内切换不清空。
    w.vm.selectCategory('credential_access')
    w.vm.selectPlugin(plugins[0])
    w.vm.selectCategory('credential_access')
    expect(w.vm.selectedId).toBe('p-cred')
  })

  it('搜索跨分组过滤插件名、说明与作者', async () => {
    const w = await loadDialog()
    w.vm.keyword = 'socks'
    await w.vm.$nextTick()
    expect(w.vm.filteredPlugins.map((p) => p.id)).toEqual(['p-proxy'])
    w.vm.keyword = '内存'
    await w.vm.$nextTick()
    expect(w.vm.filteredPlugins.map((p) => p.id)).toEqual(['p-cred'])
    w.vm.keyword = 'blue'
    await w.vm.$nextTick()
    expect(w.vm.filteredPlugins.map((p) => p.id)).toEqual(['p-other'])
  })

  it('Linux 主机只列 ELF 并显示字符串参数', async () => {
    const w = await loadDialog({ id: 'host-2', osType: 'linux', cpu: 'amd64' })
    expect(w.vm.platformPlugins.map((p) => p.id)).toEqual(['p-elf'])
    w.vm.selectPlugin(plugins[3])
    expect(w.vm.groups[0].id).toBe('other')
    expect(w.vm.args).toHaveLength(0)
  })

  it('分类目录接口失败时用内置六个分类兜底', async () => {
    listPluginCategories.mockRejectedValue(new Error('old master'))
    const w = await loadDialog()
    expect(w.vm.categories).toHaveLength(6)
    expect(w.vm.categoryRows).toHaveLength(7)
    expect(w.vm.categoryRows[1].label).toBe('权限提升')
  })

  it('空节点/空列表给出可读空态', async () => {
    const w = await loadDialog(windowsHost, [])
    expect(w.vm.emptyText).toContain('暂无')
    w.vm.workerId = ''
    expect(w.vm.emptyText).toContain('请先选择')
  })
})
