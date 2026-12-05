/**
 * 代理 TOP 画布的 3D 图标库、边几何与动画常量。
 *
 * 全部为内联 SVG（等距 2:1 dimetric 投影），不依赖外部图片/图标字体；画布组件与
 * 图例共用同一套函数，保证图例与图形永远对得上。本文件是 TOP 图标的唯一来源。
 *
 * 等距几何约定（与主机管理「网络拓扑」的图标同源）：
 *   X 轴屏幕向量 (w, w/2)（右下）、Y 轴 (-d, d/2)（左下）、Z 轴 (0, -h)（上）；
 *   每个盒体返回顶面 / 左前正面 / 右前侧面三个可见面，三档面色由基色提亮压暗得到，
 *   底部再叠一圈接地投影。离线态只把基色换成灰色，几何一字不改。
 *
 * role 取值：
 *   - 'worker'  代理节点：信号机柜（机柜 + 天线 + 信号波）
 *   - 'host'    已上线主机：按 os 渲染显示器（Windows）/ 服务器机柜（Linux）/ 笔记本（macOS）
 *   - 'planned' 计划中的主机：虚线玻璃态显示器
 *   - 'socks'   SOCKS5 动态出口：传送门圆环
 *   - 'relay'   横向下级主机：小机柜
 *   - 'failed'  失败态：红色显示器 + 告警三角
 *   - 'tower'   代理节点互联塔：双机柜 + 桥接梁 + 信号波
 */

/** 图标设计画布边长（viewBox 宽高）。 */
const ICON_BOX = 48

/** 画布上节点图标的渲染尺寸（CSS 也可以再缩放，但属性值保持一致）。 */
export const PROXY_TOP_ICON_SIZE = 44

/** 图例缩略图的渲染尺寸。 */
export const PROXY_TOP_ICON_SMALL = 20

/** 图标支持的全部角色。 */
export const PROXY_TOP_ICON_ROLES = ['worker', 'host', 'planned', 'socks', 'relay', 'failed', 'tower']

/** 历史别名（占位实现里出现过 entry；调用方也可能传 server/monitor/plan）。 */
const ROLE_ALIASES = {
  entry: 'host',
  server: 'host',
  monitor: 'host',
  plan: 'planned'
}

/** 角色基色。离线态统一换成灰色，几何不变。 */
const ICON_BASE = {
  worker: '#38bdf8',
  host: '#12d89a',
  planned: '#93a3b8',
  socks: '#a78bfa',
  relay: '#f5a524',
  failed: '#f2555a',
  tower: '#818cf8',
  offline: '#5f6f85'
}

/** 各角色的放大系数：把实体撑到画布里，视觉份量与主机拓扑图标一致。 */
const ICON_SCALE = {
  worker: 1.15,
  host: 1.3,
  planned: 1.25,
  socks: 1.1,
  relay: 1.45,
  failed: 1.15,
  tower: 1.25
}

/** 各角色实体的视觉中心（设计坐标系内），渲染时对到画布中心。 */
const ICON_FOCUS = {
  worker: [19, 27],
  host: [18, 32.5],
  planned: [18, 32.5],
  socks: [24, 26],
  relay: [21.5, 30],
  failed: [21, 30],
  tower: [22, 27]
}

/* ============================================================
 * 颜色数学
 * ============================================================ */

/** #rrggbb -> [r, g, b]。 */
function hexRgb(hex) {
  const h = String(hex).replace('#', '')
  return [
    parseInt(h.slice(0, 2), 16) || 0,
    parseInt(h.slice(2, 4), 16) || 0,
    parseInt(h.slice(4, 6), 16) || 0
  ]
}

/** 颜色混合：t=0 取 a，t=1 取 b。 */
function mixHex(a, b, t) {
  const ca = hexRgb(a)
  const cb = hexRgb(b)
  return (
    '#' +
    ca
      .map((v, i) => Math.round(v + (cb[i] - v) * t).toString(16).padStart(2, '0'))
      .join('')
  )
}

