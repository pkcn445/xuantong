<template>
  <div class="builder-form">
    <el-form label-position="top" size="small">
      <el-row :gutter="18">
        <el-col :span="12">
          <el-form-item>
            <template #label>
              <span class="flabel"><el-icon><Monitor /></el-icon>目标系统</span>
            </template>
            <el-select :model-value="form.os" style="width: 100%" :disabled="disabled" @update:model-value="onOS">
              <el-option
                v-for="opt in menu.targetOs.options"
                :key="opt.value"
                :label="opt.label"
                :value="opt.value"
                :disabled="!opt.enabled"
              />
            </el-select>
            <div class="hint">{{ menu.targetOs.help }}</div>
            <div v-for="reason in osReasons" :key="reason" class="hint disabled-hint">{{ reason }}</div>
          </el-form-item>
        </el-col>
        <el-col :span="12">
          <el-form-item>
            <template #label>
              <span class="flabel"><el-icon><Cpu /></el-icon>系统架构</span>
            </template>
            <el-select :model-value="form.arch" style="width: 100%" :disabled="disabled" @update:model-value="onArch">
              <el-option
                v-for="opt in menu.targetArch.options"
                :key="opt.value"
                :label="opt.label"
                :value="opt.value"
                :disabled="!opt.enabled"
              />
            </el-select>
            <div class="hint">{{ menu.targetArch.help }}</div>
            <div v-for="reason in archReasons" :key="reason" class="hint disabled-hint">{{ reason }}</div>
          </el-form-item>
        </el-col>
      </el-row>

      <el-form-item class="sec">
        <template #label>
          <span class="flabel"><el-icon><Setting /></el-icon>编译选项</span>
        </template>
        <el-checkbox-group
          :model-value="form.compileOptions"
          :disabled="disabled"
          @update:model-value="onCompileOptions"
        >
          <span
            v-for="opt in plainOptions"
            :key="opt.value"
            class="opt-wrap"
            :title="opt.enabled ? opt.help : opt.disabledReason"
          >
            <el-checkbox :value="opt.value" :disabled="disabled || !opt.enabled">{{ opt.label }}</el-checkbox>
          </span>
        </el-checkbox-group>
        <!-- 互斥单选组：同一组内至多选一项（如「文件传输走 HTTP 还是 WebSocket」）。 -->
        <div v-for="group in exclusiveGroups" :key="group.name" class="opt-group">
          <span class="opt-group-label">{{ group.label }}</span>
          <el-radio-group
            :model-value="group.selected"
            :disabled="disabled"
            @update:model-value="(value) => onExclusiveChange(group, value)"
          >
            <el-radio
              v-for="opt in group.options"
              :key="opt.value"
              :value="opt.value"
              :disabled="disabled || !opt.enabled"
            >
              {{ opt.label }}
            </el-radio>
          </el-radio-group>
          <div class="hint">{{ group.help }}</div>
        </div>
        <div class="hint">{{ menu.compileOptions.help }}</div>
        <div v-for="reason in compileReasons" :key="reason" class="hint disabled-hint">{{ reason }}</div>
      </el-form-item>

      <el-form-item class="sec">
        <template #label>
          <span class="flabel">
            <el-icon><MagicStick /></el-icon>载荷类型
            <span class="flabel-note">先选类型，再生成</span>
          </span>
        </template>
        <div class="payload-grid" :class="'payload-cols-' + payloadCols" role="radiogroup" aria-label="载荷类型">
          <button
            v-for="opt in menu.payloadGeneration.options"
            :key="opt.value"
            type="button"
            class="payload-card"
            :class="{
              'is-selected': selected === opt.value,
              'is-disabled': !payloadUsable(opt),
              'is-generating': generating && selected === opt.value
            }"
            :disabled="disabled || generating || !payloadUsable(opt)"
            :aria-pressed="selected === opt.value"
            @click="$emit('select', opt.value)"
          >
            <span class="pc-head">
              <span class="pc-icon"><el-icon><component :is="payloadIcon(opt)" /></el-icon></span>
              <span class="pc-title">{{ opt.label }}</span>
              <el-tag v-if="opt.defaultSelected" size="small" type="success" effect="plain" class="pc-rec">推荐</el-tag>
              <span class="pc-check" aria-hidden="true">
                <el-icon v-if="selected === opt.value"><Check /></el-icon>
              </span>
            </span>
            <span class="pc-desc">{{ opt.help || opt.disabledReason || '—' }}</span>
            <span v-if="!payloadUsable(opt)" class="pc-reason">
              <el-icon><WarningFilled /></el-icon>{{ payloadHint(opt) }}
            </span>
            <span v-else-if="generating && selected === opt.value" class="pc-reason is-running">
              <el-icon class="is-loading"><Loading /></el-icon>正在编译…
            </span>
          </button>
        </div>
        <div class="hint payload-help">{{ menu.payloadGeneration.help }}</div>
        <div v-if="menu.payloadGeneration.disabledReason" class="hint disabled-hint">
          {{ menu.payloadGeneration.disabledReason }}
        </div>
      </el-form-item>

      <div class="sec special-sec">
        <button
          type="button"
          class="special-head"
          :aria-expanded="specialOpen"
          @click="specialOpen = !specialOpen"
        >
          <span class="flabel"><el-icon><Edit /></el-icon>特殊参数</span>
          <span class="flabel-note">{{ specialNote }}</span>
          <span class="special-toggle">
            {{ specialOpen ? '收起' : '展开' }}
            <el-icon class="special-arrow" :class="{ 'is-open': specialOpen }"><ArrowDown /></el-icon>
          </span>
        </button>
        <div v-show="specialOpen" class="special-body">
          <el-input
            type="textarea"
            :rows="3"
            :model-value="form.specialParams"
            :disabled="disabled || !menu.specialParams.enabled"
            :placeholder="menu.specialParams.placeholder || '当前监听器无特殊参数'"
            :maxlength="menu.specialParams.maxLength || undefined"
            :show-word-limit="menu.specialParams.maxLength > 0"
            @update:model-value="onSpecialParams"
          />
          <div class="hint">{{ menu.specialParams.help }}</div>
          <div v-if="!menu.specialParams.enabled" class="hint disabled-hint">
            {{ menu.specialParams.disabledReason }}
          </div>
        </div>
      </div>
    </el-form>
  </div>
