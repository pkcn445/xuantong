import axios from 'axios'
import { ElMessage } from 'element-plus'
import request from './request'
import { syncView, pluginView, trojanView, fileView } from './normalize'

/** 直连 fileworker 的请求不经过 request.js 拦截器，错误需要在这里提示。 */
function transferError(action, e) {
  const msg = (e && e.message) || '网络异常'
  ElMessage.error(action + '失败：' + msg)
  return e instanceof Error ? e : new Error(msg)
}

function fileQuery(fileworker) {
  return fileworker ? '?fileworker=' + encodeURIComponent(fileworker) : ''
}

/* ---------------- 元数据列表 ---------------- */

export async function listSync(fileworker) {
  const res = await request.post('/c2/syncfilelist' + fileQuery(fileworker))
  return (res.data || []).map(syncView)
}

export async function listPlugins(fileworker) {
  const res = await request.post('/c2/getallplugin' + fileQuery(fileworker))
  return (res.data || []).map(pluginView)
}

/**
 * 拉取插件分类目录（master 透传插件 SDK 的权威目录）。
 *
 * 静默失败：旧后端没有该接口时由页面用内置目录兜底，不弹全局错误条。
 */
export async function listPluginCategories() {
  const res = await request.post('/c2/plugin/categories', {}, { silent: true })
  return res.data || []
}

export async function listTrojans(fileworker) {
  const res = await request.post('/c2/getalltrojan' + fileQuery(fileworker))
  return (res.data || []).map(trojanView)
}

/** 列出文件管理节点的存储文件分区（操作员上传的任意文件） */
export async function listFiles(fileworker) {
  const res = await request.post('/c2/filelist' + fileQuery(fileworker))
  return (res.data || []).map(fileView)
}

export function deleteSync(id, fileworker) {
  return request.post('/c2/syncfiledel' + fileQuery(fileworker), { id })
}

export function deletePlugin(id, fileworker) {
  return request.post('/c2/delplugin' + fileQuery(fileworker), { id })
}

/**
 * 让主机加载插件。BOF 插件的 params 是 {name: value} 对象；
 * 非 BOF 插件仍传字符串（兼容旧行为）。
 *
 * 文件管理节点是本次插件对象的取件来源，必须随请求体下发；master 会在
 * 铸发拉取凭据前校验节点、主机平台、插件对象与参数。
 */
export function loadPlugin(hostid, pluginid, params, fileworker) {
  return request.post('/c2/loadplugin', {
    hostid,
    pluginid,
    fileworker,
    params
  })
}

export function deleteTrojan(id, fileworker) {
  return request.post('/c2/deltrojan' + fileQuery(fileworker), { id })
}

/** 删除存储文件（admin） */
export function deleteFile(id, fileworker) {
  return request.post('/c2/filedel' + fileQuery(fileworker), { id })
}

/* ---------------- 操作员直传 ---------------- */

/** 申请直传凭证；kind: sync/plugin/trojan/shellcode/temp，direction: pull/push */
export async function grant(kind, direction, extra, fileworker) {
  const res = await request.post('/c2/filegrant' + fileQuery(fileworker), {
    kind,
    direction,
    ...(extra || {})
  })
  return res.data || {}
}

export function saveBlob(blob, filename) {
  const link = document.createElement('a')
  link.href = URL.createObjectURL(new Blob([blob]))
  link.setAttribute('download', filename || 'download.bin')
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  setTimeout(() => URL.revokeObjectURL(link.href), 1000)
}

/**
 * 凭据承载的请求头。
 *
 * 凭据只走请求头，不进 URL 查询串——查询串会被浏览器历史、代理日志与
 * Referer 留存。
 */
const CRED_HEADER = 'X-VB-Cred'

/** 直传的最大尝试次数（断线后重试的次数上限）。 */
const MAX_TRANSFER_ATTEMPTS = 3

/** 上传分片大小（1MB，与服务端既有的分片步长一致）。 */
const UPLOAD_CHUNK_SIZE = 1024 * 1024

/**
 * 断点下载：按 Range 分段取回对象，连接中断后从已收字节继续。
 *
 * 服务端不支持 Range（老节点回 200 全量）时自动回落为整份下载；
 * 服务端回 416（对象已变、范围不可满足）时清空重来。
 *
 * 返回 { chunks, received, total }。
 */
