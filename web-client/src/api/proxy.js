import request from './request'
import {
  proxyForwardView,
  proxyUpstreamView,
  proxyTopGraphView,
  proxyTopPlanView,
  proxyTopStatusView
} from './normalize'

/** 某代理节点的端口转发列表 */
export async function listProxyForwards(worker) {
  const res = await request.post('/c2/proxy/list', {}, {
    params: worker ? { worker } : {}
  })
  return (res.data || []).map(proxyForwardView)
}

/**
 * 创建代理转发（仅管理员）。
 * payload: {
 *   worker, listener_worker, host_id, listen_port, target, remark,
 *   mode: 'port'|'socks5', exit_mode: 'beacon'|'worker'|'upstream',
 *   upstream_link_id, relay_transport: 'direct'|'lateral'
 * }
 */
export async function createProxyForward(payload) {
  const res = await request.post('/c2/proxy/create', payload)
  const data = res.data || {}
  return {
    ...data,
    // 换票地址（不含凭据本体）：由 master 按节点自述的 public_addr 与 route_path 组装。
    clientKeyAuthUrl: data.client_key_auth_url || ''
  }
}

/** 关闭转发：关监听器、控制隧道与全部 stream */
export function closeProxyForward(worker, forwardId) {
  return request.post('/c2/proxy/close', { worker, forward_id: forwardId })
}

/** 删除转发记录（仅管理员） */
export function removeProxyForward(worker, forwardId) {
  return request.post('/c2/proxy/remove', { worker, forward_id: forwardId })
}

/** 修改（或清空）转发备注 */
export function setProxyRemark(worker, forwardId, remark) {
  return request.post('/c2/proxy/setremark', { worker, forward_id: forwardId, remark })
}

/** 后门进程重启后重新下发 0xB5（仅管理员） */
export function redispatchProxyForward(worker, forwardId) {
  return request.post('/c2/proxy/redispatch', { worker, forward_id: forwardId })
}

/**
 * 取回转发的外部客户端凭据（仅管理员，需 proxy:danger）。
 *
 * 凭据在创建转发时只给一次；操作员可能弄丢了它。取回动作会留痕
 * （执行日志记动作，不记凭据本体）。
 */
export async function getProxyClientKey(worker, forwardId) {
  const res = await request.post('/c2/proxy/clientkey', { worker, forward_id: forwardId })
  const data = res.data || {}
  return {
    forwardId: data.forward_id || '',
    clientKey: data.client_key || '',
    hint: data.client_key_hint || '',
    // 换票地址（不含凭据本体）：前端据此拼装可直接执行的换票命令。
    authUrl: data.client_key_auth_url || '',
    message: res.message || ''
  }
}

/**
 * 经一条已建立的转发探测目标可达性（只读，不写执行日志）。
 *
 * 失败原因由调用方自行展示（请求层静默），SOCKS5 转发的 target 必填；
 * 固定目标转发在代理节点升级前会回「不是 SOCKS5 转发」的可读原因。
 */
export async function probeProxyForward(worker, forwardId, target) {
  const res = await request.post(
    '/c2/proxy/probe',
    { worker, forward_id: forwardId, target },
    { silent: true }
  )
  const data = res.data || {}
  return {
    forwardId: data.forward_id || forwardId,
    target: data.target || target,
    rttMs: Number(data.rtt_ms) || 0
  }
}

/* ---------------- 端口探测（proxy:view） ---------------- */

/** 端口探测应答归一（recommend 的 available 恒为 true）。 */
function portProbeView(data, fallbackPort) {
  const src = data || {}
  return {
    port: Number(src.port) || Number(fallbackPort) || 0,
    available: src.available !== false,
    reason: src.reason || '',
    portMin: Number(src.port_min) || 0,
    portMax: Number(src.port_max) || 0,
    takenPorts: Array.isArray(src.taken_ports)
      ? src.taken_ports.map((v) => Number(v) || 0).filter(Boolean)
      : [],
    message: src.message || ''
  }
}

/** 推荐空闲监听端口（由代理节点在 forward_bind 上试绑探测）。 */
export async function recommendProxyPort(worker, purpose = 'forward') {
  const res = await request.post('/c2/proxy/port/recommend', { worker, purpose })
  return portProbeView(res.data, 0)
}

