/* ============================================================
 * 后端数据 -> 视图模型
 * master 返回的是旧版字段名（snake_case、字符串大小、Unix 秒），
 * 这里集中转换，视图层只使用 camelCase 视图模型。
 * 本文件保持纯函数，便于用 Node 内置 test runner 覆盖。
 * ============================================================ */

import { normalizePluginCategory } from '@/utils/pluginCategory'

export function pad2(n) {
  return String(n).padStart(2, '0')
}

/** Unix 秒 -> YYYY-MM-DD HH:mm:ss；空值返回 '-' */
export function tsToStr(sec) {
  const n = Number(sec)
  if (!n || n <= 0) return '-'
  const d = new Date(n * 1000)
  if (isNaN(d.getTime())) return '-'
  return (
    d.getFullYear() + '-' + pad2(d.getMonth() + 1) + '-' + pad2(d.getDate()) +
    ' ' + pad2(d.getHours()) + ':' + pad2(d.getMinutes()) + ':' + pad2(d.getSeconds())
  )
}

/** "1.50 MB" / "2048" -> 字节数 */
export function parseSizeText(text) {
  if (typeof text === 'number') return text
  const s = String(text || '').trim()
  if (!s || s === '未知' || s === '-') return 0
  const m = s.match(/^([\d.]+)\s*([KMGTPE]?B)?$/i)
  if (!m) return 0
  const value = parseFloat(m[1])
  if (isNaN(value)) return 0
  const unit = (m[2] || 'B').toUpperCase()
  const pow = { B: 0, KB: 1, MB: 2, GB: 3, TB: 4, PB: 5, EB: 6 }[unit]
  return Math.round(value * Math.pow(1024, pow == null ? 0 : pow))
}

/** detail_json 兼容对象、数组与空值三种形态 */
export function parseDetail(raw) {
  if (!raw) return {}
  let value = raw
  if (typeof raw === 'string') {
    try {
      value = JSON.parse(raw)
    } catch (e) {
      return {}
    }
  }
  if (Array.isArray(value)) return { buckets: value }
  if (!value || typeof value !== 'object') return {}
  return value
}

/** "host:port" / "[::1]:port" -> { ip, port } */
export function splitAddr(addr) {
  const s = String(addr || '')
  const i = s.lastIndexOf(':')
  if (i <= 0) return { ip: s, port: '' }
  return { ip: s.slice(0, i).replace(/^\[|\]$/g, ''), port: s.slice(i + 1) }
}

/** worker 台账行 -> 视图模型 */
export function workerView(item) {
  const detail = parseDetail(item.detail_json)
  const { ip, port } = splitAddr(item.addr)
  return {
    id: item.name,
    key: item.kind + ':' + item.name,
    name: item.name,
    kind: item.kind,
    type: item.kind,
    addr: item.addr || '',
    ip: ip || '-',
    port: port || '-',
    online: !!item.online,
    status: item.online ? 'online' : 'offline',
    spec: item.spec || '',
    version: item.version || '',
    lastSeen: tsToStr(item.last_seen),
    lastSeenSec: Number(item.last_seen) || 0,
    lastError: item.last_error || '',
    remark: item.remark || '',
    detail,
    system: detail.system || {},
    buckets: Array.isArray(detail.buckets) ? detail.buckets : [],
    features: Array.isArray(item.features) ? item.features : [],
    publicAddr: item.public_addr || '',
    publicAddrApi: item.public_addr_api || '',
    publicAddrBeacon: item.public_addr_beacon || '',
    routePath: item.route_path || '',
    shellPorts: Array.isArray(item.shell_ports) ? item.shell_ports : [],
    forwardBind: item.forward_bind || '',
    forwardPublicHost: item.forward_public_host || '',
    portMin: Number(item.port_min) || 0,
    portMax: Number(item.port_max) || 0
  }
}

/** nc 反弹主机行 -> 视图模型 */
export function ncHostView(item) {
  const connectedAt = Number(item.connected_at) || 0
  const disconnectedAt = Number(item.disconnected_at) || 0
  return {
    id: item.id,
    remoteIp: item.remote_ip || '-',
    remotePort: Number(item.remote_port) || 0,
    listenPort: Number(item.listen_port) || 0,
    connectedAt,
    connectedAtText: tsToStr(connectedAt),
    disconnectedAt,
    disconnectedAtText: tsToStr(disconnectedAt),
    alive: !!item.alive,
    online: !!item.alive,
    status: item.alive ? 'online' : 'offline',
    remark: item.remark || '',
    occupiedBy: item.occupied_by || '',
    bytesIn: Number(item.bytes_in) || 0
  }
}

/** 代理转发行 -> 视图模型 */
export function proxyForwardView(item) {
  const createdAt = Number(item.created_at) || 0
  const connectedAt = Number(item.connected_at) || 0
  const disconnectedAt = Number(item.disconnected_at) || 0
  // 模式/出口是本次变更新增的 additive 字段：旧节点/旧 master 不返回时
  // 回落存量语义（port/beacon/direct），保证老列表行照常展示。
  const transport = proxyTransportView(item)
  return {
    id: item.id,
    worker: item.worker || '',
    listenerWorker: item.listener_worker || '',
    hostId: item.host_id || '',
    hostName: item.host_name || '-',
    hostIp: item.host_ip || '-',
    hostOs: item.host_os || '',
    target: item.target || '-',
    listenPort: Number(item.listen_port) || 0,
    publicAddr: item.public_addr || '',
    status: item.status || 'waiting',
    controlConnected: !!item.control_connected,
    activeConns: Number(item.active_conns) || 0,
    bytesIn: Number(item.bytes_in) || 0,
    bytesOut: Number(item.bytes_out) || 0,
    createdAt,
    createdAtText: tsToStr(createdAt),
    connectedAt,
    connectedAtText: tsToStr(connectedAt),
    disconnectedAt,
    disconnectedAtText: tsToStr(disconnectedAt),
    createdBy: item.created_by || '',
    remark: item.remark || '',
    lastError: item.last_error || '',
    // 模式矩阵（模式 / 出口 / 上游通道 / 数据面传输方式）
    mode: transport.mode,
    modeLabel: transport.modeLabel,
    socks5: transport.socks5,
    exitMode: transport.exitMode,
    exitLabel: transport.exitLabel,
    exitText: transport.exitText,
    upstreamLinkId: transport.upstreamLinkId,
    upstreamLinkName: transport.upstreamLinkName,
    relayTransport: transport.relayTransport,
    relayLabel: transport.relayLabel
  }
}

/** 主机在线判定：最后心跳距今小于睡眠间隔（无睡眠间隔时给 120 秒宽限） */
export function hostOnline(item, nowSec) {
  if (typeof item.online === 'boolean') return item.online
  const now = nowSec == null ? Math.floor(Date.now() / 1000) : nowSec
  const alive = Number(item.alive_time) || 0
  const sleep = Number(item.sleep_time) || 0
  if (alive <= 0) return false
  const diff = now - alive
  if (diff < 0) return true
  return sleep > 0 ? diff < sleep : diff < 120
}

/** 主机行 -> 视图模型 */
export function hostView(item, workerName) {
  const alive = Number(item.alive_time) || 0
  const sleep = Number(item.sleep_time) || 0
  const online = hostOnline(item)
  const caps = item.caps || ''
  const lateral = item.lateral || null
  const entry = item.entry === 'lateral' || (lateral && lateral.link_id) ? 'lateral' : 'direct'
  return {
    id: item.id,
    hostname: item.hostname || '-',
    username: item.username || '-',
    osVersion: item.os_version || '-',
    osType: item.os_type || '',
    cpu: item.cpu || '',
    codeType: item.code_type || '-',
    localIp: item.local_ip || '-',
    exitIp: item.remote_ip || '-',
    pid: item.current_process || '-',
    caps,
    capsList: String(caps).split(',').map((s) => s.trim()).filter(Boolean),
    sleepSeconds: sleep,
    aliveTime: alive,
    onlineAt: tsToStr(alive),
    lastHeartbeat: tsToStr(alive),
    online,
    status: online ? 'online' : 'offline',
    remark: item.remark || '',
    workerName: item.worker || workerName || '',
    lateral,
    entry,
    entryAddr: item.entry_addr || '',
    lateralParent: item.lateral_parent || null,
    lateralRoot: item.lateral_root || null,
    lateralLink: item.lateral_link || null,
    depth: lateral && lateral.depth != null ? Number(lateral.depth) || 0 : 0,
    matched: item.matched !== false,
    context: !!item.context,
    children: [],
    commands: 0
  }
}

/** 会话树节点 -> 视图模型（递归归一化 children）。 */
export function sessionHostView(item, workerName) {
  const view = hostView(item, workerName)
  view.children = (Array.isArray(item && item.children) ? item.children : []).map((child) =>
    sessionHostView(child, workerName)
  )
  return view
}

/** 入口角色短标签：直连 / 内网 L1。 */
export function hostEntryLabel(host) {
  const h = host || {}
  if (h.entry === 'lateral') return `内网 L${Number(h.depth) || 0}`
  return '直连'
}

/** 入口角色说明（用于提示条与 tooltip）。 */
export function hostEntryDescription(host) {
  const h = host || {}
  if (h.entry !== 'lateral') return '直连回连监听器节点'
  const link = h.lateralLink || h.lateral || {}
  const transport = String(link.transport || '').toUpperCase()
  const direction = link.direction || ''
  const technique = lateralTechniqueLabel(link.technique || h.lateralLink?.technique)
  const parts = [transport, direction, technique].filter(Boolean)
  return `经父级横向链路接入${parts.length ? '（' + parts.join(' · ') + '）' : ''}`
}

/** 投递技术 -> 中文/英文短标签。 */
export function lateralTechniqueLabel(technique) {
  switch (technique) {
    case 'psexec':
      return 'psexec'
    case 'ssh':
      return 'ssh'
    case 'manual':
      return '手动'
    case '':
    case null:
    case undefined:
      return '技术未知'
    default:
      return String(technique)
  }
}

/** 链路状态 -> 中文标签。 */
export function lateralStateLabel(state) {
  switch (state) {
    case 'active':
      return '活跃'
    case 'pending':
      return '待接入'
    case 'offline':
      return '已断开'
    case 'closed':
      return '已关闭'
    case 'expired':
      return '已过期'
    case 'orphaned':
      return '孤儿'
    default:
      return state ? String(state) : '未知'
  }
}

/** 地址短标签：优先入口地址，其次本地 IP，最后主机标识前缀。 */
export function hostAddrLabel(host) {
  const h = host || {}
  const candidates = [h.entryAddr, h.localIp]
  for (const value of candidates) {
    const text = String(value || '').trim()
    if (text && text !== '未知' && text !== '-') return text
  }
  return shortId(h.id)
}