/** 角色基色 -> 各面配色：顶面最亮、左前正面居中、右前侧面最暗。 */
function isoPalette(base) {
  return {
    base,
    topHi: mixHex(base, '#ffffff', 0.42),
    topLo: mixHex(base, '#ffffff', 0.08),
    frontHi: mixHex(base, '#ffffff', 0.12),
    frontLo: mixHex(base, '#000000', 0.2),
    sideHi: mixHex(base, '#ffffff', 0.02),
    sideLo: mixHex(base, '#000000', 0.46),
    edge: mixHex(base, '#ffffff', 0.72),
    glow: mixHex(base, '#ffffff', 0.78),
    soft: mixHex(base, '#ffffff', 0.35),
    recess: mixHex(base, '#000000', 0.58),
    shadow: 'rgba(0,0,0,0.5)'
  }
}

/* ============================================================
 * 等距几何
 * ============================================================ */

/**
 * 等距（2:1 dimetric）盒体图元。
 *
 * X 轴屏幕向量 (w, w/2)（右下）、Y 轴 (-d, d/2)（左下）、Z 轴 (0, -h)（上）。
 * O 是最靠近观者的底角；返回三个可见面：顶面、左前大面、右前窄面。
 */
function isoBox(ox, oy, w, d, h) {
  const o = [ox, oy]
  const x = [ox + w, oy + w / 2]
  const y = [ox - d, oy + d / 2]
  const xy = [ox + w - d, oy + (w + d) / 2]
  const up = (p) => [p[0], p[1] - h]
  return {
    bottom: [o, x, xy, y],
    top: [o, x, xy, y].map(up),
    front: [y, xy, up(xy), up(y)],
    side: [x, xy, up(xy), up(x)]
  }
}

/** 多边形中心点。 */
function polyCenter(poly) {
  return [
    poly.reduce((s, p) => s + p[0], 0) / poly.length,
    poly.reduce((s, p) => s + p[1], 0) / poly.length
  ]
}

/** 左前大面上的点：u 沿 X（0=左，1=右），v 沿 Z（0=底，1=顶）。 */
function facePoint(box, u, v) {
  const bl = box.front[0]
  const br = box.front[1]
  const h = bl[1] - box.front[3][1]
  return [bl[0] + (br[0] - bl[0]) * u, bl[1] + (br[1] - bl[1]) * u - h * v]
}

/** 左前大面上的子矩形（模块槽、屏幕显示区等）。 */
function faceQuad(box, u0, u1, v0, v1) {
  return [facePoint(box, u0, v0), facePoint(box, u1, v0), facePoint(box, u1, v1), facePoint(box, u0, v1)]
}

/** 绕自身中心缩放多边形（顶面凹槽用）。 */
function scalePoly(poly, k) {
  const c = polyCenter(poly)
  return poly.map((p) => [c[0] + (p[0] - c[0]) * k, c[1] + (p[1] - c[1]) * k])
}

/** 多边形 -> SVG path d。 */
function polyPath(points) {
  if (!points || !points.length) return ''
  const body = points.map((p) => `${round2(p[0])},${round2(p[1])}`).join(' ')
  return `M ${body} Z`
}

/** 数字保留两位小数（去掉浮点尾巴，保证 SVG 文本稳定）。 */
function round2(n) {
  return Math.round(n * 100) / 100
}

/** 一个等距盒体的三个可见面。 */
function boxFaces(box, p, id, opts = {}) {
  const stroke = opts.stroke
    ? ` stroke="${opts.stroke}" stroke-width="${opts.sw || 0.7}" stroke-linejoin="round"`
    : ''
  const dash = opts.dash ? ` stroke-dasharray="${opts.dash}"` : ''
  const op = opts.opacity != null ? ` fill-opacity="${opts.opacity}"` : ''
  const ft = opts.fillTop || `url(#${id}-top)`
  const ff = opts.fillFront || `url(#${id}-front)`
  const fs = opts.fillSide || `url(#${id}-side)`
  const cls = opts.cls || 'pt3d-face'
  return (
    `<path class="${cls}-side" d="${polyPath(box.side)}" fill="${fs}"${op}${stroke}${dash}/>` +
    `<path class="${cls}-front" d="${polyPath(box.front)}" fill="${ff}"${op}${stroke}${dash}/>` +
    `<path class="${cls}-top" d="${polyPath(box.top)}" fill="${ft}"${op}${stroke}${dash}/>`
  )
}

/** 等距圆柱（水平圆在 2:1 投影下是 2:1 椭圆）：侧壁 + 顶面椭圆。 */
function isoDisc(cx, cy, rx, ry, h) {
  const wall =
    `M ${round2(cx - rx)} ${round2(cy)} Q ${round2(cx)} ${round2(cy + 2 * ry)} ${round2(cx + rx)} ${round2(cy)} ` +
    `L ${round2(cx + rx)} ${round2(cy + h)} Q ${round2(cx)} ${round2(cy + 2 * ry + h)} ${round2(cx - rx)} ${round2(cy + h)} Z`
  return { cx, cy, rx, ry, h, wall }
}

