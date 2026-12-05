/**
 * 任务结果里 BOF 截图标记块的解析。
 *
 * 加载器把 CALLBACK_SCREENSHOT 输出渲染成单行标记块：
 *   [VB-SCREENSHOT:png-base64 len=N]<base64>[/VB-SCREENSHOT]
 * 本模块把含标记块的文本切成有序的 text / image 段落，供任务日志按序渲染；
 * 解析发生在整段结果上（展示截断之前），截断不会切坏图片。
 */

const BEGIN_RE = /\[VB-SCREENSHOT:png-base64 len=(\d+)\]/
const END_MARK = '[/VB-SCREENSHOT]'

/** 按 base64 前缀嗅探图片 MIME；嗅探不出按 png（标记名即缺省口径）。 */
function sniffMime(b64) {
  if (b64.startsWith('iVBOR')) return 'image/png'
  if (b64.startsWith('/9j/')) return 'image/jpeg'
  return 'image/png'
}

/**
 * 把文本切成 [{kind:'text',text}] 与 [{kind:'image',dataUrl,byteLen,truncated}] 的有序数组。
 * 无标记块时返回 null（调用方走纯文本快路径）。未闭合的块按截断图片处理。
 */
export function parseScreenshotBlocks(text) {
  if (!text || text.indexOf('[VB-SCREENSHOT') < 0) return null
  const out = []
  let rest = String(text)
  for (;;) {
    const m = rest.match(BEGIN_RE)
    if (!m) break
    const head = rest.slice(0, m.index)
    if (head) out.push({ kind: 'text', text: head })
    let payload = ''
    let truncated = false
    const afterBegin = rest.slice(m.index + m[0].length)
    const endAt = afterBegin.indexOf(END_MARK)
    if (endAt >= 0) {
      payload = afterBegin.slice(0, endAt)
      rest = afterBegin.slice(endAt + END_MARK.length)
    } else {
      payload = afterBegin
      rest = ''
      truncated = true
    }
    const b64 = payload.replace(/\s+/g, '')
    if (b64) {
      out.push({ kind: 'image', dataUrl: `data:${sniffMime(b64)};base64,${b64}`, byteLen: Number(m[1]) || 0, truncated })
    }
  }
  if (rest) out.push({ kind: 'text', text: rest })
  return out
}

/**
 * 把插件任务结果切成日志行：文本按行拆分并受 limit 预算约束，
 * 截图块整块成为 shot 行（不吃文本预算、不会被截断切坏）。
 * 返回 { rows: [{text} | {shot,shotLen,shotTruncated}], truncated }。
 */
export function renderPluginResult(text, limit) {
  const full = String(text || '')
  const segs = parseScreenshotBlocks(full)
  const rows = []
  if (!segs) {
    full.slice(0, limit).split(/\r?\n/).forEach((r) => rows.push({ text: r }))
    return { rows, truncated: full.length > limit }
  }
  let budget = limit
  segs.forEach((seg) => {
    if (seg.kind === 'image') {
      rows.push({ shot: seg.dataUrl, shotLen: seg.byteLen, shotTruncated: seg.truncated })
      return
    }
    if (budget <= 0) return
    const slice = seg.text.length > budget ? seg.text.slice(0, budget) : seg.text
    budget -= slice.length
    slice.split(/\r?\n/).forEach((r) => rows.push({ text: r }))
  })
  return { rows, truncated: budget <= 0 }
}
