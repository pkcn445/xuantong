import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { createStore } from 'vuex'

// mock 接口层：断言凭据本的读取、保存与删除调用
const listSync = vi.fn()
const listFiles = vi.fn()
const listPlugins = vi.fn()
const listPluginCategories = vi.fn()
const listTrojans = vi.fn()
const listCredentials = vi.fn()
const getCredentialSecret = vi.fn()
const saveCredential = vi.fn()
const deleteCredential = vi.fn()
const listCurlKeys = vi.fn()
const deleteSync = vi.fn()
const deleteFile = vi.fn()
const deletePlugin = vi.fn()
const deleteTrojan = vi.fn()

vi.mock('@/api/files', () => ({
  listSync: (...a) => listSync(...a),
  listFiles: (...a) => listFiles(...a),
  listPlugins: (...a) => listPlugins(...a),
  listPluginCategories: (...a) => listPluginCategories(...a),
  listTrojans: (...a) => listTrojans(...a),
  deleteSync: (...a) => deleteSync(...a),
  deleteFile: (...a) => deleteFile(...a),
  deletePlugin: (...a) => deletePlugin(...a),
  deleteTrojan: (...a) => deleteTrojan(...a),
  download: vi.fn(),
  uploadPlugin: vi.fn(),
  uploadStoredFile: vi.fn(),
  createCurlKey: vi.fn(),
  listCurlKeys: (...a) => listCurlKeys(...a),
  revokeCurlKey: vi.fn(),
  listCredentials: (...a) => listCredentials(...a),
  getCredentialSecret: (...a) => getCredentialSecret(...a),
  saveCredential: (...a) => saveCredential(...a),
  deleteCredential: (...a) => deleteCredential(...a)
}))

import FileManage from '../index.vue'

const fileNode = {
  id: 'file-a',
  name: 'file-a',
  kind: 'file',
  online: true,
  spec: 'file/v1',
  buckets: []
}

function makeStore(permissions = ['host:danger']) {
  return createStore({
    state: {
      mobile: false,
      tablet: false,
      user: { name: 'admin', permissions },
      workers: [fileNode]
    },
    getters: {
      hasPerm: (s) => (key) => !key || s.user.permissions.includes(key),
      workerById: (s) => (id) => s.workers.find((w) => w.id === id) || null,
      fileNodes: (s) => s.workers.filter((w) => w.kind === 'file')
    },
    actions: {
      ensureWorkers: (ctx) => ctx.state.workers
    }
  })
}

async function mountPage(permissions = ['host:danger']) {
  const wrapper = mount(FileManage, {
    global: {
      plugins: [makeStore(permissions)],
      mocks: {
        $message: vi.fn(),
        $confirm: vi.fn(() => Promise.resolve()),
        $route: { query: {} }
      }
    }
  })
  await wrapper.vm.$nextTick()
  wrapper.vm.workerId = 'file-a'
  await wrapper.vm.loadCredentials()
  await wrapper.vm.$nextTick()
  return wrapper
}

// openCred 切到凭据本页签并等待表格渲染（该页签是懒加载的）。
async function openCred(wrapper) {
  wrapper.vm.activeTab = 'cred'
  await wrapper.vm.$nextTick()
  await new Promise((resolve) => setTimeout(resolve, 0))
  await wrapper.vm.$nextTick()
}

const credRow = {
  id: 'c1',
  username: 'dom\\ops',
  kind: 'pw',
  remark: '域管',
  created_by: 'admin',
  use_count: 2,
  last_used_at: 1760000000
}

