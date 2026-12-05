import { listAllHosts } from './hosts'

/**
 * 全部在线主机，按监听器分组。
 *
 * 代理管理的新建弹窗用：对每个在线监听器并行拉取整表，只保留在线主机；
 * 离线的监听器不查询、直接标为离线，单个监听器读取失败不影响其余分组。
 *
 * 返回 [{ listener, online, hosts, error }]，hosts 为 hostView 列表。
 */
export async function listOnlineHostsAllListeners(listeners) {
  const all = (listeners || []).filter(Boolean)
  const results = await Promise.allSettled(
    all.filter((w) => w.online).map((w) => listAllHosts(w.name))
  )
  let i = 0
  return all.map((w) => {
    if (!w.online) return { listener: w.name, online: false, hosts: [], error: '监听器节点离线' }
    const r = results[i++]
    if (r.status === 'rejected') return { listener: w.name, online: true, hosts: [], error: '读取失败' }
    return {
      listener: w.name,
      online: true,
      hosts: (r.value || []).filter((h) => h && h.online),
      error: ''
    }
  })
}
