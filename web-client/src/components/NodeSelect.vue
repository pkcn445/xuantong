<template>
  <el-select
    :model-value="modelValue"
    :placeholder="placeholder"
    :disabled="disabled"
    :clearable="clearable"
    filterable
    class="node-select"
    style="width: 100%"
    @update:model-value="$emit('update:modelValue', $event)"
    @change="$emit('change', $event)"
  >
    <el-option
      v-for="w in list"
      :key="w.key || w.id"
      :label="w.name + (w.online ? '' : '（离线）')"
      :value="w.id"
      :disabled="!w.online"
    >
      <div class="opt">
        <span class="dot" :class="w.status" />
        <span class="name">{{ w.name }}</span>
        <span class="ip mono">{{ w.ip }}:{{ w.port }}</span>
        <el-tag size="small" :type="meta(w.kind).color">{{ meta(w.kind).short }}</el-tag>
        <el-tag
          v-for="f in featureTagsOf(w)"
          :key="f.key"
          size="small"
          type="warning"
          class="feat"
          :title="f.title"
        >{{ f.label }}</el-tag>
      </div>
    </el-option>
    <el-option v-if="!list.length" disabled value="" :label="emptyText" />
  </el-select>
</template>

<script>
import { WORKER_TYPE } from '@/utils/format'

export default {
  name: 'NodeSelect',
  props: {
    modelValue: { type: String, default: '' },
    // 按台账类型过滤：listener | pty | file | nc | proxy
    kind: { type: String, default: '' },
    placeholder: { type: String, default: '请选择节点' },
    disabled: { type: Boolean, default: false },
    clearable: { type: Boolean, default: false },
    emptyText: { type: String, default: '暂无可用节点' },
    // features: 需要在选项里标出的节点自述特征，形如
    // { builder_v1: { label: '编译', title: '...' } }。
    // 未在字典里的特征不显示；节点未声明任何特征时行为与原来一致。
    features: { type: Object, default: () => ({}) }
  },
  emits: ['update:modelValue', 'change'],
  computed: {
    list() {
      const all = this.$store.state.workers
      return this.kind ? all.filter((w) => w.kind === this.kind) : all
    }
  },
  methods: {
    meta(t) {
      return WORKER_TYPE[t] || { label: t, short: t, color: 'info' }
    },
    /** 把节点自述的特征翻译成要显示的徽标；未声明的特征不显示。 */
    featureTagsOf(w) {
      const dict = this.features || {}
      const declared = w.features || []
      return declared
        .filter((k) => dict[k])
        .map((k) => ({ key: k, label: dict[k].label, title: dict[k].title || '' }))
    }
  }
}
</script>

<style scoped>
.opt {
  display: flex;
  align-items: center;
  gap: 9px;
}
.dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex: none;
  background: var(--c2-text-4);
}
.dot.online {
  background: var(--c2-primary);
  box-shadow: 0 0 0 2px var(--c2-primary-a);
}
.dot.offline {
  background: var(--c2-text-4);
}
.name {
  font-size: 13px;
}
.ip {
  font-size: 11.5px;
  color: var(--c2-text-3);
  margin-left: auto;
}
.feat {
  flex: none;
}
</style>
