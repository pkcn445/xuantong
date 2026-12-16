import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'
import { createStore } from 'vuex'

// jsdom 没有 canvas：图表组件要 mock 掉 echarts，否则渲染时抛未捕获异常。
const { initMock } = vi.hoisted(() => {
  const chartMock = {
    setOption: vi.fn(),
    resize: vi.fn(),
    dispose: vi.fn(),
    on: vi.fn()
  }
  return { initMock: vi.fn(() => chartMock) }
})
vi.mock('echarts', () => ({ init: initMock }))

// mock 接口层：断言危险模式清单的调用与参数
const listMcpDangerPatterns = vi.fn()
const listMcpBuiltinPatterns = vi.fn()
const addMcpDangerPattern = vi.fn()
const deleteMcpDangerPattern = vi.fn()
const saveMcpDangerPatterns = vi.fn()
const updateMcpSetting = vi.fn()
const getMcpStatus = vi.fn()
const getMcpCallStats = vi.fn()

vi.mock('@/api/mcp', () => ({
  getMcpStatus: (...a) => getMcpStatus(...a),
  getMcpCallStats: (...a) => getMcpCallStats(...a),
  updateMcpSetting: (...a) => updateMcpSetting(...a),
  listMcpKeys: vi.fn().mockResolvedValue([]),
  addMcpKey: vi.fn(),
  deleteMcpKey: vi.fn(),
  listMcpApprovals: vi.fn().mockResolvedValue({ total: 0, items: [] }),
  decideMcpApproval: vi.fn(),
  listMcpDangerPatterns: (...a) => listMcpDangerPatterns(...a),
  listMcpBuiltinPatterns: (...a) => listMcpBuiltinPatterns(...a),
  addMcpDangerPattern: (...a) => addMcpDangerPattern(...a),
  deleteMcpDangerPattern: (...a) => deleteMcpDangerPattern(...a),
  saveMcpDangerPatterns: (...a) => saveMcpDangerPatterns(...a)
}))

import McpManage from '../index.vue'

const statusView = {
  enabled: true,
  approval_ttl_seconds: 600,
  pending_count: 1,
  intercept_total: 4,
  key_count: 1,
  danger_pattern_count: 38,
  builtin_pattern_count: 36,
  updated_by: 'admin',
  updated_at: 1700000000
}

const dangerView = {
  patterns: [
    { pattern: 'mysqldump\\s+--all-databases', valid: true, error: '' },
    { pattern: '([unclosed', valid: false, error: 'missing closing )' }
  ],
  builtin: [
    { reason: '递归删除（rm -r/-f）', pattern: '^rm\\s+.*-[a-z]*[rf]' },
    { reason: '关机或重启（shutdown/reboot/halt/poweroff）', pattern: '^(shutdown|reboot|halt|poweroff)\\b' }
  ],
  builtin_count: 36,
  extra_count: 2,
  total_count: 38,
  max_count: 32,
  max_runes: 256,
  updated_by: 'admin',
  updated_at: 1700000000,
  broken: false,
  broken_reason: ''
}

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
    actions: {
      ensureWorkers: (ctx) => ctx.state.workers
    }
  })
}

// mountPage 挂载页面并完成首次加载。
async function mountPage(permissions = ['mcp:danger']) {
  const wrapper = mount(McpManage, {
    global: {
      plugins: [makeStore(permissions)],
      mocks: { $message: vi.fn(), $confirm: vi.fn() }
    }
  })
  await flush(wrapper)
  return wrapper
}

// flush 等待组件内的异步加载与表格渲染落定。
async function flush(wrapper) {
  await wrapper.vm.$nextTick()
  await new Promise((resolve) => setTimeout(resolve, 0))
  await wrapper.vm.$nextTick()
}

// openDanger 切到危险命令模式页签并等待加载完成。
async function openDanger(wrapper) {
  wrapper.vm.activeTab = 'danger'
  await flush(wrapper)
  await flush(wrapper)
}