/* ============================================================
 * 立体实体构造器（返回 { focus, body }）
 * ============================================================ */

/** 代理节点：信号机柜（机柜 + 天线 + 两道信号波）。 */
function buildWorker(p, id) {
  const cab = isoBox(14, 36, 14, 6, 20)
  const vent = scalePoly(cab.top, 0.6)
  const bays = [
    { q: faceQuad(cab, 0.1, 0.9, 0.08, 0.3), lamp: facePoint(cab, 0.18, 0.19) },
    { q: faceQuad(cab, 0.1, 0.9, 0.4, 0.62), lamp: facePoint(cab, 0.18, 0.51) },
    { q: faceQuad(cab, 0.1, 0.9, 0.72, 0.94), lamp: facePoint(cab, 0.18, 0.83) }
  ]
  const topC = polyCenter(cab.top)
  const tip = [topC[0], topC[1] - 10.5]
  const mast = `M ${round2(tip[0])} ${round2(topC[1])} L ${round2(tip[0])} ${round2(tip[1])}`
  return {
    body:
      `<ellipse class="pt3d-pool" cx="17" cy="45.5" rx="13" ry="3" fill="${p.shadow}"/>` +
      boxFaces(cab, p, id, { cls: 'pt3d-face', stroke: p.edge, sw: 0.7 }) +
      `<path class="pt3d-vent" d="${polyPath(vent)}" fill="${p.recess}" opacity="0.75"/>` +
      bays
        .map(
          (b) =>
            `<path class="pt3d-bay" d="${polyPath(b.q)}" fill="${p.recess}"/>` +
            `<circle class="pt3d-led-dot" cx="${round2(b.lamp[0])}" cy="${round2(b.lamp[1])}" r="1.3" fill="currentColor"/>`
        )
        .join('') +
      `<path class="pt3d-mast" d="${mast}" fill="none" stroke="${p.edge}" stroke-width="1.5" stroke-linecap="round"/>` +
      `<circle class="pt3d-mast-tip" cx="${round2(tip[0])}" cy="${round2(tip[1])}" r="1.4" fill="${p.glow}"/>` +
      `<path class="pt3d-signal" d="M 20.4 15 Q 25.6 12.4 23.8 7.6" fill="none" stroke="${p.glow}" stroke-width="1.4" stroke-linecap="round"/>` +
      `<path class="pt3d-signal" d="M 21 17.6 Q 28.4 14 26.2 6.6" fill="none" stroke="${p.base}" stroke-width="1.3" stroke-linecap="round" opacity="0.75"/>`
  }
}

/** 已上线主机（Windows）：等距显示器（底座 + 立柱 + 发光屏幕板）。 */
function buildMonitor(p, id) {
  const screen = isoBox(11, 33, 17, 3, 16)
  const stand = isoBox(16.5, 40.75, 6, 3, 5)
  const base = isoBox(16, 42, 8, 4, 2)
  const display = faceQuad(screen, 0.11, 0.89, 0.14, 0.86)
  const sheen = faceQuad(screen, 0.16, 0.36, 0.6, 0.82)
  const lamp = facePoint(screen, 0.83, 0.07)
  return {
    body:
      `<ellipse class="pt3d-pool" cx="16" cy="45.5" rx="12" ry="3" fill="${p.shadow}"/>` +
      boxFaces(base, p, id, { cls: 'pt3d-base' }) +
      boxFaces(stand, p, id, { cls: 'pt3d-stand' }) +
      boxFaces(screen, p, id, { cls: 'pt3d-face', stroke: p.edge, sw: 0.7 }) +
      `<path class="pt3d-screen" d="${polyPath(display)}" fill="url(#${id}-glow)"/>` +
      `<path class="pt3d-screen-gloss" d="${polyPath(sheen)}" fill="#ffffff" opacity="0.13"/>` +
      `<circle class="pt3d-led-dot" cx="${round2(lamp[0])}" cy="${round2(lamp[1])}" r="1.2" fill="currentColor"/>`
  }
}

