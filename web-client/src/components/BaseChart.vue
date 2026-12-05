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
    return { chart: null, resizeTimer: null }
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
  },
  beforeUnmount() {
    if (this.resizeTimer) clearTimeout(this.resizeTimer)
    window.removeEventListener('resize', this.scheduleRebuild)
    if (this.chart) this.chart.dispose()
  },
  methods: {
    createChart() {
      this.chart = echarts.init(this.$refs.el)
      // 点击事件透出给使用方（关系图要按节点跳转）。
      this.chart.on('click', (params) => {
        this.$emit('node-click', params)
      })
      this.render()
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
