import { describe, it, expect } from 'vitest'
import {
  proxyForwardView,
  proxyTransportView,
  proxyModeLabel,
  proxyExitLabel,
  proxyRelayLabel,
  proxyUpstreamView,
  proxyTopGraphView,
  proxyTopStatusView,
  proxyPlanNode,
  proxyPlanEdge,
  proxyDefaultProbePort,
  normalizeProxyTopProgress,
  proxyTopStatusMeta,
  proxyTopStepMeta,
  taskView
} from '@/api/normalize'

describe('代理转发模式矩阵归一', () => {
  it('旧转发行没有模式字段时回落 port/beacon/direct', () => {
    const view = proxyForwardView({
      id: 'f1',
      listen_port: 30001,
      target: '10.0.0.9:3389',
      status: 'forwarding'
    })
    expect(view.mode).toBe('port')
    expect(view.modeLabel).toBe('固定目标')
    expect(view.socks5).toBe(false)
    expect(view.exitMode).toBe('beacon')
    expect(view.exitLabel).toBe('后门出口')
    expect(view.relayTransport).toBe('direct')
  })

  it('SOCKS5 + 上游通道行透出模式/出口/通道名', () => {
    const view = proxyForwardView({
      id: 'f2',
      mode: 'socks5',
      exit_mode: 'upstream',
      upstream_link_id: 'l1',
      upstream_link_name: 'proxy-b',
      relay_transport: 'lateral',
      socks5: true
    })
    expect(view.socks5).toBe(true)
    expect(view.modeLabel).toBe('SOCKS5')
    expect(view.exitMode).toBe('upstream')
    expect(view.exitLabel).toBe('上游通道')
    expect(view.exitText).toContain('proxy-b')
    expect(view.upstreamLinkId).toBe('l1')
    expect(view.relayLabel).toBe('经横向链路')
  })

  it('proxyTransportView 兼容 camelCase 与 socks5 布尔', () => {
    expect(proxyTransportView({ mode: 'port', exitMode: 'worker' }).exitLabel).toBe('节点出口')
    expect(proxyTransportView({ socks5: true }).mode).toBe('socks5')
    expect(proxyModeLabel('socks5')).toBe('SOCKS5')
    expect(proxyExitLabel('upstream')).toBe('上游通道')
    expect(proxyRelayLabel('lateral')).toBe('经横向链路')
    expect(proxyRelayLabel('')).toBe('直拨')
  })
})

describe('互联通道归一', () => {
  it('只透出元数据，不含口令字段', () => {
    const view = proxyUpstreamView({
      id: 'l1',
      name: 'proxy-b',
      peer_addr: '10.0.0.8:30002',
      peer_forward_id: 'f9',
      status: 'error',
      last_error: '握手失败',
      created_at: 1760000000,
      last_ok_at: 0,
      bytes_in: 10,
      bytes_out: 20
    })
    expect(view.peerAddr).toBe('10.0.0.8:30002')
    expect(view.statusLabel).toBe('异常')
    expect(view.lastError).toBe('握手失败')
    expect(view.createdAtText).not.toBe('-')
    expect(view.lastOkText).toBe('-')
    expect(Object.keys(view)).not.toContain('password')
    expect(JSON.stringify(view)).not.toContain('password')
  })
})