/** 主标识前缀（用于同名主机在标签里区分）。 */
export function shortId(id, n = 8) {
  const text = String(id || '')
  if (!text) return '-'
  return text.length > n ? text.slice(0, n) : text
}

/** 父级展示：主机名（IP），缺失时退回父级标识。 */
export function hostParentLabel(host) {
  const h = host || {}
  const parent = h.lateralParent
  const lateral = h.lateral || {}
  if (parent) {
    const name = parent.hostname && parent.hostname !== '-' ? parent.hostname : ''
    const addr = parent.local_ip && parent.local_ip !== '未知' ? parent.local_ip : ''
    if (name && addr) return `${name}（${addr}）`
    if (name || addr) return name || addr
  }
  const id = (parent && parent.id) || lateral.parent_host_id || ''
  return id ? `父级 ${shortId(id)}` : '父级未知'
}

/** 同一台主机是否经横向链路接入。 */
export function isLateralHost(host) {
  const h = host || {}
  return h.entry === 'lateral' || !!(h.lateral && h.lateral.link_id)
}

/** 旧格式进程串 -> [{pid, name}]；对象输入按 getproc 响应解析。 */
export function parseProcessList(text) {
  if (!text) return []
  if (typeof text === 'object') {
    if (typeof text.data !== 'string' && typeof text.process_json !== 'string') return []
    return parseProcessSnapshot(text).rows
  }
  return String(text)
    .trim()
    .split(/\s+/)
    .map((item) => {
      const [pid, ...name] = item.split(',')
      const num = Number(pid)
      return {
        pid: Number.isFinite(num) && num > 0 ? num : pid || '',
        ppid: -1,
        name: name.join(',') || '未知',
        user: '',
        arch: '',
        session: -1,
        path: ''
      }
    })
    .filter((p) => p.pid)
}

function tryParseSnapshot(text) {
  try {
    const value = JSON.parse(text)
    if (!value || Number(value.version) !== 2 || !Array.isArray(value.entries)) return null
    return value
  } catch (e) {
    return null
  }
}

/**
 * /c2/getproc 响应 -> 进程快照视图模型。
 * 优先 process_json；其次 data 以 { 开头（旧 worker 把 v2 原文存进 process）；
 * 最后按旧格式解析。旧 master 响应缺少 format 字段时同样按上述顺序降级。
 */
export function parseProcessSnapshot(res) {
  const payload = res || {}
  const processAt = Number(payload.process_at) || 0
  let parsed = null
  if (typeof payload.process_json === 'string' && payload.process_json) {
    parsed = tryParseSnapshot(payload.process_json)
  }
  if (!parsed && typeof payload.data === 'string' && payload.data.trim().startsWith('{')) {
    parsed = tryParseSnapshot(payload.data)
  }
  if (parsed) {
    const entries = parsed.entries || []
    return {
      format: 'v2',
      processAt,
      total: Number(parsed.total) || entries.length,
      truncated: !!parsed.truncated,
      error: parsed.error || '',
      rows: entries.map((e) => ({
        pid: Number(e.pid) || 0,
        ppid: e.ppid == null ? -1 : Number(e.ppid),
        name: e.name || '',
        user: e.user || '',
        arch: e.arch || '',
        session: e.session == null ? -1 : Number(e.session),
        path: e.path || ''
      }))
    }
  }
  const rows = parseProcessList(payload.data)
  // v2 但还没有快照时保留 v2 标记；一旦回退到旧格式字符串就按 legacy 展示，
  // 让前端提示重新生成后门。
  const hasLegacyData = !!String(payload.data || '').trim()
  return {
    format: payload.format === 'v2' && !hasLegacyData ? 'v2' : 'legacy',
    processAt,
    total: rows.length,
    truncated: false,
    error: '',
    rows
  }
}

/**
 * 任务内容里的凭证字段在前端再兜底脱敏一次：
 * master 已脱敏时结果幂等；旧后端未脱敏时避免把 token/路由/sha 显示出来。
 */
function redactTaskContent(type, content) {
  if (!content) return ''
  const raw = String(content)
  if (type === '0xB4') {
    if (raw.startsWith('PID ')) return raw
    const parts = raw.split('|')
    return parts.length === 5 ? 'PID ' + parts[3] : '注入 Shellcode'
  }
  if (type === '0xA5' || type === '0xA6' || type === '0xB3') {
    const parts = raw.split('|')
    const want = type === '0xA5' ? 4 : 3
    if (parts.length === want) {
      parts[1] = '***'
      return parts.join('|')
    }
  }
  if (type === '0xB5') {
    // 0xB5 六段：控制ws|转发key|目标|转发ID|模式|传输方式。前两段是凭据
    // （控制 ws 地址与 16 位转发 key），第 3–6 段是目标/枚举值可展示；
    // 旧四段格式同样只掩码前两段。
    const parts = raw.split('|')
    if (parts.length >= 4) {
      parts[0] = '***'
      parts[1] = '***'
      return parts.join('|')
    }
  }
  return raw
}

/** 任务日志行 -> 视图模型 */
export function taskView(item) {
  const result = item.result == null ? '' : String(item.result)
  // summary 由 master 脱敏生成；旧后端没有该字段时回退到前端兜底脱敏后的内容。
  const fallback = redactTaskContent(item.type, item.task_content)
  return {
    id: item.id,
    username: item.username || '',
    type: item.type || '',
    action: item.action || '',
    summary: item.summary || fallback || '',
    content: redactTaskContent(item.type, item.task_content),
    result,
    time: Number(item.task_time) || 0,
    timeText: tsToStr(item.task_time),
    status: result ? 'done' : 'pending'
  }
}

/** 执行日志行 -> 视图模型 */
export function optLogView(item) {
  return {
    id: item.id,
    username: item.username || '',
    ip: item.ip || '',
    action: item.action || '',
    actionLabel: item.action_label || '',
    targetType: item.target_type || '',
    targetId: item.target_id || '',
    targetName: item.target_name || '',
    content: item.content || '',
    result: item.result === 'true',
    message: item.message || '',
    time: Number(item.user_opt_log_time) || 0,
    timeText: tsToStr(item.user_opt_log_time)
  }
}

/** 回传文件元数据 -> 视图模型 */
export function syncView(item) {
  return {
    id: item.id,
    kind: 'sync',
    name: item.filename || item.id,
    filename: item.filename || '',
    // 回传文件的记录主键与对象 key 不同：下载凭证必须绑定对象 key（path）
    key: item.path || item.id,
    downloadKey: item.path || item.id,
    sizeText: item.size || '-',
    size: parseSizeText(item.size),
    time: Number(item.sync_file_time) || 0,
    timeText: tsToStr(item.sync_file_time)
  }
}

/** 插件元数据 -> 视图模型 */
export function pluginView(item) {
  let manifest = null
  if (item.manifest && typeof item.manifest === 'object') {
    manifest = item.manifest
  } else if (typeof item.manifest === 'string' && item.manifest) {
    try {
      manifest = JSON.parse(item.manifest)
    } catch (e) {
      manifest = null
    }
  }
  const isBof = String(item.filetype || '').toLowerCase() === 'bof'
  const isElf = String(item.filetype || '').toLowerCase() === 'elf'
  const isPe = String(item.filetype || '').toLowerCase() === 'pe'
  return {
    id: item.id,
    kind: 'plugin',
    name: item.pluginname || item.filename || item.id,
    filename: item.filename || '',
    // 插件的记录主键就是 plugin 分区的对象 key
    downloadKey: item.id,
    filetype: item.filetype || '',
    executor: item.executor || '',
    category: normalizePluginCategory(item.category),
    categoryLabel: item.category_label || '',
    version: item.version || '',
    author: item.author || '',
    descript: item.descript || '',
    manifest,
    isBof,
    isElf,
    isPe,
    arch: item.arch || (manifest && manifest.arch ? manifest.arch : ''),
    entry: manifest && manifest.entry ? manifest.entry : '',
    argCount: manifest && Array.isArray(manifest.args) ? manifest.args.length : 0,
    time: Number(item.plugin_time) || 0,
    timeText: tsToStr(item.plugin_time)
  }
}

/** 后门产物元数据 -> 视图模型 */
export function trojanView(item) {
  return {
    id: item.id,
    kind: 'trojan',
    name: item.filename || item.id,
    filename: item.filename || '',
    // 后门产物的记录主键本身就是对象 key
    downloadKey: item.id,
    sizeText: item.size || '-',
    size: parseSizeText(item.size),
    user: item.user || '',
    arch: item.type || '',
    time: Number(item.trojan_time) || 0,
    timeText: tsToStr(item.trojan_time)
  }
}

/** 存储文件元数据 -> 视图模型（操作员上传到 file 分区的任意文件） */
export function fileView(item) {
  return {
    id: item.id,
    kind: 'file',
    name: item.filename || item.id,
    filename: item.filename || '',
    // 存储文件的主键就是对象 key
    key: item.path || item.id,
    downloadKey: item.path || item.id,
    sizeText: item.size || '-',
    size: parseSizeText(item.size),
    user: item.user || '',
    time: Number(item.upload_time) || 0,
    timeText: tsToStr(item.upload_time)
  }
}

/** 仪表盘聚合 -> 视图模型（补齐空字段，避免视图判空） */
export function overviewView(data) {
  const src = data || {}
  const stat = src.stat || {}
  const worker = stat.worker || {}
  const byKind = worker.byKind || {}
  worker.byKind = {
    listener: byKind.listener || 0,
    pty: byKind.pty || 0,
    file: byKind.file || 0,
    nc: byKind.nc || 0,
    proxy: byKind.proxy || 0
  }
  const trend = src.trend || {}
  return {
    stat: {
      worker,
      host: stat.host || { total: 0, online: 0, offline: 0 },
      session: stat.session || 0,
      command: stat.command || { today: 0, total: 0 },
      build: stat.build || 0
    },
    osDist: src.osDist || {},
    trend: {
      days: trend.days || [],
      hostsUp: trend.hostsUp || [],
      cmdCount: trend.cmdCount || []
    },
    unavailable: src.unavailable || [],
    updatedAt: src.updatedAt || 0
  }
}

/* ---------------- MCP 服务管理 ---------------- */

/** MCP 审批状态 -> 中文标签 */
export const MCP_APPROVAL_STATUS = {
  pending: { label: '待审批', color: 'warning' },
  approved: { label: '已批准', color: 'success' },
  rejected: { label: '已拒绝', color: 'danger' },
  expired: { label: '已过期', color: 'info' }
}

