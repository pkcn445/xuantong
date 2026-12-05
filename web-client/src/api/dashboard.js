import request from './request'
import { overviewView } from './normalize'

export async function getOverview(silent) {
  // master 会逐个监听器节点拉取主机（单节点超时 5 秒），节点较多时
  // 可能超过默认的 30 秒请求超时，这里单独放宽。
  const res = await request.post('/c2/dashboard/overview', undefined, {
    timeout: 60000,
    silent: !!silent
  })
  return overviewView(res.data)
}

export async function getSysInfo(silent) {
  const res = await request.post('/c2/sysinfo', undefined, silent ? { silent: true } : {})
  const data = res.data || {}
  return {
    available: !!data.available,
    error: data.error || '',
    master: data.master || {},
    cpu: data.cpu || {},
    mem: data.mem || {},
    disks: data.disks || [],
    net: data.net || {},
    processes: data.processes || []
  }
}
