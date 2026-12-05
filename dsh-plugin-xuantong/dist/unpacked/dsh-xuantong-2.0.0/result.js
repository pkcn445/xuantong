// 工具结果解析：把 master 返回的工具结果文本拆成可用的结构。
//
// master 的 MCP 工具结果是一个 JSON 文本；旧节点 / 纯文本响应可能不是 JSON。
// 这里一律「解析失败就返回 null」，不抛错，保证旧响应原样透出。

// parseToolPayload 尝试把工具结果文本解析成 JSON 对象，失败返回 null。
export function parseToolPayload(text) {
  const raw = String(text == null ? '' : text).trim();
  if (!raw || (raw[0] !== '{' && raw[0] !== '[')) return null;
  try {
    const parsed = JSON.parse(raw);
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? parsed : null;
  } catch (err) {
    return null;
  }
}

// extractTaskID 从工具结果里取任务标识。
//
// 新版 master 的任务类工具返回 task_id；旧节点不返回时取不到，
// 此时按「标识不可用」处理（空串），不影响其余结果。
export function extractTaskID(text) {
  const payload = parseToolPayload(text);
  if (!payload) return '';
  const id = payload.task_id;
  return typeof id === 'string' ? id.trim() : '';
}