/** MCP key -> 视图模型（列表不含明文/密文） */
export function mcpKeyView(item) {
  return {
    id: item.id,
    remark: item.remark || '',
    boundUsername: item.bound_username || '',
    createdBy: item.created_by || '',
    createdAt: Number(item.created_at) || 0,
    createdAtText: tsToStr(item.created_at),
    lastUsedAt: Number(item.last_used_at) || 0,
    lastUsedText: item.last_used_at ? tsToStr(item.last_used_at) : '从未使用',
    enabled: !!item.enabled
  }
}

/** MCP 审批/拦截记录 -> 视图模型 */
export function mcpApprovalView(item) {
  const status = item.status || 'pending'
  // args_exec 是批准后实际执行的完整参数（凭证类仍为掩码，业务参数不截断）。
  const argsExec = item.args_exec
  let argsExecText = ''
  if (argsExec !== undefined && argsExec !== null && argsExec !== '') {
    argsExecText = typeof argsExec === 'string' ? argsExec : JSON.stringify(argsExec, null, 2)
  }
  return {
    id: item.id,
    opId: item.op_id || '',
    boundUsername: item.bound_username || '',
    status,
    statusMeta: MCP_APPROVAL_STATUS[status] || { label: status, color: 'info' },
    args: item.args || {},
    argsText: JSON.stringify(item.args || {}, null, 2),
    argsExec,
    argsExecText,
    result: item.result || null,
    resultText: item.result ? JSON.stringify(item.result, null, 2) : '',
    message: item.message || '',
    requestedAt: Number(item.requested_at) || 0,
    requestedText: tsToStr(item.requested_at),
    expiresAt: Number(item.expires_at) || 0,
    expiresText: tsToStr(item.expires_at),
    decidedBy: item.decided_by || '',
    decidedAt: Number(item.decided_at) || 0,
    decidedText: item.decided_at ? tsToStr(item.decided_at) : '-'
  }
}

/**
 * MCP 调用统计 -> 视图模型。
 *
 * 补齐空字段并把趋势序列补成等长：缺失日期由后端补 0，
 * 旧版后端缺字段时这里同样给出可渲染的空态，避免视图层判空。
 */
export function mcpCallStatView(data) {
  const src = data || {}
  const today = src.today || {}
  const trend = src.trend || {}
  const days = Array.isArray(trend.days) ? trend.days : []
  const num = (v) => Number(v) || 0
  const series = (list) => {
    const arr = Array.isArray(list) ? list : []
    return days.map((_, i) => num(arr[i]))
  }
  const success = num(src.success)
  const failure = num(src.failure)
  const executed = success + failure
  const ops = (Array.isArray(src.ops) ? src.ops : []).map((item) => {
    const ok = num(item.success)
    const bad = num(item.failure)
    const done = ok + bad
    return {
      opId: item.op_id || '',
      total: num(item.total),
      success: ok,
      failure: bad,
      intercept: num(item.intercept),
      successRate: done ? Math.round((ok / done) * 1000) / 10 : 0
    }
  })
  return {
    total: num(src.total),
    success,
    failure,
    intercept: num(src.intercept),
    // 成功率 = 成功 / (成功 + 失败)：被拦截的调用尚未执行，不参与。
    successRate: executed ? Math.round((success / executed) * 1000) / 10 : 0,
    today: {
      total: num(today.total),
      success: num(today.success),
      failure: num(today.failure),
      intercept: num(today.intercept)
    },
    trend: {
      days,
      success: series(trend.success),
      failure: series(trend.failure),
      intercept: series(trend.intercept)
    },
    ops,
    days: num(src.days) || days.length,
    updatedAt: num(src.updated_at)
  }
}

/* ============================================================
 * 拓扑视图
 * ============================================================ */

/** 拓扑节点角色配色：直连 / 内网 / 孤儿 / 投递目标 / 离线。 */
export const TOPOLOGY_COLORS = {
  direct: '#12d89a',
  lateral: '#a78bfa',
  orphaned: '#f5a524',
  target: '#38bdf8',
  offline: '#5f6f85'
}

/** 链路状态 -> 边的线型与颜色。 */
export const TOPOLOGY_EDGE_STYLES = {
  active: { type: 'solid', color: '#12d89a', width: 2 },
  pending: { type: 'dashed', color: '#38bdf8', width: 1.6 },
  offline: { type: 'dotted', color: '#f5a524', width: 1.4 },
  closed: { type: 'dotted', color: '#5f6f85', width: 1 },
  expired: { type: 'dotted', color: '#5f6f85', width: 1 },
  orphaned: { type: 'dotted', color: '#f5a524', width: 1.4 }
}

/** 投递终态 -> 中文标签。 */
export const TOPOLOGY_DELIVERY_LABELS = {
  accepted: '投递中',
  succeeded: '投递成功',
  failed: '投递失败',
  timeout: '等待超时'
}

/* ------------------------------------------------------------
 * 节点图标（等距 3D 立体实体）
 *
 * 每个节点渲染成一张 48×48 的内联 SVG，两部分叠成：
 *   ① 等距 3D 立体实体：靠**物体轮廓**表达角色
 *      直连 = 显示器 / 内网 = 服务器机柜 /
 *      孤儿 = 顶层模块悬浮的机柜 / 投递目标 = 靶盘
 *   ② 右上角状态角标：在线 = 高光小球，待接入 = 实心球 + 虚线外环，
 *      离线 = 空心玻璃圈
 *
 * 图标是静态常量，不含任何后端数据；离线只换配色，几何一字不改。
 * SVG 源码必须纯 ASCII（btoa 编码前会剔除非 ASCII 字符）。
 * ------------------------------------------------------------ */

/** 节点图标边长（正方形像素）。 */
export const TOPOLOGY_ICON_SIZE = 58

/** 投递目标用靶盘，内接面积小，单独放大一档补偿视觉尺寸。 */
export const TOPOLOGY_ICON_SIZE_TARGET = 62

/** 角色基色。离线态整体换成灰色，几何不变。 */
const TOPOLOGY_ICON_BASE = {
  direct: '#12d89a',
  lateral: '#a78bfa',
  orphan: '#f5a524',
  target: '#38bdf8',
  offline: '#5f6f85'
}

/** 节点图标支持的四种角色。 */
export const TOPOLOGY_ICON_ROLES = ['direct', 'lateral', 'orphan', 'target']

/** 状态角标锚点：贴各自立体实体的右上角空档处（画布坐标，不随实体缩放）。 */
const TOPOLOGY_ICON_BADGE = {
  direct: { x: 39, y: 11 },
  lateral: { x: 39, y: 11 },
  orphan: { x: 39, y: 11 },
  target: { x: 40, y: 13 }
}

/** 角色默认角标状态：投递目标是「待接入」，其余为「在线」。 */
const TOPOLOGY_ICON_DEFAULT_STATE = {
  direct: 'on',
  lateral: 'on',
  orphan: 'on',
  target: 'pending'
}

/* ---------- 颜色数学 ---------- */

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

/* ---------- 等距几何 ---------- */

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

/** 绕自身中心缩放多边形（同心环、顶面凹槽用）。 */
function scalePoly(poly, k) {
  const cx = poly.reduce((s, p) => s + p[0], 0) / poly.length
  const cy = poly.reduce((s, p) => s + p[1], 0) / poly.length
  return poly.map((p) => [cx + (p[0] - cx) * k, cy + (p[1] - cy) * k])
}

/** 多边形 -> SVG path d。 */
function polyPath(points) {
  if (!points || !points.length) return ''
  const body = points
    .map((p) => `${Math.round(p[0] * 100) / 100},${Math.round(p[1] * 100) / 100}`)
    .join(' ')
  return `M ${body} Z`
}

/* ---------- 立体实体构造器 ---------- */

/** 一个等距盒体的三个可见面。 */
function boxFaces(box, p, id, opts = {}) {
  const stroke = opts.stroke ? ` stroke="${opts.stroke}" stroke-width="${opts.sw || 0.7}" stroke-linejoin="round"` : ''
  const dash = opts.dash ? ` stroke-dasharray="${opts.dash}"` : ''
  const op = opts.opacity != null ? ` fill-opacity="${opts.opacity}"` : ''
  const ft = opts.fillTop || `url(#${id}-top)`
  const ff = opts.fillFront || `url(#${id}-front)`
  const fs = opts.fillSide || `url(#${id}-side)`
  const cls = opts.cls || 'vt3d-face'
  return (
    `<path class="${cls}-side" d="${polyPath(box.side)}" fill="${fs}"${op}${stroke}${dash}/>` +
    `<path class="${cls}-front" d="${polyPath(box.front)}" fill="${ff}"${op}${stroke}${dash}/>` +
    `<path class="${cls}-top" d="${polyPath(box.top)}" fill="${ft}"${op}${stroke}${dash}/>`
  )
}

/** 等距圆柱（水平圆在 2:1 投影下是 2:1 椭圆）：侧壁 + 顶面椭圆。 */
function isoDisc(cx, cy, rx, ry, h) {
  const wall =
    `M ${cx - rx} ${cy} Q ${cx} ${cy + 2 * ry} ${cx + rx} ${cy} ` +
    `L ${cx + rx} ${cy + h} Q ${cx} ${cy + 2 * ry + h} ${cx - rx} ${cy + h} Z`
  return { cx, cy, rx, ry, h, wall }
}

/** 椭圆上参数 t 处的点（t 用弧度，屏幕坐标 y 向下）。 */
function ellipsePoint(disc, t) {
  return [disc.cx + disc.rx * Math.cos(t), disc.cy + disc.ry * Math.sin(t)]
}

/** 直连入口：等距显示器（底座 + 立柱 + 屏幕板，屏幕面发光）。 */
function buildDirect(p, id) {
  const screen = isoBox(11, 33, 17, 3, 16)
  const stand = isoBox(16.5, 40.75, 6, 3, 5)
  const base = isoBox(16, 42, 8, 4, 2)
  const display = faceQuad(screen, 0.11, 0.89, 0.14, 0.86)
  const sheen = faceQuad(screen, 0.16, 0.36, 0.6, 0.82)
  const lamp = facePoint(screen, 0.83, 0.07)
  return {
    focus: [18, 32.5],
    body:
      `<ellipse class="vt3d-pool" cx="16" cy="45.5" rx="12" ry="3" fill="${p.shadow}"/>` +
      boxFaces(base, p, id, { cls: 'vt3d-base' }) +
      boxFaces(stand, p, id, { cls: 'vt3d-stand' }) +
      boxFaces(screen, p, id, { cls: 'vt3d-face', stroke: p.edge, sw: 0.7 }) +
      `<path class="vt3d-screen" d="${polyPath(display)}" fill="url(#${id}-glow)"/>` +
      `<path class="vt3d-screen-gloss" d="${polyPath(sheen)}" fill="#ffffff" opacity="0.13"/>` +
      `<circle class="vt3d-led-dot" cx="${lamp[0].toFixed(2)}" cy="${lamp[1].toFixed(2)}" r="1.2" fill="currentColor"/>`
  }
}