</template>

<script>
import { sectionDisabledReasons, payloadUsable as isPayloadUsable } from '@/utils/builderMenu'

export default {
  name: 'BuilderMenuForm',
  props: {
    menu: { type: Object, required: true },
    form: { type: Object, required: true },
    // selected：当前选中的载荷类型（由父级持有，生成按钮在面板底部操作条里）。
    selected: { type: String, default: '' },
    // canDanger：是否具备「生成敏感载荷」的危险操作档权限。
    // 菜单项的 adminOnly 标记由后端按 implant:danger 判定，前端同口径。
    canDanger: { type: Boolean, default: false },
    generating: { type: Boolean, default: false },
    disabled: { type: Boolean, default: false }
  },
  data() {
    return {
      // 特殊参数属于「选填/高级」，默认收起，避免把主表单撑长
      specialOpen: false
    }
  },
  computed: {
    specialNote() {
      if (!this.menu.specialParams.enabled) return '当前监听器不支持'
      return this.form.specialParams ? '已填写' : '选填'
    },
    osReasons() {
      return sectionDisabledReasons(this.menu.targetOs)
    },
    archReasons() {
      return sectionDisabledReasons(this.menu.targetArch)
    },
    compileReasons() {
      return sectionDisabledReasons(this.menu.compileOptions)
    },
    /**
     * 不属于互斥组的编译选项：仍是复选框。
     */
    plainOptions() {
      const options = (this.menu.compileOptions && this.menu.compileOptions.options) || []
      return options.filter((opt) => !opt.exclusiveGroup)
    },
    /**
     * 互斥单选组：按组聚合，组内当前选中项只有一个。
     */
    exclusiveGroups() {
      const options = (this.menu.compileOptions && this.menu.compileOptions.options) || []
      const groups = new Map()
      options.forEach((opt) => {
        if (!opt.exclusiveGroup) return
        if (!groups.has(opt.exclusiveGroup)) {
          groups.set(opt.exclusiveGroup, { name: opt.exclusiveGroup, label: '', options: [], selected: '' })
        }
        const group = groups.get(opt.exclusiveGroup)
        group.options.push(opt)
        if (!group.label) group.label = group.options.length === 1 ? opt.label : ''
      })
      const selected = new Set(this.form.compileOptions || [])
      groups.forEach((group) => {
        const hit = group.options.find((opt) => selected.has(opt.value))
        group.selected = hit ? hit.value : ''
      })
      return Array.from(groups.values())
    },
    /**
     * 载荷卡片的列数：按选项个数取能整除的列数，避免出现「最后一格空一半」的孤行。
     * 两个/四个载荷排 2 列，三个排 3 列，单个独占整行。
     */
    payloadCols() {
      const n = (this.menu.payloadGeneration.options || []).length
      if (n <= 2) return Math.max(n, 1)
      for (const c of [3, 2]) {
        if (n % c === 0) return c
      }
      return 2
    }
  },
  methods: {
    onOS(value) {
      this.$emit('update:os', value)
      this.$emit('os-change', value)
    },
    onArch(value) {
      this.$emit('update:arch', value)
      this.$emit('arch-change', value)
    },
    onCompileOptions(value) {
      this.$emit('update:compileOptions', value)
    },
    /**
     * 互斥组切换：同组其它项自动取消，普通复选项保持不变。
     */
    onExclusiveChange(group, value) {
      const groupValues = group.options.map((opt) => opt.value)
      const kept = (this.form.compileOptions || []).filter((item) => !groupValues.includes(item))
      this.$emit('update:compileOptions', value ? kept.concat([value]) : kept)
    },
    onSpecialParams(value) {
      this.$emit('update:specialParams', value)
    },
    payloadUsable(opt) {
      return isPayloadUsable(opt, this.canDanger)
    },
    payloadHint(opt) {
      if (!opt.enabled) return opt.disabledReason || '当前不可用'
      if (opt.adminOnly && !this.canDanger) return '需要危险操作权限'
      return opt.help
    },
    /**
     * 载荷卡片图标：按载荷 value / label 归类，未知类型回落到魔法棒。
     * 图标已在 icons.js 全局注册，字符串即可解析。
     */
    payloadIcon(opt) {
      const value = String((opt && opt.value) || '').toLowerCase()
      const label = String((opt && opt.label) || '').toLowerCase()
      if (value.includes('shellcode') || label.includes('shellcode')) return 'DocumentCopy'
      if (value.includes('stager') || label.includes('stager')) return 'Link'
      if (value.includes('perl') || label.includes('perl')) return 'Promotion'
      if (value.includes('exe') || value.includes('trojan') || label.includes('后门')) return 'Monitor'
      return 'MagicStick'
    }
  }
}
</script>

