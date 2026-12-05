import request from './request'

// 编译类接口在 master 侧最长等 10 分钟，浏览器侧放宽到 11 分钟。
const BUILD_TIMEOUT = 11 * 60 * 1000

function workerQuery(listener, fileworker) {
  const q = []
  if (listener) q.push('worker=' + encodeURIComponent(listener))
  if (fileworker) q.push('fileworker=' + encodeURIComponent(fileworker))
  return q.length ? '?' + q.join('&') : ''
}

/** 拉取监听器节点的标准五段式生成参数菜单（静默失败，由页面展示菜单错误）。 */
export async function builderMenu(listener, params = {}, signal) {
  const query = listener ? '?worker=' + encodeURIComponent(listener) : ''
  const res = await request.post(
    '/c2/builder/menu' + query,
    { os: params.os || '', arch: params.arch || '' },
    { signal, silent: true }
  )
  return res.data || {}
}

/** 按菜单键生成载荷；产物由监听器节点直接写入文件管理节点。 */
export function generatePayload(body, listener, fileworker) {
  return request.post('/c2/builder/generate' + workerQuery(listener, fileworker), body, {
    timeout: BUILD_TIMEOUT
  })
}
