import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import ConnectionPanel from '../ConnectionPanel.vue'

const KEY = 'ab'.repeat(16)
const AUTH_URL = 'http://10.0.0.9:27006/proxy/uuid/auth?forward_id=f1'

function messageMock() {
  const fn = vi.fn()
  fn.error = vi.fn()
  fn.success = vi.fn()
  fn.warning = vi.fn()
  fn.info = vi.fn()
  return fn
}

function mountPanel(conn, extra = {}) {
  return mount(ConnectionPanel, {
    props: {
      visible: true,
      conn,
      probe: { loading: false, ok: false, message: '' },
      ...extra
    },
    global: { mocks: { $message: messageMock() } },
    attachTo: document.body
  })
}

function bodyButton(text) {
  return [...document.body.querySelectorAll('button')].find((b) => b.textContent.trim() === text)
}

// el-input / el-textarea 的内容在 value 属性里，textContent 取不到。
function renderedValues() {
  return [...document.body.querySelectorAll('input, textarea')].map((el) => el.value).join('\n')
}

const socks5Conn = {
  forwardId: 'f1',
  mode: 'socks5',
  accessAddr: '10.0.0.9:20001',
  target: '-',
  clientKey: KEY,
  authUrl: AUTH_URL,
  status: 'waiting',
  lastError: '',
  probeDefault: '10.1.2.3:445'
}

const fixedConn = {
  forwardId: 'f2',
  mode: 'port',
  accessAddr: '10.0.0.9:20002',
  target: '10.1.2.3:3389',
  clientKey: KEY,
  authUrl: AUTH_URL,
  status: 'forwarding',
  lastError: '',
  probeDefault: ''
}

describe('ConnectionPanel 连接方式面板', () => {
  beforeEach(() => {
    localStorage.clear()
    sessionStorage.clear()
    document.body.innerHTML = ''
  })

  it('SOCKS5：渲染用户名口令用法与含真实地址的换票命令', async () => {
    mountPanel(socks5Conn)
    await flushPromises()
    expect(document.body.textContent).toContain('等待主机接入')
    const values = renderedValues()
    expect(values).toContain(`--socks5-hostname f1:${KEY}@10.0.0.9:20001`)
    expect(values).toContain(AUTH_URL)
    expect(values).toContain(KEY)
    expect(document.body.textContent).toContain('60 秒')
    expect(document.body.textContent).toContain('来源 IP')
  })

  it('固定目标：先换票再连接', async () => {
    mountPanel(fixedConn)
    await flushPromises()
    const values = renderedValues()
    expect(values).toContain(`-H 'X-VB-Fwd-Key: ${KEY}' '${AUTH_URL}'`)
    expect(values).toContain('mstsc /v:10.0.0.9:20002')
  })

  it('没有换票地址时给出降级说明且不出现凭据命令', async () => {
    mountPanel({ ...fixedConn, authUrl: '' })
    await flushPromises()
    expect(document.body.textContent).toContain('无法生成换票命令')
    expect(renderedValues()).not.toContain('X-VB-Fwd-Key')
  })

  it('测试连通：带目标发出事件', async () => {
    const wrapper = mountPanel(socks5Conn)
    await flushPromises()
    bodyButton('测试').click()
    await flushPromises()
    expect(wrapper.emitted('probe')).toEqual([['10.1.2.3:445']])
  })

  it('测试连通：目标为空只提示不发事件', async () => {
    const wrapper = mountPanel({ ...socks5Conn, probeDefault: '' })
    await flushPromises()
    bodyButton('测试').click()
    await flushPromises()
    expect(wrapper.emitted('probe')).toBeUndefined()
    expect(wrapper.vm.$message).toHaveBeenCalled()
  })

  it('固定目标转发：测试目标锁定为转发自身目标', async () => {
    const wrapper = mountPanel(fixedConn)
    await flushPromises()
    const input = [...document.body.querySelectorAll('input')].find((el) => el.placeholder === '如 10.1.2.3:445')
    expect(input.disabled).toBe(true)
    expect(input.value).toBe('10.1.2.3:3389')
    expect(document.body.textContent).toContain('只探测它自己的目标')

    bodyButton('测试').click()
    await flushPromises()
    expect(wrapper.emitted('probe')).toEqual([['10.1.2.3:3389']])
  })

  it('监听端口异常：展示原因与重建建议，不重复渲染错误行', async () => {
    mountPanel({ ...fixedConn, status: 'bind_error', lastError: 'listen tcp :20002: bind: address already in use' })
    await flushPromises()
    const text = document.body.textContent
    expect(text).toContain('监听端口异常')
    expect(text).toContain('address already in use')
    expect(text).toContain('每 30 秒重试')
    // 错误原因只在告警里出现一次，避免重复红条
    expect(text.split('address already in use').length - 1).toBe(1)
  })

  it('已关闭：提示记录只剩历史信息', async () => {
    mountPanel({ ...fixedConn, status: 'closed' })
    await flushPromises()
    expect(document.body.textContent).toContain('转发已关闭')
    expect(document.body.textContent).toContain('历史信息')
  })

  it('关闭后不再渲染凭据，且不写任何本地存储', async () => {
    const wrapper = mountPanel(socks5Conn)
    await flushPromises()
    expect(renderedValues()).toContain(KEY)

    bodyButton('复制').click()
    await flushPromises()
    expect(localStorage.length).toBe(0)
    expect(sessionStorage.length).toBe(0)

    bodyButton('关闭').click()
    await flushPromises()
    expect(wrapper.emitted('update:visible')).toEqual([[false]])

    // 父组件收到关闭事件后清空 conn（与页面一致）
    await wrapper.setProps({ visible: false, conn: null })
    await flushPromises()
    expect(renderedValues()).not.toContain(KEY)
    expect(localStorage.length).toBe(0)
    expect(sessionStorage.length).toBe(0)
  })
})
