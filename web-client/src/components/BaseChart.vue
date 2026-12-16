<template>
  <div ref="el" class="base-chart" :style="fill ? { height: '100%' } : { height: height }" />
</template>

<script>
import * as echarts from 'echarts'

export default {
  name: 'BaseChart',
  props: {
    option: { type: Object, default: () => ({}) },
    height: { type: String, default: '260px' },
    /**
     * 填充模式：图表铺满父容器。
     * 父容器需是定位上下文且有确定高度（仪表盘用 flex:1 + 绝对定位实现），
     * 这样图表可以随面板高度变化而拉伸，不必写死像素高度。
     */
    fill: { type: Boolean, default: false }
  },
  data() {
    return { chart: null, resizeTimer: null, observer: null, lastSize: { w: 0, h: 0 } }
  },
  watch: {
    option: {
      deep: true,
      handler() {
        this.render()
      }
    },
    // 侧栏折叠/展开与断点切换会改变主区域宽度，等 CSS 过渡结束后重建图表。
    '$store.state.collapsed'() {
      this.scheduleRebuild()
    },
    '$store.state.mobile'() {
      this.scheduleRebuild()
    }
  },
  mounted() {
    this.createChart()
    window.addEventListener('resize', this.scheduleRebuild)
    // 容器自身尺寸变化也要重建：fill 模式的图表高度由父容器弹性决定，
    // 首屏时异步数据还没回来、面板较矮，等数据到达把面板撑高后画布会停在
    // 初始尺寸，下方留一片空白（只监听 window resize 抓不到这种情况）。
    this.observeContainer()
  },
  beforeUnmount() {
    if (this.resizeTimer) clearTimeout(this.resizeTimer)
    window.removeEventListener('resize', this.scheduleRebuild)
    if (this.observer) {
      this.observer.disconnect()
      this.observer = null
    }
    if (this.chart) this.chart.dispose()
  },
  methods: {
    createChart() {
      this.chart = echarts.init(this.$refs.el)
      this.lastSize = this.containerSize()
      // 点击事件透出给使用方（关系图要按节点跳转）。
      this.chart.on('click', (params) => {
        this.$emit('node-click', params)
      })
      this.render()
    },
    containerSize() {
      const el = this.$refs.el
      if (!el) return { w: 0, h: 0 }
      return { w: Math.round(el.clientWidth), h: Math.round(el.clientHeight) }
    },
    observeContainer() {
      if (typeof ResizeObserver === 'undefined' || !this.$refs.el) return
      this.observer = new ResizeObserver(() => {
        const size = this.containerSize()
        // 忽略亚像素抖动，避免自己触发的重排把重建打成死循环。
        if (Math.abs(size.w - this.lastSize.w) < 1 && Math.abs(size.h - this.lastSize.h) < 1) return
        this.lastSize = size
        this.scheduleRebuild()
      })
      this.observer.observe(this.$refs.el)
    },
    render() {
      if (this.chart && this.option) this.chart.setOption(this.option, true)
    },
    /**
     * 尺寸变化时重建实例，而不是调用 chart.resize()。
     *
     * ECharts 5.6 在「首帧动画/数据更新尚未落定」时被 resize，会让数据系列
     * 拿不到 coordinateSystem（LineView.render 读 coordinateSystem.type 抛错）。
     * 重建实例的代价是一次 setOption，管理面图表完全可以接受。
     */
    scheduleRebuild() {
      if (this.resizeTimer) clearTimeout(this.resizeTimer)
      this.resizeTimer = setTimeout(() => {
        this.resizeTimer = null
        if (!this.$refs.el) return
        if (this.chart) this.chart.dispose()
        this.createChart()
      }, 180)
    }
  }
}
</script>

<style scoped>
.base-chart {
  width: 100%;
}
</style>
