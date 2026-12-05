import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createStore } from 'vuex'

// mock 接口层：断言互联通道的列举 / 创建 / 删除调用与载荷
const listProxyUpstreamLinks = vi.fn()
const createProxyUpstreamLink = vi.fn()
const removeProxyUpstreamLink = vi.fn()

vi.mock('@/api/proxy', () => ({
  listProxyUpstreamLinks: (...a) => listProxyUpstreamLinks(...a),
  createProxyUpstreamLink: (...a) => createProxyUpstreamLink(...a),
  removeProxyUpstreamLink: (...a) => removeProxyUpstreamLink(...a)
}))

import ProxyLinkDialog from '@/components/ProxyLinkDialog.vue'
import { proxyUpstreamView } from '@/api/normalize'

const proxyA = { id: 'proxy-a', name: 'proxy-a', kind: 'proxy', online: true }
const proxyB = { id: 'proxy-b', name: 'proxy-b', kind: 'proxy', online: true }
const proxyC = { id: 'proxy-c', name: 'proxy-c', kind: 'proxy', online: false }

function makeStore(permissions = ['proxy:view', 'proxy:danger']) {
  return createStore({
    state: {
      mobile: false,
      tablet: false,
      user: { name: 'admin', permissions },
      workers: [proxyA, proxyB, proxyC]
    },
    getters: {
      hasPerm: (s) => (key) => !key || s.user.permissions.includes(key),
      proxyNodes: (s) => s.workers.filter((w) => w.kind === 'proxy')
    }
  })
}

const linkRow = {
  id: 'l1',
  name: 'to-proxy-b',
  peer_addr: '10.0.0.8:30002',
  peer_forward_id: 'f9',
  status: 'active',
  last_error: '',
  bytes_in: 1024,
  bytes_out: 2048,
  created_at: 1760000000
}

async function mountDialog(permissions, props = {}) {
  const wrapper = mount(ProxyLinkDialog, {
    props: { modelValue: true, worker: 'proxy-a', ...props },
    global: {
      plugins: [makeStore(permissions)],
      mocks: { $message: vi.fn(), $confirm: vi.fn(() => Promise.resolve()) }
    }
  })
  await flushPromises()
  return wrapper
}

describe('ProxyLinkDialog 节点级联管理', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    // 真实 api 函数会做归一；mock 层手动走同一归一函数，保持组件输入一致
    listProxyUpstreamLinks.mockImplementation(async () => [proxyUpstreamView(linkRow)])
    createProxyUpstreamLink.mockResolvedValue({ link: { id: 'l2' }, message: '已创建' })
    removeProxyUpstreamLink.mockResolvedValue({})
  })

  it('打开即以所选本节点加载级联列表', async () => {
    const wrapper = await mountDialog()
    expect(listProxyUpstreamLinks).toHaveBeenCalledWith('proxy-a')
    expect(wrapper.vm.links).toHaveLength(1)
    expect(wrapper.vm.links[0].peerAddr).toBe('10.0.0.8:30002')
    expect(wrapper.vm.links[0].statusLabel).toBe('可用')
  })

  it('上游节点选项排除本节点自身，离线节点不可选', async () => {
    const wrapper = await mountDialog()
    const options = wrapper.vm.peerOptions
    expect(options.map((w) => w.name)).toEqual(['proxy-b', 'proxy-c'])
    expect(options.find((w) => w.name === 'proxy-c').online).toBe(false)
  })

  it('创建节点级联：只提交节点与名称，不提交任何凭据', async () => {
    const wrapper = await mountDialog()
    wrapper.vm.createForm.peerWorker = 'proxy-b'
    wrapper.vm.createForm.name = 'to-proxy-b'
    wrapper.vm.createForm.remark = '跨网段接力'
    expect(wrapper.vm.canCreate).toBe(true)
    await wrapper.vm.create()
    await flushPromises()

    expect(createProxyUpstreamLink).toHaveBeenCalledTimes(1)
    const payload = createProxyUpstreamLink.mock.calls[0][0]
    expect(payload).toEqual({
      worker: 'proxy-a',
      peerWorker: 'proxy-b',
      name: 'to-proxy-b',
      remark: '跨网段接力'
    })
    expect(Object.keys(payload).join(',')).not.toContain('password')
    expect(listProxyUpstreamLinks).toHaveBeenCalledTimes(2)
    expect(wrapper.vm.$message).toHaveBeenCalled()
  })

  it('未选上游节点或与本节点相同时禁止创建', async () => {
    const wrapper = await mountDialog()
    expect(wrapper.vm.canCreate).toBe(false)
    wrapper.vm.createForm.peerWorker = 'proxy-a'
    expect(wrapper.vm.canCreate).toBe(false)
  })

  it('删除节点级联调用删除接口并刷新列表', async () => {
    const wrapper = await mountDialog()
    await wrapper.vm.remove(wrapper.vm.links[0])
    await flushPromises()

    expect(removeProxyUpstreamLink).toHaveBeenCalledWith('proxy-a', 'l1')
    expect(listProxyUpstreamLinks).toHaveBeenCalledTimes(2)
    expect(wrapper.vm.$message).toHaveBeenCalled()
  })

  it('无 proxy:danger 时界面不出现创建/删除入口', async () => {
    await mountDialog(['proxy:view'])
    const html = document.body.innerHTML
    expect(html).toContain('节点级联')
    expect(html).not.toContain('创建节点级联')
  })
})
