import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { createStore } from 'vuex'

// mock 接口层：断言凭据申请与命令下发的参数
const createNcCredential = vi.fn()
const runCommand = vi.fn()
const listWorkers = vi.fn()

vi.mock('@/api/nc', () => ({
  createNcCredential: (...a) => createNcCredential(...a)
}))

vi.mock('@/api/hosts', () => ({
  runCommand: (...a) => runCommand(...a)
}))

vi.mock('@/api/workers', () => ({
  listWorkers: (...a) => listWorkers(...a)
}))

import NcReverseDialog from '../NcReverseDialog.vue'

const ncNodes = [
  { id: 'nc-a', name: 'nc-a', kind: 'nc', online: true, shellPorts: [4444, 5555] },
  { id: 'nc-b', name: 'nc-b', kind: 'nc', online: true, shellPorts: [4444] }
]

function makeStore() {
  return createStore({
    state: { mobile: false, tablet: false, user: { name: 'admin', permissions: [] }, workers: ncNodes },
    getters: {
      hasPerm: () => () => true
    }
  })
}

function mountDialog() {
  return mount(NcReverseDialog, {
    props: { hostId: 'host-1' },
    global: {
      plugins: [makeStore()],
      mocks: { $message: vi.fn() }
    }
  })
}

describe('NcReverseDialog', () => {
  beforeEach(() => {
    createNcCredential.mockReset()
    runCommand.mockReset()
    listWorkers.mockReset()
    listWorkers.mockResolvedValue(ncNodes)
    createNcCredential.mockResolvedValue({
      worker: 'nc-a',
      listenPort: 4444,
      host: '1.2.3.4',
      credential: 'ab'.repeat(16),
      expires: Math.floor(Date.now() / 1000) + 600,
      command: `printf 'XVB1 ${'ab'.repeat(16)}\\n'; nc 1.2.3.4:4444`,
      message: '接入凭据已铸发'
    })
    runCommand.mockResolvedValue({ code: 200, message: '任务已下达' })
  })

  it('申请凭据时带上节点、端口与受害端系统', async () => {
    const wrapper = mountDialog()
    await wrapper.vm.onOpen()
    await wrapper.vm.apply()

    expect(createNcCredential).toHaveBeenCalledTimes(1)
    const params = createNcCredential.mock.calls[0][0]
    expect(params.worker).toBe('nc-a')
    expect(params.listenPort).toBe(4444)
    expect(params.os).toBe('linux')
    expect(params.subject).toBe('host-1')
  })

  it('下发命令走 0xA1 命令接口', async () => {
    const wrapper = mountDialog()
    await wrapper.vm.onOpen()
    await wrapper.vm.apply()
    await wrapper.vm.dispatch()

    expect(runCommand).toHaveBeenCalledTimes(1)
    expect(runCommand).toHaveBeenCalledWith('host-1', expect.stringContaining('XVB1'))
  })

  it('旧节点不支持时展示提示且不生成命令', async () => {
    createNcCredential.mockResolvedValue({
      worker: 'nc-a',
      listenPort: 4444,
      host: '',
      credential: '',
      expires: 0,
      command: '',
      message: '该节点未升级、不支持接入鉴权，请升级 nc 节点后重试'
    })
    const wrapper = mountDialog()
    await wrapper.vm.onOpen()
    await wrapper.vm.apply()

    expect(wrapper.vm.result.command).toBe('')
    // 没有命令就不该有下发按钮可点。
    await wrapper.vm.dispatch()
    expect(runCommand).not.toHaveBeenCalled()
  })

  it('Windows 受害端请求 windows 形态的命令', async () => {
    const wrapper = mountDialog()
    await wrapper.vm.onOpen()
    wrapper.vm.osType = 'windows'
    await wrapper.vm.apply()

    const params = createNcCredential.mock.calls[0][0]
    expect(params.os).toBe('windows')
  })

  it('节点上报的反弹端口被用于选择端口', async () => {
    const wrapper = mountDialog()
    await wrapper.vm.onOpen()
    expect(wrapper.vm.shellPorts).toEqual([4444, 5555])
    expect(wrapper.vm.listenPort).toBe(4444)
  })
})
