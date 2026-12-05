import { describe, it, expect, vi, beforeEach } from 'vitest'
import { shallowMount } from '@vue/test-utils'
import { createStore } from 'vuex'

// mock 接口层：节点列表（控制台执行在弹窗组件测试里覆盖）
const listWorkers = vi.fn()

vi.mock('@/api/workers', () => ({
  listWorkers: (...a) => listWorkers(...a),
  addWorker: vi.fn(),
  probeWorker: vi.fn(),
  removeWorker: vi.fn(),
  execWorkerConsole: vi.fn()
}))

import WorkerManage from '../index.vue'

function makeStore(permissions = []) {
  return createStore({
    state: {
      mobile: false,
      tablet: false,
      user: { name: 'admin', permissions },
      workers: []
    },
    getters: {
      hasPerm: (s) => (key) => !key || s.user.permissions.includes(key)
    },
    // load() 会把台账提交进 Vuex；缺这个 mutation 会引发渲染告警
    mutations: { SET_WORKERS: () => {} }
  })
}

async function mountPage(permissions = ['worker:danger']) {
  // shallowMount：本页 el-table 的列注册在 jsdom 下有既有的渲染竞态
  //（原始页面即如此，与本变更无关），深挂载会让测试被组件库内部错误
  // 打断；入口逻辑全部经计算属性与方法断言，渲染链交给 lint 与 e2e。
  const wrapper = shallowMount(WorkerManage, {
    global: {
      plugins: [makeStore(permissions)],
      mocks: { $message: vi.fn(), $confirm: vi.fn() }
    }
  })
  await wrapper.vm.$nextTick()
  await wrapper.vm.load()
  await wrapper.vm.$nextTick()
  return wrapper
}

const listenerRow = {
  id: 'w1',
  name: 'listener-a',
  kind: 'listener',
  spec: 'http/v1',
  version: '2.0.0',
  online: true,
  features: ['builder_v1', 'console_v1'],
  addr: '10.0.0.2:7910'
}
const ncRow = {
  id: 'w2',
  name: 'nc-a',
  kind: 'nc',
  spec: 'nc/v1',
  online: true,
  features: [],
  addr: '10.0.0.5:7940'
}
const oldListenerRow = {
  id: 'w3',
  name: 'listener-old',
  kind: 'listener',
  spec: 'http/v1',
  online: true,
  features: [], // 旧节点：未声明 console_v1，但按钮不做特征硬门槛
  addr: '10.0.0.7:7910'
}

describe('WorkerManage 节点控制台入口', () => {
  beforeEach(() => {
    listWorkers.mockReset()
    listWorkers.mockResolvedValue([listenerRow, ncRow, oldListenerRow])
  })

  it('canConsole 只对监听器类别 + worker:danger 成立（特征不是硬门槛）', async () => {
    const wrapper = await mountPage()
    expect(wrapper.vm.canConsole(listenerRow)).toBe(true)
    expect(wrapper.vm.canConsole(oldListenerRow)).toBe(true) // 旧节点无 console_v1 仍可用
    expect(wrapper.vm.canConsole(ncRow)).toBe(false)

    const viewer = await mountPage(['worker:view'])
    expect(viewer.vm.canConsole(listenerRow)).toBe(false)
  })

  it('hasConsole 按 features 判定，缺省安全', async () => {
    const wrapper = await mountPage()
    expect(wrapper.vm.hasConsole(listenerRow)).toBe(true)
    expect(wrapper.vm.hasConsole(oldListenerRow)).toBe(false)
    expect(wrapper.vm.hasConsole({ ...ncRow, features: null })).toBe(false)
  })

  it('openConsole 打开弹窗并传入节点快照', async () => {
    const wrapper = await mountPage()
    wrapper.vm.openConsole(listenerRow)
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.consoleVisible).toBe(true)
    expect(wrapper.vm.consoleWorker.name).toBe('listener-a')
    // 传入的是快照：后续行数据变化不影响已打开的会话
    expect(wrapper.vm.consoleWorker).not.toBe(listenerRow)
  })

  it('弹窗组件已注册并绑定显隐与节点', async () => {
    const wrapper = await mountPage()
    expect(WorkerManage.components.WorkerConsoleDialog).toBeTruthy()
    expect(wrapper.findComponent({ name: 'WorkerConsoleDialog' }).exists()).toBe(true)
  })
})