<style scoped>
.builder-form .opt-wrap {
  display: inline-block;
  margin-right: 14px;
}
.builder-form .opt-wrap :deep(.el-checkbox) {
  margin-right: 0;
}
/* 互斥单选组：独立成行，组标题说明这组在选什么 */
.builder-form .opt-group {
  margin-top: 8px;
}
.builder-form .opt-group-label {
  display: inline-block;
  margin-right: 10px;
  font-size: 12px;
  color: var(--c2-text-2);
}
.builder-form .opt-group :deep(.el-radio) {
  margin-right: 14px;
}
/* 五个参数段之间加分隔线，表单读起来更像「分段设置」 */
.builder-form .sec {
  padding-top: 14px;
  border-top: 1px dashed var(--c2-border);
}
/* 分节标题：图标 + 标题 + 可选说明，弱化「普通表单字段」的观感 */
.flabel {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--c2-text-2);
}
.flabel .el-icon {
  font-size: 14px;
  color: var(--c2-primary);
}
.flabel-note {
  margin-left: 8px;
  font-size: 11px;
  font-weight: 400;
  color: var(--c2-text-3);
}
/* 载荷类型卡片：整张卡片都是选择目标，选中态高亮；生成动作统一收在底部操作条 */
.payload-grid {
  display: grid;
  gap: 10px;
  width: 100%;
}
.payload-cols-1 {
  grid-template-columns: minmax(0, 1fr);
}
.payload-cols-2 {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}
.payload-cols-3 {
  grid-template-columns: repeat(3, minmax(0, 1fr));
}
.payload-card {
  appearance: none;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 8px;
  width: 100%;
  padding: 12px 13px;
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius);
  background: var(--c2-panel-2);
  color: var(--c2-text-2);
  font: inherit;
  text-align: left;
  cursor: pointer;
  transition: border-color 0.15s ease, background 0.15s ease;
}
.payload-card:hover:not(:disabled) {
  border-color: var(--c2-primary-b);
  background: var(--c2-panel-3);
}
.payload-card.is-selected {
  border-color: var(--c2-primary);
  background: linear-gradient(135deg, var(--c2-primary-a), rgba(18, 216, 154, 0.02) 72%);
  box-shadow: inset 0 0 0 1px var(--c2-primary-b);
}
.payload-card:disabled {
  cursor: not-allowed;
  opacity: 0.66;
}
.payload-card.is-disabled {
  border-style: dashed;
}
.payload-card.is-generating {
  border-color: var(--c2-primary-b);
}
.pc-head {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
}
.pc-icon {
  width: 26px;
  height: 26px;
  border-radius: 7px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex: none;
  background: var(--c2-panel-3);
  color: var(--c2-text-3);
  font-size: 15px;
}
.payload-card.is-selected .pc-icon {
  background: var(--c2-primary-a);
  color: var(--c2-primary);
}
.pc-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--c2-text);
}
.pc-rec {
  flex: none;
}
.pc-check {
  margin-left: auto;
  width: 18px;
  height: 18px;
  border-radius: 50%;
  border: 1px solid var(--c2-border-strong);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex: none;
  color: #06110d;
  font-size: 12px;
}
.payload-card.is-selected .pc-check {
  background: var(--c2-primary);
  border-color: var(--c2-primary);
}
.pc-desc {
  font-size: 11.5px;
  color: var(--c2-text-3);
  line-height: 1.55;
}
.pc-reason {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  color: var(--c2-warn);
  line-height: 1.4;
}
.pc-reason.is-running {
  color: var(--c2-primary);
}
.payload-help {
  margin-top: 10px;
}
.hint {
  font-size: 11.5px;
  color: var(--c2-text-3);
  margin-top: 5px;
  line-height: 1.5;
}
.disabled-hint {
  color: var(--c2-warn);
}
/* 特殊参数：选填高级项，默认收起；展开后是普通文本域 */
.special-sec {
  padding-top: 14px;
  border-top: 1px dashed var(--c2-border);
}
.special-head {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 0;
  border: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  text-align: left;
  cursor: pointer;
}
.special-head:hover .special-toggle {
  color: var(--c2-primary);
}
.special-toggle {
  margin-left: auto;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 11.5px;
  color: var(--c2-text-3);
}
.special-arrow {
  transition: transform 0.15s ease;
}
.special-arrow.is-open {
  transform: rotate(180deg);
}
.special-body {
  padding-top: 8px;
}
@media (max-width: 720px) {
  .payload-cols-2,
  .payload-cols-3 {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