describe('文件管理页的凭据本', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    listSync.mockResolvedValue([])
    listFiles.mockResolvedValue([])
    listPlugins.mockResolvedValue([])
    listPluginCategories.mockResolvedValue([])
    listTrojans.mockResolvedValue([])
    listCurlKeys.mockResolvedValue([])
    listCredentials.mockResolvedValue([credRow])
  })

  it('列出凭据元数据且不含明文', async () => {
    const w = await mountPage()
    expect(listCredentials).toHaveBeenCalledWith('file-a')
    expect(w.vm.credentials).toHaveLength(1)
    expect(w.vm.credentials[0].username).toBe('dom\\ops')
    // 明文列不存在：凭据材料只以密文落节点，列表不携带。
    expect(Object.keys(w.vm.credentials[0])).not.toContain('secret')
  })

  it('凭据本独立成页签，不提供下载与批量下载入口', async () => {
    const w = await mountPage()
    await openCred(w)
    const pane = w.find('#pane-cred')
    expect(pane.find('table').exists()).toBe(true)
    expect(pane.html()).not.toContain('批量下载')
  })

  it('页面按「文件对象 / curl 上传凭证 / 凭据本」三个页签分区', async () => {
    const w = await mountPage()
    const labels = w.findAll('.el-tabs__item').map((t) => t.text())
    expect(labels).toEqual(['文件对象', 'curl 上传凭证', '凭据本'])
    // 文件管理节点在页头工具条：三个页签共用同一份选择。
    expect(w.find('.page-head .node-select').exists()).toBe(true)
  })

  it('对象分区的切换项里没有凭据本（凭据本是独立页签）', async () => {
    const w = await mountPage()
    const buckets = w.findAll('.el-radio-button').map((b) => b.text())
    expect(buckets).toEqual(['回传文件', '文件存储', '插件', '后门产物'])
  })

  it('提交后清空输入框的明文', async () => {
    const w = await mountPage()
    saveCredential.mockResolvedValue({ data: { id: 'c2' } })
    w.vm.credForm = { id: '', username: 'dom\\ops', kind: 'pw', secret: 's3cret', remark: '' }
    await w.vm.submitCredential()
    expect(saveCredential).toHaveBeenCalledWith({
      fileworker: 'file-a', id: '', username: 'dom\\ops', kind: 'pw', secret: 's3cret', remark: ''
    })
    expect(w.vm.credForm.secret).toBe('')
  })

  it('sshkey 类型切换为多行私钥输入', async () => {
    const w = await mountPage()
    w.vm.openCredentialDialog()
    await w.vm.$nextTick()
    // 私钥形态用多行文本域承载（PEM 换行不能被压成一行）。
    w.vm.credForm.kind = 'sshkey'
    await w.vm.$nextTick()
    expect(w.vm.credForm.kind).toBe('sshkey')
    // 弹窗内容 teleport 到 body，从文档里找多行输入框。
    const areas = document.body.querySelectorAll('textarea')
    expect(areas.length).toBeGreaterThan(0)
    w.vm.credDialog = false
    await w.vm.$nextTick()
  })

  it('缺少危险操作档时不提供新增入口', async () => {
    const w = await mountPage(['file:view'])
    expect(w.vm.canCredOp).toBe(false)
    expect(w.vm.canCredDanger).toBe(false)
  })

  it('删除走凭据 id', async () => {
    const w = await mountPage()
    deleteCredential.mockResolvedValue({})
    await w.vm.removeCredential(credRow)
    expect(deleteCredential).toHaveBeenCalledWith('c1', 'file-a')
  })

  it('凭据本页签不展示文件名列', async () => {
    const w = await mountPage()
    await openCred(w)
    const headers = w.findAll('#pane-cred th').map((th) => th.text())
    expect(headers).not.toContain('文件名')
    expect(headers).toContain('凭据材料')
  })

  it('按需取回明文并渲染，再次点击隐藏', async () => {
    getCredentialSecret.mockResolvedValue({ id: 'c1', username: 'dom\\ops', kind: 'pw', secret: 's3cret' })
    const w = await mountPage()
    await openCred(w)
    await w.vm.toggleCredentialSecret(credRow)
    expect(getCredentialSecret).toHaveBeenCalledWith('file-a', 'c1')
    expect(w.vm.credSecrets.c1).toBe('s3cret')
    await w.vm.$nextTick()
    expect(w.html()).toContain('s3cret')
    // 再点一次收起明文。
    await w.vm.toggleCredentialSecret(credRow)
    expect(w.vm.credSecrets.c1).toBeUndefined()
  })

  it('重新加载列表即清空已取回的明文', async () => {
    getCredentialSecret.mockResolvedValue({ id: 'c1', secret: 's3cret' })
    const w = await mountPage()
    await w.vm.toggleCredentialSecret(credRow)
    expect(w.vm.credSecrets.c1).toBe('s3cret')
    await w.vm.loadCredentials()
    expect(w.vm.credSecrets).toEqual({})
  })
})

