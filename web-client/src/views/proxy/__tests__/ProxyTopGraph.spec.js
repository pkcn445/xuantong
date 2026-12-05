import { describe, it, expect, beforeEach, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ProxyTopGraph from '../ProxyTopGraph.vue'

// 动效开关会写 localStorage 记忆；每个用例从干净状态开始
beforeEach(() => {
  window.localStorage.clear()
})

/** 假 PointerEvent：jsdom 没有 PointerEvent 构造器，交互方法只读这几个字段。 */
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

/** 一份贴近 design §6.1 的 TOP 图：代理节点 + 已代理主机 + SOCKS5 叶子 + 计划主机。 */
function graphFixture() {
  return {
    workers: [{ name: 'proxy-1', public_addr: '10.0.0.5:27006', online: true }],
    nodes: [
      {
        id: 'w:proxy-1',
        kind: 'worker',
        worker: 'proxy-1',
        name: 'proxy-1',
        x: 100,
        y: 100,
        meta: { public_addr: '10.0.0.5:27006', port_min: 20000, port_max: 60000 }
      },
      {
        id: 'h:win7',
        kind: 'host',
        host_id: 'h1',
        worker: 'proxy-1',
        name: 'WIN7-TEST',
        x: 420,
        y: 120,
        meta: {
          os: 'windows',
          local_ip: '192.168.178.162',
          egress_ip: '192.168.178.162',
          listener: 'http-final',
          forward_id: 'f1',
          listen_port: 30001,
          mode: 'port',
          exit_mode: 'beacon',
          status: 'forwarding',
          relay: 'direct',
          lateral_depth: 1
        }
      },
      {
        id: 'h:leaf',
        kind: 'host',
        host_id: 'h2',
        name: 'LEAF',
        x: 740,
        y: 320,
        meta: {
          os: 'linux',
          local_ip: '10.1.1.9',
          lateral_parent: 'h1',
          lateral_depth: 2,
          mode: 'socks5',
          status: 'waiting'
        }
      },
      {
        id: 'plan:p1',
        kind: 'host',
        name: 'PLANNED',
        x: 420,
        y: 320,
        meta: { planned: true, os: 'linux', local_ip: '10.2.2.2' }
      }
    ],
    edges: [
      {
        id: 'e:attach',
        from: 'w:proxy-1',
        to: 'h:win7',
        kind: 'attach',
        status: 'active',
        label: '30001 → 127.0.0.1:3389'
      },
      {
        id: 'e:lateral',
        from: 'h:win7',
        to: 'h:leaf',
        kind: 'lateral',
        status: 'active'
      },
      {
        id: 'e:plan',
        from: 'h:win7',
        to: 'plan:p1',
        kind: 'probe',
        planned: true,
        status: 'pending',
        probe_target: '192.168.178.162:445'
      }
    ]
  }
}

/**
 * 挂载画布。
 *
 * mounted 时会自动 fit 一次（缩放/平移未知）；交互类用例统一重置到 1:1，
 * 这样世界坐标 = 客户端坐标，断言可以写死。
 */
async function mountGraph(props = {}) {
  const wrapper = mount(ProxyTopGraph, {
    props: Object.assign({ graph: graphFixture() }, props)
  })
  await wrapper.vm.$nextTick()
  await wrapper.vm.$nextTick()
  wrapper.vm.scale = 1
  wrapper.vm.tx = 0
  wrapper.vm.ty = 0
  await wrapper.vm.$nextTick()
  return wrapper
}

function nodeByName(wrapper, name) {
  return wrapper.findAll('.ptg-node').find((n) => n.text().includes(name))
}

describe('ProxyTopGraph 渲染', () => {
  it('渲染节点卡片、3D 图标、贝塞尔边与中部标签', async () => {
    const wrapper = await mountGraph()
    expect(wrapper.findAll('.ptg-node')).toHaveLength(4)
    // 图标角色：代理节点 / 已代理主机 / SOCKS5 出口 / 计划主机
    const roles = wrapper
      .findAll('.ptg-node-icon svg')
      .map((svg) => svg.attributes('data-role'))
    expect(roles).toEqual(['worker', 'host', 'socks', 'planned'])
    expect(wrapper.findAll('.ptg-edge')).toHaveLength(3)
    expect(wrapper.findAll('.ptg-edge-label')).toHaveLength(3)

    const text = wrapper.text()
    expect(text).toContain('proxy-1')
    expect(text).toContain('10.0.0.5:27006')
    expect(text).toContain('端口 20000–60000')
    expect(text).toContain('WIN7-TEST')
    expect(text).toContain('192.168.178.162')
    expect(text).toContain('SOCKS5')
    expect(text).toContain('30001 → 127.0.0.1:3389')
    expect(text).toContain('横向链路')
    expect(text).toContain('探测 192.168.178.162:445')
  })

  it('状态角标按节点状态渲染', async () => {
    const wrapper = await mountGraph()
    expect(nodeByName(wrapper, 'WIN7-TEST').find('.ptg-status').text()).toBe('转发中')
    expect(nodeByName(wrapper, 'proxy-1').find('.ptg-status').text()).toBe('在线')
    expect(nodeByName(wrapper, 'LEAF').find('.ptg-status').text()).toBe('等待接入')
    expect(nodeByName(wrapper, 'PLANNED').find('.ptg-status').text()).toBe('待建')
    expect(nodeByName(wrapper, 'PLANNED').classes()).toContain('is-planned')
  })

  it('边按状态应用线型 class（活跃 / 计划）', async () => {
    const wrapper = await mountGraph()
    expect(wrapper.findAll('.ptg-edge-group.edge-active')).toHaveLength(2)
    expect(wrapper.findAll('.ptg-edge-group.edge-planned')).toHaveLength(1)
  })

  it('活跃边渲染沿路径移动的发光粒子，计划边只保留静态虚线', async () => {
    const wrapper = await mountGraph()
    // 夹具里 2 条 active 边，每条 2 颗粒子；planned 边不渲染粒子
    const particles = wrapper.findAll('.ptg-edge-flow')
    expect(particles).toHaveLength(4)
    const html = particles[0].html()
    expect(html).toContain('animateMotion')
    expect(html).toMatch(/repeatCount="indefinite"|repeatcount="indefinite"/i)
    expect(html).toContain('path="M ')
    // 计划边没有粒子
    const planned = wrapper.find('.ptg-edge-group.edge-planned')
    expect(planned.findAll('.ptg-edge-flow')).toHaveLength(0)
    // 活跃边有底光，计划边没有
    expect(wrapper.findAll('.ptg-edge-glow')).toHaveLength(2)
  })

  it('画布「✦」可关闭连接线动效：粒子消失并记忆偏好', async () => {
    const wrapper = await mountGraph()
    expect(wrapper.find('.proxy-top-graph').classes()).not.toContain('is-motion-off')
    await wrapper.find('.ptg-ctrl-motion').trigger('click')
    expect(wrapper.find('.proxy-top-graph').classes()).toContain('is-motion-off')
    expect(wrapper.findAll('.ptg-edge-flow')).toHaveLength(0)
    expect(window.localStorage.getItem('xt_proxy_top_motion')).toBe('0')

    // 再点一次开启
    await wrapper.find('.ptg-ctrl-motion').trigger('click')
    expect(wrapper.findAll('.ptg-edge-flow')).toHaveLength(4)
    expect(window.localStorage.getItem('xt_proxy_top_motion')).toBe('1')
  })

  it('记忆为关闭动效时首帧就不渲染粒子', async () => {
    window.localStorage.setItem('xt_proxy_top_motion', '0')
    const wrapper = await mountGraph()
    expect(wrapper.find('.proxy-top-graph').classes()).toContain('is-motion-off')
    expect(wrapper.findAll('.ptg-edge-flow')).toHaveLength(0)
  })

  it('空图显示引导文案而不是空白画布', async () => {
    const wrapper = await mountGraph({ graph: { nodes: [], edges: [] } })
    expect(wrapper.find('.ptg-empty').exists()).toBe(true)
    expect(wrapper.text()).toContain('在左侧勾选待建主机（或拖入画布）')
    expect(wrapper.findAll('.ptg-node')).toHaveLength(0)
  })

  it('图例用同一套图标与边状态 class', async () => {
    const wrapper = await mountGraph()
    expect(wrapper.findAll('.ptg-legend svg')).toHaveLength(7)
    expect(wrapper.findAll('.ptg-lg-line')).toHaveLength(6)
    expect(wrapper.find('.ptg-legend').text()).toContain('代理节点')
    expect(wrapper.find('.ptg-legend').text()).toContain('失败')
  })

  it('focus 高亮指定节点', async () => {
    const wrapper = await mountGraph({ focus: 'h:win7' })
    const focused = wrapper.findAll('.ptg-node.is-focus')
    expect(focused).toHaveLength(1)
    expect(focused[0].text()).toContain('WIN7-TEST')
  })

  it('失败节点红色描边、失败边加粗并带两端脉冲，tooltip 显示错误', async () => {
    // 面板把执行进度合并进图：节点用 runStatus、边用 runError（与 ProxyTopPanel 一致）
    const edge = {
      id: 'e:bad',
      from: 'w:f',
      to: 'h:f',
      kind: 'attach',
      status: 'failed',
      label: '30001 → 1.2.3.4:22',
      runError: '目标不可达'
    }
    const graph = {
      nodes: [
        { id: 'w:f', kind: 'worker', name: 'proxy-f', x: 100, y: 100, meta: { public_addr: '10.0.0.5:27006' } },
        { id: 'h:f', kind: 'host', name: 'FAILED', x: 420, y: 100, runStatus: 'failed', meta: { os: 'linux', local_ip: '10.0.0.9' } }
      ],
      edges: [edge]
    }
    const wrapper = await mountGraph({ graph })
    expect(wrapper.findAll('.ptg-node.is-failed')).toHaveLength(1)
    expect(nodeByName(wrapper, 'FAILED').find('.ptg-node-icon svg').attributes('data-role')).toBe(
      'failed'
    )
    expect(wrapper.findAll('.ptg-edge-group.edge-failed')).toHaveLength(1)
    expect(wrapper.findAll('.ptg-edge-pulse')).toHaveLength(2)

    wrapper.vm.showEdgeTip({ clientX: 120, clientY: 140 }, edge)
    await wrapper.vm.$nextTick()
    const tip = wrapper.find('.ptg-tip')
    expect(tip.exists()).toBe(true)
    expect(tip.text()).toContain('目标不可达')
    expect(tip.text()).toContain('状态：失败')
    wrapper.vm.hideEdgeTip()
    await wrapper.vm.$nextTick()
    expect(wrapper.find('.ptg-tip').exists()).toBe(false)
  })
})

describe('ProxyTopGraph 锁定态', () => {
  it('locked 时显示锁角标与锁定横幅，禁止拖动与连线', async () => {
    const wrapper = await mountGraph({ locked: true })
    expect(wrapper.find('.proxy-top-graph').classes()).toContain('is-locked')
    expect(wrapper.find('.ptg-lockbar').exists()).toBe(true)
    expect(wrapper.findAll('.ptg-lock')).toHaveLength(4)

    const worker = wrapper.vm.nodes.find((n) => n.kind === 'worker')
    wrapper.vm.onNodePointerDown(pointer(150, 150), worker)
    wrapper.vm.onPointerMove(pointer(210, 202))
    wrapper.vm.onPointerUp(pointer(210, 202))
    expect(wrapper.emitted('node-move')).toBeUndefined()

    wrapper.vm.onPortPointerDown(pointer(310, 146), worker)
    wrapper.vm.onPointerMove(pointer(500, 360))
    wrapper.vm.onPointerUp(pointer(500, 360))
    expect(wrapper.emitted('edge-create')).toBeUndefined()
  })

  it('locked 时计划边不可删除', async () => {
    const wrapper = await mountGraph({ locked: true })
    await wrapper.find('.ptg-edge-group.edge-planned .ptg-edge-hit').trigger('dblclick')
    expect(wrapper.emitted('edge-delete')).toBeUndefined()
  })
})

describe('ProxyTopGraph 节点拖动', () => {
  it('拖动结束按 8px 网格吸附并 emit node-move', async () => {
    const wrapper = await mountGraph()
    const worker = wrapper.vm.nodes.find((n) => n.kind === 'worker')
    // 节点位于 (100,100)，按下点 (150,150) => 指针相对节点偏移 (50,50)
    wrapper.vm.onNodePointerDown(pointer(150, 150), worker)
    expect(wrapper.emitted('node-select')[0]).toEqual(['w:proxy-1'])
    await wrapper.vm.$nextTick()
    expect(wrapper.find('.ptg-node.is-dragging').exists()).toBe(true)

    // 指针移到 (210,202) => 节点目标 (160,152)，恰好落在 8px 网格上
    wrapper.vm.onPointerMove(pointer(210, 202))
    await wrapper.vm.$nextTick()
    wrapper.vm.onPointerUp(pointer(210, 202))

    expect(wrapper.emitted('node-move')[0]).toEqual([{ id: 'w:proxy-1', x: 160, y: 152 }])
    const style = nodeByName(wrapper, 'proxy-1').attributes('style')
    expect(style).toContain('left: 160px')
    expect(style).toContain('top: 152px')
  })

  it('吸附到最近的 8px 网格', async () => {
    const wrapper = await mountGraph()
    const worker = wrapper.vm.nodes.find((n) => n.kind === 'worker')
    wrapper.vm.onNodePointerDown(pointer(150, 150), worker)
    // 目标 (166.5,151.2) => 吸附 (168,152)
    wrapper.vm.onPointerMove(pointer(216.5, 201.2))
    wrapper.vm.onPointerUp(pointer(216.5, 201.2))
    expect(wrapper.emitted('node-move')[0]).toEqual([{ id: 'w:proxy-1', x: 168, y: 152 }])
  })

  it('缩放/平移后拖动仍按世界坐标换算并吸附', async () => {
    const wrapper = await mountGraph()
    wrapper.vm.scale = 2
    wrapper.vm.tx = 10
    wrapper.vm.ty = 10
    await wrapper.vm.$nextTick()
    const worker = wrapper.vm.nodes.find((n) => n.kind === 'worker')
    // 节点世界坐标 (100,100) 在 scale=2、tx=ty=10 下屏幕位置为 (210,210)
    // 指针按下 (250,250) => 世界 (120,120)，偏移 (20,20)
    wrapper.vm.onNodePointerDown(pointer(250, 250), worker)
    // 指针移到 (310,310) => 世界 (150,150) => 节点目标 (130,130) => 吸附 (128,128)
    wrapper.vm.onPointerMove(pointer(310, 310))
    wrapper.vm.onPointerUp(pointer(310, 310))
    expect(wrapper.emitted('node-move')[0]).toEqual([{ id: 'w:proxy-1', x: 128, y: 128 }])
  })

  it('没有实际位移就不 emit node-move', async () => {
    const wrapper = await mountGraph()
    const worker = wrapper.vm.nodes.find((n) => n.kind === 'worker')
    wrapper.vm.onNodePointerDown(pointer(150, 150), worker)
    wrapper.vm.onPointerUp(pointer(150, 150))
    expect(wrapper.emitted('node-move')).toBeUndefined()
  })
})

describe('ProxyTopGraph 拖线建边', () => {
  it('拖到目标节点松手 emit edge-create，并在拖动中高亮目标', async () => {
    const wrapper = await mountGraph()
    const leaf = wrapper.vm.nodes.find((n) => n.id === 'h:leaf')

    // 计划边只允许主机之间：h:leaf 输出端口 -> 计划主机输入端口
    wrapper.vm.onPortPointerDown(pointer(950, 366), leaf)
    wrapper.vm.onPointerMove(pointer(500, 360))
    expect(wrapper.vm.linking.targetId).toBe('plan:p1')
    await wrapper.vm.$nextTick()
    expect(wrapper.findAll('.ptg-node.is-link-target')).toHaveLength(1)

    wrapper.vm.onPointerUp(pointer(500, 360))
    expect(wrapper.emitted('edge-create')[0]).toEqual([{ from: 'h:leaf', to: 'plan:p1' }])
    expect(wrapper.vm.linking).toBeNull()
  })

  it('本地过滤自环、同向重复与非主机之间的连线', async () => {
    const wrapper = await mountGraph()
    const planned = wrapper.vm.nodes.find((n) => n.meta && n.meta.planned)
    const win7 = wrapper.vm.nodes.find((n) => n.id === 'h:win7')
    const leaf = wrapper.vm.nodes.find((n) => n.id === 'h:leaf')
    const worker = wrapper.vm.nodes.find((n) => n.kind === 'worker')

    // 自环：从计划主机输出端口拖回自身
    wrapper.vm.onPortPointerDown(pointer(630, 366), planned)
    wrapper.vm.onPointerMove(pointer(500, 360))
    wrapper.vm.onPointerUp(pointer(500, 360))

    // 同向重复：h:win7 → h:leaf 已存在 lateral 边
    wrapper.vm.onPortPointerDown(pointer(630, 166), win7)
    wrapper.vm.onPointerMove(pointer(800, 360))
    wrapper.vm.onPointerUp(pointer(800, 360))

    // 非计划边：worker→host 不由操作员手工建立（真实 attach 边来自后端台账）
    wrapper.vm.onPortPointerDown(pointer(310, 146), worker)
    wrapper.vm.onPointerMove(pointer(500, 360))
    wrapper.vm.onPointerUp(pointer(500, 360))

    expect(wrapper.emitted('edge-create')).toBeUndefined()
    expect(leaf).toBeTruthy()
  })
})

describe('ProxyTopGraph 选中与删除', () => {
  it('点击边 emit edge-select 并高亮；空白处按下取消选中', async () => {
    const wrapper = await mountGraph()
    await wrapper.findAll('.ptg-edge-hit')[0].trigger('click')
    expect(wrapper.emitted('edge-select')[0]).toEqual(['e:attach'])
    await wrapper.vm.$nextTick()
    expect(wrapper.findAll('.ptg-edge-group.is-selected')).toHaveLength(1)

    wrapper.vm.onCanvasPointerDown({
      target: null,
      clientX: 5,
      clientY: 5,
      button: 0,
      preventDefault() {},
      stopPropagation() {}
    })
    const emitted = wrapper.emitted('edge-select')
    expect(emitted[emitted.length - 1]).toEqual([''])
    wrapper.vm.onPointerUp(pointer(5, 5))
  })

  it('选中计划边后按 Delete emit edge-delete；真实边不可删', async () => {
    const wrapper = await mountGraph()
    await wrapper.find('.ptg-edge-group.edge-planned .ptg-edge-hit').trigger('click')
    wrapper.vm.onKeyDown({ key: 'Delete', target: { tagName: 'DIV' }, preventDefault() {} })
    expect(wrapper.emitted('edge-delete')[0]).toEqual(['e:plan'])

    // 选中的是真实边时 Delete 不生效
    const wrapper2 = await mountGraph()
    await wrapper2.findAll('.ptg-edge-hit')[0].trigger('click')
    wrapper2.vm.onKeyDown({ key: 'Delete', target: { tagName: 'DIV' }, preventDefault() {} })
    expect(wrapper2.emitted('edge-delete')).toBeUndefined()
  })

  it('双击计划边 emit edge-delete；双击真实边只选中', async () => {
    const wrapper = await mountGraph()
    await wrapper.find('.ptg-edge-group.edge-planned .ptg-edge-hit').trigger('dblclick')
    expect(wrapper.emitted('edge-delete')[0]).toEqual(['e:plan'])

    const wrapper2 = await mountGraph()
    await wrapper2.findAll('.ptg-edge-hit')[0].trigger('dblclick')
    expect(wrapper2.emitted('edge-delete')).toBeUndefined()
    expect(wrapper2.emitted('edge-select')[0]).toEqual(['e:attach'])
  })
})

describe('ProxyTopGraph 左侧主机拖入', () => {
  it('dragover 接受自定义类型，drop 按画布坐标 emit drop-host', async () => {
    const wrapper = await mountGraph()
    const host = {
      host_id: 'h9',
      hostname: 'NEWHOST',
      local_ip: '10.0.0.9',
      os: 'windows',
      online: true
    }
    const dataTransfer = {
      types: ['x-proxy-host'],
      dropEffect: '',
      getData: (type) => (type === 'x-proxy-host' ? JSON.stringify(host) : '')
    }
    wrapper.vm.onDragOver({ dataTransfer, preventDefault() {}, clientX: 400, clientY: 300 })
    expect(wrapper.vm.dragOver).toBe(true)
    await wrapper.vm.$nextTick()
    expect(wrapper.find('.ptg-drophint').exists()).toBe(true)

    wrapper.vm.onDrop({ dataTransfer, preventDefault() {}, clientX: 400, clientY: 300 })
    // 以落点为中心并吸附 8px：(400-105, 300-46) => (296, 256)
    expect(wrapper.emitted('drop-host')[0]).toEqual([{ host, x: 296, y: 256 }])
    expect(wrapper.vm.dragOver).toBe(false)
  })

  it('非法载荷与锁定态都不 emit drop-host', async () => {
    const wrapper = await mountGraph()
    const bad = { types: ['x-proxy-host'], dropEffect: '', getData: () => '{not-json' }
    wrapper.vm.onDrop({ dataTransfer: bad, preventDefault() {}, clientX: 400, clientY: 300 })
    expect(wrapper.emitted('drop-host')).toBeUndefined()

    const locked = await mountGraph({ locked: true })
    const good = {
      types: ['x-proxy-host'],
      dropEffect: '',
      getData: () => JSON.stringify({ host_id: 'h9' })
    }
    locked.vm.onDrop({ dataTransfer: good, preventDefault() {}, clientX: 400, clientY: 300 })
    expect(locked.emitted('drop-host')).toBeUndefined()
  })
})

describe('ProxyTopGraph 视图变换', () => {
  it('缩放按钮与滚轮改变倍数并在上下限处夹紧', async () => {
    const wrapper = await mountGraph()
    wrapper.vm.zoomBy(1)
    expect(wrapper.vm.scale).toBeCloseTo(1.2, 5)
    wrapper.vm.zoomBy(-1)
    expect(wrapper.vm.scale).toBeCloseTo(1, 5)

    wrapper.vm.onWheel({ deltaY: -100, clientX: 300, clientY: 200 })
    expect(wrapper.vm.scale).toBeGreaterThan(1)

    wrapper.vm.scale = 2.5
    wrapper.vm.zoomBy(1)
    expect(wrapper.vm.scale).toBe(2.5)
  })

  it('fit 把全部节点装进视口并更新百分比', async () => {
    const wrapper = await mountGraph()
    wrapper.vm.scale = 2
    wrapper.vm.tx = 100
    wrapper.vm.ty = 100
    wrapper.vm.fit()
    expect(wrapper.vm.scale).toBeGreaterThan(0)
    wrapper.vm.layoutNodes.forEach((n) => {
      const sx = n.x * wrapper.vm.scale + wrapper.vm.tx
      const sy = n.y * wrapper.vm.scale + wrapper.vm.ty
      expect(sx).toBeGreaterThanOrEqual(0)
      expect(sy).toBeGreaterThanOrEqual(0)
      expect(sx + 210 * wrapper.vm.scale).toBeLessThanOrEqual(wrapper.vm.view.w + 1)
      expect(sy + 92 * wrapper.vm.scale).toBeLessThanOrEqual(wrapper.vm.view.h + 1)
    })
    await wrapper.vm.$nextTick()
    expect(wrapper.find('.ptg-zoom-pct').text()).toBe(
      Math.round(wrapper.vm.scale * 100) + '%'
    )
  })

  it('隐藏页签里挂载量到 0 时，拿到首个真实视口尺寸后自动重新适配', async () => {
    const wrapper = await mountGraph()
    const el = wrapper.vm.$refs.viewport
    // 模拟页签未激活挂载：clientWidth/Height 为 0，先按兜底尺寸 fit 一次
    Object.defineProperty(el, 'clientWidth', { value: 0, configurable: true })
    Object.defineProperty(el, 'clientHeight', { value: 0, configurable: true })
    wrapper.vm._viewReady = false
    wrapper.vm.measureViewport()
    expect(wrapper.vm.view).toEqual({ w: 960, h: 560 })

    // 页签激活后量到真实尺寸：补一次 fit，避免右侧节点被裁掉
    const fitSpy = vi.spyOn(wrapper.vm, 'fit')
    Object.defineProperty(el, 'clientWidth', { value: 900, configurable: true })
    Object.defineProperty(el, 'clientHeight', { value: 500, configurable: true })
    wrapper.vm.measureViewport()
    await wrapper.vm.$nextTick()
    expect(wrapper.vm.view).toEqual({ w: 900, h: 500 })
    expect(fitSpy).toHaveBeenCalledTimes(1)
  })

  it('空白处拖拽平移画布', async () => {
    const wrapper = await mountGraph()
    wrapper.vm.onCanvasPointerDown({
      target: null,
      clientX: 10,
      clientY: 10,
      button: 0,
      preventDefault() {},
      stopPropagation() {}
    })
    wrapper.vm.onPointerMove({ clientX: 60, clientY: 30 })
    wrapper.vm.onPointerUp({ clientX: 60, clientY: 30 })
    expect(wrapper.vm.tx).toBe(50)
    expect(wrapper.vm.ty).toBe(20)
  })

  it('空图 fit 重置为单位视图', async () => {
    const wrapper = await mountGraph({ graph: { nodes: [], edges: [] } })
    wrapper.vm.scale = 1.8
    wrapper.vm.tx = 40
    wrapper.vm.fit()
    expect(wrapper.vm.scale).toBe(1)
    expect(wrapper.vm.tx).toBe(0)
    expect(wrapper.vm.ty).toBe(0)
  })
})
