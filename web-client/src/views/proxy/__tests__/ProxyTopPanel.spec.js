import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createStore } from 'vuex'

// mock 接口层：断言图加载、保存载荷、执行/轮询、失败渲染与恢复调用
const getProxyTopGraph = vi.fn()
const saveProxyTopPlan = vi.fn()
const runProxyTop = vi.fn()
const getProxyTopStatus = vi.fn()
const abortProxyTop = vi.fn()
const restoreProxyTop = vi.fn()

vi.mock('@/api/proxy', () => ({
  getProxyTopGraph: (...a) => getProxyTopGraph(...a),
  saveProxyTopPlan: (...a) => saveProxyTopPlan(...a),
  runProxyTop: (...a) => runProxyTop(...a),
  getProxyTopStatus: (...a) => getProxyTopStatus(...a),
  abortProxyTop: (...a) => abortProxyTop(...a),
  restoreProxyTop: (...a) => restoreProxyTop(...a),
  listProxyUpstreamLinks: vi.fn(async () => []),
  createProxyUpstreamLink: vi.fn(),
  removeProxyUpstreamLink: vi.fn()
}))

import ProxyTopPanel from '../ProxyTopPanel.vue'
import { proxyTopGraphView, proxyTopStatusView } from '@/api/normalize'

const proxyNode = { id: 'proxy-a', name: 'proxy-a', kind: 'proxy', online: true }
const proxyNodeB = { id: 'proxy-b', name: 'proxy-b', kind: 'proxy', online: true }

function makeStore(permissions = ['proxy:view', 'proxy:op', 'proxy:danger'], workers = [proxyNode]) {
  return createStore({
    state: {
      mobile: false,
      tablet: false,
      user: { name: 'admin', permissions },
      workers
    },
    getters: {
      hasPerm: (s) => (key) => !key || s.user.permissions.includes(key),
      proxyNodes: (s) => s.workers.filter((w) => w.kind === 'proxy')
    }
  })
}

// 后端 design §6.1 的原始图应答
function rawGraph() {
  return {
    workers: [{ name: 'proxy-a', public_addr: '10.0.0.9:27006', online: true }],
    nodes: [
      {
        id: 'w:proxy-a',
        kind: 'worker',
        worker: 'proxy-a',
        name: 'proxy-a',
        x: 80,
        y: 160,
        meta: { public_addr: '10.0.0.9:27006', port_min: 20000, port_max: 60000 }
      },
      {
        id: 'h:1',
        kind: 'host',
        host_id: 'host-1',
        worker: 'proxy-a',
        name: 'WIN7',
        x: 360,
        y: 120,
        meta: {
          os: 'windows',
          local_ip: '192.168.1.10',
          egress_ip: '1.2.3.4',
          listen_port: 30001,
          mode: 'port',
          exit_mode: 'beacon',
          forward_id: 'f1',
          status: 'forwarding'
        }
      },
      {
        id: 'h:2',
        kind: 'host',
        host_id: 'host-3',
        worker: 'proxy-a',
        name: 'LNX',
        x: 360,
        y: 280,
        meta: { os: 'linux', local_ip: '192.168.1.12', lateral_parent: 'host-1', lateral_depth: 1 }
      }
    ],
    edges: [
      { id: 'e:attach', from: 'w:proxy-a', to: 'h:1', kind: 'attach', status: 'active', label: '30001 → 127.0.0.1:3389' },
      {
        id: 'plan:e:1',
        from: 'h:1',
        to: 'h:2',
        kind: 'probe',
        planned: true,
        probe_target: '192.168.1.12:22',
        status: 'pending'
      }
    ],
    unproxied_hosts: [
      {
        host_id: 'host-2',
        hostname: 'WIN7-NEW',
        local_ip: '192.168.1.11',
        remote_ip: '1.2.3.4',
        os: 'windows',
        listener: 'http-final',
        online: true
      },
      {
        host_id: 'host-4',
        hostname: 'LINUX-NEW',
        local_ip: '192.168.1.13',
        remote_ip: '5.6.7.8',
        os: 'linux',
        listener: 'http-final',
        online: true
      }
    ],
    plan: { id: '', status: 'draft', error: '', progress: {} },
    stats: { workers: 1, hosts: 3, proxied: 1, unproxied: 2, socks5: 0 }
  }
}

