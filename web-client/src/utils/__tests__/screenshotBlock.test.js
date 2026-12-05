import { describe, expect, it } from 'vitest'
import { parseScreenshotBlocks, renderPluginResult } from '../screenshotBlock'

const PNG_B64 = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII='
const BLOCK = (len, b64) => `[VB-SCREENSHOT:png-base64 len=${len}]${b64}[/VB-SCREENSHOT]`

describe('parseScreenshotBlocks', () => {
  it('纯文本与空输入返回 null（快路径）', () => {
    expect(parseScreenshotBlocks('')).toBeNull()
    expect(parseScreenshotBlocks('普通输出\r\n第二行')).toBeNull()
  })

  it('纯块解析为单个图片段', () => {
    const segs = parseScreenshotBlocks(BLOCK(68, PNG_B64))
    expect(segs).toHaveLength(1)
    expect(segs[0].kind).toBe('image')
    expect(segs[0].byteLen).toBe(68)
    expect(segs[0].truncated).toBe(false)
    expect(segs[0].dataUrl).toBe(`data:image/png;base64,${PNG_B64}`)
  })

  it('文本与块混排保持顺序', () => {
    const segs = parseScreenshotBlocks(`line1\n${BLOCK(68, PNG_B64)}\nline2`)
    expect(segs.map((s) => s.kind)).toEqual(['text', 'image', 'text'])
    expect(segs[0].text).toBe('line1\n')
    expect(segs[2].text).toBe('\nline2')
  })

  it('多个块按序解析', () => {
    const segs = parseScreenshotBlocks(`${BLOCK(1, PNG_B64)}mid${BLOCK(2, '/9j/4AAQ')}`)
    expect(segs.map((s) => s.kind)).toEqual(['image', 'text', 'image'])
    expect(segs[2].dataUrl.startsWith('data:image/jpeg;base64,')).toBe(true)
  })

  it('未闭合的截断块标记为 truncated', () => {
    const segs = parseScreenshotBlocks(`head\n[VB-SCREENSHOT:png-base64 len=999]${PNG_B64}`)
    expect(segs).toHaveLength(2)
    expect(segs[1].kind).toBe('image')
    expect(segs[1].truncated).toBe(true)
    expect(segs[1].byteLen).toBe(999)
  })

  it('payload 内的换行被容忍', () => {
    const wrapped = `[VB-SCREENSHOT:png-base64 len=68]${PNG_B64.slice(0, 20)}\n${PNG_B64.slice(20)}[/VB-SCREENSHOT]`
    const segs = parseScreenshotBlocks(wrapped)
    expect(segs[0].dataUrl).toBe(`data:image/png;base64,${PNG_B64}`)
  })
})

describe('renderPluginResult', () => {
  it('无标记块：按行拆分并按长度截断', () => {
    const { rows, truncated } = renderPluginResult('a\nb\nc', 5)
    expect(rows.map((r) => r.text)).toEqual(['a', 'b', 'c'])
    expect(truncated).toBe(false)
    const cut = renderPluginResult('abcdef', 3)
    expect(cut.rows).toEqual([{ text: 'abc' }])
    expect(cut.truncated).toBe(true)
  })

  it('含块结果：图片不吃文本预算，顺序保留', () => {
    const { rows, truncated } = renderPluginResult(`t1\n${BLOCK(68, PNG_B64)}\nt2`, 100)
    expect(rows).toEqual([
      { text: 't1' },
      { text: '' },
      { shot: `data:image/png;base64,${PNG_B64}`, shotLen: 68, shotTruncated: false },
      { text: '' },
      { text: 't2' }
    ])
    expect(truncated).toBe(false)
  })

  it('文本预算耗尽后丢弃后续文本，图片行保留', () => {
    const { rows, truncated } = renderPluginResult(`aaaa\n${BLOCK(1, PNG_B64)}\nbbbb`, 4)
    expect(rows).toEqual([
      { text: 'aaaa' },
      { shot: `data:image/png;base64,${PNG_B64}`, shotLen: 1, shotTruncated: false }
    ])
    expect(truncated).toBe(true)
  })

  it('巨型 base64 不会触发文本截断提示', () => {
    const hugeB64 = 'iVBOR' + 'A'.repeat(300 * 1024)
    const { truncated } = renderPluginResult(BLOCK(300 * 1024, hugeB64), 256 * 1024)
    expect(truncated).toBe(false)
  })
})