describe('代理 TOP 图归一', () => {
  const raw = {
    workers: [{ name: 'proxy-a', public_addr: '10.0.0.9:27006', online: true }],
    nodes: [
      {
        id: 'w:proxy-a',
        kind: 'worker',
        worker: 'proxy-a',
        name: 'proxy-a',
        x: 100,
        y: 200,
        meta: { public_addr: '10.0.0.9:27006', port_min: 20000, port_max: 60000 }
      },
      {
        id: 'h:1',
        kind: 'host',
        host_id: 'host-1',
        worker: 'proxy-a',
        name: 'WIN7',
        x: 420,
        y: 120,
        meta: {
          os: 'windows',
          local_ip: '192.168.1.10',
          egress_ip: '1.2.3.4',
          listen_port: 30001,
          mode: 'socks5',
          exit_mode: 'beacon',
          forward_id: 'f1',
          lateral_depth: 1
        }
      }
    ],
    edges: [
      {
        id: 'e:1',
        from: 'w:proxy-a',
        to: 'h:1',
        kind: 'attach',
        status: 'active',
        label: '30001 → 127.0.0.1:3389'
      },
      {
        id: 'plan:e:1',
        from: 'h:1',
        to: 'h:2',
        kind: 'probe',
        planned: true,
        probe_target: '192.168.1.11:445',
        status: 'pending'
      }
    ],
    unproxied_hosts: [
      {
        host_id: 'host-2',
        hostname: 'LINUX',
        local_ip: '192.168.1.11',
        remote_ip: '5.6.7.8',
        os: 'linux',
        listener: 'http-final',
        online: true
      }
    ],
    plan: { id: 'p1', status: 'failed', error: '探测失败' },
    stats: { workers: 1, hosts: 2, proxied: 1, unproxied: 1, socks5: 1 }
  }

  it('节点/边/未代理主机/统计全量归一', () => {
    const graph = proxyTopGraphView(raw)
    expect(graph.workers).toHaveLength(1)
    expect(graph.nodes).toHaveLength(2)
    const host = graph.nodes[1]
    expect(host.hostId).toBe('host-1')
    expect(host.localIp).toBe('192.168.1.10')
    expect(host.egressIp).toBe('1.2.3.4')
    expect(host.listenPort).toBe(30001)
    expect(host.mode).toBe('socks5')
    expect(host.forwardId).toBe('f1')
    // 原始 meta 保留给画布组件消费
    expect(host.meta.local_ip).toBe('192.168.1.10')
    expect(graph.edges[1].planned).toBe(true)
    expect(graph.edges[1].probeTarget).toBe('192.168.1.11:445')
    expect(graph.unproxiedHosts[0].hostId).toBe('host-2')
    expect(graph.unproxiedHosts[0].remoteIp).toBe('5.6.7.8')
    expect(graph.plan.status).toBe('failed')
    expect(graph.plan.error).toBe('探测失败')
    expect(graph.stats.links).toBe(0)
    expect(graph.stats.socks5).toBe(1)
  })

  it('后端缺 stats/plan 时给出可渲染空态', () => {
    const graph = proxyTopGraphView({})
    expect(graph.nodes).toEqual([])
    expect(graph.edges).toEqual([])
    expect(graph.unproxiedHosts).toEqual([])
    expect(graph.stats.workers).toBe(0)
    expect(graph.plan.status).toBe('draft')
  })
})

describe('代理 TOP 状态与进度归一', () => {
  it('扁平 status 应答 -> plan 视图', () => {
    const view = proxyTopStatusView({
      plan_id: 'p1',
      status: 'running',
      error: '',
      progress: {
        nodes: [{ id: 'n:h:1', ref: 'h:1', kind: 'node', title: '主机 WIN7', status: 'running', rtt_ms: 12 }],
        edges: [{ id: 'e:plan:e:1', ref: 'plan:e:1', kind: 'edge', status: 'success', rtt_ms: 35 }]
      }
    })
    expect(view.id).toBe('p1')
    expect(view.status).toBe('running')
    // 后端步骤 id 带 n:/e: 前缀，归一后按图内 id 索引（画布与进度列表对齐）
    expect(view.progress.nodes['h:1'].status).toBe('running')
    expect(view.progress.nodes['h:1'].rtt).toBe(12)
    expect(view.progress.nodes['h:1'].title).toBe('主机 WIN7')
    expect(view.progress.nodes['h:1'].stepId).toBe('n:h:1')
    expect(view.progress.edges['plan:e:1'].rtt).toBe(35)
    expect(view.progress.edges['plan:e:1'].kind).toBe('edge')
  })

  it('兼容 plan 包裹与映射形态的进度', () => {
    const view = proxyTopStatusView({
      plan: { id: 'p2', status: 'failed', error: '建链失败' },
      progress: {
        nodes: { 'h:1': { status: 'failed', error: '隧道未连上' } },
        edges: { 'e:1': 'success' }
      }
    })
    expect(view.id).toBe('p2')
    expect(view.error).toBe('建链失败')
    expect(view.progress.nodes['h:1'].error).toBe('隧道未连上')
    expect(view.progress.edges['e:1'].status).toBe('success')
  })

  it('只给 steps 时按 steps 兜底', () => {
    const progress = normalizeProxyTopProgress({
      steps: [
        { id: 'n:h:1', kind: 'node', status: 'success' },
        { id: 'e:plan:e:1', kind: 'edge', status: 'failed', error: '超时' }
      ]
    })
    expect(progress.steps).toHaveLength(2)
    expect(progress.steps[1].status).toBe('failed')
  })

  it('状态标签映射', () => {
    expect(proxyTopStatusMeta('running').label).toBe('执行中')
    expect(proxyTopStatusMeta('failed').type).toBe('danger')
    expect(proxyTopStepMeta('success').label).toBe('成功')
    expect(proxyTopStepMeta('unknown').label).toBe('unknown')
  })
})