/** 内网主机：等距服务器机柜（三层模块槽 + 模块指示灯）。 */
function buildLateral(p, id) {
  const cab = isoBox(14, 37, 14, 6, 21)
  const vent = scalePoly(cab.top, 0.58)
  const bays = [
    { q: faceQuad(cab, 0.1, 0.9, 0.07, 0.31), lamp: facePoint(cab, 0.17, 0.19) },
    { q: faceQuad(cab, 0.1, 0.9, 0.38, 0.62), lamp: facePoint(cab, 0.17, 0.5) },
    { q: faceQuad(cab, 0.1, 0.9, 0.69, 0.93), lamp: facePoint(cab, 0.17, 0.81) }
  ]
  return {
    focus: [18, 31.5],
    body:
      `<ellipse class="vt3d-pool" cx="17" cy="45.5" rx="13" ry="3" fill="${p.shadow}"/>` +
      boxFaces(cab, p, id, { cls: 'vt3d-face', stroke: p.edge, sw: 0.7 }) +
      `<path class="vt3d-vent" d="${polyPath(vent)}" fill="${p.recess}" opacity="0.75"/>` +
      bays
        .map(
          (b) =>
            `<path class="vt3d-bay" d="${polyPath(b.q)}" fill="${p.recess}"/>` +
            `<circle class="vt3d-led-dot" cx="${b.lamp[0].toFixed(2)}" cy="${b.lamp[1].toFixed(2)}" r="1.3" fill="currentColor"/>`
        )
        .join('')
  }
}

/** 孤儿内网：顶层模块悬浮的机柜（父级链路已断）。 */
function buildOrphan(p, id) {
  const cab = isoBox(14, 38, 13, 5, 13)
  // 顶层模块整块上移，与柜顶留出可见的空隙。
  const mod = isoBox(14, 12, 13, 5, 3.5)
  const slot = scalePoly(cab.top, 0.62)
  const bays = [
    { q: faceQuad(cab, 0.1, 0.9, 0.12, 0.44), lamp: facePoint(cab, 0.17, 0.28) },
    { q: faceQuad(cab, 0.1, 0.9, 0.58, 0.9), lamp: facePoint(cab, 0.17, 0.74) }
  ]
  // 断链：从悬浮模块底面中心垂到柜体顶面中心的一段虚线。
  const a = polyCenter(mod.bottom)
  const b = polyCenter(cab.top)
  return {
    focus: [18, 27.75],
    body:
      `<ellipse class="vt3d-pool" cx="17" cy="45.5" rx="13" ry="3" fill="${p.shadow}"/>` +
      boxFaces(cab, p, id, { cls: 'vt3d-face', stroke: p.edge, sw: 0.7 }) +
      `<path class="vt3d-socket" d="${polyPath(slot)}" fill="${p.recess}" stroke="${p.base}" ` +
      `stroke-width="0.9" stroke-dasharray="2.6 2.2"/>` +
      bays
        .map(
          (x) =>
            `<path class="vt3d-bay" d="${polyPath(x.q)}" fill="${p.recess}"/>` +
            `<circle class="vt3d-led-dot" cx="${x.lamp[0].toFixed(2)}" cy="${x.lamp[1].toFixed(2)}" r="1.3" fill="currentColor"/>`
        )
        .join('') +
      `<path class="vt3d-broken-link" d="M ${a[0].toFixed(2)} ${a[1].toFixed(2)} L ${b[0].toFixed(2)} ${b[1].toFixed(2)}" ` +
      `fill="none" stroke="${p.base}" stroke-width="1.3" stroke-dasharray="2.6 2.2"/>` +
      boxFaces(mod, p, id, { cls: 'vt3d-detached', stroke: p.base, sw: 1, dash: '3 2.4', opacity: 0.55 })
  }
}

/** 投递目标：等距靶盘（扁圆柱 + 同心环 + 立针），最外圈保留虚线描边。 */
function buildTarget(p, id) {
  const disc = isoDisc(24, 30, 12, 6, 2.5)
  const ticks = [-0.785, 0.785, 2.356, 3.927].map((t) => {
    const inner = ellipsePoint({ cx: disc.cx, cy: disc.cy, rx: disc.rx * 0.63, ry: disc.ry * 0.63 }, t)
    const outer = ellipsePoint(disc, t)
    return `M ${inner[0].toFixed(2)} ${inner[1].toFixed(2)} L ${outer[0].toFixed(2)} ${outer[1].toFixed(2)}`
  })
  return {
    focus: [24.5, 25.5],
    body:
      `<ellipse class="vt3d-pool" cx="24" cy="39" rx="13" ry="2.8" fill="${p.shadow}"/>` +
      `<path class="vt3d-disc-wall" d="${disc.wall}" fill="${p.sideLo}"/>` +
      `<ellipse class="vt3d-disc" cx="${disc.cx}" cy="${disc.cy}" rx="${disc.rx}" ry="${disc.ry}" fill="url(#${id}-top)"/>` +
      `<ellipse class="vt3d-ring" cx="${disc.cx}" cy="${disc.cy}" rx="${(disc.rx * 0.63).toFixed(2)}" ` +
      `ry="${(disc.ry * 0.63).toFixed(2)}" fill="none" stroke="${p.glow}" stroke-width="1.1"/>` +
      `<ellipse class="vt3d-ring" cx="${disc.cx}" cy="${disc.cy}" rx="${(disc.rx * 0.31).toFixed(2)}" ` +
      `ry="${(disc.ry * 0.31).toFixed(2)}" fill="none" stroke="${p.glow}" stroke-width="1.1"/>` +
      `<path class="vt3d-tick" d="${ticks.join(' ')}" fill="none" stroke="currentColor" stroke-width="1.1" stroke-linecap="round"/>` +
      `<ellipse class="vt3d-socket" cx="${disc.cx}" cy="${disc.cy}" rx="3.2" ry="1.6" fill="${p.recess}"/>` +
      `<path class="vt3d-needle" d="M 22.9 30 L 24 16.5 L 25.1 30 Z" fill="${p.frontLo}" stroke="${p.edge}" stroke-width="0.7"/>` +
      `<circle class="vt3d-needle-ball" cx="24" cy="15" r="2" fill="url(#${id}-led)"/>` +
      `<ellipse class="vt3d-dashed-ring" cx="${disc.cx}" cy="${disc.cy}" rx="${disc.rx}" ry="${disc.ry}" ` +
      `fill="none" stroke="${p.glow}" stroke-width="1.3" stroke-dasharray="3 2.2"/>`
  }
}

/**
 * 角色 -> 立体实体构造器。
 *
 * 构造器返回 { focus, body }：focus 是实体的视觉中心（在设计坐标系里），
 * body 是实体图元。渲染时按 TOPOLOGY_ICON_SCALE 放大并把 focus 对到画布中心，
 * 保证实体在 48×48 画布里占满、且图形中心与节点坐标重合（标签不会被压住）。
 */
const TOPOLOGY_ICON_BUILDERS = {
  direct: buildDirect,
  lateral: buildLateral,
  orphan: buildOrphan,
  target: buildTarget
}

/** 各角色的放大系数：把实体撑到画布里，与旧的平面图标视觉份量相当。 */
const TOPOLOGY_ICON_SCALE = {
  direct: 1.3,
  lateral: 1.3,
  orphan: 1.3,
  target: 1.15
}

/** 渐变与径向高光定义。 */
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
    `<radialGradient id="${id}-led" cx="0.34" cy="0.28" r="0.8">` +
    `<stop offset="0" stop-color="${p.glow}"/><stop offset="0.5" stop-color="${p.base}"/>` +
    `<stop offset="1" stop-color="${p.sideLo}"/></radialGradient>` +
    `<radialGradient id="${id}-ledglow" cx="0.5" cy="0.5" r="0.5">` +
    `<stop offset="0" stop-color="${p.base}" stop-opacity="0.5"/>` +
    `<stop offset="0.55" stop-color="${p.base}" stop-opacity="0.16"/>` +
    `<stop offset="1" stop-color="${p.base}" stop-opacity="0"/></radialGradient>` +
    `</defs>`
  )
}

/**
 * 状态角标：在线是高光小球，待接入是实心球加虚线外环，离线是空心玻璃圈。
 * 三态共用同一套几何，只有 paint 不同。
 */
function iconBadge(p, id, state, at) {
  const { x: cx, y: cy } = at
  // 三态共用同一套几何（同心圆 + 高光椭圆），只有 paint 不同。
  const ring = `<circle class="vt3d-led-ring" cx="${cx}" cy="${cy}" r="5.8"`
  const led = `<circle class="vt3d-led" cx="${cx}" cy="${cy}" r="4"`
  const spec = `<ellipse class="vt3d-led-spec" cx="${(cx - 1.2).toFixed(2)}" cy="${(cy - 1.4).toFixed(2)}" ` +
    `rx="1.25" ry="0.9" transform="rotate(-30 ${(cx - 1.2).toFixed(2)} ${(cy - 1.4).toFixed(2)})"`
  if (state === 'off') {
    // 离线：空心虚线玻璃圈，形状保留只换质感。
    return (
      ring + ` fill="none" stroke="none"/>` +
      led + ` fill="rgba(95,111,133,0.16)" stroke="${p.soft}" stroke-width="1.8" stroke-dasharray="2.4 2"/>` +
      spec + ` fill="#ffffff" opacity="0.14"/>`
    )
  }
  if (state === 'pending') {
    // 待接入：实心球 + 外圈虚线环（还没接上）。
    return (
      ring + ` fill="none" stroke="${p.base}" stroke-width="1.2" stroke-dasharray="2.4 2.2" opacity="0.85"/>` +
      led + ` fill="url(#${id}-led)"/>` +
      spec + ` fill="#ffffff" opacity="0.85"/>`
    )
  }
  // 在线：高光 LED 球 + 柔光晕。
  return (
    ring + ` fill="url(#${id}-ledglow)"/>` +
    led + ` fill="url(#${id}-led)"/>` +
    spec + ` fill="#ffffff" opacity="0.85"/>`
  )
}

/**
 * 生成节点图标 SVG 文本。
 *
 * @param {'direct'|'lateral'|'orphan'|'target'} role 角色（决定立体实体）
 * @param {{online?: boolean, state?: 'on'|'off'|'pending'}} opts
 *   state 优先；online=false 等价于 state='off'；未给时取角色默认态。
 */