/** 已上线主机（Linux）：等距服务器机柜（三层模块槽 + 指示灯）。 */
function buildRack(p, id) {
  const cab = isoBox(14, 37, 14, 6, 21)
  const vent = scalePoly(cab.top, 0.58)
  const bays = [
    { q: faceQuad(cab, 0.1, 0.9, 0.07, 0.31), lamp: facePoint(cab, 0.17, 0.19) },
    { q: faceQuad(cab, 0.1, 0.9, 0.38, 0.62), lamp: facePoint(cab, 0.17, 0.5) },
    { q: faceQuad(cab, 0.1, 0.9, 0.69, 0.93), lamp: facePoint(cab, 0.17, 0.81) }
  ]
  return {
    body:
      `<ellipse class="pt3d-pool" cx="17" cy="45.5" rx="13" ry="3" fill="${p.shadow}"/>` +
      boxFaces(cab, p, id, { cls: 'pt3d-face', stroke: p.edge, sw: 0.7 }) +
      `<path class="pt3d-vent" d="${polyPath(vent)}" fill="${p.recess}" opacity="0.75"/>` +
      bays
        .map(
          (b) =>
            `<path class="pt3d-bay" d="${polyPath(b.q)}" fill="${p.recess}"/>` +
            `<circle class="pt3d-led-dot" cx="${round2(b.lamp[0])}" cy="${round2(b.lamp[1])}" r="1.3" fill="currentColor"/>`
        )
        .join('')
  }
}

/** 已上线主机（macOS）：等距笔记本（宽扁键盘底座 + 立起的发光屏盖）。 */
function buildLaptop(p, id) {
  const base = isoBox(10, 32, 20, 7, 2)
  const lid = isoBox(15, 30, 13, 2.5, 14)
  const display = faceQuad(lid, 0.1, 0.9, 0.1, 0.88)
  const pad = faceQuad(base, 0.18, 0.62, 0.12, 0.88)
  return {
    body:
      `<ellipse class="pt3d-pool" cx="18" cy="45.5" rx="13" ry="3" fill="${p.shadow}"/>` +
      boxFaces(base, p, id, { cls: 'pt3d-base' }) +
      `<path class="pt3d-keyboard" d="${polyPath(pad)}" fill="${p.recess}" opacity="0.7"/>` +
      boxFaces(lid, p, id, { cls: 'pt3d-lid', stroke: p.edge, sw: 0.7 }) +
      `<path class="pt3d-screen" d="${polyPath(display)}" fill="url(#${id}-glow)"/>`
  }
}

/** 计划中的主机：虚线玻璃态显示器 + 虚线外环。 */
function buildPlanned(p, id) {
  const screen = isoBox(11, 33, 17, 3, 16)
  const stand = isoBox(16.5, 40.75, 6, 3, 5)
  const base = isoBox(16, 42, 8, 4, 2)
  const display = faceQuad(screen, 0.12, 0.88, 0.16, 0.84)
  const halo = `<ellipse class="pt3d-halo" cx="20" cy="30" rx="14" ry="12" fill="none" ` +
    `stroke="${p.base}" stroke-width="1.1" stroke-dasharray="4 3" opacity="0.85"/>`
  const opt = { cls: 'pt3d-plan', stroke: p.base, sw: 1, dash: '3 2.4', opacity: 0.6 }
  return {
    body:
      halo +
      `<ellipse class="pt3d-pool" cx="16" cy="45.5" rx="12" ry="3" fill="${p.shadow}"/>` +
      boxFaces(base, p, id, opt) +
      boxFaces(stand, p, id, opt) +
      boxFaces(screen, p, id, opt) +
      `<path class="pt3d-screen" d="${polyPath(display)}" fill="${p.base}" fill-opacity="0.16" ` +
      `stroke="${p.glow}" stroke-width="0.9" stroke-dasharray="3 2.4"/>`
  }
}