describe('0xB5 任务内容前端兜底脱敏', () => {
  it('六段格式只掩码前两段（控制 ws 地址与转发 key）', () => {
    const view = taskView({
      id: 't1',
      type: '0xB5',
      task_content: 'ws://10.0.0.9:27006/proxy/route|0123456789abcdef|127.0.0.1:3389|f1|socks5|lateral',
      result: '',
      task_time: 1
    })
    expect(view.content).toBe('***|***|127.0.0.1:3389|f1|socks5|lateral')
    expect(view.content).not.toContain('0123456789abcdef')
    expect(view.content).not.toContain('ws://')
  })

  it('四段旧格式同样只掩码前两段', () => {
    const view = taskView({
      id: 't2',
      type: '0xB5',
      task_content: 'ws://1.2.3.4:27006/proxy/uuid|0123456789abcdef|127.0.0.1:3389|f1',
      result: '',
      task_time: 1
    })
    expect(view.content).toBe('***|***|127.0.0.1:3389|f1')
  })
})

describe('计划节点与计划边', () => {
  const host = {
    hostId: 'host-1',
    hostname: 'WIN7',
    localIp: '192.168.1.10',
    remoteIp: '1.2.3.4',
    os: 'windows',
    listener: 'http-final'
  }

  it('host -> planned 节点：id 前缀 plan:、保留台账信息', () => {
    const node = proxyPlanNode(host, 120, 90, 'plan:abc')
    expect(node.id).toBe('plan:abc')
    expect(node.kind).toBe('host')
    expect(node.planned).toBe(true)
    expect(node.x).toBe(120)
    expect(node.y).toBe(90)
    expect(node.hostId).toBe('host-1')
    expect(node.meta.planned).toBe(true)
    expect(node.meta.local_ip).toBe('192.168.1.10')
    expect(node.localIp).toBe('192.168.1.10')
    expect(node.egressIp).toBe('1.2.3.4')
  })

  it('默认探测端口：windows 445、linux 22', () => {
    expect(proxyDefaultProbePort('windows')).toBe(445)
    expect(proxyDefaultProbePort('linux')).toBe(22)
    expect(proxyDefaultProbePort('')).toBe(445)
  })

  it('计划边默认 probe_target 为目标本地 IP + 平台端口', () => {
    const from = proxyPlanNode(host, 0, 0, 'plan:a')
    const linux = proxyPlanNode(
      { hostId: 'host-2', hostname: 'LNX', localIp: '192.168.1.11', os: 'linux' },
      0,
      0,
      'plan:b'
    )
    const edge = proxyPlanEdge(from, linux, 'plan:e:1')
    expect(edge.kind).toBe('probe')
    expect(edge.planned).toBe(true)
    expect(edge.from).toBe('plan:a')
    expect(edge.to).toBe('plan:b')
    expect(edge.probe_target).toBe('192.168.1.11:22')
    // 显式传入 probe_target 时优先使用
    const custom = proxyPlanEdge(from, linux, 'plan:e:2', '192.168.1.11:445')
    expect(custom.probeTarget).toBe('192.168.1.11:445')
  })
})
