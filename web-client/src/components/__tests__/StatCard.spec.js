import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import StatCard from '../StatCard.vue'

describe('StatCard', () => {
  it('渲染标签、数值、单位与说明', () => {
    const wrapper = mount(StatCard, {
      props: {
        label: '节点总数',
        value: 5,
        unit: '个',
        sub: '在线 4',
        icon: 'el-icon-cpu',
        tone: 'info'
      }
    })
    expect(wrapper.text()).toContain('节点总数')
    expect(wrapper.text()).toContain('5')
    expect(wrapper.text()).toContain('个')
    expect(wrapper.text()).toContain('在线 4')
    expect(wrapper.classes()).toContain('tone-info')
    expect(wrapper.find('.ico .el-icon').exists()).toBe(true)
    expect(wrapper.findComponent({ name: 'Cpu' }).exists()).toBe(true)
  })

  it('extra 插槽只在提供时渲染', () => {
    const plain = mount(StatCard, { props: { label: 'x' } })
    expect(plain.find('.extra').exists()).toBe(false)

    const withExtra = mount(StatCard, {
      props: { label: 'x' },
      slots: { extra: '<span class="slot-extra">详情</span>' }
    })
    expect(withExtra.find('.slot-extra').exists()).toBe(true)
  })
})