export function topologyIconSvg(role, opts = {}) {
  const key = TOPOLOGY_ICON_BUILDERS[role] ? role : 'direct'
  const state = resolveIconState(key, opts)
  const palette = isoPalette(state === 'off' ? TOPOLOGY_ICON_BASE.offline : TOPOLOGY_ICON_BASE[key])
  // 渐变 id 按「角色 + 状态」确定性命名：图例与提示条用 v-html 把多张图标
  // 注入同一个 DOM，同名 id 的定义完全一致，解析到首个即可。
  const id = `vt3d-${key}-${state}`
  const built = TOPOLOGY_ICON_BUILDERS[key](palette, id)
  // 实体放大后对齐画布中心：图形中心与节点坐标重合，标签位置不受影响。
  const k = TOPOLOGY_ICON_SCALE[key]
  const [fx, fy] = built.focus
  const transform = `translate(${(24 - fx * k).toFixed(2)} ${(24 - fy * k).toFixed(2)}) scale(${k})`
  return (
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 48 48" width="48" height="48" color="${palette.base}">` +
    iconDefs(palette, id) +
    `<g class="vt3d-body" transform="${transform}">${built.body}</g>` +
    `<g class="vt3d-badge">${iconBadge(palette, id, state, TOPOLOGY_ICON_BADGE[key])}</g>` +
    `</svg>`
  )
}

/** 解析图标状态：显式 state 优先，其次 online=false 视作离线，最后取角色默认态。 */
function resolveIconState(role, opts) {
  if (opts.state === 'on' || opts.state === 'off' || opts.state === 'pending') return opts.state
  if (opts.online === false) return 'off'
  return TOPOLOGY_ICON_DEFAULT_STATE[role] || 'on'
}

/** 节点角色：direct / lateral / orphan / target。 */
export function topologyRole(node) {
  const n = node || {}
  if (n.kind === 'target' || n.entry === 'target') return 'target'
  if (n.entry === 'lateral' || (n.lateral && n.lateral.link_id)) {
    return n.lateral && n.lateral.state === 'orphaned' ? 'orphan' : 'lateral'
  }
  return 'direct'
}

/** 节点角色标签：直连 / 内网 Lx / 孤儿 Lx / 待接入。 */
export function topologyRoleLabel(node) {
  const n = node || {}
  const role = topologyRole(n)
  const depth = n.lateral && n.lateral.depth != null ? Number(n.lateral.depth) || 0 : 0
  switch (role) {
    case 'target':
      return '待接入'
    case 'orphan':
      return `孤儿 L${depth}`
    case 'lateral':
      return `内网 L${depth}`
    default:
      return '直连'
  }
}

/** 节点可读地址：入口地址 > 本地 IP > 标识前缀。 */
export function topologyAddr(node) {
  const n = node || {}
  const candidates = [n.entry_addr, n.local_ip]
  for (const value of candidates) {
    const text = String(value || '').trim()
    if (text && text !== '未知' && text !== '-') return text
  }
  return shortId(n.id)
}

/** 链路边标签：传输 · 投递技术。 */
export function topologyEdgeLabel(edge) {
  const e = edge || {}
  const transport = String(e.transport || '').toUpperCase()
  const tech = e.technique ? lateralTechniqueLabel(e.technique) : ''
  return [transport, tech].filter(Boolean).join(' · ') || '链路'
}

/** 拓扑 tooltip 文本转义（主机名/备注来自被控端，不能直接拼 HTML）。 */
function escapeHtml(value) {
  return String(value == null ? '' : value).replace(/[&<>"']/g, (c) => ({
    '&': '&amp;',
    '<': '&lt;',
    '>': '&gt;',
    '"': '&quot;',
    "'": '&#39;'
  }[c]))
}

/**
 * 计算分层树坐标。
 *
 * 与力导向不同，横向父子关系是已知的：入口根在左，子级按深度右移，
 * 同一父级的兄弟纵向排列，父节点居中于子节点。多棵树（多个入口根）
 * 上下排布。父指针成环时把该节点提升为根，避免递归死循环。
 *
 * @returns {{positions: Map<string,{x:number,y:number}>, roots: string[],
 *            children: Map<string,string[]>, parentOf: Map<string,string>}}
 */
export function buildTopologyLayout(nodes, edges) {
  const list = Array.isArray(nodes) ? nodes : []
  const links = Array.isArray(edges) ? edges : []
  const byId = new Map()
  list.forEach((n) => {
    if (n && n.id && !byId.has(n.id)) byId.set(n.id, n)
  })

  const parentOf = new Map()
  links.forEach((e) => {
    if (!e || !byId.has(e.source) || !byId.has(e.target)) return
    if (e.source === e.target) return
    if (parentOf.has(e.target)) return // 第一条边为准，重复链路不改变树形
    parentOf.set(e.target, e.source)
  })

  // 环保护：反复删掉成环节点的父指针，直到没有环。
  let changed = true
  while (changed) {
    changed = false
    byId.forEach((_, id) => {
      const seen = new Set([id])
      let cur = parentOf.get(id)
      while (cur) {
        if (seen.has(cur)) {
          parentOf.delete(id)
          changed = true
          break
        }
        seen.add(cur)
        cur = parentOf.get(cur)
      }
    })
  }

  const children = new Map()
  const roots = []
  byId.forEach((_, id) => children.set(id, []))
  byId.forEach((_, id) => {
    const parent = parentOf.get(id)
    if (parent && children.has(parent)) children.get(parent).push(id)
    else roots.push(id)
  })

  const rank = { direct: 0, lateral: 1, orphan: 1, target: 2 }
  const sortIds = (a, b) => {
    const na = byId.get(a) || {}
    const nb = byId.get(b) || {}
    const ra = rank[topologyRole(na)] ?? 3
    const rb = rank[topologyRole(nb)] ?? 3
    if (ra !== rb) return ra - rb
    if (!!na.online !== !!nb.online) return na.online ? -1 : 1
    return String(na.hostname || na.id).localeCompare(String(nb.hostname || nb.id))
  }
  roots.sort(sortIds)
  children.forEach((kids) => kids.sort(sortIds))

  const positions = new Map()
  let cursor = 0
  const place = (id, depth) => {
    const kids = children.get(id) || []
    let y
    if (!kids.length) {
      y = cursor
      cursor += 1
    } else {
      const ys = kids.map((kid) => place(kid, depth + 1))
      y = (ys[0] + ys[ys.length - 1]) / 2
    }
    positions.set(id, { x: depth * 290, y })
    return y
  }
  roots.forEach((id) => {
    place(id, 0)
    cursor += 0.5 // 根与根之间留出视觉分隔
  })

  let minY = Infinity
  positions.forEach((p) => {
    minY = Math.min(minY, p.y)
  })
  positions.forEach((p, id) => {
    positions.set(id, { x: p.x + 40, y: (p.y - minY) * 96 + 34 })
  })
  return { positions, roots, children, parentOf }
}

/* ------------------------------------------------------------
 * 拓扑画布场景
 *
 * 「网络拓扑」Tab 用自绘 SVG/HTML 画布渲染：分层树坐标来自
 * buildTopologyLayout，节点图标来自 topologyIconSvg。本段补齐画布需要的
 * 三样东西：
 *   ① 链路边几何（三次贝塞尔，也是流动粒子的运动轨迹）；
 *   ② 节点 / 边的详情摘要（悬停 tooltip 的 HTML）；
 *   ③ buildTopologyScene：把聚合应答转成可直接渲染的视图模型
 *      （角色、聚焦淡化、关键字命中、坐标、边路径与标签）。
 * ------------------------------------------------------------ */

/** 链路边从节点图标中心外移的起止距离（留出图标半径与箭头尖端）。 */
const TOPOLOGY_EDGE_TRIM_FROM = 30
const TOPOLOGY_EDGE_TRIM_TO = 34

/**
 * 链路边路径：父节点图标 -> 子节点图标的三次贝塞尔。
 *
 * 起止点沿连线方向从节点中心外移，避免箭头与线头被立体图标盖住；控制点
 * 沿水平方向展开（分层树里父子横向间距固定），让流动粒子保持
 * 「入口 -> 内网」的方向感，也更像一条真实的数据通道。
 */
export function topologyEdgePath(from, to) {
  const a = from || { x: 0, y: 0 }
  const b = to || { x: 0, y: 0 }
  const dx = b.x - a.x
  const dy = b.y - a.y
  const len = Math.hypot(dx, dy) || 1
  const ux = dx / len
  const uy = dy / len
  const start = { x: a.x + ux * TOPOLOGY_EDGE_TRIM_FROM, y: a.y + uy * TOPOLOGY_EDGE_TRIM_FROM }
  const end = { x: b.x - ux * TOPOLOGY_EDGE_TRIM_TO, y: b.y - uy * TOPOLOGY_EDGE_TRIM_TO }
  const c = Math.max(28, Math.min(150, Math.abs(end.x - start.x) * 0.55))
  const d =
    `M ${start.x.toFixed(2)} ${start.y.toFixed(2)} ` +
    `C ${(start.x + c).toFixed(2)} ${start.y.toFixed(2)} ` +
    `${(end.x - c).toFixed(2)} ${end.y.toFixed(2)} ${end.x.toFixed(2)} ${end.y.toFixed(2)}`
  return { d, start, end, length: Math.hypot(end.x - start.x, end.y - start.y) }
}

/**
 * 拓扑节点悬停摘要（HTML）：主机基础信息、角色、父级与链路参数。
 *
 * 画布用自绘 tooltip，不再经过 ECharts formatter；所有来自被控端的文本
 * （主机名 / 账户 / 备注 / 错误）都先转义，防止 HTML 注入。
 *
 * @param {object} node 聚合应答里的主机节点
 * @param {{role?: string, link?: object, parentName?: string, rootName?: string}} ctx
 *   画布侧预计算的上下文（角色、所属链路、父级 / 根主机名）
 */
