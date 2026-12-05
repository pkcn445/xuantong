import request from './request'

/** 横向链路列表（可按节点/父级/状态过滤；不返回密钥）。 */
export async function listLateralLinks(params = {}) {
  const res = await request.post('/c2/lateral/list', params)
  return res.data || []
}

/** 创建链路 + 编译叶子载荷。 */
export async function createLateralLink(payload) {
  return request.post('/c2/lateral/create', payload)
}

/** 取 0xB6 内容并下发父级。 */
export function startLateralLink(linkId, parentHostId, worker = '') {
  return request.post('/c2/lateral/start', { link_id: linkId, parent_host_id: parentHostId, worker })
}

/** 撤销链路。 */
export function closeLateralLink(linkId, parentHostId, worker = '') {
  return request.post('/c2/lateral/close', { link_id: linkId, parent_host_id: parentHostId, worker })
}

/** 删除已关闭/过期链路记录。 */
export function removeLateralLink(linkId, parentHostId, worker = '') {
  return request.post('/c2/lateral/remove', { link_id: linkId, parent_host_id: parentHostId, worker })
}

/** 一键横向投递（创建 + 0xB8 投递 + 可选自动启动）。 */
export function execLateralLink(payload) {
  return request.post('/c2/lateral/exec', payload)
}

/* 凭据本已迁至文件管理节点（平台级凭据资产），API 见 @/api/files：
   listCredentials / saveCredential / deleteCredential。 */

/** 令牌操纵（0xB9）：steal / make / revert / status。 */
export function tokenTask(action, payload = {}) {
  return request.post(`/c2/token/${action}`, payload)
}
