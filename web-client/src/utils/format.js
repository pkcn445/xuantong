/* 通用格式化工具 */

export function formatSize(bytes) {
  const n = Number(bytes) || 0
  if (n <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']
  const i = Math.min(Math.floor(Math.log(n) / Math.log(1024)), units.length - 1)
  const v = n / Math.pow(1024, i)
  return (i === 0 ? v : v.toFixed(2)) + ' ' + units[i]
}

/** 16 位 RPC Key 掩码展示 */
export function maskKey(key) {
  const k = String(key || '')
  if (k.length <= 8) return k
  return k.slice(0, 4) + '•'.repeat(Math.max(4, k.length - 8)) + k.slice(-4)
}

/** 相对时间：刚刚 / 5 分钟前 / 3 小时前 */
export function relativeTime(str) {
  if (!str || str === '-') return '-'
  const t = new Date(String(str).replace(/-/g, '/')).getTime()
  if (isNaN(t)) return str
  const diff = Date.now() - t
  if (diff < 0) return '刚刚'
  const min = Math.floor(diff / 60000)
  if (min < 1) return '刚刚'
  if (min < 60) return min + ' 分钟前'
  const h = Math.floor(min / 60)
  if (h < 24) return h + ' 小时前'
  const d = Math.floor(h / 24)
  if (d < 30) return d + ' 天前'
  return String(str).slice(0, 10)
}

/** 秒 → mm:ss */
export function toClock(sec) {
  const s = Math.max(0, Math.floor(sec))
  const m = Math.floor(s / 60)
  return String(m).padStart(2, '0') + ':' + String(s % 60).padStart(2, '0')
}

export function copyText(text) {
  if (navigator.clipboard && navigator.clipboard.writeText) {
    navigator.clipboard.writeText(text)
    return true
  }
  const ta = document.createElement('textarea')
  ta.value = text
  ta.style.position = 'fixed'
  ta.style.opacity = '0'
  document.body.appendChild(ta)
  ta.select()
  try {
    document.execCommand('copy')
  } catch (e) {
    /* ignore */
  }
  document.body.removeChild(ta)
  return true
}

export const WORKER_TYPE = {
  // listener：监听器节点，承载后门回连与后门编译。
  // 协议中立：内置实现走 HTTP，第三方可自声明 tcp / dns 等协议，
  // 由各自的规范标识（spec）区分。
  listener: { label: '监听器节点', short: '监听器', icon: 'el-icon-headset', color: 'success' },
  // nc_worker：NC 节点，接管裸 TCP 反弹 shell，作为独立节点类型展示。
  // 标签使用 Element 默认蓝色（type 为空），避免与监听器节点的 success 标签混淆。
  nc: { label: 'NC 节点', short: 'NC', icon: 'el-icon-link', color: '' },
  pty: { label: '终端节点', short: '终端', icon: 'el-icon-connection', color: 'warning' },
  file: { label: '文件管理节点', short: '文件', icon: 'el-icon-folder-opened', color: 'info' },
  // proxy_worker 是端口转发代理节点，不是监听协议，作为独立能力类别展示。
  proxy: { label: '代理节点', short: '代理', icon: 'el-icon-share', color: 'danger' }
}

// 控制台展示的节点类别：监听器节点协议中立（内置走 HTTP，第三方自声明协议）；
// NC 节点独立成类。
export const WORKER_CATEGORY = {
  listener: {
    label: '监听器节点',
    short: '监听器',
    icon: 'el-icon-headset',
    color: 'success',
    kinds: ['listener']
  },
  nc: {
    label: 'NC 节点',
    short: 'NC',
    icon: 'el-icon-link',
    color: '',
    kinds: ['nc']
  },
  terminal: {
    label: '终端节点',
    short: '终端',
    icon: 'el-icon-connection',
    color: 'warning',
    kinds: ['pty']
  },
  file: {
    label: '文件管理节点',
    short: '文件',
    icon: 'el-icon-folder-opened',
    color: 'info',
    kinds: ['file']
  },
  proxy: {
    label: '代理节点',
    short: '代理',
    icon: 'el-icon-share',
    color: 'danger',
    kinds: ['proxy']
  }
}

/** 把协议 kind 归入展示类别；未知 kind 返回空串，由调用方按原文展示。 */
export function workerCategoryKey(kind) {
  return Object.keys(WORKER_CATEGORY).find((key) => WORKER_CATEGORY[key].kinds.includes(kind)) || ''
}

/**
 * 按展示类别汇总台账 kind 计数（仪表盘的各类别节点总数）。
 * 类别与 kind 的对应关系只由 WORKER_CATEGORY 决定，调用方不再各自硬编码 kind 名，
 * 避免 kind 改名后统计静默归零。
 */
export function workerCategoryTotals(byKind) {
  const src = byKind || {}
  const totals = {}
  Object.keys(WORKER_CATEGORY).forEach((key) => {
    totals[key] = WORKER_CATEGORY[key].kinds.reduce((sum, kind) => sum + (Number(src[kind]) || 0), 0)
  })
  return totals
}

// 与 master CreateTrojan 的 arch 入参保持一致：x64→amd64、x32→386、
// arm_x64→arm64、arm_x32→arm；目标系统由 os_type 单独选择。
export const ARCH_LIST = [
  { value: 'x64', label: '64 位 (x86_64 / amd64)' },
  { value: 'x32', label: '32 位 (x86 / 386)' },
  { value: 'arm_x64', label: 'ARM64' },
  { value: 'arm_x32', label: 'ARM32' }
]
