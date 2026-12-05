<template>
  <div class="stat-card" :class="'tone-' + tone">
    <div class="ico"><el-icon><component :is="icon" /></el-icon></div>
    <div class="body">
      <div class="label">{{ label }}</div>
      <div class="value">
        <span class="num">{{ value }}</span>
        <span v-if="unit" class="unit">{{ unit }}</span>
      </div>
      <div v-if="sub" class="sub">{{ sub }}</div>
    </div>
    <div v-if="$slots.extra" class="extra"><slot name="extra" /></div>
  </div>
</template>

<script>
export default {
  name: 'StatCard',
  props: {
    label: { type: String, default: '' },
    value: { type: [String, Number], default: '' },
    unit: { type: String, default: '' },
    sub: { type: String, default: '' },
    icon: { type: String, default: 'el-icon-data-line' },
    tone: { type: String, default: 'primary' }
  }
}
</script>

<style scoped>
.stat-card {
  position: relative;
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 16px 18px;
  background: var(--c2-panel);
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius);
  overflow: hidden;
  transition: border-color 0.2s ease, transform 0.2s ease;
}
.stat-card::after {
  content: '';
  position: absolute;
  right: -28px;
  top: -28px;
  width: 96px;
  height: 96px;
  border-radius: 50%;
  background: currentColor;
  opacity: 0.05;
}
.stat-card:hover {
  border-color: var(--c2-border-strong);
  transform: translateY(-1px);
}
.ico {
  width: 42px;
  height: 42px;
  border-radius: 10px;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 20px;
  flex: none;
  background: var(--c2-primary-a);
  color: var(--c2-primary);
}
.body {
  min-width: 0;
  flex: 1;
}
.label {
  font-size: 12px;
  color: var(--c2-text-3);
  letter-spacing: 0.3px;
}
.value {
  display: flex;
  align-items: baseline;
  gap: 4px;
  margin-top: 3px;
}
.num {
  font-size: 25px;
  font-weight: 700;
  color: var(--c2-text);
  font-family: var(--c2-mono);
  line-height: 1.1;
}
.unit {
  font-size: 12px;
  color: var(--c2-text-3);
}
.sub {
  font-size: 11.5px;
  color: var(--c2-text-3);
  margin-top: 5px;
}
.extra {
  position: relative;
  z-index: 1;
}

.tone-info .ico {
  background: var(--c2-info-a);
  color: var(--c2-info);
}
.tone-warn .ico {
  background: var(--c2-warn-a);
  color: var(--c2-warn);
}
.tone-danger .ico {
  background: var(--c2-danger-a);
  color: var(--c2-danger);
}
.tone-purple .ico {
  background: var(--c2-purple-a);
  color: var(--c2-purple);
}

@media (max-width: 640px) {
  .stat-card {
    padding: 13px 14px;
    gap: 12px;
  }
  .ico {
    width: 38px;
    height: 38px;
    border-radius: 9px;
    font-size: 18px;
  }
  .num {
    font-size: 22px;
  }
  .sub {
    line-height: 1.5;
  }
}
</style>
