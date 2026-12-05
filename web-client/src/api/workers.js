import request from './request'
import { workerView, parseDetail } from './normalize'

/** 读取 worker 台账；kind 为空取全部（http / pty / file / nc） */
export async function listWorkers(kind, silent) {
  const res = await request.post('/c2/worker/list', {}, {
    params: kind ? { kind } : {},
    silent: !!silent
  })
  return (res.data || []).map(workerView)
}

/** 添加节点：master 现场拨号探测并自动发现类型/名称
 *  节点准入由 16 位接入密钥承担，不需要额外的信任材料 */
export function addWorker(data) {
  const payload = {
    ip: data.ip,
    port: data.port,
    key: data.key,
    remark: data.remark || ''
  }
  return request.post('/c2/worker/add', payload)
}

/** 按需探活节点 */
export async function probeWorker(kind, name) {
  const res = await request.post('/c2/worker/probe', { kind, name })
  const data = res.data || {}
  return {
    ...data,
    message: res.message || '',
    detail: parseDetail(data.detail)
  }
}

/** 从台账移除节点（仅管理员） */
export function removeWorker(kind, name) {
  return request.post('/c2/worker/remove', { kind, name })
}

/**
 * 在监听器节点控制台执行一条命令（要 worker:danger）。
 *
 * 命令集由节点开发者自定义（help 由节点固定渲染）；业务失败（未知命令/
 * 超时）也是成功的一次 master RPC——ok=false 与原因经 data 透传，
 * 输出正文只进终端渲染，不入执行日志。错误一律静默（silent），由控制台
 * 弹窗内渲染；超时放宽到 45s 以容纳节点侧 25s 执行上限加拨号开销。
 */
export async function execWorkerConsole(name, command) {
  const res = await request.post('/c2/worker/console', { kind: 'listener', name, command }, {
    silent: true,
    timeout: 45000
  })
  const data = res.data || {}
  return {
    ok: !!data.ok,
    message: data.message || res.message || '',
    output: data.output || ''
  }
}