export async function fetchObjectChunks(url, credential, attempts = MAX_TRANSFER_ATTEMPTS) {
  const chunks = []
  let received = 0
  let total = 0
  for (let attempt = 0; attempt < attempts; attempt++) {
    const headers = { [CRED_HEADER]: credential }
    if (received > 0) headers.Range = 'bytes=' + received + '-'
    let resp
    try {
      resp = await fetch(url, { headers })
    } catch (e) {
      // 连接建立失败：下一轮带 Range 续（已收部分不丢）。
      continue
    }
    if (!resp.ok) {
      if (resp.status === 416 && received > 0) {
        // 范围不可满足：对象多半已被覆盖写，清空重来。
        chunks.length = 0
        received = 0
        continue
      }
      throw new Error('HTTP ' + resp.status)
    }
    if (received > 0 && resp.status !== 206) {
      // 服务端忽略了 Range（老节点）：只能整份重下。
      chunks.length = 0
      received = 0
    }
    total = readTotal(resp, received)
    try {
      const reader = resp.body.getReader()
      for (;;) {
        const { done, value } = await reader.read()
        if (done) break
        chunks.push(value)
        received += value.length
      }
    } catch (e) {
      // 流中断：已收部分留着，下一轮带 Range 续。
      continue
    }
    return { chunks, received, total }
  }
  throw new Error('传输中断，重试次数用尽')
}

/** 从响应头推断对象总长：优先用 Content-Range，其次 Content-Length。 */
function readTotal(resp, received) {
  const cr = resp.headers.get('Content-Range')
  if (cr) {
    const m = /\/(\d+)\s*$/.exec(cr)
    if (m) return Number(m[1])
  }
  const len = Number(resp.headers.get('Content-Length') || 0)
  return len ? len + received : 0
}

/** 用生成/授权接口返回的凭据从文件管理节点直连下载（断点续传） */
export async function downloadGrant(data, fallbackName) {
  if (!data || !data.credential || !data.api_addr) {
    const err = new Error('下载凭据不完整')
    ElMessage.error(err.message)
    throw err
  }
  const url = String(data.api_addr).replace(/\/$/, '') + '/api/v1/object'
  let result
  try {
    result = await fetchObjectChunks(url, data.credential)
  } catch (e) {
    throw transferError('文件下载', e)
  }
  saveBlob(new Blob(result.chunks), data.filename || fallbackName || 'download.bin')
}

/** 申请 PULL 凭证后下载元数据对应的对象 */
export async function download(kind, id, filename, fileworker) {
  const g = await grant(kind, 'pull', { id }, fileworker)
  await downloadGrant(g, filename)
}

/**
 * 断点上传：以服务端回带的「已收字节数」为下一次写入位置。
 *
 * 服务端是真值来源——它按对象在盘上的实际长度判定空洞并回 409，
 * 客户端据此对齐后续写入，不靠自己的记忆推算起点。
 */
export async function uploadChunks(url, credential, file, attempts = MAX_TRANSFER_ATTEMPTS) {
  let received = 0
  let failures = 0
  let first = true
  for (;;) {
    if (!first && received >= file.size) break
    first = false
    const end = Math.min(received + UPLOAD_CHUNK_SIZE, file.size)
    const formData = new FormData()
    formData.append('file', file.slice(received, end))
    formData.append('offset', String(received))
    try {
      const resp = await axios.post(url, formData, { headers: { [CRED_HEADER]: credential } })
      failures = 0
      const got = Number((resp.data || {}).received)
      received = Number.isFinite(got) && got >= received ? got : end
    } catch (e) {
      failures++
      if (failures >= attempts) throw e
      // 向服务端要真值：从断点继续，而不是盲目重发整片。
      const synced = await queryReceived(url, credential)
      if (synced !== null && synced !== received) {
        received = synced
        failures = 0
      }
    }
  }
  return received
}

/** 查询上传方向已收字节数；查不到时返回 null。 */
async function queryReceived(url, credential) {
  try {
    const resp = await fetch(url, { method: 'HEAD', headers: { [CRED_HEADER]: credential } })
    if (!resp.ok) return null
    const n = Number(resp.headers.get('X-VB-Received'))
    return Number.isFinite(n) ? n : null
  } catch (e) {
    return null
  }
}

/**
 * 申请 PUSH 凭证后分片直传文件到文件管理节点（1MB 分片，断点续传）。
 * 返回服务端生成的对象 key，用于登记元数据或下发 0xA5。
 */
