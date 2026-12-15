<template>
  <div class="page page-fill implant-page">
    <div class="page-head">
      <div>
        <div class="page-title"><span class="bar" />后门生成器</div>
        <div class="page-desc">
          选择编译节点与目标平台，挑一种载荷类型生成；产物统一保存到文件管理节点的后门产物分区
        </div>
      </div>
      <div class="toolbar">
        <!-- 文件管理节点是两个页签的共同上下文：生成页是产物落点，历史页是列表来源 -->
        <div class="ctx-field">
          <span class="ctx-label">{{ fileworkerLabel }}</span>
          <node-select
            v-model="form.fileworkerId"
            kind="file"
            placeholder="选择文件管理节点"
            style="width: 220px"
            @change="onFileworkerChange"
          />
        </div>
        <el-button v-if="activeTab === 'gen'" size="small" icon="el-icon-refresh" :loading="menuLoading" :disabled="!form.listenerId" @click="refreshMenu">
          刷新菜单
        </el-button>
        <el-button v-else size="small" icon="el-icon-tickets" :loading="loading" @click="loadTrojans">刷新记录</el-button>
      </div>
    </div>

    <el-tabs v-model="activeTab" class="implant-tabs fill-tabs">
      <!-- 载荷生成 -->
      <el-tab-pane label="载荷生成" name="gen" class="gen-pane">
        <div class="grid grid-12 gen-grid">
          <!-- 配置表单 -->
          <div class="span-8 gen-main">
            <div class="panel gen-panel">
              <div class="panel-head">
                <div class="panel-title"><span class="dot" />生成配置</div>
                <el-tag size="small" type="info">master 调度 · 监听器节点编译</el-tag>
              </div>
              <div class="panel-body">
                <el-form :model="form" label-position="top" size="small">
                  <el-row :gutter="18">
                    <el-col :span="12">
                      <el-form-item label="监听器（编译节点）" prop="listenerId">
                        <node-select
                          v-model="form.listenerId"
                          kind="listener"
                          placeholder="选择编译节点"
                          :features="listenerFeatures"
                          @change="onListenerChange"
                        />
                      </el-form-item>
                    </el-col>
                    <el-col :span="12">
                      <el-form-item label="回连地址">
                        <div class="addr-box mono">{{ serverAddr || '—' }}</div>
                      </el-form-item>
                    </el-col>
                  </el-row>
                </el-form>

                <el-alert
                  v-if="menuError"
                  :title="menuError"
                  type="error"
                  :closable="false"
                  show-icon
                  class="menu-alert"
                />
                <el-alert
                  v-else-if="menu && menu.legacyWorker"
                  :title="menu.message || '监听器节点版本过旧，未提供标准生成参数菜单；请升级后使用本页'"
                  type="warning"
                  :closable="false"
                  show-icon
                  class="menu-alert"
                />
                <el-alert
                  v-else-if="menu && !menu.available"
                  :title="menu.message || '当前监听器没有可用载荷'"
                  type="warning"
                  :closable="false"
                  show-icon
                  class="menu-alert"
                />

                <div v-if="!form.listenerId" class="empty-tip">
                  <el-icon><Connection /></el-icon>
                  <span>请先选择监听器节点</span>
                </div>
                <div v-else-if="menuLoading && !menu" class="empty-tip">
                  <el-icon class="is-loading"><Loading /></el-icon>
                  <span>正在加载参数菜单…</span>
                </div>
                <builder-menu-form
                  v-else-if="menu"
                  :menu="menu"
                  :form="form"
                  :selected="selectedPayload"
                  :can-danger="canDanger"
                  :generating="generating"
                  :disabled="menuDisabled || menuLoading"
                  @select="selectedPayload = $event"
                  @update:os="form.os = $event"
                  @update:arch="form.arch = $event"
                  @update:compileOptions="form.compileOptions = $event"
                  @update:specialParams="form.specialParams = $event"
                  @os-change="refreshMenu"
                  @arch-change="refreshMenu"
                />
              </div>
              <div class="panel-foot">
                <div class="foot-main">
                  <div class="foot-summary">
                    <template v-if="selectedPayloadOption">
                      <span class="fs-kicker">当前选择：</span>
                      <span class="fs-name">{{ selectedPayloadOption.label }}</span>
                      <span class="fs-meta">{{ targetSummary }}</span>
                    </template>
                    <span v-else class="text-3">在上方选择一种载荷类型</span>
                  </div>
                  <div class="foot-note">
                    <template v-if="generating">
                      <el-icon class="is-loading"><Loading /></el-icon>
                      <span>正在编译，通常需要数十秒到数分钟，请勿关闭页面</span>
                    </template>
                    <span v-else-if="generateBlockedReason" class="text-warn">{{ generateBlockedReason }}</span>
                    <span v-else class="text-3">生成后可在「最近生成结果」或「生成历史」里下载样本</span>
                  </div>
                </div>
                <div class="foot-actions">
                  <el-button icon="el-icon-refresh-left" :disabled="generating" @click="reset">重置配置</el-button>
                  <el-button
                    type="primary"
                    icon="el-icon-magic-stick"
                    :loading="generating"
                    :disabled="!canGenerate"
                    @click="generate"
                  >
                    生成载荷
                  </el-button>
                </div>
              </div>
            </div>
          </div>

          <!-- 帮助与结果 -->
          <div class="span-4 gen-side">
            <div class="panel help-panel">
              <div class="panel-head">
                <div class="panel-title"><span class="dot" />参数说明</div>
                <span v-if="helpCount" class="head-note">共 {{ helpCount }} 项</span>
              </div>
              <div class="panel-body">
                <builder-help-panel :menu="menu" />
              </div>
            </div>

            <div class="panel">
              <div class="panel-head">
                <div class="panel-title"><span class="dot" />最近生成结果</div>
                <el-button link size="small" class="head-link" @click="activeTab = 'history'">全部记录</el-button>
              </div>
              <div class="panel-body">
                <div v-if="!latest" class="empty-tip">
                  <el-icon><MagicStick /></el-icon>
                  <span>尚未生成样本</span>
                </div>
                <template v-else>
                  <div class="res-name mono">{{ latest.name }}</div>
                  <div class="res-tags">
                    <el-tag size="small" type="success">{{ latest.arch || '-' }}</el-tag>
                    <el-tag size="small" type="info">{{ latest.sizeText }}</el-tag>
                  </div>
                  <div class="res-row">
                    <span class="r-label">提交用户</span>
                    <span class="mono r-val">{{ latest.user || '-' }}</span>
                  </div>
                  <div class="res-row">
                    <span class="r-label">生成时间</span>
                    <span class="mono r-val">{{ latest.timeText }}</span>
                  </div>
                  <div class="res-actions">
                    <el-button size="small" type="primary" :disabled="!canDanger" @click="downloadTrojan(latest)">下载样本</el-button>
                    <span v-if="!canDanger" class="text-3" style="font-size: 11.5px">需要危险操作权限</span>
                  </div>
                </template>
              </div>
            </div>

            <div class="panel">
              <div class="panel-head">
                <div class="panel-title"><span class="dot" />可用监听器节点</div>
              </div>
              <div class="panel-body">
                <div
                  v-for="b in listeners"
                  :key="b.key || b.id"
                  class="gen-node"
                  :class="{ 'is-current': b.id === form.listenerId, 'is-clickable': b.online }"
                  :title="b.online ? (b.id === form.listenerId ? '当前编译节点' : '点击切换为该编译节点') : '节点离线，无法编译'"
                  @click="selectListener(b)"
                >
                  <span class="dot" :class="b.status" />
                  <div class="flex-1">
                    <div class="gn-name">
                      {{ b.name }}
                      <el-tag
                        v-if="(b.features || []).indexOf('builder_v1') >= 0"
                        size="small"
                        type="warning"
                        class="cap-tag"
                        title="该节点自述具备载荷编译能力"
                      >编译</el-tag>
                      <el-tag v-if="b.id === form.listenerId" size="small" type="success" class="cap-tag">当前</el-tag>
                    </div>
                    <div class="gn-sub mono">{{ b.addr }} · {{ b.spec || '-' }}</div>
                  </div>
                  <el-tag size="small" :type="b.online ? 'success' : 'info'">{{ b.online ? '在线' : '离线' }}</el-tag>
                </div>
                <div v-if="!listeners.length" class="text-3" style="font-size: 12px">暂无监听器节点</div>
              </div>
            </div>
          </div>
        </div>
      </el-tab-pane>

      <!-- 生成历史 -->
      <el-tab-pane label="生成历史" name="history" lazy class="history-pane">
        <div class="panel fill-panel">
          <div class="panel-head">
            <div class="panel-title"><span class="dot" />生成历史</div>
            <div class="toolbar">
              <el-input
                v-model="keyword"
                size="small"
                class="hist-search"
                placeholder="按样本名称过滤"
                prefix-icon="el-icon-search"
                clearable
              />
              <span class="text-3 hist-count">
                共 {{ trojans.length }} 条<template v-if="keyword">（命中 {{ filteredTrojans.length }} 条）</template>
              </span>
              <el-button
                size="small"
                type="danger"
                plain
                icon="el-icon-delete"
                :disabled="!selection.length || !canDelTrojan"
                :loading="batchDeleting"
                @click="batchRemoveTrojans"
              >
                批量删除({{ selection.length }})
              </el-button>
            </div>
          </div>
          <div class="fill-table">
            <el-table
              v-loading="loading"
              :data="filteredTrojans"
              row-key="id"
              size="small"
              height="100%"
              style="width: 100%"
              :empty-text="emptyText"
              @selection-change="(v) => (selection = v)"
            >
              <el-table-column type="selection" width="42" />
              <el-table-column label="样本名称" :min-width="isMobile ? 150 : 220" show-overflow-tooltip>
                <template #default="{ row }"><span class="mono text-primary">{{ row.name }}</span></template>
              </el-table-column>
              <el-table-column label="架构" width="90">
                <template #default="{ row }"><el-tag size="small" type="success">{{ row.arch || '-' }}</el-tag></template>
              </el-table-column>
              <el-table-column v-if="!isMobile" label="提交用户" width="120">
                <template #default="{ row }"><span class="mono">{{ row.user || '-' }}</span></template>
              </el-table-column>
              <el-table-column v-if="!isMobile" label="大小" width="108">
                <template #default="{ row }"><span class="mono text-3">{{ row.sizeText }}</span></template>
              </el-table-column>
              <el-table-column v-if="!isMobile" label="生成时间" width="170">
                <template #default="{ row }"><span class="mono text-3 nowrap">{{ row.timeText }}</span></template>
              </el-table-column>
              <el-table-column label="操作" :width="isMobile ? 110 : 150" :fixed="isMobile ? false : 'right'">
                <template #default="{ row }">
                  <el-button link size="small" :disabled="!canDanger" @click="downloadTrojan(row)">下载</el-button>
                  <el-button link size="small" class="text-danger" :disabled="!canDelTrojan" @click="removeTrojan(row)">删除</el-button>
                </template>
              </el-table-column>
            </el-table>
          </div>
        </div>
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<script>
import NodeSelect from '@/components/NodeSelect.vue'
import BuilderMenuForm from '@/components/BuilderMenuForm.vue'
import BuilderHelpPanel from '@/components/BuilderHelpPanel.vue'
import responsive from '@/mixins/responsive'
import { listTrojans, deleteTrojan, serverAddr, download } from '@/api/files'
import { builderMenu, generatePayload } from '@/api/implant'
import { settleBatch, batchOutcomeText } from '@/utils/batch'
import {
  normalizeBuilderMenu,
  defaultOS,
  defaultArch,
  pickCompileOptions,
  pickPayloadOption,
  payloadUsable,
  buildGenerateBody
} from '@/utils/builderMenu'

