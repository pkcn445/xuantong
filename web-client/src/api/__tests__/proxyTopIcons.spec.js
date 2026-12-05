import { describe, it, expect } from 'vitest'
import {
  PROXY_TOP_EDGE_CLASS,
  PROXY_TOP_ICON_ROLES,
  PROXY_TOP_NODE_H,
  PROXY_TOP_NODE_W,
  proxyTopEdgeClass,
  proxyTopEdgeMid,
  proxyTopEdgePath,
  proxyTopIconDataUri,
  proxyTopIconSvg,
  proxyTopNodeOnline,
  proxyTopNodeOs,
  proxyTopNodeRole,
  proxyTopNodeStatus
} from '../proxyTopIcons'

/** 取出图标 SVG 里实体部分（忽略状态角标等外层差异）。 */
function bodyOf(svg) {
  const start = svg.indexOf('<g class="pt3d-body"')
  if (start < 0) return ''
  return svg.slice(start, svg.indexOf('</g>', start))
}

/** 去掉全部 paint 属性，只留几何与 class。 */
function stripPaint(fragment) {
  return fragment.replace(/\s(?:fill|stroke|stop-color|color|opacity|fill-opacity)="[^"]*"/g, '')
}

describe('proxyTopIconSvg', () => {
  it('七个角色都产出非空的内联 SVG，且带填充与角色标记', () => {
    expect(PROXY_TOP_ICON_ROLES).toEqual([
      'worker',
      'host',
      'planned',
      'socks',
      'relay',
      'failed',
      'tower'
    ])
    PROXY_TOP_ICON_ROLES.forEach((role) => {
      const svg = proxyTopIconSvg(role)
      expect(svg.startsWith('<svg')).toBe(true)
      expect(svg.endsWith('</svg>')).toBe(true)
      expect(svg).toContain('viewBox="0 0 48 48"')
      expect(svg).toContain('fill=')
      expect(svg).toContain(`data-role="${role}"`)
      expect(svg).toContain('data-online="1"')
    })
  })

  it('图标是纯 ASCII 内联字符串，可安全走 btoa 编码', () => {
    PROXY_TOP_ICON_ROLES.forEach((role) => {
      // eslint-disable-next-line no-control-regex
      expect(/^[\x00-\x7f]*$/.test(proxyTopIconSvg(role))).toBe(true)
    })
  })

  it('small 参数输出图例缩略尺寸，缺省为画布尺寸', () => {
    expect(proxyTopIconSvg('worker', { small: true })).toContain('width="20" height="20"')
    expect(proxyTopIconSvg('worker', { size: 'small' })).toContain('width="20" height="20"')
    expect(proxyTopIconSvg('worker')).toContain('width="44" height="44"')
  })

  it('离线只换灰色配色，实体几何与在线逐字一致', () => {
    const online = proxyTopIconSvg('host', { os: 'linux', online: true })
    const offline = proxyTopIconSvg('host', { os: 'linux', online: false })
    expect(online).toContain('#12d89a')
    expect(offline).toContain('#5f6f85')
    expect(stripPaint(bodyOf(offline))).toBe(stripPaint(bodyOf(online)))
  })

  it('角色/平台用不同的立体几何区分', () => {
    // 代理节点：机柜 + 天线 + 两道信号波
    expect(proxyTopIconSvg('worker')).toContain('pt3d-signal')
    expect(proxyTopIconSvg('worker')).toContain('pt3d-mast')
    // Windows：显示器（发光屏幕面）
    expect(proxyTopIconSvg('host', { os: 'windows' })).toContain('pt3d-screen')
    // Linux：服务器机柜（模块槽）
    expect(proxyTopIconSvg('host', { os: 'linux' })).toContain('pt3d-bay')
    expect(proxyTopIconSvg('host', { os: 'linux' })).not.toContain('pt3d-screen')
    // macOS：笔记本（立起的屏盖）
    expect(proxyTopIconSvg('host', { os: 'darwin' })).toContain('pt3d-lid')
    // 计划主机：虚线玻璃态 + 虚线外环
    expect(proxyTopIconSvg('planned')).toContain('pt3d-plan')
    expect(proxyTopIconSvg('planned')).toContain('stroke-dasharray')
    expect(proxyTopIconSvg('planned')).toContain('pt3d-halo')
    // SOCKS5 出口：传送门圆环
    expect(proxyTopIconSvg('socks')).toContain('pt3d-portal')
    // 横向下级：小机柜的散热槽
    expect(proxyTopIconSvg('relay')).toContain('pt3d-vent')
    // 失败：红色基色 + 告警三角
    expect(proxyTopIconSvg('failed')).toContain('#f2555a')
    expect(proxyTopIconSvg('failed')).toContain('pt3d-alert')
    // 互联塔：桥接梁 + 信号波
    expect(proxyTopIconSvg('tower')).toContain('pt3d-bridge')
    expect(proxyTopIconSvg('tower')).toContain('pt3d-signal')
  })

  it('未知角色与历史别名回落 host，os 大小写/别名归一', () => {
    expect(proxyTopIconSvg('unknown-role')).toContain('data-role="host"')
    expect(proxyTopIconSvg('entry')).toContain('data-role="host"')
    expect(proxyTopIconSvg('host', { os: 'Windows' })).toContain('data-os="windows"')
    expect(proxyTopIconSvg('host', { os: 'macOS' })).toContain('data-os="darwin"')
    expect(proxyTopIconSvg('host', { os: 'ubuntu-linux' })).toContain('data-os="linux"')
    expect(proxyTopIconSvg('host', { os: 'freebsd' })).toContain('data-os="windows"')
  })

  it('data-uri 编码带 image:// 前缀且可解回同一份 SVG', () => {
    const svg = proxyTopIconSvg('worker', { small: true })
    const uri = proxyTopIconDataUri(svg)
    expect(uri.startsWith('image://data:image/svg+xml;base64,')).toBe(true)
    expect(atob(uri.replace('image://data:image/svg+xml;base64,', ''))).toBe(svg)
  })
})