/** SOCKS5 动态出口：传送门圆环（底座 + 立式圆环 + 内芯）。 */
function buildPortal(p, id) {
  const disc = isoDisc(24, 35, 11, 5, 2)
  const ringCy = 22
  const ringRy = 12.6
  const pillars = isoBox(21, 34.5, 6, 3, 2.5)
  return {
    body:
      `<ellipse class="pt3d-pool" cx="24" cy="45.5" rx="13" ry="3" fill="${p.shadow}"/>` +
      `<path class="pt3d-disc-wall" d="${disc.wall}" fill="${p.sideLo}"/>` +
      `<ellipse class="pt3d-disc" cx="${disc.cx}" cy="${disc.cy}" rx="${disc.rx}" ry="${disc.ry}" fill="url(#${id}-top)"/>` +
      boxFaces(pillars, p, id, { cls: 'pt3d-base' }) +
      `<ellipse class="pt3d-portal" cx="24" cy="${ringCy}" rx="10.6" ry="${ringRy}" ` +
      `fill="none" stroke="url(#${id}-glow)" stroke-width="2.6"/>` +
      `<ellipse class="pt3d-portal-inner" cx="24" cy="${ringCy}" rx="6.4" ry="7.6" ` +
      `fill="url(#${id}-glow)" opacity="0.3"/>` +
      `<ellipse class="pt3d-portal-core" cx="24" cy="${ringCy}" rx="3" ry="3.6" fill="${p.glow}" opacity="0.8"/>`
  }
}

/** 横向下级主机：小机柜（两层模块槽）。 */
function buildRelay(p, id) {
  const cab = isoBox(17, 37, 11, 5, 14)
  const vent = scalePoly(cab.top, 0.6)
  const bays = [
    { q: faceQuad(cab, 0.09, 0.91, 0.14, 0.46), lamp: facePoint(cab, 0.17, 0.3) },
    { q: faceQuad(cab, 0.09, 0.91, 0.6, 0.92), lamp: facePoint(cab, 0.17, 0.76) }
  ]
  return {
    body:
      `<ellipse class="pt3d-pool" cx="22" cy="45.5" rx="12" ry="2.8" fill="${p.shadow}"/>` +
      boxFaces(cab, p, id, { cls: 'pt3d-face', stroke: p.edge, sw: 0.7 }) +
      `<path class="pt3d-vent" d="${polyPath(vent)}" fill="${p.recess}" opacity="0.7"/>` +
      bays
        .map(
          (b) =>
            `<path class="pt3d-bay" d="${polyPath(b.q)}" fill="${p.recess}"/>` +
            `<circle class="pt3d-led-dot" cx="${round2(b.lamp[0])}" cy="${round2(b.lamp[1])}" r="1.2" fill="currentColor"/>`
        )
        .join('')
  }
}

/** 失败态：红色显示器 + 告警三角。 */
function buildFailed(p, id) {
  const monitor = buildMonitor(p, id)
  return {
    body:
      monitor.body +
      `<path class="pt3d-alert" d="M 31 10 L 39.5 23.5 L 22.5 23.5 Z" fill="${p.frontLo}" ` +
      `stroke="${p.glow}" stroke-width="1.2" stroke-linejoin="round"/>` +
      `<path class="pt3d-alert-mark" d="M 31 14 L 31 18.6" stroke="#ffffff" stroke-width="1.9" stroke-linecap="round"/>` +
      `<circle class="pt3d-alert-mark" cx="31" cy="21.4" r="1.2" fill="#ffffff"/>`
  }
}

