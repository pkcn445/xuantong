/**
 * 代理转发「连接方式」与「诊断」的纯函数。
 *
 * 只做字符串拼装与结论归类：不发请求、不持有状态。凭据由调用方从创建响应
 * 或经审计的取回接口传入，函数不把它写进任何存储。
 */

/** 票据约束：连接方式面板固定展示，操作员照做即可连上。 */
export const TICKET_NOTE =
  '票据 60 秒内有效，只放行一次连接；换票和连接必须在同一台机器上发起（票据绑定来源 IP）。'

/** 换票命令：凭据走请求头，不进 URL、不进命令历史。 */
export function ticketCommand(authUrl, clientKey) {
  const url = String(authUrl || '').trim()
  const key = String(clientKey || '').trim()
  if (!url || !key) return ''
  return `curl -fsS -H 'X-VB-Fwd-Key: ${key}' '${url}'`
}

/** 目标端口 -> 连接示例；只给常见协议一个可直接改用的命令，其余给通用写法。 */
function connectExample(accessAddr, target) {
  const port = Number(String(target || '').split(':').pop()) || 0
  const host = accessAddr.replace(/:\d+$/, '')
  const listen = accessAddr.split(':').pop()
  if (port === 3389) return `mstsc /v:${accessAddr}`
  if (port === 22) return `ssh -p ${listen} <用户名>@${host}`
  if (port === 80) return `curl http://${accessAddr}/`
  if (port === 443) return `curl https://${accessAddr}/`
  return `nc ${accessAddr}`
}

/**
 * SOCKS5 转发（mode=socks5）的连接方式。
 *
 * 两种用法并存：支持 RFC1929 的客户端直接用「用户名=转发标识、口令=凭据」；
 * 不支持认证的客户端（proxychains 等）先换票再无认证接入。
 */
export function socks5Usage({ forwardId, clientKey, accessAddr, authUrl } = {}) {
  const id = String(forwardId || '').trim()
  const key = String(clientKey || '').trim()
  const addr = String(accessAddr || '').trim()
  const commands = []
  if (id && key && addr) {
    commands.push({
      key: 'auth',
      label: '支持 SOCKS5 认证的客户端（curl / 浏览器 / Proxifier）',
      cmd: `curl --socks5-hostname ${id}:${key}@${addr} http://<目标地址>`,
      note: `用户名 ${id}，口令为上面的凭据`
    })
  }
  const ticket = ticketCommand(authUrl, key)
  if (ticket) {
    commands.push({
      key: 'ticket',
      label: '不支持 SOCKS5 认证的客户端（proxychains 等）',
      cmd: ticket,
      note: '先换票，再把代理指向上面的地址（无需认证）。每次连接消耗一张票，需要多次连接就多换几张。'
    })
  }
  return {
    mode: 'socks5',
    username: id,
    password: key,
    accessAddr: addr,
    target: '',
    commands,
    ticketMissing: !ticket,
    notes: [TICKET_NOTE]
  }
}

/** 固定目标转发（mode=port）的连接方式：先换票，再连接。 */
export function fixedUsage({ clientKey, accessAddr, target, authUrl } = {}) {
  const addr = String(accessAddr || '').trim()
  const tgt = String(target || '').trim()
  const commands = []
  const ticket = ticketCommand(authUrl, keyOf(clientKey))
  if (ticket) {
    commands.push({
      key: 'ticket',
      label: '第一步：换票',
      cmd: ticket,
      note: '看到 {"code":200,"message":"已授权"} 即换票成功。'
    })
  }
  if (addr) {
    commands.push({
      key: 'connect',
      label: '第二步：连接（示例，换成你的客户端）',
      cmd: connectExample(addr, tgt),
      note: tgt ? `流量会转到 ${tgt}` : ''
    })
  }
  return {
    mode: 'port',
    username: '',
    password: '',
    accessAddr: addr,
    target: tgt,
    commands,
    ticketMissing: !ticket,
    notes: [TICKET_NOTE, '浏览器这类一次开很多连接的场景更适合「进入主机内网」（SOCKS5）。']
  }
}

function keyOf(v) {
  return String(v || '').trim()
}

/** 转发状态 -> 标签、颜色与白话解释（列表与连接方式面板共用）。 */
export function forwardStatusMeta(status) {
  switch (status) {
    case 'forwarding':
      return { label: '转发中', type: 'success', explain: '后门已连回代理节点，外部连接可以进来。' }
    case 'waiting':
      return {
        label: '等待主机接入',
        type: 'warning',
        explain: '0xB5 已下发，后门还没连回代理节点；连上后自动转为「转发中」。'
      }
    case 'closed':
      return { label: '已关闭', type: 'info', explain: '转发已关闭，监听端口已释放；可删除记录。' }
    case 'bind_error':
      return {
        label: '端口异常',
        type: 'danger',
        explain: '监听端口被占用或绑定失败，节点会每 30 秒重试；可删除后换个端口重建。'
      }
    default:
      return { label: status || '-', type: 'info', explain: '' }
  }
}