describe('proxyTopEdgeClass', () => {
  it('按状态映射到画布/图例共用的 class', () => {
    expect(proxyTopEdgeClass('active')).toBe('edge-active')
    expect(proxyTopEdgeClass('pending')).toBe('edge-pending')
    expect(proxyTopEdgeClass('running')).toBe('edge-running')
    expect(proxyTopEdgeClass('success')).toBe('edge-success')
    expect(proxyTopEdgeClass('failed')).toBe('edge-failed')
    expect(proxyTopEdgeClass('lateral')).toBe('edge-lateral')
    expect(proxyTopEdgeClass('ACTIVE')).toBe('edge-active')
  })

  it('计划边用独立的蓝色虚线 class，但执行态优先于 planned', () => {
    expect(proxyTopEdgeClass('pending', true)).toBe('edge-planned')
    expect(proxyTopEdgeClass('', true)).toBe('edge-planned')
    expect(proxyTopEdgeClass('running', true)).toBe('edge-running')
    expect(proxyTopEdgeClass('success', true)).toBe('edge-success')
    expect(proxyTopEdgeClass('failed', true)).toBe('edge-failed')
    expect(proxyTopEdgeClass('active', true)).toBe('edge-active')
  })

  it('未知状态回落到灰色虚线，映射表覆盖全部图例 class', () => {
    expect(proxyTopEdgeClass('whatever')).toBe('edge-pending')
    expect(proxyTopEdgeClass('')).toBe('edge-pending')
    const values = Object.values(PROXY_TOP_EDGE_CLASS)
    expect(values).toContain('edge-active')
    expect(values).toContain('edge-planned')
    expect(values).toContain('edge-lateral')
    values.forEach((v) => expect(typeof v).toBe('string'))
  })
})

describe('proxyTopEdgePath / proxyTopEdgeMid', () => {
  it('生成水平出线的三次贝塞尔路径', () => {
    const d = proxyTopEdgePath({ x: 0, y: 0 }, { x: 200, y: 100 })
    expect(d).toBe('M 0 0 C 110 0 90 100 200 100')
  })

  it('反向边形成外扩回环而不是直线', () => {
    expect(proxyTopEdgePath({ x: 200, y: 0 }, { x: 0, y: 0 })).toBe(
      'M 200 0 C 90 0 110 0 0 0'
    )
  })

  it('近垂直边向右绕行，避免贝塞尔退化成直线', () => {
    expect(proxyTopEdgePath({ x: 100, y: 0 }, { x: 100, y: 200 })).toBe(
      'M 100 0 C 156 0 156 200 100 200'
    )
  })

  it('曲线中点用于边标签定位', () => {
    expect(proxyTopEdgeMid({ x: 0, y: 0 }, { x: 200, y: 0 })).toEqual({ x: 100, y: 0 })
    expect(proxyTopEdgeMid({ x: 100, y: 0 }, { x: 100, y: 200 })).toEqual({ x: 142, y: 100 })
    // 起终点重合也走垂直回环，中点落在回环右侧
    expect(proxyTopEdgeMid({ x: 0, y: 0 }, { x: 0, y: 0 })).toEqual({ x: 42, y: 0 })
  })

  it('缺省端点不抛错，坐标落到原点', () => {
    expect(proxyTopEdgePath()).toBe('M 0 0 C 56 0 56 0 0 0')
    expect(() => proxyTopEdgeMid()).not.toThrow()
  })

  it('节点卡片尺寸为正数常量（画布与测试共用）', () => {
    expect(PROXY_TOP_NODE_W).toBeGreaterThan(0)
    expect(PROXY_TOP_NODE_H).toBeGreaterThan(0)
  })
})

