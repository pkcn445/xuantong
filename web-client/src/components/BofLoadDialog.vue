<template>
  <el-dialog
    title="加载插件"
    v-model="visible"
    width="min(960px, 94vw)"
    append-to-body
    @open="onOpen"
  >
    <el-alert
      v-if="!isLinux"
      title="BOF 需要新版 Windows x64 后门；旧后门会返回不支持。参数按插件清单打包。"
      type="info"
      :closable="false"
      show-icon
      style="margin-bottom: 12px"
    />
    <el-alert
      v-else
      title="Linux 插件由新版后门读入内存经 memfd 执行，不在目标机落盘；插件需为 ELF，参数以字符串传入。"
      type="info"
      :closable="false"
      show-icon
      style="margin-bottom: 12px"
    />

    <div class="bar-row">
      <node-select v-model="workerId" kind="file" placeholder="选择文件管理节点（必选）" style="width: 260px" @change="onWorkerChange" />
      <el-button size="small" icon="el-icon-refresh" :disabled="!workerId" @click="load">刷新</el-button>
      <span class="text-3" style="font-size: 12px">共 {{ platformPlugins.length }} 个 {{ pluginLabel }} 插件</span>
    </div>
    <div class="text-3 hint-line">
      所选文件节点是插件对象的取件来源。下发前会校验目标平台、插件对象与参数，任一不通过不会生成任务。
    </div>

    <div v-loading="loading" class="plugin-picker">
      <aside class="category-rail">
        <button
          v-for="row in categoryRows"
          :key="row.id"
          type="button"
          class="category-item"
          :class="{ active: activeCategory === row.id }"
          :title="row.description"
          @click="selectCategory(row.id)"
        >
          <span class="category-icon" :style="{ color: row.color, background: row.color + '1f' }">
            <el-icon><component :is="row.icon" /></el-icon>
          </span>
          <span class="category-text">
            <span class="category-label">{{ row.label }}</span>
            <span class="category-en">{{ row.en || 'All Plugins' }}</span>
          </span>
          <span class="category-count" :class="{ empty: !row.count }">{{ row.count }}</span>
        </button>
      </aside>

      <section class="plugin-pane">
        <div class="pane-head">
          <el-input
            v-model="keyword"
            size="small"
            placeholder="搜索插件名 / 说明 / 作者"
            prefix-icon="el-icon-search"
            clearable
          />
          <span class="text-3 mono pane-total">{{ filteredPlugins.length }} / {{ platformPlugins.length }}</span>
        </div>

        <div class="plugin-list">
          <template v-for="group in groups" :key="group.id">
            <div class="group-head">
              <span class="group-dot" :style="{ background: group.color }" />
              <span>{{ group.label }}</span>
              <span class="group-en">{{ group.en }}</span>
              <span class="group-count">{{ group.plugins.length }}</span>
            </div>
            <button
              v-for="p in group.plugins"
              :key="p.id"
              type="button"
              class="plugin-row"
              :class="{ selected: p.id === selectedId }"
              @click="selectPlugin(p)"
            >
              <span class="plugin-main">
                <span class="plugin-title">
                  <span class="mono text-primary plugin-name">{{ p.name }}</span>
                  <el-tag size="small" effect="plain" class="type-tag">{{ p.filetype }}</el-tag>
                  <span v-if="p.version" class="text-3 plugin-version">v{{ p.version }}</span>
                </span>
                <span class="plugin-desc">{{ p.descript || '暂无说明' }}</span>
                <span class="plugin-meta">
                  <span>{{ p.author || '未知作者' }}</span>
                  <span v-if="!isLinux">{{ p.arch || '-' }} · {{ p.entry || '-' }} · {{ p.argCount }} 参数</span>
                  <span v-else>{{ p.executor || '默认执行' }} · {{ p.arch || '架构未声明' }}</span>
                </span>
              </span>
              <span class="plugin-side">
                <span class="category-chip" :style="categoryChipStyle(p.category)">
                  {{ categoryMeta(p.category).label }}
                </span>
                <el-icon v-if="p.id === selectedId" class="selected-mark"><Check /></el-icon>
              </span>
            </button>
          </template>

          <div v-if="!loading && !filteredPlugins.length" class="empty-tip">
            <el-icon><FolderOpened /></el-icon>
            <span>{{ emptyText }}</span>
          </div>
        </div>

        <div v-if="selectedPlugin" class="selected-bar">
          <div class="selected-info">
            <span class="text-3">已选</span>
            <span class="mono text-primary">{{ selectedPlugin.name }}</span>
            <el-tag size="small" effect="plain" :style="categoryChipStyle(selectedPlugin.category)">
              {{ selectedCategory.label }}
            </el-tag>
            <span class="text-3 selected-detail">
              {{ selectedPlugin.filetype }} · {{ selectedPlugin.arch || '架构未声明' }}
              <template v-if="!isLinux"> · {{ selectedPlugin.entry || '-' }} · {{ selectedPlugin.argCount }} 参数</template>
              <template v-else> · {{ selectedPlugin.executor || '默认执行' }}</template>
            </span>
          </div>
          <el-button link size="small" @click="clearSelection">清除</el-button>
        </div>
      </section>
    </div>

    <el-form v-if="selectedPlugin" label-width="120px" size="small" class="plugin-form">
      <template v-if="!isLinux">
        <el-form-item
          v-for="arg in args"
          :key="arg.name"
          :label="arg.name"
          :required="!!arg.required"
        >
          <el-input-number
            v-if="arg.type === 'i' || arg.type === 's'"
            v-model="values[arg.name]"
            :min="arg.type === 's' ? -32768 : -2147483648"
            :max="arg.type === 's' ? 32767 : 2147483647"
            :step="1"
            controls-position="right"
            style="width: 220px"
          />
          <el-input
            v-else-if="arg.type === 'z'"
            v-model="values[arg.name]"
            :maxlength="arg.max_len || 4096"
            placeholder="NUL 结尾字符串"
            style="width: 100%"
          />
          <el-input
            v-else-if="arg.type === 'Z'"
            v-model="values[arg.name]"
            type="textarea"
            :rows="2"
            :maxlength="arg.max_len || 4096"
            placeholder="长度前缀字符串"
          />
          <div v-else-if="arg.type === 'b'">
            <el-input
              v-model="values[arg.name]"
              type="textarea"
              :rows="2"
              placeholder="十六进制，例如 9090c3"
            />
            <div class="b-row">
              <el-button size="small" icon="el-icon-folder-opened" @click="pickBinary(arg)">选择本地文件</el-button>
              <span class="text-3" style="font-size: 12px">
                {{ hexBytes(values[arg.name]) }} 字节 / 上限 {{ arg.max_len || 262144 }}
              </span>
            </div>
          </div>
          <div v-if="arg.desc" class="text-3 arg-desc">{{ arg.desc }}</div>
        </el-form-item>
        <div v-if="!args.length" class="text-3">该插件未声明参数</div>
      </template>

      <el-form-item v-else label="参数">
        <el-input
          v-model="paramText"
          type="textarea"
          :rows="2"
          placeholder="传给插件的字符串参数，可留空"
        />
        <div class="text-3 arg-desc">参数会原样作为子进程参数传入；使用 sh/bash 执行方式时由解释器解析。</div>
      </el-form-item>
    </el-form>

    <template #footer><div>
      <el-button size="small" @click="visible = false">取消</el-button>
      <el-button size="small" type="primary" :loading="submitting" :disabled="!host || !host.id || !workerId || !selectedId" @click="submit">
        校验并下发
      </el-button>
    </div></template>
  </el-dialog>
