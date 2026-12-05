<template>
  <span class="cd" :class="[level, { off: !running }]">
    <el-icon><Timer /></el-icon>
    <span class="txt mono">{{ text }}</span>
    <span v-if="bar" class="bar"><span class="fill" :style="{ width: pct + '%' }" /></span>
  </span>
</template>

<script>
import { toClock } from '@/utils/format'

export default {
  name: 'CountDown',
  props: {
    // 睡眠间隔（秒）
    seconds: { type: Number, default: 300 },
    // 主机是否在线；离线时倒计时冻结
    running: { type: Boolean, default: true },
    bar: { type: Boolean, default: true }
  },
  data() {
    return { left: Math.max(0, this.seconds), timer: null }
  },
  computed: {
    text() {
      return toClock(this.left)
    },
    pct() {
      const total = Math.max(1, this.seconds)
      return Math.max(0, Math.min(100, (this.left / total) * 100))
    },
    level() {
      if (!this.running) return 'off'
      if (this.left <= 30) return 'danger'
      if (this.left <= 90) return 'warn'
      return 'ok'
    }
  },
  watch: {
    seconds(v) {
      this.left = Math.max(0, v)
    }
  },
  mounted() {
    this.timer = setInterval(() => this.tick(), 1000)
  },
  beforeUnmount() {
    clearInterval(this.timer)
  },
  methods: {
    tick() {
      if (!this.running) return
      this.left -= 1
      if (this.left <= 0) {
        this.left = this.seconds
        this.$emit('expire')
      }
    }
  }
}
</script>

<style scoped>
.cd {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
}
.cd .txt {
  font-weight: 600;
  letter-spacing: 0.4px;
}
.cd .bar {
  display: inline-block;
  width: 52px;
  height: 4px;
  border-radius: 3px;
  background: #0d141d;
  overflow: hidden;
  vertical-align: middle;
}
.cd .fill {
  display: block;
  height: 100%;
  border-radius: 3px;
  background: currentColor;
  transition: width 1s linear;
}
.cd.ok {
  color: var(--c2-primary);
}
.cd.warn {
  color: var(--c2-warn);
}
.cd.danger {
  color: var(--c2-danger);
}
.cd.off {
  color: var(--c2-text-4);
}
</style>