describe('文件管理页的插件分类', () => {
  const pluginRows = [
    {
      id: 'p1', kind: 'plugin', name: 'dump', filename: 'dump.zip', filetype: 'bof',
      category: 'credential_access', categoryLabel: '凭据获取', isBof: true, isElf: false, isPe: false,
      arch: 'x64', entry: 'go', argCount: 0, version: '1.0', timeText: '-'
    },
    {
      id: 'p2', kind: 'plugin', name: 'socks', filename: 'socks.zip', filetype: 'bof',
      category: 'proxy', categoryLabel: '代理', isBof: true, isElf: false, isPe: false,
      arch: 'x64', entry: 'go', argCount: 0, version: '1.0', timeText: '-'
    }
  ]

  beforeEach(() => {
    vi.clearAllMocks()
    listSync.mockResolvedValue([])
    listFiles.mockResolvedValue([])
    listPluginCategories.mockResolvedValue([])
    listTrojans.mockResolvedValue([])
    listCredentials.mockResolvedValue([])
    listPlugins.mockResolvedValue(pluginRows)
  })

  it('插件分区展示分类列并可按分类筛选', async () => {
    const w = await mountPage()
    w.vm.bucket = 'plugin'
    await w.vm.loadCurrent()
    await w.vm.$nextTick()
    expect(w.vm.filtered).toHaveLength(2)
    const headers = w.findAll('#pane-objects th').map((th) => th.text())
    expect(headers).toContain('分类')

    w.vm.pluginCategory = 'credential_access'
    await w.vm.$nextTick()
    expect(w.vm.filtered.map((p) => p.id)).toEqual(['p1'])
    expect(w.vm.pluginCategoryCount('credential_access')).toBe(1)
    expect(w.vm.pluginCategoryCount('proxy')).toBe(1)
    // 分类中文名优先用后端回带的 label。
    expect(w.vm.pluginCategoryLabelOf(pluginRows[0])).toBe('凭据获取')
  })

  it('分类筛选与关键字过滤叠加', async () => {
    const w = await mountPage()
    w.vm.bucket = 'plugin'
    await w.vm.loadCurrent()
    w.vm.pluginCategory = 'proxy'
    w.vm.keyword = 'socks'
    await w.vm.$nextTick()
    expect(w.vm.filtered.map((p) => p.id)).toEqual(['p2'])
    w.vm.keyword = 'dump'
    await w.vm.$nextTick()
    expect(w.vm.filtered).toHaveLength(0)
  })

  it('切换文件节点时分类筛选回到全部', async () => {
    const w = await mountPage()
    w.vm.pluginCategory = 'proxy'
    w.vm.onWorkerChange()
    expect(w.vm.pluginCategory).toBe('all')
  })
})

describe('文件管理页的对象列表分页与切节点竞态', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    listSync.mockResolvedValue([])
    listFiles.mockResolvedValue([])
    listPlugins.mockResolvedValue([])
    listPluginCategories.mockResolvedValue([])
    listTrojans.mockResolvedValue([])
    listCurlKeys.mockResolvedValue([])
    listCredentials.mockResolvedValue([])
  })

  it('对象列表按每页条数分页，切分区回到第一页', async () => {
    const rows = Array.from({ length: 120 }, (_, i) => ({ id: `s${i}`, name: `f${i}.txt`, size: 1 }))
    listSync.mockResolvedValue(rows)
    const w = await mountPage()
    w.vm.bucket = 'sync'
    await w.vm.loadCurrent()
    await w.vm.$nextTick()

    expect(w.vm.filtered).toHaveLength(120)
    expect(w.vm.paged).toHaveLength(50)
    w.vm.page = 3
    await w.vm.$nextTick()
    expect(w.vm.paged).toHaveLength(20)

    // 切分区回到第一页，避免停在新分区的空页
    w.vm.onBucketChange()
    await w.vm.$nextTick()
    expect(w.vm.page).toBe(1)
    await w.vm.loadCurrent()
    expect(w.vm.paged).toHaveLength(50)
  })

  it('切节点时旧请求的响应不覆盖新节点的列表', async () => {
    const w = await mountPage()
    let resolveOld
    listSync.mockImplementationOnce(() => new Promise((resolve) => { resolveOld = resolve }))
    listSync.mockResolvedValueOnce([{ id: 'n2', name: 'new.txt' }])

    w.vm.workerId = 'file-a'
    const oldLoad = w.vm.loadCurrent()
    w.vm.workerId = 'file-b'
    await w.vm.loadCurrent()
    resolveOld([{ id: 'n1', name: 'old.txt' }])
    await oldLoad

    expect(w.vm.syncList.map((f) => f.name)).toEqual(['new.txt'])
  })
})