/** 互联塔：两侧机柜 + 桥接梁 + 中央天线信号波。 */
function buildTower(p, id) {
  const left = isoBox(8, 37, 9, 4, 12)
  const right = isoBox(30, 34, 9, 4, 12)
  const lTop = polyCenter(left.top)
  const rTop = polyCenter(right.top)
  const mid = [(lTop[0] + rTop[0]) / 2, (lTop[1] + rTop[1]) / 2]
  const mastTop = [mid[0], mid[1] - 13]
  const bridge = `M ${round2(lTop[0])} ${round2(lTop[1])} L ${round2(rTop[0])} ${round2(rTop[1])}`
  const mast = `M ${round2(mid[0])} ${round2(mid[1])} L ${round2(mastTop[0])} ${round2(mastTop[1])}`
  // 两侧机柜各开两道模块槽，避免看起来像两个浮空方块。
  const slots = [left, right]
    .map((cab) =>
      [0.2, 0.56]
        .map((v) => {
          const lamp = facePoint(cab, 0.16, v + 0.12)
          return (
            `<path class="pt3d-bay" d="${polyPath(faceQuad(cab, 0.12, 0.88, v, v + 0.24))}" fill="${p.recess}"/>` +
            `<circle class="pt3d-led-dot" cx="${round2(lamp[0])}" cy="${round2(lamp[1])}" r="1" fill="currentColor"/>`
          )
        })
        .join('')
    )
    .join('')
  return {
    body:
      `<ellipse class="pt3d-pool" cx="22" cy="45.5" rx="18" ry="3" fill="${p.shadow}"/>` +
      boxFaces(left, p, id, { cls: 'pt3d-face', stroke: p.edge, sw: 0.7 }) +
      boxFaces(right, p, id, { cls: 'pt3d-face', stroke: p.edge, sw: 0.7 }) +
      slots +
      `<path class="pt3d-bridge" d="${bridge}" fill="none" stroke="${p.edge}" stroke-width="2.2" stroke-linecap="round"/>` +
      `<circle class="pt3d-node-dot" cx="${round2(lTop[0])}" cy="${round2(lTop[1])}" r="1.6" fill="${p.glow}"/>` +
      `<circle class="pt3d-node-dot" cx="${round2(rTop[0])}" cy="${round2(rTop[1])}" r="1.6" fill="${p.glow}"/>` +
      `<path class="pt3d-mast" d="${mast}" fill="none" stroke="${p.edge}" stroke-width="1.5" stroke-linecap="round"/>` +
      `<circle class="pt3d-mast-tip" cx="${round2(mastTop[0])}" cy="${round2(mastTop[1])}" r="1.4" fill="${p.glow}"/>` +
      `<path class="pt3d-signal" d="M 24 24 Q 29 21 27.4 15.4" fill="none" stroke="${p.glow}" stroke-width="1.4" stroke-linecap="round"/>` +
      `<path class="pt3d-signal" d="M 19 24 Q 14 21 15.6 15.4" fill="none" stroke="${p.base}" stroke-width="1.3" stroke-linecap="round" opacity="0.8"/>`
  }
}

/** host 角色按 os 分派：Windows=显示器、Linux=服务器机柜、macOS=笔记本。 */
const HOST_BUILDERS = {
  windows: buildMonitor,
  linux: buildRack,
  darwin: buildLaptop
}

/** 渐变与高光定义。 */
function iconDefs(p, id) {
  return (
    `<defs>` +
    `<linearGradient id="${id}-top" x1="0" y1="0" x2="0.8" y2="1">` +
    `<stop offset="0" stop-color="${p.topHi}"/><stop offset="1" stop-color="${p.topLo}"/></linearGradient>` +
    `<linearGradient id="${id}-front" x1="0" y1="0" x2="1" y2="0.6">` +
    `<stop offset="0" stop-color="${p.frontHi}"/><stop offset="1" stop-color="${p.frontLo}"/></linearGradient>` +
    `<linearGradient id="${id}-side" x1="0" y1="0" x2="1" y2="0.6">` +
    `<stop offset="0" stop-color="${p.sideHi}"/><stop offset="1" stop-color="${p.sideLo}"/></linearGradient>` +
    `<radialGradient id="${id}-glow" cx="0.42" cy="0.36" r="0.78">` +
    `<stop offset="0" stop-color="${p.glow}"/><stop offset="1" stop-color="${p.frontLo}"/></radialGradient>` +
    `</defs>`
  )
}

/** 规范化角色名（未知角色回落 host，历史别名归一）。 */
function resolveRole(role) {
  if (PROXY_TOP_ICON_ROLES.includes(role)) return role
  return ROLE_ALIASES[role] || 'host'
}

/** os 字符串归一为图标变体键：windows / linux / darwin。 */
function hostOsKey(os) {
  const s = String(os || '').toLowerCase()
  if (s.includes('linux')) return 'linux'
  if (s.includes('darwin') || s.includes('mac') || s.includes('osx')) return 'darwin'
  return 'windows'
}

/**
 * 生成代理 TOP 节点的内联 SVG 图标文本。
 *
 * 图标是静态常量拼出的字符串：不含任何后端数据，离线只换配色、几何一字不改；
 * 同角色同状态的多张图标注入同一个 DOM 时渐变 id 相同且定义一致，解析到首个即可。
 * SVG 源码纯 ASCII（data-uri 编码前不需要剔除字符）。
 *
 * @param {'worker'|'host'|'planned'|'socks'|'relay'|'failed'|'tower'} role 角色
 * @param {{online?: boolean, small?: boolean, size?: 'small'|'normal', os?: string}} [opts]
 *   online=false 时整体换成灰色；small=true（或 size='small'）输出图例缩略尺寸；
 *   os 只在 role='host' 时生效（windows/linux/darwin，缺省 windows）。
 * @returns {string} SVG 文本
 */
