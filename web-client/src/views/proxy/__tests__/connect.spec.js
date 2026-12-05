import { describe, it, expect } from 'vitest'
import { TICKET_NOTE, ticketCommand, socks5Usage, fixedUsage, diagnoseForward } from '../connect'

const KEY = 'ab'.repeat(16)
const AUTH_URL = 'http://10.0.0.9:27006/proxy/uuid/auth?forward_id=f1'

describe('连接方式命令', () => {
  it('换票命令把凭据放在请求头，地址用真实值', () => {
    const cmd = ticketCommand(AUTH_URL, KEY)
    expect(cmd).toBe(`curl -fsS -H 'X-VB-Fwd-Key: ${KEY}' '${AUTH_URL}'`)
    expect(cmd).not.toContain('?key=')
  })

  it('换票地址或凭据缺失时不生成命令', () => {
    expect(ticketCommand('', KEY)).toBe('')
    expect(ticketCommand(AUTH_URL, '')).toBe('')
  })

  it('SOCKS5 给出用户名口令用法与换票用法，并写明票据约束', () => {
    const usage = socks5Usage({ forwardId: 'f1', clientKey: KEY, accessAddr: '10.0.0.9:20001', authUrl: AUTH_URL })
    expect(usage.username).toBe('f1')
    expect(usage.password).toBe(KEY)
    expect(usage.commands.map((c) => c.key)).toEqual(['auth', 'ticket'])
    expect(usage.commands[0].cmd).toContain(`--socks5-hostname f1:${KEY}@10.0.0.9:20001`)
    expect(usage.commands[1].cmd).toContain(AUTH_URL)
    expect(usage.notes).toContain(TICKET_NOTE)
    expect(TICKET_NOTE).toContain('60 秒')
    expect(TICKET_NOTE).toContain('一次')
    expect(TICKET_NOTE).toContain('来源 IP')
    expect(usage.ticketMissing).toBe(false)
  })

  it('SOCKS5 没有换票地址时只给用户名口令用法', () => {
    const usage = socks5Usage({ forwardId: 'f1', clientKey: KEY, accessAddr: '10.0.0.9:20001', authUrl: '' })
    expect(usage.commands.map((c) => c.key)).toEqual(['auth'])
    expect(usage.ticketMissing).toBe(true)
  })

  it('固定目标转发先换票再连接，连接示例按目标端口给', () => {
    const usage = fixedUsage({ clientKey: KEY, accessAddr: '10.0.0.9:20001', target: '10.1.2.3:3389', authUrl: AUTH_URL })
    expect(usage.commands.map((c) => c.key)).toEqual(['ticket', 'connect'])
    expect(usage.commands[0].cmd).toContain(`'${AUTH_URL}'`)
    expect(usage.commands[1].cmd).toBe('mstsc /v:10.0.0.9:20001')
    expect(usage.commands[1].note).toContain('10.1.2.3:3389')
    expect(usage.notes).toContain(TICKET_NOTE)
    expect(usage.ticketMissing).toBe(false)
  })

  it('固定目标转发没有换票地址时标记缺失并仍给连接地址', () => {
    const usage = fixedUsage({ clientKey: KEY, accessAddr: '10.0.0.9:20001', target: '10.1.2.3:22', authUrl: '' })
    expect(usage.ticketMissing).toBe(true)
    expect(usage.commands.map((c) => c.key)).toEqual(['connect'])
    expect(usage.commands[0].cmd).toBe('ssh -p 20001 <用户名>@10.0.0.9')
  })
})

describe('转发状态诊断', () => {
  const waiting = { status: 'waiting', exitMode: 'beacon', relayTransport: 'direct', hostId: 'h1' }
  const onlineHost = { id: 'h1', online: true }

  it('主机离线：结论为收不到任务，不建议重新下发', () => {
    const r = diagnoseForward({ forward: waiting, host: { id: 'h1', online: false }, taskLog: [], workerOnline: true })
    expect(r.level).toBe('warn')
    expect(r.conclusion).toContain('主机已离线')
    expect(r.actions.map((a) => a.key)).not.toContain('redispatch')
  })

  it('后门回报失败：展示回报内容', () => {
    const log = [{ type: '0xB5', result: '端口转发参数错误：目标非法', time: 2, timeText: '12:00:02' }]
    const r = diagnoseForward({ forward: waiting, host: onlineHost, taskLog: log, workerOnline: true })
    expect(r.level).toBe('error')
    expect(r.conclusion).toContain('端口转发参数错误：目标非法')
  })

  it('0xB5 已下发无结果：结论为后门尚未连回，并给检查项与重新下发', () => {
    const log = [
      { type: '0xB5', result: '', time: 3, timeText: '12:00:03' },
      { type: '0xA1', result: 'ok', time: 1, timeText: '12:00:01' }
    ]
    const r = diagnoseForward({ forward: waiting, host: onlineHost, taskLog: log, workerOnline: true })
    expect(r.level).toBe('warn')
    expect(r.conclusion).toContain('后门尚未连回代理节点')
    expect(r.checks.map((c) => c.label)).toContain('主机能否出网到代理节点')
    expect(r.actions.map((a) => a.key)).toContain('redispatch')
  })

  it('没有 0xB5 记录：提示可能未下发', () => {
    const r = diagnoseForward({ forward: waiting, host: onlineHost, taskLog: [{ type: '0xA1', result: 'ok', time: 1 }], workerOnline: true })
    expect(r.conclusion).toContain('没有 0xB5 记录')
  })

  it('缺主机信息或任务日志时不给确定性结论', () => {
    expect(diagnoseForward({ forward: waiting, host: null, taskLog: [], workerOnline: true }).level).toBe('unknown')
    expect(diagnoseForward({ forward: waiting, host: onlineHost, taskLog: null, workerOnline: true }).level).toBe('unknown')
  })

  it('转发中、已关闭、端口异常与代理节点不可用各给对应结论', () => {
    expect(diagnoseForward({ forward: { status: 'forwarding' }, host: onlineHost, taskLog: [], workerOnline: true }).level).toBe('ok')
    expect(diagnoseForward({ forward: { status: 'closed' }, host: onlineHost, taskLog: [], workerOnline: true }).conclusion).toContain('已关闭')
    const bind = diagnoseForward({ forward: { status: 'bind_error', lastError: '端口被占用' }, host: onlineHost, taskLog: [], workerOnline: true })
    expect(bind.level).toBe('error')
    expect(bind.conclusion).toContain('端口被占用')
    expect(diagnoseForward({ forward: waiting, host: onlineHost, taskLog: [], workerOnline: false }).level).toBe('error')
  })
})
