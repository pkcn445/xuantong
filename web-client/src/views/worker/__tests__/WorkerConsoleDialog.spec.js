import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { createStore } from 'vuex'

// mock 控制台执行接口
const execWorkerConsole = vi.fn()

vi.mock('@/api/workers', () => ({
  execWorkerConsole: (...a) => execWorkerConsole(...a)
}))

import WorkerConsoleDialog from '../WorkerConsoleDialog.vue'

function makeStore() {
  return createStore({
    state: { mobile: false, tablet: false, user: { name: 'admin', permissions: [] } },
    getters: { hasPerm: () => () => true }
  })
}

function mountDialog(worker = { name: 'listener-a', kind: 'listener', spec: 'http/v1', version: '2.0.0' }) {
  return mount(WorkerConsoleDialog, {
    props: { modelValue: true, worker },
    global: { plugins: [makeStore()] }
  })
}

/** 指定类型（in/out/err/sys）的行文本 */
function lineTexts(vm, kind) {
  return vm.lines.filter((l) => l.kind === kind).map((l) => l.text)
}

describe('WorkerConsoleDialog', () => {
  beforeEach(() => {
    execWorkerConsole.mockReset()
  })

  it('打开即自动执行一次 help 并渲染输出；自动 help 不进历史', async () => {
    execWorkerConsole.mockResolvedValue({ ok: true, message: '', output: '可用命令（3 条）：\n  help   帮助\n  status 状态' })
    const wrapper = mountDialog()
    await vi.waitFor(() => expect(execWorkerConsole).toHaveBeenCalledTimes(1))
    expect(execWorkerConsole).toHaveBeenCalledWith('listener-a', 'help')
    await vi.waitFor(() => expect(wrapper.vm.lines.length).toBeGreaterThan(3))
    expect(lineTexts(wrapper.vm, 'sys').join('\n')).toContain('已连接节点 listener-a')
    expect(lineTexts(wrapper.vm, 'in')).toEqual(['listener-a > help'])
    expect(lineTexts(wrapper.vm, 'out').join('\n')).toContain('可用命令')
    expect(wrapper.vm.history).toEqual([])
    expect(wrapper.vm.busy).toBe(false)
  })

  it('提交命令渲染回显与输出；ok=false 渲染 err 行并进历史', async () => {
    execWorkerConsole.mockResolvedValue({ ok: true, message: '', output: '节点名称：listener-a' })
    const wrapper = mountDialog()
    await vi.waitFor(() => expect(execWorkerConsole).toHaveBeenCalled())

    wrapper.vm.input = 'status'
    wrapper.vm.submit()
    await vi.waitFor(() => expect(wrapper.vm.busy).toBe(false))
    expect(lineTexts(wrapper.vm, 'in')).toContain('listener-a > status')
    expect(lineTexts(wrapper.vm, 'out').join('\n')).toContain('listener-a')
    expect(wrapper.vm.history).toEqual(['status'])

    execWorkerConsole.mockResolvedValue({ ok: false, message: '未知命令：nosuch', output: '' })
    wrapper.vm.input = 'nosuch'
    wrapper.vm.submit()
    await vi.waitFor(() => expect(lineTexts(wrapper.vm, 'err')).toContain('未知命令：nosuch'))
    expect(wrapper.vm.history).toEqual(['status', 'nosuch'])
  })

  it('请求失败（未升级降级提示）渲染 err 行', async () => {
    execWorkerConsole.mockRejectedValue(new Error('节点未升级或未实现控制台'))
    const wrapper = mountDialog()
    await vi.waitFor(() => expect(lineTexts(wrapper.vm, 'err')).toContain('节点未升级或未实现控制台'))
    expect(wrapper.vm.busy).toBe(false)
  })

  it('执行期间 busy：空行不提交、执行结束后复位', async () => {
    let release
    execWorkerConsole.mockImplementation(
      () =>
        new Promise((resolve) => {
          release = resolve
        })
    )
    const wrapper = mountDialog()
    await vi.waitFor(() => expect(wrapper.vm.busy).toBe(true))

    wrapper.vm.input = '  '
    wrapper.vm.submit()
    expect(execWorkerConsole).toHaveBeenCalledTimes(1) // 空行不提交

    release({ ok: true, message: '', output: 'done' })
    await vi.waitFor(() => expect(wrapper.vm.busy).toBe(false))
  })

  it('↑/↓ 遍历历史；清屏清空行缓冲', async () => {
    execWorkerConsole.mockResolvedValue({ ok: true, message: '', output: '' })
    const wrapper = mountDialog()
    await vi.waitFor(() => expect(execWorkerConsole).toHaveBeenCalled())
    for (const cmd of ['aa', 'bb']) {
      wrapper.vm.input = cmd
      wrapper.vm.submit()
      await vi.waitFor(() => expect(wrapper.vm.busy).toBe(false))
    }
    wrapper.vm.historyPrev()
    expect(wrapper.vm.input).toBe('bb')
    wrapper.vm.historyPrev()
    expect(wrapper.vm.input).toBe('aa')
    wrapper.vm.historyNext()
    expect(wrapper.vm.input).toBe('bb')

    wrapper.vm.clearScreen()
    expect(wrapper.vm.lines).toEqual([])
  })
})
