import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createStore } from 'vuex'

// 只 mock 接口层：拓扑画布不再依赖 ECharts，组件可以在 jsdom 里真实渲染。
const fetchTopologyGraph = vi.fn()
vi.mock('@/api/topology', () => ({
  fetchTopologyGraph: (...a) => fetchTopologyGraph(...a)
}))

import TopologyGraph from '../TopologyGraph.vue'

const workers = [
  { id: 'listener-1', name: 'listener-1', kind: 'listener', online: true, ip: '10.0.0.3', port: 7910 }
]

function makeStore() {
  return createStore({
    state: { mobile: false, tablet: false, collapsed: false, user: { name: 'admin', permissions: [] }, workers },
    getters: {
      hasPerm: (s) => (key) => !key || s.user.permissions.includes(key)
    }
  })
}

function graphFixture() {
  return {
    nodes: [
      { id: 'parent-1', kind: 'host', worker: 'listener-1', hostname: 'EDGE', os_type: 'windows', username: 'Administrator', online: true, entry: 'direct', local_ip: '10.0.0.1' },
      {
        id: 'child-1',
        kind: 'host',
        worker: 'listener-1',
        hostname: 'LEAF',
        os_type: 'windows',
        username: 'Administrator',
        online: true,
        entry: 'lateral',
        entry_addr: '10.0.0.9',
        lateral: { link_id: 'link-1', parent_host_id: 'parent-1', depth: 1, state: 'active', transport: 'smb', direction: 'bind' }
      },
      { id: 'target:topo:link-2', kind: 'target', worker: 'listener-1', hostname: '10.0.0.9', entry: 'target' }
    ],
    edges: [
      {
        link_id: 'link-1',
        source: 'parent-1',
        target: 'child-1',
        transport: 'smb',
        direction: 'bind',
        technique: 'psexec',
        state: 'active',
        depth: 1
      },
      {
        link_id: 'link-2',
        source: 'parent-1',
        target: 'target:topo:link-2',
        transport: 'smb',
        direction: 'bind',
        technique: 'psexec',
        state: 'pending',
        depth: 1,
        delivery: { state: 'accepted', detail: '' }
      }
    ],
    stats: { hosts: 2, online: 2, direct: 1, leaves: 1, links: 2, active_links: 1, pending: 1, targets: 1, max_depth: 1 },
    skipped: [],
    truncated: false,
    total_nodes: 3
  }
}

/** 一份 PointerEvent 替身：jsdom 没有 PointerEvent 构造器，交互方法只读这几个字段。 */
function pointer(clientX, clientY, extra = {}) {
  return Object.assign(
    {
      clientX,
      clientY,
      button: 0,
      preventDefault() {},
      stopPropagation() {}
    },
    extra
  )
}

async function readyGraph(props = {}) {
  const wrapper = mount(TopologyGraph, {
    props: Object.assign({ active: true }, props),
    global: {
      plugins: [makeStore()],
      mocks: { $router: { push: vi.fn() } }
    }
  })
  await flushPromises()
  await wrapper.vm.$nextTick()
  return wrapper
}

