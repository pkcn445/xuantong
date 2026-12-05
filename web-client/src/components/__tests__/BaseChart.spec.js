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
})