async function mountPanel(
  permissions = ['proxy:view', 'proxy:op', 'proxy:danger'],
  props = {},
  workers = [proxyNode]
) {
  const wrapper = mount(ProxyTopPanel, {
    props: { active: true, ...props },
    global: {
      plugins: [makeStore(permissions, workers)],
      mocks: { $message: vi.fn(), $confirm: vi.fn(() => Promise.resolve()) },
      stubs: {
        ProxyTopGraph: { template: '<div class="graph-stub" />' },
        ProxyLinkDialog: true
      }
    }
  })
  await flushPromises()
  return wrapper
}

beforeEach(() => {
  // 编排节点选择会写 localStorage 记忆；每个用例从干净状态开始
  window.localStorage.clear()
})

describe('ProxyTopPanel 图与编排操作面板', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getProxyTopGraph.mockImplementation(async () => proxyTopGraphView(rawGraph()))
    saveProxyTopPlan.mockResolvedValue({
      planId: 'p1',
      plan: { id: 'p1', name: '代理编排', status: 'draft' },
      message: '已保存'
    })
    runProxyTop.mockResolvedValue({ planId: 'p1', status: 'running' })
    getProxyTopStatus.mockResolvedValue(
      proxyTopStatusView({ plan_id: 'p1', status: 'running', error: '', progress: {} })
    )
    abortProxyTop.mockResolvedValue({ planId: 'p1', status: 'aborted' })
    restoreProxyTop.mockResolvedValue({ planId: 'p1', status: 'draft' })
  })

  it('进入编排页签即拉图并渲染统计与待建主机', async () => {
    const wrapper = await mountPanel()
    expect(getProxyTopGraph).toHaveBeenCalled()
    expect(wrapper.vm.loaded).toBe(true)
    expect(wrapper.vm.graph.nodes).toHaveLength(3)
    expect(wrapper.vm.stats.proxied).toBe(1)
    expect(wrapper.vm.stats.unproxied).toBe(2)
    const html = wrapper.html()
    expect(html).toContain('待建主机')
    expect(html).toContain('WIN7-NEW')
    expect(html).toContain('LINUX-NEW')
  })

  it('左侧搜索过滤待建主机', async () => {
    const wrapper = await mountPanel()
    wrapper.vm.hostKeyword = 'linux'
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.filteredHosts).toHaveLength(1)
    expect(wrapper.vm.filteredHosts[0].hostId).toBe('host-4')
  })

  it('拖入主机生成本地 planned 节点（id=plan:<uuid>、坐标来自拖放点）', async () => {
    const wrapper = await mountPanel()
    wrapper.vm.worker = 'proxy-a'
    const host = wrapper.vm.graph.unproxiedHosts[0]
    wrapper.vm.onDropHost({ host, x: 100, y: 120 })
    await wrapper.vm.$nextTick()

    const nodes = wrapper.vm.graph.nodes
    expect(nodes).toHaveLength(4)
    const planned = nodes[nodes.length - 1]
    expect(planned.id.startsWith('plan:')).toBe(true)
    expect(planned.planned).toBe(true)
    expect(planned.hostId).toBe('host-2')
    expect(planned.worker).toBe('proxy-a')
    expect(planned.x).toBe(100)
    expect(planned.y).toBe(120)
    expect(planned.meta.planned).toBe(true)
    expect(planned.meta.local_ip).toBe('192.168.1.11')
  })

  it('未选择单个代理节点时拖入被拒绝', async () => {
    const wrapper = await mountPanel()
    // 单节点会被自动选中；这里显式退回「全部」总览，验证未选节点时不可编排
    wrapper.vm.worker = ''
    const host = wrapper.vm.graph.unproxiedHosts[0]
    wrapper.vm.onDropHost({ host, x: 100, y: 120 })
    expect(wrapper.vm.graph.nodes).toHaveLength(3)
    expect(wrapper.vm.$message).toHaveBeenCalled()
  })

  it('保存草稿提交 planned 节点与既有节点坐标', async () => {
    const wrapper = await mountPanel()
    wrapper.vm.worker = 'proxy-a'
    const host = wrapper.vm.graph.unproxiedHosts[0]
    wrapper.vm.onDropHost({ host, x: 100, y: 120 })
    // 画布拖动节点结束：面板更新坐标，保存时提交最新位置
    const plannedNode = wrapper.vm.graph.nodes[wrapper.vm.graph.nodes.length - 1]
    wrapper.vm.onNodeMove({ id: plannedNode.id, x: 150, y: 140 })
    expect(wrapper.vm.dirty).toBe(true)
    const ok = await wrapper.vm.savePlan()
    await flushPromises()
    expect(wrapper.vm.dirty).toBe(false)

    expect(ok).toBe(true)
    expect(saveProxyTopPlan).toHaveBeenCalledTimes(1)
    const payload = saveProxyTopPlan.mock.calls[0][0]
    expect(payload.worker).toBe('proxy-a')
    expect(payload.graph.nodes).toHaveLength(4)
    const planned = payload.graph.nodes.find((n) => n.planned)
    expect(planned.host_id).toBe('host-2')
    expect(planned.x).toBe(150)
    expect(planned.y).toBe(140)
    // 既有节点坐标同样提交（恢复/重绘用）
    const workerNode = payload.graph.nodes.find((n) => n.id === 'w:proxy-a')
    expect(workerNode.x).toBe(80)
    // 真实 attach/lateral 边由 master 从台账重建，草稿只提交计划边
    expect(payload.graph.edges).toHaveLength(1)
    expect(payload.graph.edges[0].id).toBe('plan:e:1')
    expect(payload.graph.edges[0].from).toBe('h:1')
    expect(payload.graph.edges[0].to).toBe('h:2')
    expect(wrapper.vm.plan.status).toBe('draft')
    expect(wrapper.vm.plan.id).toBe('p1')
  })

  it('主机之间拖线建立验证关系，保存时带 probe_target', async () => {
    const wrapper = await mountPanel()
    wrapper.vm.worker = 'proxy-a'
    const [h1, h2] = wrapper.vm.graph.unproxiedHosts
    wrapper.vm.onDropHost({ host: h1, x: 100, y: 100 })
    wrapper.vm.onDropHost({ host: h2, x: 340, y: 220 })
    await wrapper.vm.$nextTick()
    const planned = wrapper.vm.graph.nodes.filter((n) => n.planned)
    expect(planned).toHaveLength(2)
    wrapper.vm.onEdgeCreate({ from: planned[0].id, to: planned[1].id })
    await wrapper.vm.$nextTick()

    const created = wrapper.vm.graph.edges[wrapper.vm.graph.edges.length - 1]
    expect(created.kind).toBe('probe')
    expect(created.planned).toBe(true)
    // 目标主机是 Linux，默认探测端口 22
    expect(created.probeTarget).toBe('192.168.1.13:22')

    await wrapper.vm.savePlan()
    const payload = saveProxyTopPlan.mock.calls[0][0]
    const saved = payload.graph.edges.find((e) => e.id === created.id)
    expect(saved.from).toBe(planned[0].id)
    expect(saved.to).toBe(planned[1].id)
    expect(saved.probe_target).toBe('192.168.1.13:22')
  })

  it('勾选主机生成待建节点（自动布局），取消勾选连同验证关系一起移除', async () => {
    const wrapper = await mountPanel()
    wrapper.vm.worker = 'proxy-a'
    const [h1, h2] = wrapper.vm.graph.unproxiedHosts
    wrapper.vm.toggleHost(h1, true)
    expect(wrapper.vm.allChecked).toBe(false)
    expect(wrapper.vm.someChecked).toBe(true)
    wrapper.vm.toggleHost(h2, true)
    await wrapper.vm.$nextTick()

    expect(wrapper.vm.plannedCount).toBe(2)
    expect(wrapper.vm.isPlanned('host-2')).toBe(true)
    expect(wrapper.vm.allChecked).toBe(true)
    const [p1, p2] = wrapper.vm.graph.nodes.filter((n) => n.planned)
    expect(p1.x).toBe(120)
    expect(p2.x).toBe(360)
    expect(wrapper.vm.addProbeEdge(p1, p2, '192.168.1.13:445')).toBe(true)
    expect(wrapper.vm.graph.edges.filter((e) => e.planned)).toHaveLength(2)

    wrapper.vm.toggleHost(h1, false)
    expect(wrapper.vm.plannedCount).toBe(1)
    expect(wrapper.vm.graph.edges.some((e) => e.from === p1.id || e.to === p1.id)).toBe(false)
    expect(wrapper.vm.dirty).toBe(true)
  })

  it('连通性验证表单生成带端口的验证关系，同向重复被去重', async () => {
    const wrapper = await mountPanel()
    wrapper.vm.worker = 'proxy-a'
    // 夹具里 h:1 → h:2 已有一条计划边；表单走反方向（同一对节点允许相反方向的两条边）
    wrapper.vm.probeForm = { from: 'h:2', to: 'h:1', port: '8443' }
    expect(wrapper.vm.canAddProbe).toBe(true)
    wrapper.vm.addProbeFromForm()

    const created = wrapper.vm.graph.edges[wrapper.vm.graph.edges.length - 1]
    expect(created.kind).toBe('probe')
    expect(created.planned).toBe(true)
    expect(created.probeTarget).toBe('192.168.1.10:8443')
    expect(wrapper.vm.probeForm.port).toBe('')

    wrapper.vm.probeForm = { from: 'h:2', to: 'h:1', port: '' }
    wrapper.vm.addProbeFromForm()
    const same = wrapper.vm.graph.edges.filter((e) => e.planned && e.from === 'h:2' && e.to === 'h:1')
    expect(same).toHaveLength(1)
  })

  it('未选择单个代理节点时勾选与验证表单都不生效', async () => {
    const wrapper = await mountPanel()
    wrapper.vm.worker = ''
    wrapper.vm.toggleHost(wrapper.vm.graph.unproxiedHosts[0], true)
    expect(wrapper.vm.graph.nodes).toHaveLength(3)
    wrapper.vm.probeForm = { from: 'h:1', to: 'h:2', port: '' }
    expect(wrapper.vm.canAddProbe).toBe(false)
    wrapper.vm.addProbeFromForm()
    expect(wrapper.vm.graph.edges).toHaveLength(2)
  })

  it('工具条提供开始建立 / 撤销本次改动，不再有节点级联入口', async () => {
    const wrapper = await mountPanel()
    const html = wrapper.html()
    expect(html).toContain('开始建立')
    expect(html).toContain('撤销本次改动')
    expect(html).not.toContain('互联通道')
    expect(html).not.toContain('执行编排')
  })

  it('真实链路（非计划边）不可删除', async () => {
    const wrapper = await mountPanel()
    wrapper.vm.onEdgeDelete('e:attach')
    expect(wrapper.vm.graph.edges.some((e) => e.id === 'e:attach')).toBe(true)
    expect(wrapper.vm.$message).toHaveBeenCalled()
  })

  it('只有一个在线代理节点时自动选中，省一次选择操作', async () => {
    const wrapper = await mountPanel()
    expect(wrapper.vm.worker).toBe('proxy-a')
    expect(wrapper.vm.canEdit).toBe(true)
    expect(getProxyTopGraph).toHaveBeenCalledWith('proxy-a', expect.objectContaining({ silent: false }))
  })

  it('多个在线节点时默认总览，可用快捷按钮一键进入编排', async () => {
    const wrapper = await mountPanel(undefined, {}, [proxyNode, proxyNodeB])
    expect(wrapper.vm.worker).toBe('')
    expect(wrapper.html()).toContain('选节点开始编排')
    wrapper.vm.pickWorker('proxy-b')
    await flushPromises()
    expect(wrapper.vm.worker).toBe('proxy-b')
    expect(getProxyTopGraph).toHaveBeenLastCalledWith('proxy-b', expect.anything())
    // 选择会记忆，供下次进入沿用
    expect(window.localStorage.getItem('xt_proxy_top_worker')).toBe('proxy-b')
  })

  it('待建节点落在已有真实拓扑下方，不遮挡代理节点卡片', async () => {
    const wrapper = await mountPanel()
    const realMaxY = Math.max(
      ...wrapper.vm.graph.nodes.filter((n) => !n.planned).map((n) => Number(n.y) || 0)
    )
    wrapper.vm.toggleHost(wrapper.vm.graph.unproxiedHosts[0], true)
    await wrapper.vm.$nextTick()
    const planned = wrapper.vm.graph.nodes.find((n) => n.planned)
    expect(planned.y).toBeGreaterThan(realMaxY)
  })

  it('选中验证关系后可修改探测目标并随保存提交', async () => {
    const wrapper = await mountPanel()
    wrapper.vm.onEdgeSelect('plan:e:1')
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.probeEdit).toBe('192.168.1.12:22')

    wrapper.vm.probeEdit = '192.168.1.12:8443'
    wrapper.vm.applyProbeEdit()
    const edge = wrapper.vm.graph.edges.find((e) => e.id === 'plan:e:1')
    expect(edge.probeTarget).toBe('192.168.1.12:8443')
    expect(edge.probe_target).toBe('192.168.1.12:8443')
    expect(edge.label).toBe('192.168.1.12:8443')
    expect(wrapper.vm.dirty).toBe(true)

    await wrapper.vm.savePlan()
    const payload = saveProxyTopPlan.mock.calls[0][0]
    const saved = payload.graph.edges.find((e) => e.id === 'plan:e:1')
    expect(saved.probe_target).toBe('192.168.1.12:8443')
  })

  it('非法探测目标不写入，并给出可读提示', async () => {
    const wrapper = await mountPanel()
    wrapper.vm.onEdgeSelect('plan:e:1')
    await wrapper.vm.$nextTick()
    wrapper.vm.probeEdit = 'not-a-target'
    wrapper.vm.applyProbeEdit()
    const edge = wrapper.vm.graph.edges.find((e) => e.id === 'plan:e:1')
    expect(edge.probeTarget).toBe('192.168.1.12:22')
    expect(wrapper.vm.dirty).toBe(false)
    expect(wrapper.vm.$message).toHaveBeenCalled()
  })

  it('开始建立前校验：画布为空 / 验证目标非法时不提交执行', async () => {
    const empty = await mountPanel()
    empty.vm.worker = 'proxy-a'
    empty.vm.graph = { ...empty.vm.graph, nodes: [], edges: [] }
    await empty.vm.runPlan()
    expect(runProxyTop).not.toHaveBeenCalled()

    const wrapper = await mountPanel()
    wrapper.vm.onEdgeSelect('plan:e:1')
    await wrapper.vm.$nextTick()
    // 绕过 applyProbeEdit 直接塞非法目标，模拟草稿数据异常
    const edge = wrapper.vm.graph.edges.find((e) => e.id === 'plan:e:1')
    edge.probeTarget = 'bad-target'
    await wrapper.vm.runPlan()
    expect(runProxyTop).not.toHaveBeenCalled()
    expect(wrapper.vm.selectedEdgeId).toBe('plan:e:1')
  })

  it('切换代理节点前确认丢弃未保存改动，取消则回退选择', async () => {
    const wrapper = await mountPanel(undefined, {}, [proxyNode, proxyNodeB])
    wrapper.vm.pickWorker('proxy-a')
    await flushPromises()
    wrapper.vm.toggleHost(wrapper.vm.graph.unproxiedHosts[0], true)
    expect(wrapper.vm.dirty).toBe(true)

    wrapper.vm.lastWorker = 'proxy-a'
    wrapper.vm.worker = 'proxy-b'
    wrapper.vm.$confirm = vi.fn(() => Promise.reject(new Error('cancel')))
    await wrapper.vm.onWorkerChange()
    expect(wrapper.vm.worker).toBe('proxy-a')

    wrapper.vm.worker = 'proxy-b'
    wrapper.vm.$confirm = vi.fn(() => Promise.resolve())
    await wrapper.vm.onWorkerChange()
    await flushPromises()
    expect(wrapper.vm.worker).toBe('proxy-b')
    expect(wrapper.vm.dirty).toBe(false)
    expect(getProxyTopGraph).toHaveBeenLastCalledWith('proxy-b', expect.anything())
  })
})

