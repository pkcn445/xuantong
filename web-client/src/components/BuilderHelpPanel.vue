<template>
  <div class="builder-help">
    <div v-for="section in sections" :key="section.key" class="help-section">
      <div class="help-title">{{ section.title }}</div>
      <div class="help-text">{{ section.help || '暂无说明' }}</div>
      <div v-if="!section.enabled && section.disabledReason" class="help-disabled">
        不可用：{{ section.disabledReason }}
      </div>
      <div v-for="opt in section.options" :key="opt.value" class="help-option">
        <div class="help-option-label">
          <span>{{ opt.label }}</span>
          <el-tag v-if="opt.adminOnly" size="small" type="warning">仅管理员</el-tag>
          <el-tag v-if="!opt.enabled" size="small" type="info">不可用</el-tag>
        </div>
        <div class="help-option-text">{{ opt.help }}</div>
        <div v-if="!opt.enabled && opt.disabledReason" class="help-option-disabled">
          {{ opt.disabledReason }}
        </div>
      </div>
    </div>
    <div v-if="!sections.length" class="help-empty">选择监听器后显示参数说明</div>
  </div>
</template>

<script>
import { helpSections } from '@/utils/builderMenu'

export default {
  name: 'BuilderHelpPanel',
  props: {
    menu: { type: Object, default: null }
  },
  computed: {
    sections() {
      return helpSections(this.menu)
    }
  }
}
</script>

<style scoped>
.builder-help {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding-right: 4px;
  /* 滚动阴影：内容超出时上下浮出阴影，滚到头/尾自动消失，提示还有内容 */
  background:
    linear-gradient(var(--c2-panel) 30%, rgba(17, 24, 35, 0)) top / 100% 22px no-repeat local,
    linear-gradient(rgba(17, 24, 35, 0), var(--c2-panel) 70%) bottom / 100% 22px no-repeat local,
    radial-gradient(farthest-side at 50% 0, rgba(0, 0, 0, 0.45), rgba(0, 0, 0, 0)) top / 100% 10px no-repeat scroll,
    radial-gradient(farthest-side at 50% 100%, rgba(0, 0, 0, 0.45), rgba(0, 0, 0, 0)) bottom / 100% 10px no-repeat scroll;
}
.help-section {
  padding: 0 0 12px;
  margin-bottom: 12px;
  border-bottom: 1px dashed var(--c2-border);
}
.help-section:last-child {
  border-bottom: none;
  margin-bottom: 0;
}
.help-title {
  font-size: 12.5px;
  color: var(--c2-text);
  font-weight: 600;
  margin-bottom: 5px;
}
.help-text {
  font-size: 11.5px;
  color: var(--c2-text-3);
  line-height: 1.6;
}
.help-disabled {
  margin-top: 5px;
  font-size: 11.5px;
  color: var(--c2-warn);
  line-height: 1.6;
}
.help-option {
  padding: 7px 0 0 8px;
  border-left: 1px solid var(--c2-border);
  margin-top: 7px;
}
.help-option-label {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  color: var(--c2-text-2);
}
.help-option-text {
  margin-top: 3px;
  font-size: 11.5px;
  color: var(--c2-text-3);
  line-height: 1.55;
}
.help-option-disabled {
  margin-top: 3px;
  font-size: 11.5px;
  color: var(--c2-warn);
  line-height: 1.55;
}
.help-empty {
  font-size: 12px;
  color: var(--c2-text-3);
  padding: 12px 0;
}
@media (max-width: 1100px) {
  /* 侧栏整宽堆叠：说明面板回到「最多 560px + 内部滚动」，避免整页被说明文字撑得过长 */
  .builder-help {
    flex: none;
    max-height: 560px;
  }
}

@media (max-width: 992px) {
  /* 手机上不再内部滚动，整段展开 */
  .builder-help {
    max-height: none;
    overflow: visible;
    background: none;
  }
}
</style>