export function topologyNodeTip(node, ctx = {}) {
  const raw = node || {}
  const role = ctx.role || topologyRole(raw)
  const link = ctx.link || null
  const lines = [`<b>${escapeHtml(raw.hostname || raw.id)}</b>`, `角色：${escapeHtml(topologyRoleLabel(raw))}`]
  if (role === 'target') {
    lines.push('类型：投递目标（尚未接入）')
    lines.push(`目标地址：${escapeHtml(raw.entry_addr || raw.hostname || '-')}`)
    if (raw.remark) lines.push(`投递技术：${escapeHtml(lateralTechniqueLabel(raw.remark))}`)
    if (link && link.delivery && TOPOLOGY_DELIVERY_LABELS[link.delivery.state]) {
      lines.push(`投递：${escapeHtml(TOPOLOGY_DELIVERY_LABELS[link.delivery.state])}`)
    }
    if (link && link.last_error) lines.push(`最近错误：${escapeHtml(link.last_error)}`)
    lines.push('<span class="htg-tip-hint">目标尚未接入，点击不跳转</span>')
    return lines.join('<br/>')
  }
  lines.push(`状态：${raw.online ? '在线' : '离线'}`)
  lines.push(`地址：${escapeHtml(topologyAddr(raw))}`)
  lines.push(`系统 / 账户：${escapeHtml(raw.os_type || '-')} / ${escapeHtml(raw.username || '-')}`)
  if (raw.lateral) {
    const parent = ctx.parentName || raw.lateral.parent_host_id || '-'
    const root = ctx.rootName || raw.lateral.root_host_id || '-'
    lines.push(`父级：${escapeHtml(parent)}（${escapeHtml(raw.lateral.parent_host_id || '-')}）`)
    lines.push(`根：${escapeHtml(root)}`)
    lines.push(
      `链路：${escapeHtml((raw.lateral.transport || '-').toUpperCase())} · ` +
        `${escapeHtml(raw.lateral.direction || '-')} · 深度 ${escapeHtml(raw.lateral.depth == null ? '-' : raw.lateral.depth)}`
    )
    lines.push(`链路状态：${escapeHtml(lateralStateLabel(raw.lateral.state))}`)
    if (link) {
      lines.push(`投递技术：${escapeHtml(lateralTechniqueLabel(link.technique))}`)
      if (link.last_error) lines.push(`最近错误：${escapeHtml(link.last_error)}`)
    }
    if (raw.entry_addr) lines.push(`入口地址：${escapeHtml(raw.entry_addr)}`)
  } else {
    lines.push('入口：直连监听器')
  }
  if (raw.remark) lines.push(`备注：${escapeHtml(raw.remark)}`)
  lines.push('<span class="htg-tip-hint">点击打开主机详情</span>')
  return lines.join('<br/>')
}

/** 拓扑链路悬停摘要（HTML）：链路参数、投递终态、最近错误与创建时间。 */
export function topologyEdgeTip(edge) {
  const raw = edge || {}
  const delivery = raw.delivery || null
  const lines = [
    `<b>链路 ${escapeHtml(raw.link_id || '-')}</b>`,
    `类型：${escapeHtml((raw.transport || '-').toUpperCase())} · ${escapeHtml(raw.direction || '-')} · ${escapeHtml(lateralTechniqueLabel(raw.technique))}`,
    `状态：${escapeHtml(lateralStateLabel(raw.state))}（深度 ${raw.depth == null ? '-' : escapeHtml(raw.depth)}）`,
    `父级标识：${escapeHtml(raw.source || '-')} → 目标：${escapeHtml(raw.target_addr || raw.target || '-')}`
  ]
  if (delivery) {
    lines.push(`投递：${escapeHtml(TOPOLOGY_DELIVERY_LABELS[delivery.state] || delivery.state || '-')}`)
    if (delivery.detail) lines.push(`结论：${escapeHtml(delivery.detail)}`)
  }
  if (raw.last_error) lines.push(`最近错误：${escapeHtml(raw.last_error)}`)
  if (raw.created_at) lines.push(`创建：${escapeHtml(tsToStr(raw.created_at))}`)
  return lines.join('<br/>')
}

/** 节点视觉外扩：图标半径 + 标签占位（直连标签在下、内网 / 目标标签在右）。 */
const TOPOLOGY_NODE_HALF = 36
const TOPOLOGY_LABEL_W = 240

/** 单个节点在画布世界坐标里的包围盒（含标签占位，fit 时不被裁切）。 */
function topologyNodeExtent(node) {
  if (node.placement === 'bottom') {
    return {
      minX: node.x - TOPOLOGY_LABEL_W / 2,
      maxX: node.x + TOPOLOGY_LABEL_W / 2,
      minY: node.y - TOPOLOGY_NODE_HALF,
      maxY: node.y + 92
    }
  }
  return {
    minX: node.x - TOPOLOGY_NODE_HALF,
    maxX: node.x + TOPOLOGY_LABEL_W,
    minY: node.y - 44,
    maxY: node.y + 44
  }
}

/**
 * 聚合拓扑应答 -> 画布场景。
 *
 * 输出可直接渲染的节点 / 边视图模型：
 *   - 节点：角色（直连 / 内网 / 孤儿 / 投递目标）、离线只换配色的图标、
 *     坐标、标签位置、聚焦与关键字淡化状态；
 *   - 边：三次贝塞尔路径（也是粒子运动轨迹）、线型与颜色、方向箭头、
 *     传输 / 技术标签、投递终态。
 *
 * 布局是稳定的分层树，聚焦 / 关键字只做淡化不改坐标（规格要求聚焦不重新布局）；
 * 世界坐标整体平移到正象限，SVG viewBox 与缩放计算都不必处理负值。
 *
 * @param {object} graph 拓扑聚合应答
 * @param {{focus?: 'all'|'direct'|'lateral', keyword?: string}} opts
 *   focus 聚焦角色；keyword 为本地定位关键字（只淡化不删节点）。
 */
export function buildTopologyScene(graph, opts = {}) {
  const src = graph || {}
  const focus = opts.focus === 'direct' || opts.focus === 'lateral' ? opts.focus : 'all'
  const keyword = String(opts.keyword || '').trim().toLowerCase()
  const nodes = (Array.isArray(src.nodes) ? src.nodes : []).filter((n) => n && n.id)
  const edges = (Array.isArray(src.edges) ? src.edges : []).filter((e) => e && e.source && e.target)
  const layout = buildTopologyLayout(nodes, edges)
  const byId = new Map(nodes.map((n) => [n.id, n]))
  const linkByChild = new Map()
  edges.forEach((e) => {
    if (!linkByChild.has(e.target)) linkByChild.set(e.target, e)
  })
  const nameOf = (id) => {
    const hit = byId.get(id)
    return hit ? hit.hostname || hit.id : id || ''
  }
  // 根主机名：优先用监听器上报的 root_host_id；旧节点只带 parent_host_id 时
  // 沿树的父指针回溯到根，保证悬停摘要里的「根」不空。
  const rootOf = (node) => {
    if (!node.lateral) return ''
    if (node.lateral.root_host_id) return nameOf(node.lateral.root_host_id)
    let cur = node.id
    const seen = new Set()
    while (layout.parentOf.has(cur) && !seen.has(cur)) {
      seen.add(cur)
      cur = layout.parentOf.get(cur)
    }
    return cur === node.id ? '' : nameOf(cur)
  }
  // 关键字只在本机做定位高亮，不触发服务端查询：命中主机名 / 地址 / 账户 /
  // 系统 / 备注 / 入口地址 / 标识，输入即时生效。
  const matchTextOf = (n) =>
    [n.hostname, topologyAddr(n), n.username, n.os_type, n.remark, n.entry_addr, n.id]
      .filter(Boolean)
      .join(' ')
      .toLowerCase()
  const inFocus = (role) =>
    focus === 'all' || (focus === 'direct' ? role === 'direct' : role === 'lateral' || role === 'orphan')

  const sceneNodes = nodes.map((n, index) => {
    const role = topologyRole(n)
    const isTarget = role === 'target'
    const isOrphan = role === 'orphan'
    const offline = !n.online && !isTarget
    const roleKey = isOrphan ? 'orphan' : role
    const state = offline ? 'off' : isTarget ? 'pending' : 'on'
    const matched = !keyword || matchTextOf(n).includes(keyword)
    const pos = layout.positions.get(n.id) || { x: 0, y: 0 }
    return {
      id: n.id,
      raw: n,
      index,
      role,
      roleKey,
      roleLabel: topologyRoleLabel(n),
      isTarget,
      isOrphan,
      online: !offline,
      matched,
      // 聚焦与关键字都只淡化，不改坐标（聚焦切换不重新布局）。
      dim: !inFocus(role) || (!!keyword && !matched),
      x: pos.x,
      y: pos.y,
      name: n.hostname || n.id,
      addr: topologyAddr(n),
      iconSize: isTarget ? TOPOLOGY_ICON_SIZE_TARGET : TOPOLOGY_ICON_SIZE,
      icon: topologyIconSvg(roleKey, { state }),
      // 直连是入口根，标签放节点下方；内网 / 目标放右侧，避免上下相邻节点重叠。
      placement: role === 'direct' ? 'bottom' : 'right',
      link: linkByChild.get(n.id) || null,
      parentName: n.lateral ? nameOf(n.lateral.parent_host_id) : '',
      rootName: rootOf(n)
    }
  })

  const bounds = { minX: Infinity, minY: Infinity, maxX: -Infinity, maxY: -Infinity }
  sceneNodes.forEach((node) => {
    const extent = topologyNodeExtent(node)
    bounds.minX = Math.min(bounds.minX, extent.minX)
    bounds.minY = Math.min(bounds.minY, extent.minY)
    bounds.maxX = Math.max(bounds.maxX, extent.maxX)
    bounds.maxY = Math.max(bounds.maxY, extent.maxY)
  })
  const empty = sceneNodes.length === 0
  const offsetX = empty ? 0 : 60 - bounds.minX
  const offsetY = empty ? 0 : 60 - bounds.minY
  sceneNodes.forEach((node) => {
    node.x += offsetX
    node.y += offsetY
  })
  const nodeMap = new Map(sceneNodes.map((n) => [n.id, n]))

  const sceneEdges = []
  edges.forEach((e, index) => {
    if (e.source === e.target) return
    const fromNode = nodeMap.get(e.source)
    const toNode = nodeMap.get(e.target)
    if (!fromNode || !toNode) return
    const style = TOPOLOGY_EDGE_STYLES[e.state] || {
      type: 'dotted',
      color: TOPOLOGY_COLORS.offline,
      width: 1
    }
    const dim = (fromNode.dim && toNode.dim) || (!!keyword && !fromNode.matched && !toNode.matched)
    const curve = topologyEdgePath(fromNode, toNode)
    // 投递终态只挂在尚无子主机的 pending 边上；active 边只显示传输与技术，
    // 避免「SMB · psexec · 投递成功」这类过长标签压住连线。
    const delivery =
      e.state === 'pending' && e.delivery ? TOPOLOGY_DELIVERY_LABELS[e.delivery.state] || '' : ''
    sceneEdges.push({
      id: e.link_id || e.source + '->' + e.target + ':' + index,
      raw: e,
      index,
      source: e.source,
      target: e.target,
      state: e.state || 'active',
      style,
      dim,
      path: curve.d,
      length: curve.length,
      label: [topologyEdgeLabel(e), delivery].filter(Boolean).join(' · '),
      showLabel: !dim && ['active', 'pending', 'offline', 'orphaned'].includes(e.state),
      // 贝塞尔中点在两端中心连线的中点，标签稍上移避免压住连线。
      labelX: (fromNode.x + toNode.x) / 2,
      labelY: (fromNode.y + toNode.y) / 2 - 14
    })
  })

  const world = empty
    ? { minX: 0, minY: 0, maxX: 1200, maxY: 640, width: 1200, height: 640 }
    : {
        minX: 60,
        minY: 60,
        maxX: bounds.maxX + offsetX + 80,
        maxY: bounds.maxY + offsetY + 80
      }
  if (!empty) {
    world.width = world.maxX - world.minX
    world.height = world.maxY - world.minY
  }
  return { nodes: sceneNodes, edges: sceneEdges, bounds: world }
}