export default {
  name: 'ImplantBuilder',
  components: { NodeSelect, BuilderMenuForm, BuilderHelpPanel },
  mixins: [responsive],
  data() {
    return {
      activeTab: 'gen',
      loading: false,
      generating: false,
      // selectedPayload：载荷类型（卡片选择），生成动作统一由底部操作条触发
      selectedPayload: '',
      menuLoading: false,
      menuError: '',
      menu: null,
      menuSeq: 0,
      menuAbort: null,
      serverAddr: '',
      trojans: [],
      keyword: '',
      selection: [],
      batchDeleting: false,
      form: this.emptyForm()
    }
  },
  computed: {
    listeners() {
      return this.$store.getters.listeners
    },
    // 监听器下拉里标注的自述特征：编译能力。
    // 只是提前提示——生成菜单才是编译可用性的权威探测，缺工具链时给全禁用菜单。
    listenerFeatures() {
      return {
        builder_v1: {
          label: '编译',
          title: '该节点自述具备载荷编译能力（工具链可用且后门模板树存在）'
        }
      }
    },
    // 危险操作档：生成敏感载荷、下载后门产物（trojan 分区的下载凭证）
    canDanger() {
      return this.$store.getters.hasPerm('implant:danger')
    },
    // 删除后门产物元数据属文件管理的危险操作档
    canDelTrojan() {
      return this.$store.getters.hasPerm('file:danger')
    },
    // 同一个节点在两个页签里扮演不同角色，标签随页签切换
    fileworkerLabel() {
      return this.activeTab === 'gen' ? '产物落点 · 文件管理节点' : '文件管理节点'
    },
    latest() {
      return this.trojans.length ? this.trojans[0] : null
    },
    // 历史列表按样本名过滤
    filteredTrojans() {
      const kw = (this.keyword || '').trim().toLowerCase()
      if (!kw) return this.trojans
      return this.trojans.filter((t) => (t.name || '').toLowerCase().includes(kw))
    },
    emptyText() {
      if (!this.form.fileworkerId) return '请先选择文件管理节点'
      if (this.keyword) return '没有匹配的样本'
      return '尚未生成样本'
    },
    menuDisabled() {
      return !this.menu || this.menu.legacyWorker || !this.menu.available
    },
    payloadOptions() {
      return (this.menu && this.menu.payloadGeneration && this.menu.payloadGeneration.options) || []
    },
    selectedPayloadOption() {
      return this.payloadOptions.find((opt) => opt.value === this.selectedPayload) || null
    },
    osLabel() {
      const opt = ((this.menu && this.menu.targetOs && this.menu.targetOs.options) || []).find(
        (o) => o.value === this.form.os
      )
      return opt ? opt.label : this.form.os
    },
    archLabel() {
      const opt = ((this.menu && this.menu.targetArch && this.menu.targetArch.options) || []).find(
        (o) => o.value === this.form.arch
      )
      return opt ? opt.label : this.form.arch
    },
    fileworkerName() {
      const worker = this.$store.getters.workerById(this.form.fileworkerId)
      return worker ? worker.name : ''
    },
    // 底部操作条的摘要：类型 + 平台 + 产物落点
    targetSummary() {
      const parts = [this.osLabel, this.archLabel].filter(Boolean)
      if (this.fileworkerName) parts.push('保存到 ' + this.fileworkerName)
      return parts.join(' · ')
    },
    canGenerate() {
      return (
        !!this.selectedPayloadOption &&
        payloadUsable(this.selectedPayloadOption, this.canDanger) &&
        !this.menuDisabled &&
        !this.generating &&
        !!this.form.listenerId &&
        !!this.form.fileworkerId
      )
    },
    // 生成按钮不可用时，把原因写在操作条里，避免用户只看到灰按钮
    generateBlockedReason() {
      if (this.generating) return ''
      if (this.menuDisabled) {
        return this.menuError || (this.menu && this.menu.message) || '当前监听器没有可用载荷'
      }
      if (!this.form.listenerId) return '请先选择监听器节点'
      if (!this.form.fileworkerId) return '请先选择文件管理节点'
      if (!this.selectedPayloadOption) return '请选择载荷类型'
      if (!this.selectedPayloadOption.enabled) {
        return this.selectedPayloadOption.disabledReason || '该载荷当前不可用'
      }
      if (this.selectedPayloadOption.adminOnly && !this.canDanger) {
        return '当前账号没有生成敏感载荷的权限（implant:danger）'
      }
      return ''
    },
    // 帮助面板的选项总数，用于面板头部提示
    helpCount() {
      if (!this.menu) return 0
      const keys = ['targetOs', 'targetArch', 'compileOptions', 'payloadGeneration', 'specialParams']
      return keys.reduce((n, k) => {
        const opts = (this.menu[k] && this.menu[k].options) || []
        return n + opts.length
      }, 0)
    }
  },
  watch: {
    // 过滤变化后看不见的行不能还留在勾选里，否则批量删除会作用到被筛掉的样本
    keyword() {
      this.selection = []
    }
  },
  async created() {
    await this.$store.dispatch('ensureWorkers')
    const listeners = this.listeners
    const files = this.$store.getters.fileNodes
    if (listeners.length) this.form.listenerId = (listeners.find((w) => w.online) || listeners[0]).id
    if (files.length) this.form.fileworkerId = (files.find((w) => w.online) || files[0]).id
    if (this.form.listenerId) {
      this.fetchServerAddr(this.form.listenerId)
      this.refreshMenu()
    }
    this.loadTrojans()
  },
  beforeUnmount() {
    this.cancelMenuRequest()
  },
  methods: {
    emptyForm() {
      return {
        listenerId: '',
        fileworkerId: '',
        os: '',
        arch: '',
        compileOptions: [],
        specialParams: ''
      }
    },
    cancelMenuRequest() {
      if (this.menuAbort) {
        this.menuAbort.abort()
        this.menuAbort = null
      }
    },
    onFileworkerChange() {
      this.loadTrojans()
    },
    async onListenerChange() {
      this.serverAddr = ''
      this.cancelMenuRequest()
      this.menu = null
      this.menuError = ''
      this.form.os = ''
      this.form.arch = ''
      this.form.compileOptions = []
      this.form.specialParams = ''
      const id = this.form.listenerId
      if (!id) return
      this.fetchServerAddr(id)
      await this.refreshMenu()
    },
    async fetchServerAddr(id) {
      try {
        const addr = await serverAddr(id)
        // 快速切换监听器时只采用最后一次选择的结果
        if (this.form.listenerId !== id) return
        this.serverAddr = addr.server_addr ? addr.server_addr + ':' + addr.server_port : ''
      } catch (e) {
        if (this.form.listenerId === id) this.serverAddr = ''
      }
    },
    async refreshMenu() {
      const listener = this.form.listenerId
      if (!listener) {
        this.menu = null
        this.menuError = ''
        this.menuLoading = false
        return
      }
      const seq = ++this.menuSeq
      this.cancelMenuRequest()
      const controller = new AbortController()
      this.menuAbort = controller
      this.menuLoading = true
      this.menuError = ''
      try {
        const data = await builderMenu(
          listener,
          { os: this.form.os, arch: this.form.arch },
          controller.signal
        )
        // 快速切换监听器/系统/架构时只应用最后一次应答
        if (seq !== this.menuSeq || listener !== this.form.listenerId) return
        const menu = normalizeBuilderMenu(data)
        this.menu = menu
        const osValues = menu.targetOs.options.filter((o) => o.enabled).map((o) => o.value)
        if (!osValues.includes(this.form.os)) this.form.os = defaultOS(menu)
        const archValues = menu.targetArch.options.filter((o) => o.enabled).map((o) => o.value)
        if (!archValues.includes(this.form.arch)) this.form.arch = defaultArch(menu)
        this.form.compileOptions = pickCompileOptions(menu, this.form.compileOptions)
        if (!menu.specialParams.enabled) this.form.specialParams = ''
        this.syncSelectedPayload()
      } catch (e) {
        if (seq !== this.menuSeq) return
        if (e && (e.name === 'CanceledError' || e.code === 'ERR_CANCELED')) return
        this.menu = null
        this.menuError = (e && e.message) || '获取生成参数菜单失败'
      } finally {
        if (seq === this.menuSeq) {
          this.menuLoading = false
          this.menuAbort = null
        }
      }
    },
    /**
     * 菜单刷新后校准载荷选择：保留仍可用的类型，否则回落到默认项/首个可用项。
     */
    syncSelectedPayload() {
      const picked = pickPayloadOption(this.menu, this.selectedPayload, this.canDanger)
      this.selectedPayload = picked ? picked.value : ''
    },
    /** 右栏「可用监听器节点」点击切换编译节点。 */
    selectListener(worker) {
      if (!worker || !worker.online || worker.id === this.form.listenerId) return
      this.form.listenerId = worker.id
      this.onListenerChange()
    },
    reset() {
      this.form.os = this.menu ? defaultOS(this.menu) : ''
      this.form.arch = this.menu ? defaultArch(this.menu) : ''
      this.form.compileOptions = this.menu ? pickCompileOptions(this.menu, []) : []
      this.form.specialParams = ''
      this.selectedPayload = ''
      this.refreshMenu()
    },
    async generate() {
      if (!this.form.listenerId || !this.form.fileworkerId) {
        this.$message({ message: '请先选择监听器节点与文件管理节点', type: 'warning' })
        return
      }
      const opt = this.selectedPayloadOption
      if (!opt) {
        this.$message({ message: '请先选择载荷类型', type: 'warning' })
        return
      }
      if (!payloadUsable(opt, this.canDanger)) {
        this.$message({ message: this.generateBlockedReason || '该载荷当前不可用', type: 'warning' })
        return
      }
      if (this.generating) return
      this.generating = true
      try {
        const body = buildGenerateBody({
          payload: opt.value,
          os: this.form.os,
          arch: this.form.arch,
          compileOptions: this.form.compileOptions,
          specialParams: this.form.specialParams
        })
        await generatePayload(body, this.form.listenerId, this.form.fileworkerId)
        this.$message({
          message: '生成成功！产物已保存到文件管理节点的后门产物分区',
          type: 'success',
          duration: 4000
        })
        await this.loadTrojans()
      } catch (e) {
        /* 生成失败已由请求拦截器提示 */
      } finally {
        this.generating = false
      }
    },
    async loadTrojans() {
      // 重新拉取历史后旧勾选可能已不存在，统一清空
      this.selection = []
      if (!this.form.fileworkerId) {
        this.trojans = []
        return
      }
      this.loading = true
      try {
        this.trojans = await listTrojans(this.form.fileworkerId)
      } finally {
        this.loading = false
      }
    },
    async downloadTrojan(row) {
      try {
        await download('trojan', row.id, row.name, this.form.fileworkerId)
        this.$message({ message: '样本已开始下载', type: 'success' })
      } catch (e) {
        /* 直连下载失败已由 api/files.js 提示 */
      }
    },
    async removeTrojan(row) {
      try {
        await this.$confirm(`确认删除样本「${row.name}」？`, '删除确认', {
          type: 'warning',
          confirmButtonText: '删除',
          cancelButtonText: '取消'
        })
      } catch (e) {
        return
      }
      await deleteTrojan(row.id, this.form.fileworkerId)
      this.$message({ message: '样本已删除', type: 'success' })
      this.loadTrojans()
    },
    /**
     * 批量删除选中的后门产物：逐条调用既有删除接口，单项失败不中断其余项。
     *
     * 后门产物在 trojan 桶里，删除后不可恢复；与单条删除一致，需要 file:danger。
     */
    async batchRemoveTrojans() {
      if (this.batchDeleting) return
      if (!this.canDelTrojan) {
        this.$message({ message: '没有删除样本的权限', type: 'warning' })
        return
      }
      const rows = this.selection.slice()
      if (!rows.length) {
        this.$message({ message: '没有可删除的选中样本', type: 'warning' })
        return
      }
      const fileworkerId = this.form.fileworkerId
      try {
        await this.$confirm(
          `确认删除选中的 ${rows.length} 个样本？该操作会同时删除存储对象，且不可恢复。`,
          '批量删除确认',
          {
            type: 'warning',
            confirmButtonText: '确认删除',
            cancelButtonText: '取消'
          }
        )
      } catch (e) {
        return
      }
      this.batchDeleting = true
      try {
        const outcome = await settleBatch(rows, (row) => deleteTrojan(row.id, fileworkerId))
        this.$message({
          message: batchOutcomeText(outcome, { verb: '删除', unit: '项' }),
          type: outcome.failed ? 'warning' : 'success'
        })
      } finally {
        this.batchDeleting = false
      }
      try {
        await this.loadTrojans()
      } catch (e) {
        /* 请求层已提示；删除结果已经提示过，刷新失败不翻转成功结论 */
      }
    }
  }
}
</script>