describe('McpManage 危险命令模式清单', () => {
  beforeEach(() => {
    listMcpDangerPatterns.mockReset()
    listMcpBuiltinPatterns.mockReset()
    addMcpDangerPattern.mockReset()
    deleteMcpDangerPattern.mockReset()
    saveMcpDangerPatterns.mockReset()
    updateMcpSetting.mockReset()
    getMcpStatus.mockReset()
    getMcpCallStats.mockReset()
    listMcpDangerPatterns.mockResolvedValue(dangerView)
    listMcpBuiltinPatterns.mockResolvedValue({ builtin: dangerView.builtin, builtin_count: 36 })
    getMcpStatus.mockResolvedValue(statusView)
    getMcpCallStats.mockResolvedValue({
      total: 0, success: 0, failure: 0, intercept: 0, successRate: 0,
      today: { total: 0, success: 0, failure: 0, intercept: 0 },
      trend: { days: [], success: [], failure: [], intercept: [] },
      ops: []
    })
    updateMcpSetting.mockResolvedValue({})
    addMcpDangerPattern.mockResolvedValue(dangerView)
    deleteMcpDangerPattern.mockResolvedValue(dangerView)
    saveMcpDangerPatterns.mockResolvedValue(dangerView)
  })

  it('页面按标签页分区，服务开关与统计卡常驻', async () => {
    const wrapper = await mountPage()
    const tabs = wrapper.findAll('.el-tabs__item')
    const labels = tabs.map((t) => t.text())
    expect(labels).toEqual(['服务概览', '调用 Key', '审批与拦截', '危险命令模式', '接入指南'])
    // 顶部统计卡在页签之上：切换页签后仍在（概览页签里另有 5 张调用统计卡）。
    expect(wrapper.findAll('.grid-4 > .stat-card').length).toBe(4)
    await openDanger(wrapper)
    expect(wrapper.findAll('.grid-4 > .stat-card').length).toBe(4)
  })

  it('危险模式页签逐条列出既有规则与内置清单', async () => {
    const wrapper = await mountPage()
    await openDanger(wrapper)

    expect(listMcpDangerPatterns).toHaveBeenCalled()
    const html = wrapper.html()
    expect(html).toContain('mysqldump')
    expect(html).toContain('递归删除（rm -r/-f）')
    // 非法条目标出来，不让整份清单读不出来。
    expect(html).toContain('非法')
  })

  it('追加一条规则时提交 trim 后的正文', async () => {
    const wrapper = await mountPage()
    await openDanger(wrapper)

    wrapper.vm.dangerInput = '  shutdown  '
    await wrapper.vm.addDangerPattern()
    await wrapper.vm.$nextTick()

    expect(addMcpDangerPattern).toHaveBeenCalledWith('shutdown')
  })

  it('删除规则按正则原文提交', async () => {
    const wrapper = await mountPage()
    await openDanger(wrapper)

    await wrapper.vm.removeDangerPattern(dangerView.patterns[0])
    await wrapper.vm.$nextTick()

    expect(deleteMcpDangerPattern).toHaveBeenCalledWith('mysqldump\\s+--all-databases')
  })

  it('批量编辑提交去空行后的清单', async () => {
    const wrapper = await mountPage()
    await openDanger(wrapper)

    wrapper.vm.dangerBulkText = 'shutdown\n\n   \nrm -rf'
    await wrapper.vm.saveDangerPatterns()
    await wrapper.vm.$nextTick()

    expect(saveMcpDangerPatterns).toHaveBeenCalledWith(['shutdown', 'rm -rf'], false)
  })

  it('开关服务不提交 danger_patterns，避免覆盖操作员配的规则', async () => {
    const wrapper = await mountPage()

    wrapper.vm.setting.enabled = false
    await wrapper.vm.toggleService(false)
    await wrapper.vm.$nextTick()

    expect(updateMcpSetting).toHaveBeenCalled()
    const payload = updateMcpSetting.mock.calls[0][0]
    expect(payload).not.toHaveProperty('danger_patterns')
  })

  it('只读操作员看不到追加清单与增删入口，只看到内置清单', async () => {
    const wrapper = await mountPage(['mcp:view'])
    await openDanger(wrapper)

    expect(listMcpDangerPatterns).not.toHaveBeenCalled()
    expect(listMcpBuiltinPatterns).toHaveBeenCalled()
    const html = wrapper.html()
    expect(html).toContain('mcp:danger')
    expect(html).not.toContain('mysqldump')
  })

  it('切换页签只加载该页签的数据', async () => {
    const wrapper = await mountPage()
    listMcpDangerPatterns.mockClear()

    wrapper.vm.activeTab = 'danger'
    await wrapper.vm.$nextTick()
    await wrapper.vm.$nextTick()

    expect(listMcpDangerPatterns).toHaveBeenCalled()
  })
})

describe('McpManage 调用统计', () => {
  beforeEach(() => {
    listMcpDangerPatterns.mockReset()
    listMcpBuiltinPatterns.mockReset()
    getMcpStatus.mockReset()
    getMcpCallStats.mockReset()
    listMcpDangerPatterns.mockResolvedValue(dangerView)
    listMcpBuiltinPatterns.mockResolvedValue({ builtin: dangerView.builtin, builtin_count: 36 })
    getMcpStatus.mockResolvedValue(statusView)
    getMcpCallStats.mockResolvedValue({
      total: 120, success: 100, failure: 12, intercept: 8, successRate: 89.3,
      today: { total: 9, success: 7, failure: 1, intercept: 1 },
      trend: { days: ['11-11', '11-12'], success: [1, 2], failure: [0, 1], intercept: [0, 0] },
      ops: [
        { opId: 'host.cmd', total: 60, success: 52, failure: 5, intercept: 3 },
        { opId: 'host.file.list', total: 40, success: 38, failure: 2, intercept: 0 }
      ]
    })
  })

  // 工具条数会随版本增长（几十上百条），明细表必须限高在表体内滚动，
  // 否则整个概览面板被撑长、趋势图被拉走。
  it('按工具明细表限高，与趋势图同高并在表体内滚动', async () => {
    const wrapper = await mountPage()
    const chart = wrapper.find('.call-stat-body .base-chart')
    expect(chart.exists()).toBe(true)
    // 图表高度与表格 max-height 取自同一个计算属性，保证左右对齐。
    expect(chart.attributes('style')).toContain('height: 250px')

    const table = wrapper.find('.call-stat-body .el-table')
    expect(table.exists()).toBe(true)
    // el-table 有限高（max-height）时才会给表体加滚动容器。
    expect(table.classes()).toContain('el-table--fluid-height')
    expect(wrapper.vm.detailPaneHeight).toBe('250px')
  })
})
