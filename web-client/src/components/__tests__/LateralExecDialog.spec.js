import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { createStore } from 'vuex'

// mock 接口层：断言一键投递与凭据本的调用参数
const listLateralLinks = vi.fn()
const createLateralLink = vi.fn()
const execLateralLink = vi.fn()
const listCredentials = vi.fn()
const saveCredential = vi.fn()
const deleteCredential = vi.fn()
const listWorkers = vi.fn()

vi.mock('@/api/lateral', () => ({
  listLateralLinks: (...a) => listLateralLinks(...a),
  createLateralLink: (...a) => createLateralLink(...a),
  startLateralLink: vi.fn(),
  closeLateralLink: vi.fn(),
  removeLateralLink: vi.fn(),
  execLateralLink: (...a) => execLateralLink(...a)
}))

// 凭据本已迁至文件管理节点：接口在 @/api/files，数据源是文件节点。
vi.mock('@/api/files', () => ({
  listCredentials: (...a) => listCredentials(...a),
  saveCredential: (...a) => saveCredential(...a),
  deleteCredential: (...a) => deleteCredential(...a)
}))

vi.mock('@/api/workers', () => ({
  listWorkers: (...a) => listWorkers(...a)
}))

import LateralDialog from '../LateralDialog.vue'

function makeStore() {
  return createStore({
    state: { mobile: false, tablet: false, user: { name: 'admin', permissions: [] } },
    getters: { hasPerm: () => () => true }
  })
}

const linuxParent = {
  id: 'edge-1',
  online: true,
  osType: 'linux',
  cpu: 'amd64',
  caps: 'lateral_parent_v1,lateral_tcp_v1,lateral_exec_ssh_v1'
}

const windowsParent = {
  id: 'edge-2',
  online: true,
  osType: 'windows',
  cpu: 'amd64',
  caps: 'lateral_parent_v1,lateral_smb_v1,lateral_exec_psexec_v1,token_ops_v1'
}

function mountDialog(host) {
  return mount(LateralDialog, {
    props: { host },
    global: { plugins: [makeStore()], mocks: { $message: vi.fn() } }
  })
}

describe('LateralDialog 投递与凭据本', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    listLateralLinks.mockResolvedValue([])
    listWorkers.mockResolvedValue([{ name: 'node-a', features: ['lateral_v1'] }])
    listCredentials.mockResolvedValue([])
  })

  it('投递方式按平台与 caps 过滤：Linux 父级只有 ssh，Windows 父级只有 psexec', async () => {
    const linux = mountDialog(linuxParent)
    await linux.vm.open()
    expect(linux.vm.canSSH).toBe(true)
    expect(linux.vm.canPsexec).toBe(false)
    const win = mountDialog(windowsParent)
    await win.vm.open()
    expect(win.vm.canPsexec).toBe(true)
    expect(win.vm.canSSH).toBe(false)
    expect(win.vm.canToken).toBe(true)
  })

  it('ssh 投递自动锁定 tcp/linux 并携带凭据段', async () => {
    const w = mountDialog(linuxParent)
    await w.vm.open()
    w.vm.form.technique = 'ssh'
    w.vm.form.target_host = '10.0.0.9'
    w.vm.form.cred_kind = 'pw'
    w.vm.form.cred_username = 'ops'
    w.vm.form.cred_password = 'secret'
    execLateralLink.mockResolvedValue({ message: '已受理', data: { link_id: 'l1' } })
    await w.vm.submitExec()
    expect(execLateralLink).toHaveBeenCalledTimes(1)
    const payload = execLateralLink.mock.calls[0][0]
    expect(payload.technique).toBe('ssh')
    expect(payload.transport).toBe('tcp')
    expect(payload.os).toBe('linux')
    expect(payload.credential).toMatchObject({ kind: 'pw', username: 'ops', password: 'secret' })
    expect(payload.auto_start).toBe(true)
  })

  it('缺内联凭据且未选凭据本时拒绝提交', async () => {
    const w = mountDialog(linuxParent)
    await w.vm.open()
    w.vm.form.technique = 'ssh'
    w.vm.form.cred_kind = 'pw'
    w.vm.form.cred_username = ''
    await w.vm.submitExec()
    expect(execLateralLink).not.toHaveBeenCalled()
  })

  it('凭据本：向文件节点读取、保存不回显、删除走 id', async () => {
    const w = mountDialog(linuxParent)
    await w.vm.open()
    w.vm.credWorker = 'file-a'
    await w.vm.loadCreds()
    expect(listCredentials).toHaveBeenCalledWith('file-a')
    w.vm.credForm = { username: 'DOM\\ops', secret: 'pw1', remark: 'r1' }
    saveCredential.mockResolvedValue({ message: 'ok', data: { id: 'c1' } })
    await w.vm.addCred()
    expect(saveCredential).toHaveBeenCalledWith({
      fileworker: 'file-a', username: 'DOM\\ops', secret: 'pw1', remark: 'r1'
    })
    deleteCredential.mockResolvedValue({ message: 'ok' })
    await w.vm.delCred({ id: 'c1' })
    expect(deleteCredential).toHaveBeenCalledWith('c1', 'file-a')
  })

  it('文件节点未声明 cred_store_v1 时提示降级', async () => {
    listWorkers.mockResolvedValue([{ name: 'old-file', features: [] }])
    const w = mountDialog(linuxParent)
    await w.vm.open()
    w.vm.credWorker = 'old-file'
    expect(w.vm.credSupported).toBe(false)
  })

  it('非口令凭据不进可选下拉（v1 投递只吃口令）', async () => {
    listCredentials.mockResolvedValue([
      { id: 'c1', username: 'ops', kind: 'pw' },
      { id: 'c2', username: 'ops', kind: 'hash' }
    ])
    const w = mountDialog(linuxParent)
    await w.vm.open()
    w.vm.credWorker = 'file-a'
    await w.vm.loadCreds()
    expect(w.vm.credOptions.map((c) => c.id)).toEqual(['c1'])
  })
})
