import { describe, it, expect } from 'vitest'
import { quickHostCommands } from '../hostCommandHints'

describe('主机指令快捷提示', () => {
  it('Windows 使用 shell 前缀的常用侦察指令', () => {
    const list = quickHostCommands(true, false)
    expect(list).toContain('shell whoami')
    expect(list).toContain('shell ipconfig /all')
    expect(list).toContain('help')
  })

  it('Linux 使用 shell 前缀的常用侦察指令', () => {
    const list = quickHostCommands(false, true)
    expect(list).toContain('shell id')
    expect(list).toContain('shell uname -a')
    expect(list).toContain('help')
  })

  it('平台未知时仍给出 help 与最小建议', () => {
    expect(quickHostCommands(false, false)).toEqual(['shell whoami', 'help'])
  })
})