describe('TopologyGraph 渲染', () => {
  beforeEach(() => {
    window.localStorage.clear()
    fetchTopologyGraph.mockReset()
    fetchTopologyGraph.mockResolvedValue(graphFixture())
  })

  it('挂载时按空节点过滤查询拓扑，并渲染节点 / 边 / 标签', async () => {
    const wrapper = await readyGraph()
    expect(fetchTopologyGraph).toHaveBeenCalledWith('')
    expect(wrapper.vm.stat.hosts).toBe(2)
    expect(wrapper.vm.stat.active_links).toBe(1)

    // 三台主机（直连 / 内网 / 投递目标）与两条边都渲染成 HTML/SVG 元素。
    expect(wrapper.findAll('.htg-node')).toHaveLength(3)
    expect(wrapper.findAll('.htg-edge')).toHaveLength(2)
    expect(wrapper.findAll('.htg-edge-label')).toHaveLength(2)
    expect(wrapper.findAll('.htg-node-icon-placeholder')).toHaveLength(0)
    // 立体图标是内联 SVG（v-html 注入）。
    expect(wrapper.findAll('.htg-node .htg-icon svg')).toHaveLength(3)
    const text = wrapper.text()
    expect(text).toContain('EDGE')
    expect(text).toContain('LEAF')
    expect(text).toContain('直连')
    expect(text).toContain('内网 L1')
    expect(text).toContain('SMB · psexec')
    expect(text).toContain('投递中')
  })

  it('活跃链路渲染呼吸底光与流动粒子，待接入链路只有慢速粒子', async () => {
    const wrapper = await readyGraph()
    // 活跃边 1 条：底光 + 沿路径移动的粒子（SMIL animateMotion）。
    expect(wrapper.findAll('.htg-edge-glow')).toHaveLength(1)
    const flows = wrapper.findAll('.htg-edge-flow')
    expect(flows.length).toBeGreaterThanOrEqual(3)
    const html = flows[0].html()
    expect(html).toContain('animateMotion')
    expect(html).toMatch(/repeatCount="indefinite"|repeatcount="indefinite"/i)
    expect(html).toContain('path="M ')
    // 待接入边：流动虚线（inline stroke-dasharray）+ 粒子颜色 class 不同。
    const pending = wrapper.find('.htg-edge-group.state-pending')
    expect(pending.exists()).toBe(true)
    expect(pending.find('.htg-edge').attributes('style')).toContain('stroke-dasharray')
    expect(pending.findAll('.htg-edge-flow.flow-pending').length).toBeGreaterThanOrEqual(1)
    // 已关闭 / 过期链路不该有粒子：把第二条边改成 closed 验证。
    fetchTopologyGraph.mockResolvedValue({
      ...graphFixture(),
      edges: [{ ...graphFixture().edges[1], state: 'closed', delivery: undefined }]
    })
    const wrapper2 = await readyGraph()
    expect(wrapper2.findAll('.htg-edge-flow')).toHaveLength(0)
  })

  it('画布「✦」可关闭动画特效：粒子消失并记忆偏好', async () => {
    const wrapper = await readyGraph()
    const root = wrapper.find('.topology')
    expect(root.classes()).not.toContain('is-motion-off')
    expect(wrapper.findAll('.htg-edge-flow').length).toBeGreaterThan(0)

    await wrapper.find('.htg-ctrl-motion').trigger('click')
    expect(wrapper.find('.topology').classes()).toContain('is-motion-off')
    expect(wrapper.findAll('.htg-edge-flow')).toHaveLength(0)
    expect(window.localStorage.getItem('xt_host_topology_motion')).toBe('0')

    await wrapper.find('.htg-ctrl-motion').trigger('click')
    expect(wrapper.findAll('.htg-edge-flow').length).toBeGreaterThan(0)
    expect(window.localStorage.getItem('xt_host_topology_motion')).toBe('1')
  })

  it('记忆为关闭动效时首帧就不渲染粒子', async () => {
    window.localStorage.setItem('xt_host_topology_motion', '0')
    const wrapper = await readyGraph()
    expect(wrapper.find('.topology').classes()).toContain('is-motion-off')
    expect(wrapper.findAll('.htg-edge-flow')).toHaveLength(0)
  })

  it('聚焦只淡化不请求数据也不改坐标', async () => {
    const wrapper = await readyGraph()
    const calls = fetchTopologyGraph.mock.calls.length
    const before = wrapper.vm.scene.nodes.map((n) => ({ id: n.id, x: n.x, y: n.y }))
    wrapper.vm.focus = 'lateral'
    await wrapper.vm.$nextTick()
    expect(fetchTopologyGraph.mock.calls.length).toBe(calls)
    // 直连节点被淡化，内网保留；坐标完全一致（不重新布局）。
    expect(wrapper.vm.scene.nodes.find((n) => n.id === 'parent-1').dim).toBe(true)
    expect(wrapper.vm.scene.nodes.find((n) => n.id === 'child-1').dim).toBe(false)
    expect(wrapper.vm.scene.nodes.map((n) => ({ id: n.id, x: n.x, y: n.y }))).toEqual(before)
    expect(wrapper.findAll('.htg-node.is-dim').length).toBeGreaterThan(0)
  })

  it('关键字定位只做本机淡化与命中计数，不重新请求', async () => {
    const wrapper = await readyGraph()
    const calls = fetchTopologyGraph.mock.calls.length
    wrapper.vm.keyword = 'LEAF'
    await wrapper.vm.$nextTick()
    expect(fetchTopologyGraph.mock.calls.length).toBe(calls)
    expect(wrapper.vm.matchCount).toBe(1)
    expect(wrapper.vm.scene.nodes.find((n) => n.id === 'parent-1').dim).toBe(true)
    expect(wrapper.findAll('.htg-node.is-match')).toHaveLength(1)

    wrapper.vm.keyword = '不存在的主机'
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.matchCount).toBe(0)
    expect(wrapper.text()).toContain('没有匹配')
  })

  it('点击主机节点跳转详情，投递目标伪节点不跳转', async () => {
    const wrapper = await readyGraph()
    wrapper.vm.onNodeClick(wrapper.vm.renderNodes.find((n) => n.id === 'child-1'))
    expect(wrapper.vm.$router.push).toHaveBeenCalledWith('/host/child-1')

    wrapper.vm.$router.push.mockClear()
    wrapper.vm.onNodeClick(wrapper.vm.renderNodes.find((n) => n.isTarget))
    expect(wrapper.vm.$router.push).not.toHaveBeenCalled()
  })

  it('悬停节点 / 链路展示详情摘要', async () => {
    const wrapper = await readyGraph()
    const leaf = wrapper.vm.renderNodes.find((n) => n.id === 'child-1')
    wrapper.vm.showNodeTip(pointer(120, 140), leaf)
    await wrapper.vm.$nextTick()
    const tip = wrapper.find('.htg-tip')
    expect(tip.exists()).toBe(true)
    expect(tip.text()).toContain('LEAF')
    expect(tip.text()).toContain('内网 L1')
    expect(tip.text()).toContain('父级')
    wrapper.vm.hideTip()
    await wrapper.vm.$nextTick()
    expect(wrapper.find('.htg-tip').exists()).toBe(false)

    const edge = wrapper.vm.renderEdges.find((e) => e.state === 'active')
    wrapper.vm.showEdgeTip(pointer(200, 160), edge.raw)
    await wrapper.vm.$nextTick()
    expect(wrapper.find('.htg-tip').text()).toContain('链路 link-1')
    expect(wrapper.find('.htg-tip').text()).toContain('SMB · bind · psexec')
  })

  it('刷新时新增 / 上下线翻转的节点闪一下并保留当前视野', async () => {
    const wrapper = await readyGraph()
    const scaleBefore = wrapper.vm.scale
    const next = graphFixture()
    next.nodes[0].online = false
    next.nodes.push({ id: 'new-1', kind: 'host', hostname: 'NEWBIE', online: true, entry: 'direct' })
    fetchTopologyGraph.mockResolvedValue(next)
    await wrapper.vm.load()
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.freshIds).toEqual(expect.arrayContaining(['parent-1', 'new-1']))
    expect(wrapper.findAll('.htg-node.is-fresh').length).toBeGreaterThanOrEqual(2)
    expect(wrapper.vm.scale).toBe(scaleBefore)
  })

  it('刷新失败保留上次成功画布并给出可读错误', async () => {
    const wrapper = await readyGraph()
    fetchTopologyGraph.mockRejectedValueOnce(new Error('listener unreachable'))
    await wrapper.vm.load()
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.loadError).toBeTruthy()
    expect(wrapper.text()).toContain('已保留上次成功结果')
    expect(wrapper.findAll('.htg-node')).toHaveLength(3)
  })

  it('空拓扑呈现空态而不是空白画布', async () => {
    fetchTopologyGraph.mockResolvedValue({ nodes: [], edges: [], stats: {}, skipped: [], truncated: false })
    const wrapper = await readyGraph()
    expect(wrapper.vm.hasData).toBe(false)
    expect(wrapper.text()).toContain('暂无主机与横向链路数据')
    expect(wrapper.find('.topo-legend').exists()).toBe(false)
  })

  it('被跳过的节点在提示条里说明原因', async () => {
    fetchTopologyGraph.mockResolvedValue({
      nodes: [{ id: 'h1', kind: 'host', hostname: 'h', online: true }],
      edges: [],
      stats: { hosts: 1 },
      skipped: ['listener-x：读取主机失败：connection refused'],
      truncated: false
    })
    const wrapper = await readyGraph()
    expect(wrapper.text()).toContain('部分节点的数据未能采集')
    expect(wrapper.text()).toContain('connection refused')
  })

  it('规模截断时给出过滤指引且不渲染图', async () => {
    fetchTopologyGraph.mockResolvedValue({
      nodes: [],
      edges: [],
      stats: { hosts: 900 },
      skipped: [],
      truncated: true,
      total_nodes: 900
    })
    const wrapper = await readyGraph()
    expect(wrapper.vm.truncated).toBe(true)
    expect(wrapper.vm.hasData).toBe(false)
    expect(wrapper.text()).toContain('请在上方选择单个监听器节点后重试')
  })

  it('图例与顶部提示条渲染真实立体图标，数量与角色一一对应', async () => {
    const wrapper = await readyGraph()
    expect(wrapper.text()).toContain('图标即角色')
    expect(wrapper.element.querySelectorAll('.topo-legend .ico svg').length).toBe(5)
    expect(wrapper.element.querySelectorAll('.topo-hint .ico svg').length).toBe(4)
    // 图例多了「粒子方向」提示（动效开启时）。
    expect(wrapper.find('.topo-legend').text()).toContain('粒子方向')
  })

  it('缩放 / 适配视图：fit 后所有节点都在视口内', async () => {
    const wrapper = await readyGraph()
    wrapper.vm.scale = 2
    wrapper.vm.tx = 100
    wrapper.vm.ty = 100
    wrapper.vm.fit()
    expect(wrapper.vm.scale).toBeGreaterThan(0)
    const b = wrapper.vm.scene.bounds
    const left = b.minX * wrapper.vm.scale + wrapper.vm.tx
    const top = b.minY * wrapper.vm.scale + wrapper.vm.ty
    expect(left).toBeGreaterThanOrEqual(0)
    expect(top).toBeGreaterThanOrEqual(0)
    expect(left + b.width * wrapper.vm.scale).toBeLessThanOrEqual(wrapper.vm.view.w + 1)
    expect(top + b.height * wrapper.vm.scale).toBeLessThanOrEqual(wrapper.vm.view.h + 1)
    expect(wrapper.vm.zoomPercent).toBe(Math.round(wrapper.vm.scale * 100) + '%')
  })

  it('空白处拖拽平移画布，双击空白处适配视图', async () => {
    const wrapper = await readyGraph()
    const tx0 = wrapper.vm.tx
    wrapper.vm.onCanvasPointerDown({
      target: null,
      clientX: 10,
      clientY: 10,
      button: 0,
      preventDefault() {},
      stopPropagation() {}
    })
    wrapper.vm.onPointerMove(pointer(60, 30))
    wrapper.vm.onPointerUp(pointer(60, 30))
    expect(wrapper.vm.tx).toBe(tx0 + 50)
    expect(wrapper.vm.pan).toBeNull()

    wrapper.vm.onCanvasDblClick({ target: null })
    expect(wrapper.vm.hasFitted).toBe(true)
  })

  it('轮询开关与刷新时间可读', async () => {
    const wrapper = await readyGraph()
    expect(wrapper.text()).toContain('自动刷新')
    expect(wrapper.vm.lastLoadedText).toContain('更新于')
    wrapper.vm.autoRefresh = false
    wrapper.vm.onAutoRefreshChange(false)
    expect(wrapper.vm.timer).toBeNull()
  })
})