export function proxyTopIconSvg(role, opts = {}) {
  const key = resolveRole(role)
  const online = opts.online !== false
  const small = opts.small === true || opts.size === 'small'
  const osKey = key === 'host' ? hostOsKey(opts.os) : ''
  const palette = isoPalette(online ? ICON_BASE[key] : ICON_BASE.offline)
  // 渐变 id 按「角色 + 主机平台 + 状态」确定性命名。
  const id = `pt3d-${key}${osKey ? '-' + osKey : ''}-${online ? 'on' : 'off'}`
  const built =
    key === 'worker'
      ? buildWorker(palette, id)
      : key === 'planned'
        ? buildPlanned(palette, id)
        : key === 'socks'
          ? buildPortal(palette, id)
          : key === 'relay'
            ? buildRelay(palette, id)
            : key === 'failed'
              ? buildFailed(palette, id)
              : key === 'tower'
                ? buildTower(palette, id)
                : HOST_BUILDERS[osKey](palette, id)
  const focus = ICON_FOCUS[key]
  const k = ICON_SCALE[key]
  const transform = `translate(${round2(ICON_BOX / 2 - focus[0] * k)} ${round2(ICON_BOX / 2 - focus[1] * k)}) scale(${k})`
  const size = small ? PROXY_TOP_ICON_SMALL : PROXY_TOP_ICON_SIZE
  return (
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${ICON_BOX} ${ICON_BOX}" ` +
    `width="${size}" height="${size}" color="${palette.base}" ` +
    `data-role="${key}" data-online="${online ? '1' : '0'}"` +
    (osKey ? ` data-os="${osKey}"` : '') +
    ` class="pt3d-icon pt3d-icon-${key}">` +
    iconDefs(palette, id) +
    `<g class="pt3d-body" transform="${transform}">${built.body}</g>` +
    `</svg>`
  )
}

/**
 * 图标 data-uri（ECharts image:// 或 <img> 使用）。
 * 图标文本为纯 ASCII，btoa 不会因非 ASCII 字符抛错。
 *
 * @param {string} svg proxyTopIconSvg 产出的 SVG 文本
 * @returns {string} `image://data:image/svg+xml;base64,...`
 */
export function proxyTopIconDataUri(svg) {
  return 'image://data:image/svg+xml;base64,' + window.btoa(svg)
}

/* ============================================================
 * 节点 -> 图标角色 / 状态推导
 * ============================================================ */

/** 读取节点状态：执行进度（runStatus）/ API 节点（status）/ progress.status / meta 三处兼容。 */
export function proxyTopNodeStatus(node) {
  if (!node || typeof node !== 'object') return ''
  const progress = node.progress || {}
  const meta = node.meta || {}
  return String(
    node.runStatus ||
      node.status ||
      node.plan_status ||
      progress.status ||
      meta.status ||
      meta.plan_status ||
      ''
  )
}

/** 节点是否在线：显式 online 字段优先，离线/关闭状态视作不在线。 */
export function proxyTopNodeOnline(node) {
  if (!node || typeof node !== 'object') return true
  const meta = node.meta || {}
  const status = proxyTopNodeStatus(node)
  if (node.online === false || meta.online === false) return false
  if (status === 'offline' || status === 'closed') return false
  return true
}

/** 节点平台（host 图标按平台变化）：os / os_type / meta 两处兼容。 */
export function proxyTopNodeOs(node) {
  if (!node || typeof node !== 'object') return ''
  const meta = node.meta || {}
  return String(node.os || node.os_type || meta.os || meta.os_type || '')
}

/**
 * 节点 -> 图标角色。
 *
 * 优先级：失败态 > 计划态 > worker/tower > SOCKS5 出口 > 横向中继 > 普通主机。
 * 计划节点（meta.planned）仍是 host 的一种，只是用虚线玻璃态图标。
 */