</template>

<script>
import NodeSelect from '@/components/NodeSelect.vue'
import { listPlugins, listPluginCategories, loadPlugin } from '@/api/files'
import {
  resolvePluginCategories,
  countPluginsByCategory,
  filterPluginsByCategory,
  groupPluginsByCategory,
  pluginCategoryMeta,
  normalizePluginCategory
} from '@/utils/pluginCategory'

/** 「全部」分类项：不参与后端分类，只用于聚合视图。 */
const ALL_CATEGORY = {
  id: 'all',
  label: '全部',
  en: 'All Plugins',
  description: '全部插件',
  color: '#7aa2ff',
  icon: 'FolderOpened'
}

export default {
  name: 'BofLoadDialog',
  components: { NodeSelect },
  props: {
    host: { type: Object, default: null },
    fileWorkerId: { type: String, default: '' }
  },
  data() {
    return {
      visible: false,
      loading: false,
      submitting: false,
      workerId: '',
      plugins: [],
      categories: resolvePluginCategories(),
      activeCategory: 'all',
      keyword: '',
      selectedId: '',
      values: {},
      paramText: ''
    }
  },
  computed: {
    isLinux() {
      return String((this.host && this.host.osType) || '').toLowerCase().indexOf('linux') >= 0
    },
    pluginLabel() {
      return this.isLinux ? 'ELF' : 'BOF / PE'
    },
    platformPlugins() {
      return this.plugins.filter((p) => (this.isLinux ? p.isElf : p.isBof || p.isPe))
    },
    categoryCounts() {
      return countPluginsByCategory(this.platformPlugins)
    },
    categoryRows() {
      return [
        { ...ALL_CATEGORY, count: this.platformPlugins.length },
        ...this.categories.map((c) => ({ ...c, count: this.categoryCounts[c.id] || 0 }))
      ]
    },
    filteredPlugins() {
      const k = (this.keyword || '').trim().toLowerCase()
      if (!k) return this.platformPlugins
      return this.platformPlugins.filter((p) =>
        [p.name, p.descript, p.author, p.filename, p.categoryLabel]
          .some((v) => String(v || '').toLowerCase().includes(k))
      )
    },
    groups() {
      const list = filterPluginsByCategory(this.filteredPlugins, this.activeCategory)
      if (this.activeCategory === 'all') {
        return groupPluginsByCategory(list, this.categories)
      }
      const meta = pluginCategoryMeta(this.activeCategory, this.categories)
      return list.length ? [{ ...meta, plugins: list }] : []
    },
    selectedPlugin() {
      return this.plugins.find((p) => p.id === this.selectedId) || null
    },
    selectedCategory() {
      return pluginCategoryMeta(this.selectedPlugin && this.selectedPlugin.category, this.categories)
    },
    args() {
      return this.selectedPlugin && this.selectedPlugin.manifest && Array.isArray(this.selectedPlugin.manifest.args)
        ? this.selectedPlugin.manifest.args
        : []
    },
    emptyText() {
      if (!this.workerId) return '请先选择文件管理节点'
      if (!this.platformPlugins.length) return `该文件管理节点暂无 ${this.pluginLabel} 插件`
      if (this.keyword) return '没有匹配的插件'
      if (this.activeCategory !== 'all') return '该分类暂无插件，切换到其他分类看看'
      return '暂无可加载插件'
    }
  },
  methods: {
    open() {
      this.visible = true
    },
    onOpen() {
      this.workerId = this.fileWorkerId || ''
      this.activeCategory = 'all'
      this.keyword = ''
      this.plugins = []
      this.categories = resolvePluginCategories()
      this.clearSelection()
      this.load()
    },
    onWorkerChange() {
      this.activeCategory = 'all'
      this.keyword = ''
      this.clearSelection()
      this.load()
    },
    async load() {
      if (!this.workerId) {
        this.plugins = []
        return
      }
      this.loading = true
      try {
        // 分类目录失败不阻断插件列表：resolvePluginCategories 会回落到内置目录。
        const [list, remoteCategories] = await Promise.all([
          listPlugins(this.workerId),
          listPluginCategories().catch(() => [])
        ])
        this.plugins = list
        this.categories = resolvePluginCategories(remoteCategories)
        if (this.selectedPlugin && !this.platformPlugins.some((p) => p.id === this.selectedId)) {
          this.clearSelection()
        }
      } catch (e) {
        this.plugins = []
        this.categories = resolvePluginCategories()
        this.clearSelection()
      } finally {
        this.loading = false
      }
    },
    selectCategory(id) {
      this.activeCategory = id
      if (
        this.selectedPlugin &&
        id !== 'all' &&
        normalizePluginCategory(this.selectedPlugin.category) !== id
      ) {
        this.clearSelection()
      }
    },
    selectPlugin(plugin) {
      if (!plugin) return
      this.selectedId = plugin.id
      this.onPluginChange()
    },
    clearSelection() {
      this.selectedId = ''
      this.values = {}
      this.paramText = ''
    },
    categoryMeta(id) {
      return pluginCategoryMeta(id, this.categories)
    },
    categoryChipStyle(id) {
      const meta = this.categoryMeta(id)
      return {
        color: meta.color,
        borderColor: meta.color + '66',
        background: meta.color + '14'
      }
    },
    onPluginChange() {
      const values = {}
      this.args.forEach((arg) => {
        if (arg.default !== undefined && arg.default !== null) {
          values[arg.name] = arg.default
        } else if (arg.type === 'i' || arg.type === 's') {
          values[arg.name] = undefined
        } else {
          values[arg.name] = ''
        }
      })
      this.values = values
      this.paramText = ''
    },
    byteLength(text) {
      if (!text) return 0
      if (typeof TextEncoder !== 'undefined') return new TextEncoder().encode(text).length
      return String(text).length
    },
    hexBytes(text) {
      const clean = this.cleanHex(text)
      return Math.floor(clean.length / 2)
    },
    cleanHex(text) {
      return String(text || '')
        .replace(/0x/gi, '')
        .replace(/[\s,:_-]/g, '')
    },
    pickBinary(arg) {
      const input = document.createElement('input')
      input.type = 'file'
      input.onchange = () => {
        const file = input.files && input.files[0]
        if (!file) return
        const limit = arg.max_len || 262144
        if (file.size > limit) {
          this.$message.error(`文件大小 ${file.size} 字节，超过参数 ${arg.name} 的上限 ${limit} 字节`)
          return
        }
        const reader = new FileReader()
        reader.onload = () => {
          const bytes = new Uint8Array(reader.result)
          let hex = ''
          bytes.forEach((b) => {
            hex += b.toString(16).padStart(2, '0')
          })
          this.values[arg.name] = hex
        }
        reader.readAsArrayBuffer(file)
      }
      input.click()
    },
    validate() {
      for (const arg of this.args) {
        const value = this.values[arg.name]
        const empty = value === undefined || value === null || value === ''
        if (arg.required && empty) return `参数 ${arg.name} 必填`
        if (empty) continue
        if (arg.type === 'i' || arg.type === 's') {
          if (typeof value !== 'number' || !Number.isFinite(value)) return `参数 ${arg.name} 必须是整数`
          const min = arg.type === 's' ? -32768 : -2147483648
          const max = arg.type === 's' ? 32767 : 2147483647
          if (value < min || value > max) return `参数 ${arg.name} 超出范围`
        } else if (arg.type === 'z') {
          if (String(value).indexOf('\u0000') >= 0) return `参数 ${arg.name} 不能包含 NUL`
          if (arg.max_len && this.byteLength(value) > arg.max_len) return `参数 ${arg.name} 超过长度上限`
        } else if (arg.type === 'Z') {
          if (arg.max_len && this.byteLength(value) > arg.max_len) return `参数 ${arg.name} 超过长度上限`
        } else if (arg.type === 'b') {
          const clean = this.cleanHex(value)
          if (!/^[0-9a-fA-F]*$/.test(clean) || clean.length % 2 !== 0) return `参数 ${arg.name} 不是合法十六进制`
          if (arg.max_len && clean.length / 2 > arg.max_len) return `参数 ${arg.name} 超过长度上限`
        }
      }
      return ''
    },
    async submit() {
      if (!this.host || !this.host.id) return
      if (!this.workerId) {
        this.$message.error('请先选择文件管理节点')
        return
      }
      if (!this.selectedId) {
        this.$message.error('请先选择插件')
        return
      }
      if (!this.isLinux) {
        const err = this.validate()
        if (err) {
          this.$message.error(err)
          return
        }
      }
      this.submitting = true
      try {
        if (this.isLinux) {
          await loadPlugin(this.host.id, this.selectedId, this.paramText, this.workerId)
        } else {
          const params = {}
          this.args.forEach((arg) => {
            const value = this.values[arg.name]
            if (value !== undefined && value !== null && value !== '') params[arg.name] = value
          })
          await loadPlugin(this.host.id, this.selectedId, params, this.workerId)
        }
        this.$message.success('插件加载任务已下发（已校验平台、插件对象与参数）')
        this.visible = false
        this.$emit('success')
      } catch (e) {
        this.$message.error((e && e.message) || '插件加载失败')
      } finally {
        this.submitting = false
      }
    }
  }
}
</script>

