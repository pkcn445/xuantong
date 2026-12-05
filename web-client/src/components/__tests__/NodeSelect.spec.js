import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import { createStore } from 'vuex'
import { ElSelect } from 'element-plus'
import NodeSelect from '../NodeSelect.vue'

function makeStore() {
  return createStore({
    state: {
      workers: [
        { id: 'http-01', key: 'http:http-01', name: 'http-01', kind: 'listener', online: true, ip: '10.0.0.1', port: 7910 },
        { id: 'file-01', key: 'file:file-01', name: 'file-01', kind: 'file', online: false, ip: '10.0.0.2', port: 7920, features: ['dp_key_v1'] }
      ]
    }
  })
}

describe('NodeSelect', () => {
  it('按 kind 过滤节点', () => {
    const wrapper = mount(NodeSelect, {
      props: { modelValue: '', kind: 'file' },
      global: { plugins: [makeStore()] }
    })
    expect(wrapper.vm.list.map((w) => w.id)).toEqual(['file-01'])
  })

  it('选择节点时发出 update:modelValue 与 change', async () => {
    const wrapper = mount(NodeSelect, {
      props: { modelValue: '', kind: 'listener' },
      global: { plugins: [makeStore()] }
    })
    const select = wrapper.findComponent(ElSelect)
    select.vm.$emit('update:modelValue', 'http-01')
    select.vm.$emit('change', 'http-01')
    expect(wrapper.emitted('update:modelValue')[0]).toEqual(['http-01'])
    expect(wrapper.emitted('change')[0]).toEqual(['http-01'])
  })

  it('把节点自述特征翻译成徽标', () => {
    const wrapper = mount(NodeSelect, {
      props: {
        modelValue: '',
        features: { dp_key_v1: { label: '会话密钥', title: '支持数据面会话密钥' } }
      },
      global: { plugins: [makeStore()] }
    })
    const tags = wrapper.vm.featureTagsOf({ features: ['dp_key_v1', 'unknown'] })
    expect(tags).toEqual([{ key: 'dp_key_v1', label: '会话密钥', title: '支持数据面会话密钥' }])
  })
})