/* ============================================================
 * 进程树
 * ============================================================ */

/**
 * 进程快照 -> 进程树。
 *
 * 以 PPID 建父子关系：父进程不在快照内的条目作为根节点；同一父节点的子进程
 * 按 PID 升序。PPID 构成环时（互相为父）把环上节点按孤儿根处理——条目一个
 * 都不能丢，也不能陷入死循环。
 *
 * 返回的节点带 children 数组；无子节点的 children 为空数组（el-tree 友好）。
 */
export function buildProcessTree(rows) {
  const list = Array.isArray(rows) ? rows : []
  const nodes = new Map()
  list.forEach((r, idx) => {
    if (!r) return
    const pid = String(r.pid)
    nodes.set(pid, {
      pid: r.pid,
      ppid: r.ppid,
      name: r.name || '-',
      user: r.user || '',
      arch: r.arch || '',
      session: r.session,
      path: r.path || '',
      row: r,
      _order: idx,
      children: []
    })
  })

  const roots = []
  const attached = new Set()
  list.forEach((r) => {
    if (!r) return
    const pid = String(r.pid)
    const node = nodes.get(pid)
    if (!node) return
    const ppid = String(r.ppid)
    const parent = ppid !== pid ? nodes.get(ppid) : null
    if (parent && parent !== node) {
      parent.children.push(node)
      attached.add(pid)
    }
  })

  // 收集根：没有被挂到任何父节点下的条目。
  nodes.forEach((node, pid) => {
    if (!attached.has(pid)) roots.push(node)
  })

  // 环保护：环上的节点互相为父，attached 会把它们都标记为已挂载但实际形成环。
  // 这里做一次可达性检查——从根出发能走到的才是真节点，走不到的按孤儿根提出来。
  const reachable = new Set()
  const walk = (node) => {
    if (!node || reachable.has(String(node.pid))) return
    reachable.add(String(node.pid))
    node.children.forEach(walk)
  }
  roots.forEach(walk)
  const orphans = []
  nodes.forEach((node, pid) => {
    if (!reachable.has(pid)) {
      node.children = []
      orphans.push(node)
    }
  })

  const sortTree = (items) => {
    items.sort((a, b) => {
      const na = Number(a.pid)
      const nb = Number(b.pid)
      if (Number.isFinite(na) && Number.isFinite(nb) && na !== nb) return na - nb
      return String(a.pid).localeCompare(String(b.pid))
    })
    items.forEach((item) => sortTree(item.children))
    return items
  }

  return sortTree(roots.concat(orphans))
}

/**
 * 进程的祖先链 PID 集合（含自身）。
 *
 * PPID 缺失（<0）或父进程不在快照内时，链到此为止；环保护同上。
 */
export function processAncestorPids(rows, pid) {
  const list = Array.isArray(rows) ? rows : []
  const byPid = new Map()
  list.forEach((r) => {
    if (r) byPid.set(String(r.pid), r)
  })
  const chain = new Set()
  const self = String(pid)
  if (!self || self === '0' || !byPid.has(self)) return chain
  let cur = self
  const guard = new Set()
  while (cur && !guard.has(cur)) {
    guard.add(cur)
    chain.add(cur)
    const row = byPid.get(cur)
    if (!row) break
    const ppid = String(row.ppid)
    if (!ppid || ppid === '-1' || ppid === cur || !byPid.has(ppid)) break
    cur = ppid
  }
  return chain
}

/* ============================================================
 * 代理转发模式 / 互联通道 / 代理 TOP
 *
 * 本次变更给代理转发新增了「目标模式 × 出口 × 数据面传输」矩阵，
 * 并给代理管理页新增「代理 TOP」编排视图与代理节点互联通道。
 * 这里集中做视图归一，视图层只使用 camelCase 视图模型。
 * ============================================================ */

/** 目标模式可选项（新建转发弹窗）。 */
export const PROXY_MODE_OPTIONS = [
  {
    value: 'port',
    label: '固定目标',
    desc: '监听口是裸 TCP 透传，只转发到固定目标 host:port（存量语义）'
  },
  {
    value: 'socks5',
    label: 'SOCKS5 动态目标',
    desc: '监听口是 SOCKS5 服务（仅 CONNECT），目标由客户端每次请求动态指定'
  }
]

/** 出口模式可选项。 */
export const PROXY_EXIT_OPTIONS = [
  {
    value: 'beacon',
    label: '后门出口',
    desc: '由关联后门发起拨号（需要在线主机与所属监听器节点）'
  },
  {
    value: 'worker',
    label: '代理节点出口',
    desc: '由代理节点本机拨目标，不需要主机'
  },
  {
    value: 'upstream',
    label: '上游互联通道',
    desc: '经已创建的互联通道，由上游代理节点的 SOCKS5 出口拨目标'
  }
]

/** 0xB5 数据面传输方式。 */
export const PROXY_RELAY_OPTIONS = [
  { value: 'direct', label: '直拨', desc: '后门直接连接代理节点（要求后门能出网）' },
  { value: 'lateral', label: '经横向链路', desc: '后门经父级横向链路中转，适用于不出网的内网叶子' }
]

/** 目标模式 -> 中文标签。 */
export function proxyModeLabel(mode) {
  switch (mode) {
    case 'socks5':
      return 'SOCKS5'
    case 'port':
      return '固定目标'
    default:
      return mode ? String(mode) : '固定目标'
  }
}

/** 出口模式 -> 中文标签。 */
export function proxyExitLabel(exitMode) {
  switch (exitMode) {
    case 'worker':
      return '节点出口'
    case 'upstream':
      return '上游通道'
    case 'beacon':
      return '后门出口'
    default:
      return exitMode ? String(exitMode) : '后门出口'
  }
}

/** 数据面传输方式 -> 中文标签。 */
export function proxyRelayLabel(relay) {
  return relay === 'lateral' ? '经横向链路' : '直拨'
}

/**
 * 转发模式矩阵 -> 统一视图。
 *
 * 入参可以是转发列表行（snake_case）也可以是本地 camelCase 表单/节点，
 * 缺失字段一律回落存量语义（port/beacon/direct），便于旧节点平滑展示。
 */
export function proxyTransportView(item) {
  const src = item || {}
  const mode = src.mode || (src.socks5 ? 'socks5' : 'port')
  const exitMode = src.exitMode || src.exit_mode || 'beacon'
  const relayTransport = src.relayTransport || src.relay_transport || 'direct'
  const upstreamLinkId = src.upstreamLinkId || src.upstream_link_id || ''
  const upstreamLinkName = src.upstreamLinkName || src.upstream_link_name || ''
  const exitBase = proxyExitLabel(exitMode)
  const exitText = exitMode === 'upstream' && upstreamLinkName
    ? exitBase + ' ' + upstreamLinkName
    : exitBase
  return {
    mode,
    modeLabel: proxyModeLabel(mode),
    socks5: mode === 'socks5' || !!src.socks5,
    exitMode,
    exitLabel: exitBase,
    // 列表「出口」列的展示文本：上游通道时附上通道名，便于区分多级接力。
    exitText,
    upstreamLinkId,
    upstreamLinkName,
    relayTransport,
    relayLabel: proxyRelayLabel(relayTransport)
  }
}

/** 互联通道行 -> 视图模型（不含任何口令/客户端凭据）。 */
export function proxyUpstreamView(item) {
  const src = item || {}
  const createdAt = Number(src.created_at) || 0
  const lastOkAt = Number(src.last_ok_at) || 0
  const status = src.status || 'active'
  return {
    id: src.id || '',
    name: src.name || '',
    peerAddr: src.peer_addr || '',
    peerForwardId: src.peer_forward_id || '',
    username: src.username || '',
    status,
    statusLabel: status === 'error' ? '异常' : '可用',
    lastError: src.last_error || '',
    createdBy: src.created_by || '',
    createdAt,
    createdAtText: tsToStr(createdAt),
    remark: src.remark || '',
    bytesIn: Number(src.bytes_in) || 0,
    bytesOut: Number(src.bytes_out) || 0,
    activeConns: Number(src.active_conns) || 0,
    lastOkAt,
    lastOkText: lastOkAt ? tsToStr(lastOkAt) : '-'
  }
}

/** 未建代理主机行 -> 视图模型（TOP 左侧列表）。 */
export function proxyUnproxiedHostView(item) {
  const src = item || {}
  return {
    hostId: src.host_id || src.hostId || src.id || '',
    hostname: src.hostname || src.name || '-',
    localIp: src.local_ip || src.localIp || '-',
    remoteIp: src.remote_ip || src.remoteIp || src.egress_ip || '-',
    os: src.os || src.os_type || '',
    listener: src.listener || src.listener_worker || '',
    online: src.online !== false,
    lateralParent: src.lateral_parent || src.lateralParent || '',
    lateralDepth: Number(src.lateral_depth || src.lateralDepth) || 0
  }
}

/** 代理 TOP 节点 -> 视图模型。
 *
 * 保留后端原字段（画布组件直接消费 design §6.1 的 id/kind/name/x/y/meta），
 * 同时附加 camelCase 便利字段供面板与执行进度面板使用。 */
export function proxyTopNodeView(node) {
  const src = node || {}
  const meta = src.meta && typeof src.meta === 'object' ? src.meta : {}
  const planned = !!(src.planned || meta.planned)
  const kind = src.kind || 'host'
  return {
    ...src,
    id: src.id || '',
    kind,
    worker: src.worker || '',
    name: src.name || src.hostname || src.id || '',
    hostId: src.hostId || src.host_id || meta.host_id || '',
    x: Number(src.x) || 0,
    y: Number(src.y) || 0,
    planned,
    meta,
    localIp: src.localIp || meta.local_ip || '',
    egressIp: src.egressIp || meta.egress_ip || meta.remote_ip || '',
    listenPort: Number(src.listenPort || meta.listen_port) || 0,
    mode: src.mode || meta.mode || '',
    exitMode: src.exitMode || meta.exit_mode || '',
    forwardId: src.forwardId || meta.forward_id || '',
    status: src.status || meta.status || '',
    relay: src.relay || meta.relay || '',
    lateralParent: src.lateralParent || meta.lateral_parent || '',
    lateralDepth: Number(src.lateralDepth || meta.lateral_depth) || 0,
    publicAddr: src.publicAddr || meta.public_addr || '',
    portMin: Number(src.portMin || meta.port_min) || 0,
    portMax: Number(src.portMax || meta.port_max) || 0,
    os: src.os || meta.os || ''
  }
}