describe('proxyTopNodeRole / 状态推导', () => {
  it('按节点类型、计划态与 SOCKS5 模式选择图标角色', () => {
    expect(proxyTopNodeRole({ id: 'w', kind: 'worker' })).toBe('worker')
    expect(proxyTopNodeRole({ id: 'h', kind: 'host' })).toBe('host')
    expect(proxyTopNodeRole({ id: 'p', kind: 'host', meta: { planned: true } })).toBe('planned')
    // 归一化后的计划节点把 planned/mode 提到顶层（ProxyTopPanel 消费的形态）
    expect(proxyTopNodeRole({ id: 'p2', kind: 'host', planned: true })).toBe('planned')
    expect(proxyTopNodeRole({ id: 's', kind: 'host', meta: { mode: 'socks5' } })).toBe('socks')
    expect(proxyTopNodeRole({ id: 's2', kind: 'host', mode: 'socks5' })).toBe('socks')
    expect(
      proxyTopNodeRole({ id: 'l', kind: 'host', meta: { lateral_parent: 'p1', lateral_depth: 1 } })
    ).toBe('relay')
    expect(proxyTopNodeRole({ id: 'l2', kind: 'host', meta: { lateral_depth: 3 } })).toBe('relay')
    expect(proxyTopNodeRole({ id: 'l3', kind: 'host', lateralParent: 'p1', lateralDepth: 2 })).toBe(
      'relay'
    )
    expect(proxyTopNodeRole({ id: 'f', kind: 'host', status: 'failed' })).toBe('failed')
    expect(proxyTopNodeRole({ id: 'f2', kind: 'host', runStatus: 'failed' })).toBe('failed')
    expect(proxyTopNodeRole({ id: 't', kind: 'tower' })).toBe('tower')
    expect(proxyTopNodeRole({ id: 'w2', kind: 'worker', meta: { upstream: true } })).toBe('tower')
    expect(proxyTopNodeRole(null)).toBe('host')
  })

  it('失败态优先于计划态，显式 icon_role 覆盖推导', () => {
    expect(
      proxyTopNodeRole({ id: 'x', kind: 'host', meta: { planned: true }, status: 'failed' })
    ).toBe('failed')
    expect(proxyTopNodeRole({ id: 'x', kind: 'host', meta: { icon_role: 'tower' } })).toBe('tower')
    expect(proxyTopNodeRole({ id: 'x', kind: 'host', icon_role: 'socks' })).toBe('socks')
  })

  it('状态兼容 runStatus / status / plan_status / progress.status / meta.status', () => {
    expect(proxyTopNodeStatus({ runStatus: 'failed', status: 'forwarding' })).toBe('failed')
    expect(proxyTopNodeStatus({ status: 'running' })).toBe('running')
    expect(proxyTopNodeStatus({ plan_status: 'failed' })).toBe('failed')
    expect(proxyTopNodeStatus({ progress: { status: 'success' } })).toBe('success')
    expect(proxyTopNodeStatus({ meta: { status: 'forwarding' } })).toBe('forwarding')
    expect(proxyTopNodeStatus(null)).toBe('')
  })

  it('在线判定：显式 offline / 关闭状态视为离线', () => {
    expect(proxyTopNodeOnline({})).toBe(true)
    expect(proxyTopNodeOnline({ online: false })).toBe(false)
    expect(proxyTopNodeOnline({ meta: { online: false } })).toBe(false)
    expect(proxyTopNodeOnline({ status: 'offline' })).toBe(false)
    expect(proxyTopNodeOnline({ status: 'failed' })).toBe(true)
  })

  it('平台字段兼容 os / os_type / meta 两处', () => {
    expect(proxyTopNodeOs({ meta: { os: 'windows' } })).toBe('windows')
    expect(proxyTopNodeOs({ os: 'linux' })).toBe('linux')
    expect(proxyTopNodeOs({ os_type: 'darwin' })).toBe('darwin')
    expect(proxyTopNodeOs(null)).toBe('')
  })
})
