import request from './request'
import { mcpKeyView, mcpApprovalView, mcpCallStatView } from './normalize'

/** MCP 服务状态与统计 */
export async function getMcpStatus() {
  const res = await request.post('/mcp/status')
  return res.data || {}
}

/** MCP 工具调用统计（累计/当日/按天趋势/按工具明细） */
export async function getMcpCallStats({ days } = {}) {
  const res = await request.post('/mcp/stats', { days: days || 0 })
  return mcpCallStatView(res.data)
}

/** 开关 MCP 服务、设置审批 TTL 与危险命令追加模式（mcp:danger） */
export async function updateMcpSetting(payload) {
  return request.post('/mcp/setting', payload)
}

/**
 * 危险命令模式清单：追加清单（逐条 + 校验结论）与内置清单（只读）。
 * 清单正文归 mcp:danger 管，状态接口只回条数。
 */
export async function listMcpDangerPatterns() {
  const res = await request.post('/mcp/danger/list')
  return res.data || {}
}

/** 内置危险命令模式（只读，mcp:view 即可看） */
export async function listMcpBuiltinPatterns() {
  const res = await request.post('/mcp/danger/builtin')
  return res.data || {}
}

/**
 * 追加一条危险命令模式（mcp:danger）。
 * silent：错误由页面就地提示，不重复弹 toast。
 */
export function addMcpDangerPattern(pattern) {
  return request.post('/mcp/danger/add', { pattern }, { silent: true })
}

/** 删除一条危险命令模式（mcp:danger）。silent：同 add */
export function deleteMcpDangerPattern(pattern) {
  return request.post('/mcp/danger/del', { pattern }, { silent: true })
}

/** 整表保存危险命令模式（mcp:danger）：批量编辑，也是损坏清单的修复通道 */
export function saveMcpDangerPatterns(patterns, confirmClear = false) {
  return request.post('/mcp/danger/save', { patterns, confirm_clear: confirmClear }, { silent: true })
}

/** MCP key 列表（不回显明文） */
export async function listMcpKeys() {
  const res = await request.post('/mcp/key/list')
  return (res.data || []).map(mcpKeyView)
}

/** 创建 MCP key：响应中的 key 是唯一一次明文回显（mcp:danger） */
export async function addMcpKey(remark) {
  const res = await request.post('/mcp/key/add', { remark })
  return res.data || {}
}

/** 移除 MCP key（mcp:danger） */
export function deleteMcpKey(id) {
  return request.post('/mcp/key/del', { id })
}

/** 拦截/审批记录分页查询 */
export async function listMcpApprovals({ status, opId, page, pageSize } = {}) {
  const res = await request.post('/mcp/approval/list', {
    status: status || '',
    op_id: opId || '',
    page: page || 1,
    page_size: pageSize || 20
  })
  const data = res.data || {}
  return {
    total: Number(data.total) || 0,
    items: (data.items || []).map(mcpApprovalView)
  }
}

/** 批准/拒绝一条记录（mcp:op，且需具备该操作的业务权限点） */
export function decideMcpApproval({ id, decision, message }) {
  return request.post('/mcp/approval/decide', { id, decision, message: message || '' })
}