export async function uploadToBucket(file, kind, fileworker) {
  const g = await grant(kind, 'push', { filename: file.name }, fileworker)
  if (!g.credential || !g.api_addr) throw new Error('上传凭据不完整')
  const url = String(g.api_addr).replace(/\/$/, '') + '/api/v1/object'
  try {
    await uploadChunks(url, g.credential, file)
  } catch (e) {
    throw transferError('文件上传', e)
  }
  return g.object_key
}

/** 管理员上传插件包：先到 temp 分区，再由 master 调 fileworker 加工登记 */
export async function uploadPlugin(file, fileworker) {
  const key = await uploadToBucket(file, 'temp', fileworker)
  return request.post('/c2/plugininfo' + fileQuery(fileworker), { filetime: key })
}

/**
 * 上传任意文件到文件管理节点的存储分区（file），上传完成后登记元数据。
 * 返回服务端生成的对象 key（投递到主机时用它申请一次性凭证）。
 */
export async function uploadStoredFile(file, fileworker) {
  const key = await uploadToBucket(file, 'file', fileworker)
  await request.post('/c2/fileinfo' + fileQuery(fileworker), {
    filetime: key,
    filename: file.name
  })
  return key
}

/* ---------------- 临时上传凭证（面向只有 curl 的目标机） ---------------- */

/**
 * 申请一把一次性上传凭证。
 *
 * 返回的 key 只在本次响应里出现一次——关闭弹窗后无法再取回，
 * 只能重新申请一把。目标机用它把文件直接推到文件节点的数据面，
 * 文件落回传文件分区，与被控端回传的文件完全同构。
 */
export async function createCurlKey(fileworker, ttlSeconds) {
  const res = await request.post('/c2/curlkey/create' + fileQuery(fileworker), {
    fileworker: fileworker || '',
    ttl_seconds: Number(ttlSeconds) || 0
  })
  return res.data || {}
}

/**
 * 列出临时上传凭证（只含标识、申请人、时间与状态，永不回显凭证本体）。
 *
 * 静默失败：节点未升级时由页面就地提示，不弹全局错误条。
 */
export async function listCurlKeys(fileworker) {
  const res = await request.post(
    '/c2/curlkey/list' + fileQuery(fileworker),
    { fileworker: fileworker || '' },
    { silent: true }
  )
  return res.data || []
}

/** 按标识撤销一把尚未使用的临时上传凭证 */
export function revokeCurlKey(keyId, fileworker) {
  return request.post('/c2/curlkey/revoke' + fileQuery(fileworker), {
    fileworker: fileworker || '',
    key_id: keyId
  })
}

/* ---------------- 凭据本（平台级凭据资产，持有方是文件节点） ---------------- */

/**
 * 列出凭据本条目（元数据：用户名、类型、备注、创建人、使用次数与最近使用）。
 *
 * 静默失败：节点未升级（未声明 cred_store_v1）时由页面就地提示，
 * 不弹全局错误条。
 */
export async function listCredentials(fileworker) {
  const res = await request.post(
    '/c2/cred/list' + fileQuery(fileworker),
    { fileworker: fileworker || '' },
    { silent: true }
  )
  return res.data || []
}

/**
 * 按需取回一条凭据的明文。
 *
 * 明文只在这次响应里出现一次：页面不缓存，刷新即失效。
 */
export async function getCredentialSecret(fileworker, id) {
  const res = await request.post('/c2/cred/get', {
    fileworker: fileworker || '',
    id: id || ''
  })
  return res.data || {}
}

/**
 * 新增或替换一条凭据。
 *
 * 明文只在这次请求里出现一次——页面不缓存，列表也不回显。
 * 响应只含凭据 id。
 */
export async function saveCredential(payload) {
  const res = await request.post('/c2/cred/put', {
    fileworker: payload.fileworker || '',
    id: payload.id || '',
    username: payload.username || '',
    kind: payload.kind || 'pw',
    secret: payload.secret || '',
    remark: payload.remark || ''
  })
  return res.data || {}
}

/** 删除一条凭据（幂等） */
export function deleteCredential(id, fileworker) {
  return request.post('/c2/cred/del', {
    fileworker: fileworker || '',
    id: id || ''
  })
}

/** 监听器当前的回连地址 */
export async function serverAddr(listener) {
  const res = await request.post('/c2/getserverip', {}, {
    params: listener ? { worker: listener } : {}
  })
  return res.data || {}
}
