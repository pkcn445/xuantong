import request from './request'

/**
 * 聚合拓扑（受控主机 + 横向链路 + 投递终态）。
 *
 * worker 为空表示聚合全部监听器节点。返回：
 *   nodes[]  主机节点（kind=host）与投递目标伪节点（kind=target）
 *   edges[]  横向链路（带投递终态 delivery）
 *   stats    统计摘要
 *   skipped  被跳过的节点及原因（不可达 / 未实现链路方法）
 *   truncated 规模超限时置位，此时 nodes/edges 为空，需按节点过滤
 */
export async function fetchTopologyGraph(worker = '') {
  const res = await request.post('/c2/topology/graph', { worker })
  return res.data || {}
}