/** 代理 TOP 边 -> 视图模型（计划边 planned=true，只有计划边可删）。 */
export function proxyTopEdgeView(edge) {
  const src = edge || {}
  const kind = src.kind || 'probe'
  const probeTarget = src.probeTarget || src.probe_target || ''
  return {
    ...src,
    id: src.id || '',
    from: src.from || src.source || '',
    to: src.to || src.target || '',
    kind,
    status: src.status || 'pending',
    label: src.label || probeTarget,
    planned: !!(src.planned || kind === 'probe'),
    probeTarget,
    rtt: Number(src.rtt || src.rtt_ms) || 0,
    error: src.error || ''
  }
}

/** 执行进度里的单步状态 -> 视图模型。
 *
 * 后端步骤 id 形如 `n:<节点id>` / `e:<边id>`，`ref` 才是图内节点/边的 id；
 * 这里把 id 归一成图内 id（画布与进度列表要按它对齐），stepId 保留原始步骤 id。
 */
export function proxyTopStepView(item) {
  const src = item || {}
  const rawId = String(src.id || '').trim()
  const ref = String(src.ref || '').trim()
  let id = ref
  if (!id && (rawId.startsWith('n:') || rawId.startsWith('e:'))) id = rawId.slice(2)
  if (!id) id = rawId
  const rtt = Number(src.rtt_ms != null ? src.rtt_ms : src.rtt) || 0
  return {
    id,
    stepId: rawId,
    kind: src.kind || '',
    title: src.title || '',
    status: src.status || 'pending',
    rtt,
    error: src.error || '',
    forwardId: src.forward_id || src.forwardId || '',
    linkId: src.link_id || src.linkId || '',
    worker: src.worker || '',
    managed: !!src.managed,
    listenPort: Number(src.listen_port || src.listenPort) || 0,
    target: src.target || src.probe_target || '',
    label: src.title || src.label || ''
  }
}

/** 进度集合（数组或 id->状态 映射两种形态）-> 图内 id 索引对象。 */
function proxyProgressMap(raw) {
  const out = {}
  if (Array.isArray(raw)) {
    raw.forEach((item) => {
      const step = proxyTopStepView(item)
      if (step.id) out[step.id] = step
    })
    return out
  }
  if (raw && typeof raw === 'object') {
    Object.keys(raw).forEach((id) => {
      const value = raw[id]
      // 映射形态的 key 已经是图内 id，不能再按步骤 id 前缀裁剪
      const item = value && typeof value === 'object' ? { ...value, ref: value.ref || id } : { ref: id, status: value }
      const step = proxyTopStepView(item)
      if (step.id) out[step.id] = step
    })
  }
  return out
}

/** 编排执行进度 -> 视图模型（nodes/edges 按 id 索引 + 可选 steps 有序列表）。 */
export function normalizeProxyTopProgress(raw) {
  const src = raw || {}
  const nodes = proxyProgressMap(src.nodes || src.node_status)
  const edges = proxyProgressMap(src.edges || src.edge_status)
  let steps = []
  if (Array.isArray(src.steps)) {
    steps = src.steps.map(proxyTopStepView).filter((s) => s.id)
  }
  return { nodes, edges, steps, raw: src }
}

/** 编排 plan -> 视图模型。 */
export function proxyTopPlanView(plan) {
  const src = plan || {}
  return {
    id: src.id || src.plan_id || '',
    name: src.name || '',
    status: src.status || 'draft',
    error: src.error || '',
    progress: normalizeProxyTopProgress(src.progress),
    graph: src.graph || null,
    createdBy: src.created_by || '',
    createdAt: Number(src.created_at) || 0,
    updatedAt: Number(src.updated_at) || 0,
    startedAt: Number(src.started_at) || 0,
    finishedAt: Number(src.finished_at) || 0
  }
}

/**
 * /c2/proxy/top/status 应答 -> 视图模型。
 *
 * 约定（Lead 收口）：data 是扁平对象 {plan_id, status, progress, error}；
 * 同时兼容后端把整个 plan 包在 plan 字段里的形态。
 */
export function proxyTopStatusView(data) {
  const src = data || {}
  const plan = src.plan && typeof src.plan === 'object' ? src.plan : {}
  const progress = src.progress != null ? src.progress : plan.progress
  return proxyTopPlanView({
    id: plan.id || src.plan_id || '',
    name: plan.name || src.name || '',
    status: src.status || plan.status || 'draft',
    error: src.error != null && src.error !== '' ? src.error : plan.error || '',
    progress: progress || {},
    graph: plan.graph || src.graph || null,
    created_by: plan.created_by || src.created_by || '',
    created_at: plan.created_at || src.created_at,
    updated_at: plan.updated_at || src.updated_at,
    started_at: plan.started_at || src.started_at,
    finished_at: plan.finished_at || src.finished_at
  })
}

/** 代理 TOP 图（design §6.1）-> 视图模型。 */
export function proxyTopGraphView(data) {
  const src = data || {}
  const nodes = (Array.isArray(src.nodes) ? src.nodes : []).map(proxyTopNodeView)
  const edges = (Array.isArray(src.edges) ? src.edges : []).map(proxyTopEdgeView)
  const rawHosts = Array.isArray(src.unproxied_hosts)
    ? src.unproxied_hosts
    : Array.isArray(src.unproxiedHosts)
      ? src.unproxiedHosts
      : []
  const unproxiedHosts = rawHosts.map(proxyUnproxiedHostView)
  const rawWorkers = Array.isArray(src.workers) ? src.workers : []
  const workers = rawWorkers.map((w) => ({
    name: (w && (w.name || w.worker)) || '',
    publicAddr: (w && (w.public_addr || w.publicAddr)) || '',
    online: !w || w.online !== false
  }))
  const stats = src.stats && typeof src.stats === 'object' ? src.stats : {}
  const num = (v, fallback) => {
    const n = Number(v)
    return Number.isFinite(n) ? n : fallback
  }
  return {
    workers,
    nodes,
    edges,
    unproxiedHosts,
    plan: proxyTopPlanView(src.plan || {}),
    stats: {
      workers: num(stats.workers, workers.length),
      hosts: num(stats.hosts, nodes.filter((n) => n.kind === 'host' && !n.planned).length),
      proxied: num(stats.proxied, nodes.filter((n) => n.kind === 'host' && n.forwardId).length),
      unproxied: num(stats.unproxied, unproxiedHosts.length),
      socks5: num(stats.socks5, nodes.filter((n) => n.mode === 'socks5').length),
      links: num(stats.links, edges.filter((e) => e.kind === 'lateral').length)
    }
  }
}

/** 代理 TOP plan 状态 -> 中文标签与颜色。 */
export const PROXY_TOP_STATUS = {
  draft: { label: '草稿', type: 'info' },
  running: { label: '执行中', type: 'primary' },
  success: { label: '执行成功', type: 'success' },
  failed: { label: '执行失败', type: 'danger' },
  aborted: { label: '已终止', type: 'warning' }
}

/** 编排步骤状态 -> 中文标签与颜色。 */
export const PROXY_TOP_STEP_STATUS = {
  pending: { label: '待执行', type: 'info' },
  running: { label: '执行中', type: 'primary' },
  success: { label: '成功', type: 'success' },
  failed: { label: '失败', type: 'danger' },
  skipped: { label: '已跳过', type: 'info' },
  aborted: { label: '已终止', type: 'warning' }
}

/** plan 状态 -> 展示元数据。 */
export function proxyTopStatusMeta(status) {
  return PROXY_TOP_STATUS[status] || { label: status ? String(status) : '未知', type: 'info' }
}

/** 编排步骤状态 -> 展示元数据。 */
export function proxyTopStepMeta(status) {
  return PROXY_TOP_STEP_STATUS[status] || { label: status ? String(status) : '待执行', type: 'info' }
}

/** 平台默认探测端口：windows 445、linux 22、其他 445（design §6.1）。 */
export function proxyDefaultProbePort(os) {
  const text = String(os || '').toLowerCase()
  return text.includes('linux') ? 22 : 445
}

/**
 * 未建代理主机 -> 画布 planned 节点（本地草稿，id 形如 plan:<uuid>）。
 *
 * x/y 来自拖放点；节点保留 host 台账信息，保存草稿时原样提交给后端，
 * 执行编排时由 master 按 host_id 建 socks5/exit_mode=beacon 转发。
 */
export function proxyPlanNode(host, x, y, id) {
  const h = host || {}
  const hostId = h.hostId || h.host_id || h.id || ''
  const os = h.os || h.osType || ''
  const localIp = h.localIp || h.local_ip || ''
  const remoteIp = h.remoteIp || h.remote_ip || h.egress_ip || ''
  const meta = {
    planned: true,
    host_id: hostId,
    os,
    local_ip: localIp,
    egress_ip: remoteIp,
    listener: h.listener || h.listener_worker || '',
    lateral_parent: h.lateralParent || '',
    lateral_depth: Number(h.lateralDepth) || 0
  }
  return {
    id: id || 'plan:' + hostId,
    kind: 'host',
    worker: h.worker || '',
    name: h.hostname || h.name || hostId || '未命名主机',
    host_id: hostId,
    hostId,
    x: Number(x) || 0,
    y: Number(y) || 0,
    planned: true,
    meta,
    localIp,
    egressIp: remoteIp,
    os
  }
}

/**
 * 两个节点 -> 计划探测边（kind=probe）。
 *
 * 默认探针目标取「目标节点的本地 IP + 平台默认端口」：windows 445、
 * linux 22、其他 445。用户可在保存前改 probe_target。
 */
export function proxyPlanEdge(fromNode, toNode, id, probeTarget) {
  const to = toNode || {}
  const targetIp = to.localIp || (to.meta && to.meta.local_ip) || ''
  const os = to.os || (to.meta && to.meta.os) || ''
  const target = probeTarget || (targetIp ? targetIp + ':' + proxyDefaultProbePort(os) : '')
  return {
    id: id || 'plan:e:' + (fromNode ? fromNode.id : '') + ':' + to.id,
    from: fromNode ? fromNode.id : '',
    to: to.id || '',
    kind: 'probe',
    planned: true,
    status: 'pending',
    probe_target: target,
    probeTarget: target,
    label: target
  }
}