/** 校验指定监听端口是否可用（端口输入框失焦时调用）。 */
export async function checkProxyPort(worker, port) {
  const res = await request.post('/c2/proxy/port/check', { worker, port })
  return portProbeView(res.data, port)
}

/* ---------------- 代理节点互联通道 ---------------- */

/** 列举某代理节点（下游）的互联通道（不含任何口令/客户端凭据）。 */
export async function listProxyUpstreamLinks(worker) {
  const res = await request.post('/c2/proxy/link/list', { worker })
  const data = res.data
  const list = Array.isArray(data) ? data : data && Array.isArray(data.links) ? data.links : []
  return list.map(proxyUpstreamView)
}

/**
 * 创建互联通道（仅管理员，需 proxy:danger）。
 *
 * worker 是下游代理节点，peerWorker 是上游代理节点；真正的 SOCKS5 出口转发、
 * 端口推荐与凭据流转都由 master 编排，前端既不生成也不保存任何凭据。
 */
export async function createProxyUpstreamLink(payload) {
  const src = payload || {}
  const res = await request.post('/c2/proxy/link/create', {
    worker: src.worker || '',
    peer_worker: src.peerWorker || '',
    name: src.name || '',
    remark: src.remark || ''
  })
  const data = res.data || {}
  // 兼容 data.link 与字段平铺在 data 顶层的两种回包。
  return { link: proxyUpstreamView(data.link || data), message: res.message || '' }
}

/** 删除互联通道（仅管理员）；上游节点上对应的转发由 master 一并清理。 */
export function removeProxyUpstreamLink(worker, linkId) {
  return request.post('/c2/proxy/link/remove', { worker, link_id: linkId })
}

/* ---------------- 代理 TOP 编排 ---------------- */

/**
 * 拉取代理 TOP 图（design §6.1）。
 *
 * worker 为空表示全部在线代理节点；opts.silent 用于后台自动刷新，不弹错误提示。
 */
export async function getProxyTopGraph(worker, opts = {}) {
  const res = await request.post(
    '/c2/proxy/top/graph',
    worker ? { worker } : {},
    { silent: !!opts.silent }
  )
  return proxyTopGraphView(res.data || {})
}

/** 保存编排草稿（仅允许 draft/failed/aborted，running 时后端会拒绝）。 */
export async function saveProxyTopPlan(payload) {
  const src = payload || {}
  const graph = src.graph || { nodes: [], edges: [] }
  const res = await request.post('/c2/proxy/top/plan/save', {
    worker: src.worker || '',
    name: src.name || '',
    graph
  })
  const data = res.data || {}
  // 回包只关心新草稿的 id/name/status；图仍以本地提交内容为准。
  return {
    planId: data.plan_id || data.id || '',
    plan: proxyTopPlanView({ ...data, graph: data.graph || graph }),
    message: res.message || ''
  }
}

/** 执行编排（仅管理员）：立即返回 running，随后轮询 status。 */
export async function runProxyTop(worker, planId) {
  const res = await request.post('/c2/proxy/top/run', { worker, plan_id: planId || '' })
  const data = res.data || {}
  return {
    planId: data.plan_id || data.id || planId || '',
    status: data.status || 'running',
    message: res.message || ''
  }
}

/** 查询编排执行状态（静默轮询，不弹错误提示）。 */
export async function getProxyTopStatus(worker, planId) {
  const res = await request.post(
    '/c2/proxy/top/status',
    { worker, plan_id: planId || '' },
    { silent: true }
  )
  return proxyTopStatusView(res.data || {})
}

/** 终止编排任务（仅管理员）：取消剩余步骤并恢复执行前图。 */
export async function abortProxyTop(worker, planId) {
  const res = await request.post('/c2/proxy/top/abort', { worker, plan_id: planId || '' })
  const data = res.data || {}
  return { planId: data.plan_id || data.id || planId || '', status: data.status || 'aborted', message: res.message || '' }
}

/** 恢复改动前 TOP（仅管理员）：删除本次执行创建的转发/互联通道并回滚图。 */
export async function restoreProxyTop(worker, planId) {
  const res = await request.post('/c2/proxy/top/restore', { worker, plan_id: planId || '' })
  const data = res.data || {}
  return { planId: data.plan_id || data.id || planId || '', status: data.status || 'draft', message: res.message || '' }
}
