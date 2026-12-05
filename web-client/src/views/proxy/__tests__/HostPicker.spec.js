import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'

// 只 mock 底层的整表拉取：分组、失败降级与离线过滤走真实的聚合函数。
const listAllHosts = vi.fn()

vi.mock('@/api/hosts', () => ({
  listAllHosts: (...a) => listAllHosts(...a)
}))

import HostPicker from '../HostPicker.vue'

const listeners = [
  { name: 'listener-a', kind: 'listener', online: true },
  { name: 'listener-b', kind: 'listener', online: true },
  { name: 'listener-c', kind: 'listener', online: false }
]

const FULL_CAPS = ['proxy_socks_v1', 'proxy_stream_key_v1', 'proxy_relay_v1']

function host(overrides = {}) {
  return {
    id: 'h1',
    hostname: 'victim',
    localIp: '10.1.2.3',
    osType: 'windows',
    online: true,
    capsList: FULL_CAPS,
    entry: 'direct',
    depth: 0,
    ...overrides
  }
}

async function mountPicker(props = {}) {
  const wrapper = mount(HostPicker, {
    props: { modelValue: '', scenario: 'socks', listeners, ...props }
  })
  await flushPromises()
  return wrapper
}

describe('HostPicker 全部在线主机选择', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    listAllHosts.mockImplementation(async (name) => {
      if (name === 'listener-a') {
        return [host({ id: 'h1', hostname: 'win7' }), host({ id: 'h-off', hostname: 'offline', online: false })]
      }
      return [host({ id: 'h2', hostname: 'kali', localIp: '10.1.2.4', osType: 'linux' })]
    })
  })

  it('按监听器分组，只列在线主机；离线监听器不查询并标注', async () => {
    const wrapper = await mountPicker()
    expect(listAllHosts.mock.calls.map((c) => c[0])).toEqual(['listener-a', 'listener-b'])
    expect(wrapper.vm.optionGroups.map((g) => g.listener)).toEqual(['listener-a', 'listener-b', 'listener-c'])
    expect(wrapper.vm.optionGroups[0].label).toContain('1 台在线')
    expect(wrapper.vm.optionGroups[2].error).toBe('监听器节点离线')
    expect(wrapper.vm.flatHosts.map((h) => h.id)).toEqual(['h1', 'h2'])
    expect(wrapper.vm.flatHosts[1].listener).toBe('listener-b')
  })

  it('单个监听器读取失败不影响其余分组', async () => {
    listAllHosts.mockImplementation(async (name) => {
      if (name === 'listener-a') return [host({ id: 'h1' })]
      throw new Error('节点不可用')
    })
    const wrapper = await mountPicker()
    expect(wrapper.vm.optionGroups[1].error).toBe('读取失败')
    expect(wrapper.vm.flatHosts.map((h) => h.id)).toEqual(['h1'])
  })

  it('能力门控：SOCKS5 场景要求 proxy_socks_v1，固定目标场景不要求', async () => {
    listAllHosts.mockImplementation(async (name) =>
      name === 'listener-a'
        ? [
            host({ id: 'h1', capsList: ['proxy_stream_key_v1'] }),
            host({ id: 'h2', capsList: ['proxy_stream_key_v1', 'proxy_socks_v1'] })
          ]
        : []
    )
    const socks = await mountPicker({ scenario: 'socks' })
    expect(socks.vm.flatHosts.find((h) => h.id === 'h1').disabledReason).toContain('SOCKS5')
    expect(socks.vm.flatHosts.find((h) => h.id === 'h2').disabledReason).toBe('')

    const port = await mountPicker({ scenario: 'port' })
    expect(port.vm.flatHosts.find((h) => h.id === 'h1').disabledReason).toBe('')
  })

  it('能力门控：缺流密钥一律置灰；内网叶子缺横向中继能力置灰', async () => {
    listAllHosts.mockImplementation(async (name) =>
      name === 'listener-a'
        ? [
            host({ id: 'h1', capsList: ['proxy_socks_v1'] }),
            host({ id: 'h2', entry: 'lateral', depth: 1, capsList: ['proxy_socks_v1', 'proxy_stream_key_v1'] })
          ]
        : []
    )
    const wrapper = await mountPicker()
    expect(wrapper.vm.flatHosts.find((h) => h.id === 'h1').disabledReason).toContain('流密钥')
    expect(wrapper.vm.flatHosts.find((h) => h.id === 'h2').disabledReason).toContain('横向链路')
  })

  it('选中内网叶子时提示将经父级中继；选中不在线的主机时提示不可创建', async () => {
    listAllHosts.mockImplementation(async () => [host({ id: 'h1', entry: 'lateral', depth: 1 })])
    const leaf = await mountPicker({ modelValue: 'h1' })
    expect(leaf.vm.hint).toContain('经父级横向链路')

    const missing = await mountPicker({ modelValue: 'h-off' })
    expect(missing.vm.hint).toContain('不在线')
  })

  it('选择主机时回传带监听器的主机对象', async () => {
    const wrapper = await mountPicker()
    wrapper.vm.onSelect('h2')
    expect(wrapper.emitted('update:modelValue')).toEqual([['h2']])
    const changed = wrapper.emitted('change')[0][0]
    expect(changed.id).toBe('h2')
    expect(changed.listener).toBe('listener-b')
  })

  it('换场景后已选主机不再满足门控时清空选择', async () => {
    listAllHosts.mockImplementation(async () => [host({ id: 'h1', capsList: ['proxy_stream_key_v1'] })])
    const wrapper = await mountPicker({ scenario: 'port', modelValue: 'h1' })
    expect(wrapper.vm.selected.disabledReason).toBe('')
    await wrapper.setProps({ scenario: 'socks' })
    expect(wrapper.emitted('update:modelValue')).toEqual([['']])
  })
})