describe('文件管理页的对象批量删除', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    listSync.mockResolvedValue([])
    listFiles.mockResolvedValue([])
    listPlugins.mockResolvedValue([])
    listPluginCategories.mockResolvedValue([])
    listTrojans.mockResolvedValue([])
    listCurlKeys.mockResolvedValue([])
    listCredentials.mockResolvedValue([])
    deleteSync.mockResolvedValue({})
    deleteFile.mockResolvedValue({})
    deletePlugin.mockResolvedValue({})
    deleteTrojan.mockResolvedValue({})
  })

  it('四个文件分区都提供批量删除按钮', async () => {
    const w = await mountPage(['file:danger'])
    for (const bucket of ['sync', 'file', 'plugin', 'trojan']) {
      w.vm.bucket = bucket
      await w.vm.$nextTick()
      const button = w.findAll('.bar-row button').find((b) => b.text().includes('批量删除'))
      expect(button, `分区 ${bucket} 缺少批量删除按钮`).toBeTruthy()
      expect(button.attributes('disabled')).toBeDefined()
    }
  })

  it.each([
    ['sync', () => deleteSync],
    ['file', () => deleteFile],
    ['plugin', () => deletePlugin],
    ['trojan', () => deleteTrojan]
  ])('分区 %s 批量删除调用对应接口', async (bucket, getDelete) => {
    const w = await mountPage(['file:danger'])
    w.vm.bucket = bucket
    await w.vm.loadCurrent()
    const rows = [
      { id: `${bucket}-1`, name: 'a.bin' },
      { id: `${bucket}-2`, name: 'b.bin' }
    ]
    w.vm.selection = rows

    await w.vm.batchRemove()

    expect(w.vm.$confirm).toHaveBeenCalled()
    const del = getDelete()
    expect(del).toHaveBeenCalledTimes(2)
    expect(del).toHaveBeenNthCalledWith(1, `${bucket}-1`, 'file-a')
    expect(del).toHaveBeenNthCalledWith(2, `${bucket}-2`, 'file-a')
    expect(w.vm.$message).toHaveBeenCalledWith(expect.objectContaining({
      message: '已批量删除 2 项',
      type: 'success'
    }))
    expect(w.vm.selection).toEqual([])
  })

  it('单项删除失败不中断其余项并汇总失败数', async () => {
    deleteSync.mockRejectedValueOnce(new Error('boom'))
    const w = await mountPage(['file:danger'])
    w.vm.bucket = 'sync'
    await w.vm.loadCurrent()
    w.vm.selection = [
      { id: 's1', name: 'a.bin' },
      { id: 's2', name: 'b.bin' }
    ]

    await w.vm.batchRemove()

    expect(deleteSync).toHaveBeenCalledTimes(2)
    expect(w.vm.$message).toHaveBeenCalledWith(expect.objectContaining({
      message: '已删除 1 项，1 项失败',
      type: 'warning'
    }))
    expect(w.vm.batchDeleting).toBe(false)
  })

  it('取消确认不执行删除', async () => {
    const w = await mountPage(['file:danger'])
    w.vm.selection = [{ id: 's1', name: 'a.bin' }]
    w.vm.$confirm = vi.fn(() => Promise.reject(new Error('cancel')))

    await w.vm.batchRemove()

    expect(deleteSync).not.toHaveBeenCalled()
    expect(w.vm.selection).toHaveLength(1)
  })

  it('缺少 file:danger 时不允许批量删除', async () => {
    const w = await mountPage(['file:view'])
    w.vm.selection = [{ id: 's1', name: 'a.bin' }]

    await w.vm.batchRemove()

    expect(w.vm.$confirm).not.toHaveBeenCalled()
    expect(deleteSync).not.toHaveBeenCalled()
    expect(w.vm.$message).toHaveBeenCalledWith(expect.objectContaining({
      message: '没有删除文件的权限',
      type: 'warning'
    }))
  })
})