/** 测试连通的默认目标端口：与 TOP 编排一致（Windows 445、Linux 22、其它 445）。 */
export function defaultProbePort(os) {
  return String(os || '').toLowerCase().includes('linux') ? 22 : 445
}

/**
 * 「为什么还在等待主机接入」的结论。
 *
 * @param {object} input
 * @param {object} input.forward      列表行（status / lastError / exitMode / relayTransport / disconnectedAtText）
 * @param {object|null} input.host    主机视图；null 表示读取失败
 * @param {array|null} input.taskLog  主机任务日志；null 表示读取失败
 * @param {boolean} input.workerOnline 代理节点是否在线
 * @returns {{level: string, conclusion: string, checks: array, actions: array}}
 */
export function diagnoseForward({ forward, host, taskLog, workerOnline } = {}) {
  const f = forward || {}
  const checks = []
  const check = (label, state, detail) => checks.push({ label, state, detail: detail || '' })
  const result = (level, conclusion, actions) => ({ level, conclusion, checks, actions: actions || [] })

  check('代理节点', workerOnline ? 'ok' : 'bad', workerOnline ? '在线' : '不可用')

  if (f.status === 'closed') {
    return result('info', '转发已关闭，监听端口已释放。', [{ key: 'remove', label: '删除记录' }])
  }
  if (f.status === 'bind_error') {
    return result('error', '监听端口异常：' + (f.lastError || '端口被占用'), [
      { key: 'remove', label: '删除记录' }
    ])
  }
  if (f.status === 'forwarding') {
    return result('ok', '转发已连通，可以直接使用。', [{ key: 'test', label: '测试连通' }])
  }
  if (f.exitMode && f.exitMode !== 'beacon') {
    return result('warn', '该转发不依赖后门，状态由代理节点直接给出；请刷新列表后重试。')
  }
  if (!workerOnline) {
    return result('error', '代理节点不可用，无法判断转发状态。')
  }
  if (!host) {
    return result('unknown', '缺少主机信息，无法判断。')
  }
  check('主机', host.online ? 'ok' : 'bad', host.online ? '在线' : '离线')
  if (!host.online) {
    return result('warn', '主机已离线，后门收不到任务；主机重新上线后会自动恢复。', [
      { key: 'tasklog', label: '查看主机任务日志' }
    ])
  }
  if (!Array.isArray(taskLog)) {
    return result('unknown', '缺少主机任务日志，无法判断 0xB5 是否已下发。', [
      { key: 'tasklog', label: '查看主机任务日志' }
    ])
  }
  const last = taskLog
    .filter((t) => t && t.type === '0xB5')
    .sort((a, b) => (Number(b.time) || 0) - (Number(a.time) || 0))[0]
  if (!last) {
    return result('warn', '主机任务日志里没有 0xB5 记录，任务可能尚未下发；可点「重新下发」。', [
      { key: 'redispatch', label: '重新下发' },
      { key: 'tasklog', label: '查看主机任务日志' }
    ])
  }
  const reported = String(last.result || '').trim()
  check('0xB5 任务', reported ? 'ok' : 'unknown', (last.timeText || '') + (reported ? '：' + reported : '：已下发，尚无结果'))
  if (reported && reported !== '转发已建立') {
    return result('error', '后门回报失败：' + reported, [{ key: 'tasklog', label: '查看主机任务日志' }])
  }
  if (reported === '转发已建立') {
    return result('warn', '后门已回报转发建立，但代理节点侧仍显示等待接入；请刷新列表后重试。', [
      { key: 'test', label: '测试连通' }
    ])
  }
  if (f.relayTransport === 'lateral') check('传输方式', 'ok', '经父级横向链路中转')
  if (f.disconnectedAtText) check('上次连接', 'unknown', '断开于 ' + f.disconnectedAtText)
  check('主机能否出网到代理节点', 'unknown', '确认代理节点地址从主机可达')
  check('主机进程是否重启过', 'unknown', '重启后点「重新下发」')
  return result('warn', '0xB5 已下发，后门尚未连回代理节点。', [
    { key: 'redispatch', label: '重新下发' },
    { key: 'tasklog', label: '查看主机任务日志' }
  ])
}