export function proxyTopNodeRole(node) {
  if (!node || typeof node !== 'object') return 'host'
  const meta = node.meta || {}
  const explicit = node.icon_role || meta.icon_role || meta.icon
  if (PROXY_TOP_ICON_ROLES.includes(explicit)) return explicit
  const kind = String(node.kind || meta.kind || 'host')
  if (proxyTopNodeStatus(node) === 'failed') return 'failed'
  if (node.planned === true || meta.planned === true || kind === 'planned') return 'planned'
  if (kind === 'worker') {
    if (meta.tower === true || meta.upstream === true || meta.has_upstream === true) return 'tower'
    return 'worker'
  }
  if (kind === 'tower') return 'tower'
  if (kind === 'socks' || node.mode === 'socks5' || meta.mode === 'socks5' || meta.socks5 === true) {
    return 'socks'
  }
  const lateralDepth = Number(node.lateralDepth || meta.lateral_depth) || 0
  if (kind === 'relay' || node.lateralParent || meta.lateral_parent || lateralDepth > 1) {
    return 'relay'
  }
  return 'host'
}

/* ============================================================
 * 边几何与状态
 * ============================================================ */

/** 节点卡片尺寸（世界坐标，与 ProxyTopGraph 的节点 div 尺寸一致）。 */
export const PROXY_TOP_NODE_W = 210
export const PROXY_TOP_NODE_H = 92

/** 边状态 class 映射（画布、图例共用；DOM 上用这些 class 驱动颜色/动画）。 */
export const PROXY_TOP_EDGE_CLASS = {
  active: 'edge-active',
  pending: 'edge-pending',
  running: 'edge-running',
  success: 'edge-success',
  failed: 'edge-failed',
  lateral: 'edge-lateral',
  planned: 'edge-planned',
  waiting: 'edge-pending',
  draft: 'edge-pending'
}

/**
 * 边状态 -> CSS class。
 *
 * 执行态（failed/running/success/active/lateral）优先于 planned：计划边被执行后
 * 会按真实状态着色，未执行/未落到状态的计划边才用蓝色虚线区分。
 *
 * @param {string} status 边状态（active/pending/running/success/failed/lateral/...）
 * @param {boolean} [planned] 是否为计划边
 * @returns {string} 边状态 class
 */
export function proxyTopEdgeClass(status, planned = false) {
  const key = String(status || '').toLowerCase()
  if (key === 'failed' || key === 'running' || key === 'success' || key === 'active' || key === 'lateral') {
    return PROXY_TOP_EDGE_CLASS[key]
  }
  if (planned === true) return PROXY_TOP_EDGE_CLASS.planned
  return PROXY_TOP_EDGE_CLASS[key] || PROXY_TOP_EDGE_CLASS.pending
}

/** 三次贝塞尔的两个控制点：水平出线，往回走时形成外扩回环。 */
function edgeControls(from, to) {
  const dx = to.x - from.x
  if (Math.abs(dx) < 2) {
    // 近垂直：统一向右绕行，避免贝塞尔退化成直线、标签压住节点。
    const bend = 56
    return {
      p1: { x: from.x + bend, y: from.y },
      p2: { x: to.x + bend, y: to.y }
    }
  }
  const c = Math.max(48, Math.min(Math.abs(dx) * 0.55, 220))
  const sign = dx >= 0 ? 1 : -1
  return {
    p1: { x: from.x + c * sign, y: from.y },
    p2: { x: to.x - c * sign, y: to.y }
  }
}

/**
 * 端点到端点的三次贝塞尔路径（世界坐标）。
 *
 * @param {{x:number,y:number}} from 起点（上游节点右侧输出端口）
 * @param {{x:number,y:number}} to 终点（下游节点左侧输入端口）
 * @returns {string} SVG path 的 d 属性
 */
export function proxyTopEdgePath(from, to) {
  const f = from || { x: 0, y: 0 }
  const t = to || { x: 0, y: 0 }
  const { p1, p2 } = edgeControls(f, t)
  return (
    `M ${round2(f.x)} ${round2(f.y)} ` +
    `C ${round2(p1.x)} ${round2(p1.y)} ${round2(p2.x)} ${round2(p2.y)} ${round2(t.x)} ${round2(t.y)}`
  )
}

/**
 * 贝塞尔曲线中点（t=0.5）：边标签与 tooltip 锚点。
 *
 * @param {{x:number,y:number}} from 起点
 * @param {{x:number,y:number}} to 终点
 * @returns {{x:number,y:number}} 中点坐标
 */
export function proxyTopEdgeMid(from, to) {
  const f = from || { x: 0, y: 0 }
  const t = to || { x: 0, y: 0 }
  const { p1, p2 } = edgeControls(f, t)
  return {
    x: round2((f.x + 3 * p1.x + 3 * p2.x + t.x) / 8),
    y: round2((f.y + 3 * p1.y + 3 * p2.y + t.y) / 8)
  }
}