describe('ProxyTopPanel 执行与轮询', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getProxyTopGraph.mockImplementation(async () => proxyTopGraphView(rawGraph()))
    saveProxyTopPlan.mockResolvedValue({
      planId: 'p1',
      plan: { id: 'p1', name: '代理编排', status: 'draft' },
      message: '已保存'
    })
    runProxyTop.mockResolvedValue({ planId: 'p1', status: 'running' })
    getProxyTopStatus.mockResolvedValue(
      proxyTopStatusView({ plan_id: 'p1', status: 'running', error: '', progress: {} })
    )
    restoreProxyTop.mockResolvedValue({ planId: 'p1', status: 'draft' })
  })

  async function mountedWithPlan() {
    const wrapper = await mountPanel()
    wrapper.vm.worker = 'proxy-a'
    const host = wrapper.vm.graph.unproxiedHosts[0]
    wrapper.vm.onDropHost({ host, x: 100, y: 120 })
    return wrapper
  }

  it('开始建立：先保存草稿再 run，running 时画布锁定', async () => {
    const wrapper = await mountedWithPlan()
    await wrapper.vm.runPlan()
    await flushPromises()

    expect(saveProxyTopPlan).toHaveBeenCalledTimes(1)
    expect(runProxyTop).toHaveBeenCalledWith('proxy-a', 'p1')
    expect(wrapper.vm.plan.status).toBe('running')
    expect(wrapper.vm.locked).toBe(true)
    expect(wrapper.vm.canEdit).toBe(false)
    // running 期间轮询计时器已启动
    expect(wrapper.vm.pollTimer).not.toBe(null)
    // 锁定横幅渲染
    expect(wrapper.html()).toContain('正在建立')
  })

  it('执行期锁定：勾选与验证表单不生效，只有终止可用', async () => {
    const wrapper = await mountedWithPlan()
    await wrapper.vm.runPlan()
    await flushPromises()
    const nodesBefore = wrapper.vm.graph.nodes.length
    const edgesBefore = wrapper.vm.graph.edges.length

    wrapper.vm.toggleHost(wrapper.vm.graph.unproxiedHosts[1], true)
    wrapper.vm.probeForm = { from: 'h:1', to: 'h:2', port: '445' }
    expect(wrapper.vm.canAddProbe).toBe(false)
    wrapper.vm.addProbeFromForm()
    expect(wrapper.vm.graph.nodes).toHaveLength(nodesBefore)
    expect(wrapper.vm.graph.edges).toHaveLength(edgesBefore)
    expect(wrapper.html()).toContain('终止任务')
  })

  it('running 时保存草稿直接拒绝，不调用后端', async () => {
    const wrapper = await mountedWithPlan()
    await wrapper.vm.runPlan()
    await flushPromises()
    const ok = await wrapper.vm.savePlan()
    expect(ok).toBe(false)
    expect(saveProxyTopPlan).toHaveBeenCalledTimes(1) // 只有执行前那次保存
    expect(wrapper.vm.$message).toHaveBeenCalled()
  })

  it('轮询 running -> success 后解锁并刷新图', async () => {
    const wrapper = await mountedWithPlan()
    await wrapper.vm.runPlan()
    await flushPromises()
    const graphCallsBefore = getProxyTopGraph.mock.calls.length

    getProxyTopStatus.mockResolvedValueOnce(
      proxyTopStatusView({
        plan_id: 'p1',
        status: 'running',
        error: '',
        progress: { nodes: [{ id: 'n:h:1', ref: 'h:1', kind: 'node', status: 'success', rtt_ms: 12 }] }
      })
    )
    await wrapper.vm.pollStatus()
    expect(getProxyTopStatus).toHaveBeenCalledWith('proxy-a', 'p1')
    expect(wrapper.vm.locked).toBe(true)
    expect(wrapper.vm.progressEntries).toHaveLength(1)
    expect(wrapper.vm.progressEntries[0].status).toBe('success')

    getProxyTopStatus.mockResolvedValueOnce(
      proxyTopStatusView({
        plan_id: 'p1',
        status: 'success',
        error: '',
        progress: { nodes: [{ id: 'n:h:1', ref: 'h:1', kind: 'node', status: 'success', rtt_ms: 12 }] }
      })
    )
    await wrapper.vm.pollStatus()
    await flushPromises()
    expect(wrapper.vm.locked).toBe(false)
    expect(wrapper.vm.$message).toHaveBeenCalled()
    expect(getProxyTopGraph.mock.calls.length).toBeGreaterThan(graphCallsBefore)
  })

  it('执行失败展示结果面板与失败边原因', async () => {
    const wrapper = await mountedWithPlan()
    await wrapper.vm.runPlan()
    await flushPromises()
    // 失败后 onRunFinished 会静默重拉图；让重拉的图也带失败态，避免被草稿覆盖
    getProxyTopGraph.mockImplementation(async () => {
      const raw = rawGraph()
      raw.plan = {
        id: 'p1',
        status: 'failed',
        error: '探测边失败',
        progress: {
          edges: [{ id: 'plan:e:1', status: 'failed', rtt_ms: 8000, error: '目标不可达' }]
        }
      }
      return proxyTopGraphView(raw)
    })
    getProxyTopStatus.mockResolvedValueOnce(
      proxyTopStatusView({
        plan_id: 'p1',
        status: 'failed',
        error: '探测边失败',
        progress: {
          edges: [{ id: 'plan:e:1', status: 'failed', rtt_ms: 8000, error: '目标不可达' }]
        }
      })
    )
    await wrapper.vm.pollStatus()
    await flushPromises()
    await wrapper.vm.$nextTick()

    expect(wrapper.vm.resultVisible).toBe(true)
    expect(wrapper.vm.failedEntries).toHaveLength(1)
    expect(wrapper.vm.failedEntries[0].error).toBe('目标不可达')
    expect(wrapper.vm.failedEntries[0].kind).toBe('edge')
    // 失败结果面板通过 teleport 挂到 body
    expect(document.body.innerHTML).toContain('建立结果')
    expect(document.body.innerHTML).toContain('目标不可达')
  })

  it('撤销本次改动调用 restore 并重新拉图', async () => {
    const wrapper = await mountedWithPlan()
    wrapper.vm.plan = { ...wrapper.vm.plan, id: 'p1', status: 'failed', error: '建链失败' }
    const callsBefore = getProxyTopGraph.mock.calls.length
    await wrapper.vm.restorePlan()
    await flushPromises()

    expect(restoreProxyTop).toHaveBeenCalledWith('proxy-a', 'p1')
    expect(getProxyTopGraph.mock.calls.length).toBeGreaterThan(callsBefore)
    expect(wrapper.vm.$message).toHaveBeenCalled()
  })
})