<style scoped>
.menu-alert {
  margin: 14px 0;
}
.head-note {
  font-size: 11.5px;
  color: var(--c2-text-3);
}
.empty-tip {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 9px;
  padding: 40px 0;
  color: var(--c2-text-3);
  font-size: 12.5px;
}
.empty-tip i {
  font-size: 28px;
  opacity: 0.6;
}
.res-name {
  font-size: 15px;
  font-weight: 700;
  color: var(--c2-primary);
  word-break: break-all;
}
.res-tags {
  display: flex;
  gap: 7px;
  margin: 9px 0 14px;
}
.res-row {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 7px 0;
  border-bottom: 1px dashed var(--c2-border);
  font-size: 12.5px;
}
.r-label {
  width: 62px;
  flex: none;
  color: var(--c2-text-3);
}
.r-val {
  flex: 1;
  color: var(--c2-text-2);
  word-break: break-all;
}
.res-actions {
  display: flex;
  align-items: center;
  gap: 9px;
  margin-top: 14px;
}
.gen-node {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 9px 8px;
  margin: 0 -8px;
  border-bottom: 1px dashed var(--c2-border);
  border-radius: var(--c2-radius-sm);
  transition: background 0.15s ease;
}
.gen-node.is-clickable {
  cursor: pointer;
}
.gen-node.is-clickable:hover {
  background: var(--c2-panel-2);
}
.gen-node.is-current {
  background: var(--c2-primary-a);
  box-shadow: inset 2px 0 0 var(--c2-primary);
}
.gen-node:last-child {
  border-bottom: none;
}
.gen-node .dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex: none;
  background: var(--c2-text-4);
}
.gen-node .dot.online {
  background: var(--c2-primary);
  box-shadow: 0 0 0 2px var(--c2-primary-a);
}
.gn-name {
  font-size: 12.5px;
  color: var(--c2-text);
  display: flex;
  align-items: center;
  gap: 6px;
}
.cap-tag {
  flex: none;
  transform: scale(0.85);
  transform-origin: left center;
}
.gn-sub {
  font-size: 11px;
  color: var(--c2-text-3);
  margin-top: 2px;
}