<style scoped>
.bar-row {
  display: flex;
  align-items: center;
  gap: 8px;
}
.hint-line {
  font-size: 12px;
  margin-top: 6px;
}
.plugin-picker {
  display: flex;
  gap: 12px;
  margin-top: 12px;
  min-height: 260px;
  border: 1px solid var(--border-color, rgba(120, 140, 170, 0.18));
  border-radius: 6px;
  overflow: hidden;
  background: var(--bg-2, rgba(16, 24, 38, 0.35));
}
.category-rail {
  width: 196px;
  flex: none;
  border-right: 1px solid var(--border-color, rgba(120, 140, 170, 0.18));
  padding: 8px;
  display: flex;
  flex-direction: column;
  gap: 4px;
  background: rgba(10, 16, 28, 0.35);
}
.category-item {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  padding: 8px;
  border: 1px solid transparent;
  border-radius: 5px;
  background: transparent;
  color: inherit;
  cursor: pointer;
  text-align: left;
  transition: background 0.15s, border-color 0.15s;
}
.category-item:hover {
  background: rgba(120, 150, 200, 0.1);
}
.category-item.active {
  background: rgba(56, 132, 255, 0.14);
  border-color: rgba(56, 132, 255, 0.45);
}
.category-icon {
  width: 26px;
  height: 26px;
  border-radius: 5px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex: none;
  font-size: 15px;
}
.category-text {
  display: flex;
  flex-direction: column;
  min-width: 0;
  flex: 1;
}
.category-label {
  font-size: 13px;
  line-height: 1.3;
  color: var(--text-1, #dbe4f0);
}
.category-en {
  font-size: 10px;
  color: var(--text-3, #8494aa);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.category-count {
  font-family: JetBrains Mono, Consolas, monospace;
  font-size: 11px;
  color: var(--text-2, #a8b6c9);
  background: rgba(120, 150, 200, 0.12);
  border-radius: 9px;
  min-width: 20px;
  padding: 0 6px;
  text-align: center;
}
.category-count.empty {
  opacity: 0.45;
}
.plugin-pane {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
}
.pane-head {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 10px;
  border-bottom: 1px solid var(--border-color, rgba(120, 140, 170, 0.18));
}
.pane-total {
  font-size: 11px;
  flex: none;
}
.plugin-list {
  flex: 1;
  max-height: 330px;
  overflow-y: auto;
  padding: 4px 8px 8px;
}
.group-head {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 8px 4px 4px;
  font-size: 11px;
  color: var(--text-2, #a8b6c9);
  position: sticky;
  top: 0;
  background: var(--dialog-bg, #141c2a);
  z-index: 1;
}
.group-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
}
.group-en {
  font-size: 10px;
  color: var(--text-3, #8494aa);
}
.group-count {
  margin-left: auto;
  font-family: JetBrains Mono, Consolas, monospace;
  font-size: 10px;
  color: var(--text-3, #8494aa);
}
.plugin-row {
  display: flex;
  align-items: stretch;
  gap: 10px;
  width: 100%;
  padding: 7px 9px;
  border: 1px solid transparent;
  border-radius: 5px;
  background: transparent;
  color: inherit;
  text-align: left;
  cursor: pointer;
}
.plugin-row:hover {
  background: rgba(120, 150, 200, 0.08);
}
.plugin-row.selected {
  background: rgba(56, 132, 255, 0.13);
  border-color: rgba(56, 132, 255, 0.42);
}
.plugin-main {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  flex: 1;
}
.plugin-title {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.plugin-name {
  font-size: 13px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.type-tag {
  flex: none;
}
.plugin-version {
  font-size: 10px;
  flex: none;
}
.plugin-desc {
  font-size: 11px;
  color: var(--text-3, #8494aa);
  line-height: 1.35;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.plugin-meta {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 10px;
  color: var(--text-3, #8494aa);
  font-family: JetBrains Mono, Consolas, monospace;
  white-space: nowrap;
  overflow: hidden;
}
.plugin-side {
  display: flex;
  align-items: center;
  gap: 6px;
  flex: none;
}
.category-chip {
  font-size: 10px;
  line-height: 16px;
  border: 1px solid transparent;
  border-radius: 9px;
  padding: 0 7px;
  white-space: nowrap;
}
.selected-mark {
  color: var(--primary, #3884ff);
  font-size: 15px;
}
.selected-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 7px 10px;
  border-top: 1px solid var(--border-color, rgba(120, 140, 170, 0.18));
  background: rgba(56, 132, 255, 0.06);
}
.selected-info {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  flex-wrap: wrap;
}
.selected-detail {
  font-size: 11px;
}
.plugin-form {
  margin-top: 12px;
}
.b-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 4px;
}
.arg-desc {
  font-size: 12px;
  line-height: 1.5;
  margin-top: 2px;
}
.empty-tip {
  text-align: center;
  color: var(--text-3, #909399);
  padding: 30px 0;
}
.empty-tip i {
  display: block;
  font-size: 22px;
  margin-bottom: 6px;
}

@media (max-width: 720px) {
  .bar-row {
    flex-wrap: wrap;
  }
  .bar-row :deep(.el-select) {
    width: 100% !important;
  }
  .plugin-picker {
    flex-direction: column;
  }
  .category-rail {
    width: 100%;
    flex-direction: row;
    flex-wrap: wrap;
    border-right: none;
    border-bottom: 1px solid var(--border-color, rgba(120, 140, 170, 0.18));
  }
  .category-item {
    width: calc(50% - 4px);
  }
  .plugin-list {
    max-height: 300px;
  }
  .b-row {
    flex-wrap: wrap;
  }
  .selected-detail {
    display: none;
  }
}
</style>
