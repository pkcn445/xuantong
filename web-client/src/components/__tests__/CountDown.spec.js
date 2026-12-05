import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount } from '@vue/test-utils'
import CountDown from '../CountDown.vue'

describe('CountDown', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('按秒递减并展示时钟文本', async () => {
    const wrapper = mount(CountDown, { props: { seconds: 3 } })
    expect(wrapper.text()).toContain('00:03')
    vi.advanceTimersByTime(1000)
    await wrapper.vm.$nextTick()
    expect(wrapper.text()).toContain('00:02')
    vi.advanceTimersByTime(1000)
    await wrapper.vm.$nextTick()
    expect(wrapper.text()).toContain('00:01')
  })

  it('归零时重新开始并触发 expire', async () => {
    const wrapper = mount(CountDown, { props: { seconds: 2 } })
    vi.advanceTimersByTime(2000)
    await wrapper.vm.$nextTick()
    expect(wrapper.emitted('expire')).toHaveLength(1)
    expect(wrapper.text()).toContain('00:02')
  })

  it('离线时冻结倒计时并显示 off 状态', async () => {
    const wrapper = mount(CountDown, { props: { seconds: 10, running: false } })
    vi.advanceTimersByTime(3000)
    await wrapper.vm.$nextTick()
    expect(wrapper.text()).toContain('00:10')
    expect(wrapper.classes()).toContain('off')
  })

  it('seconds 变化时重置剩余时间', async () => {
    const wrapper = mount(CountDown, { props: { seconds: 10 } })
    await wrapper.setProps({ seconds: 5 })
    expect(wrapper.text()).toContain('00:05')
  })
})
