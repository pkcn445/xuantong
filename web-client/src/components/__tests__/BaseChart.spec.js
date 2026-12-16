import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount } from '@vue/test-utils'

const { chartMock, initMock } = vi.hoisted(() => {
  const chartMock = {
    setOption: vi.fn(),
    resize: vi.fn(),
    dispose: vi.fn(),
    on: vi.fn()
  }
  return { chartMock, initMock: vi.fn(() => chartMock) }
})

vi.mock('echarts', () => ({ init: initMock }))

const BaseChart = (await import('../BaseChart.vue')).default

describe('BaseChart', () => {
  beforeEach(() => {
    initMock.mockClear()
    chartMock.setOption.mockClear()
    chartMock.resize.mockClear()
    chartMock.dispose.mockClear()
    chartMock.on.mockClear()
  })

  it('挂载时初始化 ECharts 并写入 option', () => {
    const option = { series: [{ type: 'line', data: [1, 2] }] }
    const wrapper = mount(BaseChart, { props: { option, height: '200px' } })
    expect(initMock).toHaveBeenCalledTimes(1)
    expect(chartMock.setOption).toHaveBeenCalledWith(option, true)
    expect(wrapper.attributes('style')).toContain('height: 200px')
  })

  it('option 变化时重新 setOption', async () => {
    const wrapper = mount(BaseChart, { props: { option: { series: [{ type: 'line', data: [1] }] } } })
    await wrapper.setProps({ option: { series: [{ type: 'line', data: [1, 2] }] } })
    expect(chartMock.setOption).toHaveBeenCalledTimes(2)
  })

  it('卸载时释放图表实例', () => {
    const wrapper = mount(BaseChart, { props: { option: { series: [] } } })
    wrapper.unmount()
    expect(chartMock.dispose).toHaveBeenCalledTimes(1)
  })

  it('窗口尺寸变化时重建实例而不是调用 resize', () => {
    vi.useFakeTimers()
    const wrapper = mount(BaseChart, { props: { option: { series: [] } } })
    window.dispatchEvent(new Event('resize'))
    vi.advanceTimersByTime(300)
    expect(chartMock.resize).not.toHaveBeenCalled()
    expect(chartMock.dispose).toHaveBeenCalledTimes(1)
    expect(initMock).toHaveBeenCalledTimes(2)
    expect(chartMock.setOption).toHaveBeenCalledTimes(2)
    vi.useRealTimers()
    wrapper.unmount()
  })

  // fill 模式的图表高度由父容器弹性决定：首屏数据未到时容器较矮，数据到达后
  // 容器变高，画布必须跟着长高，否则下方留白（只监听 window resize 抓不到）。
  it('容器自身尺寸变化时重建实例，尺寸不变则不重建', () => {
    vi.useFakeTimers()
    const observers = []
    const original = globalThis.ResizeObserver
    globalThis.ResizeObserver = class {
      constructor(cb) {
        this.cb = cb
        observers.push(this)
      }
      observe() {}
      unobserve() {}
      disconnect() {}
    }

    const wrapper = mount(BaseChart, { props: { option: { series: [] }, fill: true } })
    const el = wrapper.element
    expect(observers.length).toBe(1)

    // 容器被内容撑高（高度 0 -> 300）：触发重建。
    let h = 0
    Object.defineProperty(el, 'clientHeight', { configurable: true, get: () => h })
    Object.defineProperty(el, 'clientWidth', { configurable: true, get: () => 800 })
    expect(chartMock.dispose).not.toHaveBeenCalled()
    h = 300
    observers[0].cb()
    vi.advanceTimersByTime(300)
    expect(chartMock.dispose).toHaveBeenCalledTimes(1)
    expect(initMock).toHaveBeenCalledTimes(2)

    // 尺寸没变（亚像素抖动）：不应再重建，避免自己触发自己形成死循环。
    observers[0].cb()
    vi.advanceTimersByTime(300)
    expect(chartMock.dispose).toHaveBeenCalledTimes(1)

    wrapper.unmount()
    globalThis.ResizeObserver = original
    vi.useRealTimers()
  })
})
