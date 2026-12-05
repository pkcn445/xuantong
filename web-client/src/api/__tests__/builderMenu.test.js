import { it } from 'vitest'
import assert from 'node:assert/strict'
import {
  normalizeBuilderMenu,
  defaultOS,
  defaultArch,
  pickCompileOptions,
  buildGenerateBody,
  helpSections,
  sectionDisabledReasons,
  payloadUsable,
  pickPayloadOption
} from '../../utils/builderMenu.js'

const raw = {
  worker: 'node-a',
  legacy_worker: false,
  message: '',
  menu: {
    menu_version: 'builder-menu/v1',
    os: 'windows',
    arch: 'amd64',
    available: true,
    target_os: {
      help: '选择目标系统',
      enabled: true,
      options: [
        { value: 'windows', label: 'Windows', help: 'Windows', enabled: true, default_selected: true },
        { value: 'linux', label: 'Linux', help: 'Linux', enabled: true }
      ]
    },
    target_arch: {
      help: '选择架构',
      enabled: true,
      options: [{ value: 'amd64', label: '64 位', help: 'amd64', enabled: true, default_selected: true }]
    },
    compile_options: {
      help: '选择编译选项',
      enabled: true,
      options: [
        { value: 'nocgo', label: 'nocgo', help: '禁用 cgo', enabled: true, default_selected: true },
        { value: 'garble', label: 'garble', help: '混淆', enabled: false, disabled_reason: '仅 Windows' }
      ]
    },
    payload_generation: {
      help: '选择载荷',
      enabled: true,
      options: [
        { value: 'trojan', label: '生成后门', help: '可执行后门', enabled: true },
        { value: 'windows_shellcode', label: 'Windows Shellcode', help: 'shellcode', enabled: true, admin_only: true }
      ]
    },
    special_params: {
      help: '特殊参数',
      enabled: false,
      disabled_reason: '内置节点不使用',
      placeholder: 'key=value',
      max_length: 4096
    }
  }
}

it('normalizeBuilderMenu 补齐默认值并保留五段', () => {
  const menu = normalizeBuilderMenu(raw)
  assert.equal(menu.menuVersion, 'builder-menu/v1')
  assert.equal(menu.worker, 'node-a')
  assert.equal(menu.legacyWorker, false)
  assert.equal(menu.available, true)
  assert.equal(menu.targetOs.options[0].defaultSelected, true)
  assert.equal(menu.compileOptions.options[1].disabledReason, '仅 Windows')
  assert.equal(menu.payloadGeneration.options[1].adminOnly, true)
  assert.equal(menu.specialParams.enabled, false)
  assert.equal(menu.specialParams.maxLength, 4096)
})

it('normalizeBuilderMenu 兼容空对象与省略字段', () => {
  const menu = normalizeBuilderMenu({})
  assert.equal(menu.available, false)
  assert.equal(menu.targetOs.enabled, false)
  assert.deepEqual(menu.targetOs.options, [])
  assert.deepEqual(helpSections(menu).map((s) => s.title), [
    '目标系统',
    '系统架构',
    '编译选项',
    '载荷生成',
    '特殊参数'
  ])
})

it('defaultOS/defaultArch 选默认或首个可用项', () => {
  const menu = normalizeBuilderMenu(raw)
  assert.equal(defaultOS(menu), 'windows')
  assert.equal(defaultArch(menu), 'amd64')
  assert.equal(defaultOS(null), '')
})

it('pickCompileOptions 保留仍可用勾选，否则回落默认', () => {
  const menu = normalizeBuilderMenu(raw)
  assert.deepEqual(pickCompileOptions(menu, ['nocgo']), ['nocgo'])
  assert.deepEqual(pickCompileOptions(menu, ['garble']), ['nocgo'])
  assert.deepEqual(pickCompileOptions(menu, []), ['nocgo'])
})

it('buildGenerateBody 组装菜单键请求', () => {
  assert.deepEqual(
    buildGenerateBody({
      payload: 'windows_shellcode',
      os: 'windows',
      arch: 'amd64',
      compileOptions: ['nocgo'],
      specialParams: ''
    }),
    {
      payload: 'windows_shellcode',
      os: 'windows',
      arch: 'amd64',
      compile_options: ['nocgo'],
      special_params: ''
    }
  )
})

it('payloadUsable 与 pickPayloadOption 按权限回落', () => {
  const menu = normalizeBuilderMenu(raw)
  const exe = menu.payloadGeneration.options[0]
  const shellcode = menu.payloadGeneration.options[1]
  assert.equal(payloadUsable(exe, false), true)
  assert.equal(payloadUsable(shellcode, false), false)
  assert.equal(payloadUsable(shellcode, true), true)
  assert.equal(pickPayloadOption(menu, 'windows_shellcode', false).value, 'trojan')
  assert.equal(pickPayloadOption(menu, 'windows_shellcode', true).value, 'windows_shellcode')
  assert.equal(pickPayloadOption(menu, 'not-exist', false).value, 'trojan')
  assert.equal(pickPayloadOption(null, '', false), null)
})

it('helpSections 与 sectionDisabledReasons 覆盖五段帮助', () => {
  const menu = normalizeBuilderMenu(raw)
  const sections = helpSections(menu)
  assert.equal(sections.length, 5)
  assert.equal(sections[2].key, 'compileOptions')
  assert.ok(sections.every((s) => s.help))
  assert.deepEqual(sectionDisabledReasons(menu.compileOptions), ['garble：仅 Windows'])
})
