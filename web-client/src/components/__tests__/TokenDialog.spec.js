import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'

const tokenTask = vi.fn()

vi.mock('@/api/lateral', () => ({
  tokenTask: (...a) => tokenTask(...a)
}))

import TokenDialog from '../TokenDialog.vue'

const capable = { id: 'host-1', online: true, osType: 'windows', caps: 'token_ops_v1' }
const incapable = { id: 'host-2', online: true, osType: 'linux', caps: 'token_ops_v1' }
const noCap = { id: 'host-3', online: true, osType: 'windows', caps: '' }

function mountDialog(host) {
  return mount(TokenDialog, {
    props: { host },
    global: { mocks: { $message: vi.fn() } }
  })
}

describe('TokenDialog', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    tokenTask.mockResolvedValue({ message: '任务已下发' })
  })

  it('仅 Windows 且含 token_ops_v1 的在线主机可用', () => {
    expect(mountDialog(capable).vm.canToken).toBe(true)
    expect(mountDialog(incapable).vm.canToken).toBe(false)
    expect(mountDialog(noCap).vm.canToken).toBe(false)
  })

  it('steal 携带 PID、make 携带掩码口令', async () => {
    const w = mountDialog(capable)
    w.vm.open()
    w.vm.form.pid = 4321
    await w.vm.steal()
    expect(tokenTask).toHaveBeenCalledWith('steal', { id: 'host-1', pid: 4321 })

    w.vm.form.username = 'DOM\\ops'
    w.vm.form.password = 'pw'
    w.vm.form.logon_type = 'netonly'
    await w.vm.make()
    expect(tokenTask).toHaveBeenLastCalledWith('make', {
      id: 'host-1', username: 'DOM\\ops', password: 'pw', logon_type: 'netonly'
    })
    expect(w.vm.form.password).toBe('')
  })

  it('缺 PID 或缺凭据时拒绝提交', async () => {
    const w = mountDialog(capable)
    w.vm.open()
    w.vm.form.pid = 0
    await w.vm.steal()
    expect(tokenTask).not.toHaveBeenCalled()
    w.vm.form.username = ''
    await w.vm.make()
    expect(tokenTask).not.toHaveBeenCalled()
  })
})