/* 生成页内容较长：页面至少铺满视口，内容更多时允许整页滚动，
   避免矮屏把右栏「最近生成结果 / 可用监听器节点」裁掉。 */
.page.implant-page {
  height: auto;
  min-height: 100%;
}
/* ============================================================
   页签与工具条
   ============================================================ */
.implant-tabs {
  flex: 1 1 auto;
  min-height: 0;
}
.implant-tabs :deep(.el-tabs__header) {
  margin-bottom: 14px;
}
/* 生成页：让主区表单与右栏一起铺满剩余高度，生成操作条固定在卡片底部 */
.implant-tabs :deep(.gen-pane) {
  display: flex;
  flex-direction: column;
  height: 100%;
}
.implant-tabs :deep(.history-pane) {
  display: flex;
  flex-direction: column;
  height: 100%;
}
.implant-tabs :deep(.history-pane > .panel) {
  flex: 1 1 auto;
  min-height: 0;
}
/* 工具条里的文件管理节点：两个页签共用同一份选择状态 */
.ctx-field {
  display: flex;
  align-items: center;
  gap: 8px;
}
.ctx-label {
  font-size: 12px;
  color: var(--c2-text-3);
  white-space: nowrap;
}
/* 回连地址只读展示，样式贴近输入框 */
.addr-box {
  width: 100%;
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius-sm);
  background: var(--c2-panel-2);
  padding: 6px 10px;
  min-height: 28px;
  line-height: 16px;
  font-size: 12.5px;
  color: var(--c2-text-2);
  word-break: break-all;
}
.hist-search {
  width: 220px;
}
.hist-count {
  font-size: 12px;
}