describe('文件管理页的凭据批量删除', () => {
  const rows = [
    { id: 'c1', username: 'dom\\ops', kind: 'pw', remark: '域管' },
    { id: 'c2', username: 'root', kind: 'pw', remark: '' }
  ]

  beforeEach(() => {
    vi.clearAllMocks()
    listSync.mockResolvedValue([])
    listFiles.mockResolvedValue([])
    listPlugins.mockResolvedValue([])
    listPluginCategories.mockResolvedValue([])
    listTrojans.mockResolvedValue([])
    listCurlKeys.mockResolvedValue([])
    listCredentials.mockResolvedValue(rows)
    deleteCredential.mockResolvedValue({})
  })

  it('凭据本提供批量删除按钮，随 host:danger 与勾选状态启用', async () => {
    const readonly = await mountPage(['host:view'])
    await openCred(readonly)
    const roBtn = readonly.findAll('#pane-cred button').find((b) => b.text().includes('批量删除'))
    expect(roBtn, '凭据本缺少批量删除按钮').toBeTruthy()
    readonly.vm.credSelection = rows
    await readonly.vm.$nextTick()
    expect(roBtn.attributes('disabled')).toBeDefined()

    const w = await mountPage(['host:danger'])
    await openCred(w)
    const btn = w.findAll('#pane-cred button').find((b) => b.text().includes('批量删除'))
    expect(btn.attributes('disabled')).toBeDefined()
    w.vm.credSelection = rows
    await w.vm.$nextTick()
    expect(btn.attributes('disabled')).toBeUndefined()
    expect(btn.text()).toContain('批量删除(2)')
  })

  it('批量删除凭据逐条调用删除接口并汇总', async () => {
    const w = await mountPage(['host:danger'])
    await openCred(w)
    w.vm.credSelection = rows

    await w.vm.batchRemoveCredentials()

    expect(w.vm.$confirm).toHaveBeenCalled()
    expect(deleteCredential).toHaveBeenCalledTimes(2)
    expect(deleteCredential).toHaveBeenNthCalledWith(1, 'c1', 'file-a')
    expect(deleteCredential).toHaveBeenNthCalledWith(2, 'c2', 'file-a')
    expect(w.vm.$message).toHaveBeenCalledWith(expect.objectContaining({
      message: '已批量删除 2 条',
      type: 'success'
    }))
    expect(w.vm.credSelection).toEqual([])
  })

  it('凭据单项失败不中断其余项并汇总失败数', async () => {
    deleteCredential.mockRejectedValueOnce(new Error('boom'))
    const w = await mountPage(['host:danger'])
    await openCred(w)
    w.vm.credSelection = rows

    await w.vm.batchRemoveCredentials()

    expect(deleteCredential).toHaveBeenCalledTimes(2)
    expect(w.vm.$message).toHaveBeenCalledWith(expect.objectContaining({
      message: '已删除 1 条，1 条失败',
      type: 'warning'
    }))
    expect(w.vm.credBatchDeleting).toBe(false)
  })

  it('取消确认不删除凭据', async () => {
    const w = await mountPage(['host:danger'])
    await openCred(w)
    w.vm.credSelection = rows
    w.vm.$confirm = vi.fn(() => Promise.reject(new Error('cancel')))

    await w.vm.batchRemoveCredentials()

    expect(deleteCredential).not.toHaveBeenCalled()
    expect(w.vm.credSelection).toHaveLength(2)
  })

  it('缺少 host:danger 时不允许批量删除凭据', async () => {
    const w = await mountPage(['host:view'])
    await openCred(w)
    w.vm.credSelection = rows

    await w.vm.batchRemoveCredentials()

    expect(w.vm.$confirm).not.toHaveBeenCalled()
    expect(deleteCredential).not.toHaveBeenCalled()
    expect(w.vm.$message).toHaveBeenCalledWith(expect.objectContaining({
      message: '没有删除凭据的权限',
      type: 'warning'
    }))
  })

  it('过滤或刷新后清空凭据勾选', async () => {
    const w = await mountPage(['host:danger'])
    await openCred(w)
    w.vm.credSelection = rows
    w.vm.credKeyword = 'ops'
    await w.vm.$nextTick()
    expect(w.vm.credSelection).toEqual([])

    w.vm.credSelection = rows
    await w.vm.loadCredentials()
    expect(w.vm.credSelection).toEqual([])
  })
})
