import request from './request'
import { ncHostView } from './normalize'

/** 某 NC 节点接管的反弹主机列表（在线 + 离线历史） */
export async function listNcHosts(worker) {
  const res = await request.post('/c2/nc/hosts', {}, {
    params: worker ? { worker } : {}
  })
  return (res.data || []).map(ncHostView)
}

/** 修改（或清空）主机备注 */
export function setNcRemark(worker, id, remark) {
  return request.post('/c2/nc/setremark', { worker, id, remark })
}

/** 下线在线主机：关闭裸 TCP 并置离线 */
export function closeNcHost(worker, id) {
  return request.post('/c2/nc/close', { worker, id })
}

/** 删除离线主机记录 */
export function removeNcHost(worker, id) {
  return request.post('/c2/nc/remove', { worker, id })
}

/**
 * 申请 NC 操作员终端会话。
 *
 * master 只做控制面编排：向所选 nc 节点申请一次性凭证，返回终端地址与凭证；
 * 浏览器之后凭凭证直连 nc 节点，字节流不经过 master。
 */
export async function createNcSession(worker, id) {
  const res = await request.post('/c2/nc/session', { worker, id })
  const data = res.data || {}
  return {
    hostId: data.host_id || '',
    wsAddr: data.ws_addr || '',
    operatorToken: data.operator_token || '',
    expires: Number(data.expires) || 0,
    message: res.message || ''
  }
}

/**
 * 申请一条反弹接入凭据。
 *
 * 凭据由 nc 节点铸发（master 只转发），单次使用、有效期有限。
 * 返回可直接粘贴到受害端执行的反弹命令——凭据是命令的首行，
 * 未带凭据的反弹连接不再被登记为主机。
 */
export async function createNcCredential(params) {
  const res = await request.post('/c2/nc/credential', {
    worker: params.worker || '',
    listen_port: Number(params.listenPort) || 0,
    host: params.host || '',
    os: params.os || '',
    subject: params.subject || ''
  })
  const data = res.data || {}
  return {
    worker: data.worker || '',
    listenPort: Number(data.listen_port) || 0,
    host: data.host || '',
    credential: data.credential || '',
    expires: Number(data.expires) || 0,
    command: data.command || '',
    message: res.message || ''
  }
}