/* ============================================================
   主区 / 侧栏等高
   栅格行高取两侧自然高度的最大值；侧栏的帮助面板吸收全部余量，
   内部滚动，不再出现「表单拉得很高、右栏留一大块空洞」的错位。
   ============================================================ */
.grid-12.gen-grid {
  flex: 1 1 auto;
  min-height: 0;
  align-items: stretch;
  grid-template-rows: minmax(0, 1fr);
}
.gen-main,
.gen-side {
  display: flex;
  flex-direction: column;
  min-height: 0;
}
.gen-main > .panel {
  flex: 1 1 auto;
  display: flex;
  flex-direction: column;
  min-height: 0;
}
.gen-main > .panel > .panel-body {
  flex: 1;
  min-height: 0;
  overflow: auto;
}
.gen-side {
  gap: 14px;
}
.gen-side > .panel {
  flex: 0 0 auto;
  display: flex;
  flex-direction: column;
  min-height: 0;
}
/* 帮助面板：基准高度取 0，行高由主区决定，余量全部给到它 */
.gen-side > .panel.help-panel {
  flex: 1 1 0;
  min-height: 240px;
}
.gen-side > .panel.help-panel > .panel-body {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

/* 面板底部操作条：左侧是「将生成」摘要与阻断原因，右侧是唯一的生成入口 */
.panel-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 12px 16px;
  border-top: 1px solid var(--c2-border);
  background: linear-gradient(0deg, rgba(255, 255, 255, 0.02), transparent);
  flex: none;
}
.foot-main {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}
.foot-summary {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 4px 8px;
  min-width: 0;
  font-size: 13px;
}
.fs-kicker {
  font-size: 11px;
  letter-spacing: 0.4px;
  color: var(--c2-text-3);
}
.fs-name {
  font-weight: 600;
  color: var(--c2-text);
}
.fs-meta {
  font-size: 11.5px;
  color: var(--c2-text-3);
  word-break: break-all;
}
.foot-note {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
  font-size: 11.5px;
  color: var(--c2-text-3);
}
.foot-actions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex: none;
}
.foot-actions :deep(.el-button + .el-button) {
  margin-left: 0;
}
.head-link {
  padding: 0;
  height: auto;
  font-size: 12px;
  color: var(--c2-text-3);
}
.head-link:hover {
  color: var(--c2-primary);
}

@media (max-width: 1100px) {
  /* 侧栏改为整宽堆叠，帮助面板按内容高度展开（不再内部滚动） */
  .gen-side > .panel.help-panel {
    flex: 0 0 auto;
    min-height: 0;
  }
}

@media (max-width: 640px) {
  .res-actions {
    flex-wrap: wrap;
  }
  .panel-foot {
    flex-direction: column;
    align-items: stretch;
  }
  .foot-actions {
    width: 100%;
  }
  .foot-actions .el-button {
    flex: 1;
    width: auto;
  }
  /* 工具条里的节点选择与过滤框占满整行 */
  .ctx-field {
    width: 100%;
  }
  .ctx-field .node-select {
    width: 100% !important;
  }
  .hist-search {
    width: 100% !important;
  }
}
</style>
