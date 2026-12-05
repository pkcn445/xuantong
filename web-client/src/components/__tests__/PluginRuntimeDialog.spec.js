import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { createStore } from 'vuex'

const listHostPlugins = vi.fn()
const killHostPlugin = vi.fn()
vi.mock('@/api/hosts', () => ({
  getTaskLog: vi.fn(() => Promise.resolve([])),
  listHostPlugins: (...a) => listHostPlugins(...a),
  killHostPlugin: (...a) => killHostPlugin(...a)
}))

import PluginRuntimeDialog from '../PluginRuntimeDialog.vue'

function makeStore(permissions = []) {
  return createStore({
    state: { mobile: false, tablet: false, user: { name: 'admin', permissions } },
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
  caps: 'plugin_ctl_v1,proc_kill_v1',
  sleepSeconds: 10
}

function mountDialog(host, permissions) {
  return mount(PluginRuntimeDialog, {
    props: { host },
    global: {
      plugins: [makeStore(permissions)],
      mocks: { $message: vi.fn(), $confirm: vi.fn(() => Promise.resolve()) }
    }
  })
}

describe('PluginRuntimeDialog', () => {
  beforeEach(() => {
    listHostPlugins.mockReset().mockResolvedValue({ code: 200, task_id: 't-1' })
    killHostPlugin.mockReset().mockResolvedValue({ code: 200, message: '已受理' })
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('具备 plugin_ctl_v1 时管理员可查询与终止', () => {
    const wrapper = mountDialog(baseHost, ['host:view', 'host:danger'])
    expect(wrapper.vm.hasCtlCap).toBe(true)
    expect(wrapper.vm.canQuery).toBe(true)
    expect(wrapper.vm.canKill).toBe(true)
    expect(wrapper.vm.gateText).toBe('')
  })

  it('旧后门缺少 plugin_ctl_v1 时禁用并提示重编译', () => {
    const wrapper = mountDialog({ ...baseHost, caps: 'proc_kill_v1' }, ['host:view', 'host:danger'])
    expect(wrapper.vm.canQuery).toBe(false)
    expect(wrapper.vm.gateText).toContain('plugin_ctl_v1')
  })

  it('离线主机禁用查询', () => {
    const wrapper = mountDialog({ ...baseHost, online: false }, ['host:view', 'host:danger'])
    expect(wrapper.vm.canQuery).toBe(false)
    expect(wrapper.vm.gateText).toContain('离线')
  })

  it('无 host:danger 时不渲染终止入口', () => {
    const wrapper = mountDialog(baseHost, ['host:view'])
    expect(wrapper.vm.canQuery).toBe(true)
    expect(wrapper.vm.canKill).toBe(false)
  })

  it('解析 0xAB list 的 JSON 结果', () => {
    const wrapper = mountDialog(baseHost, ['host:view'])
    wrapper.vm.applyResult(
      JSON.stringify({
        running: [
          { id: 1, kind: 'bof', entry: 'go', started_at: 1730000000, phase: 'async', output_bytes: 2048 },
          { id: 2, kind: 'elf', entry: 'sh', started_at: 1730000100, phase: 'running', output_bytes: 12, pid: 4242 }
        ]
      })
    )
    expect(wrapper.vm.rows).toHaveLength(2)
    expect(wrapper.vm.rows[0]).toMatchObject({ id: 1, kind: 'bof', phase: 'async', outputBytes: 2048 })
    expect(wrapper.vm.rows[1]).toMatchObject({ id: 2, kind: 'elf', entry: 'sh', pid: 4242 })
    expect(wrapper.vm.loadedOnce).toBe(true)
  })

  it('无法解析的结果给出可读错误而不是假造空列表', () => {
    const wrapper = mountDialog(baseHost, ['host:view'])
    wrapper.vm.applyResult('not-json')
    expect(wrapper.vm.rows).toHaveLength(0)
    expect(wrapper.vm.errorText).toContain('无法解析')
    expect(wrapper.vm.loadedOnce).toBe(false)
  })

  it('终止携带插件编号并提示结果看任务日志', async () => {
    vi.useFakeTimers()
    const wrapper = mountDialog(baseHost, ['host:view', 'host:danger'])
    await wrapper.vm.kill({ id: 3, kind: 'bof', entry: 'go' })
    expect(wrapper.vm.$confirm).toHaveBeenCalled()
    expect(killHostPlugin).toHaveBeenCalledWith('host-1', 3)
    expect(wrapper.vm.$message).toHaveBeenCalledWith(
      expect.objectContaining({ message: expect.stringContaining('任务日志') })
    )
    vi.clearAllTimers()
  })
})
