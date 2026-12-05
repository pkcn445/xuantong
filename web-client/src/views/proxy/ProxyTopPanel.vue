<template>
  <div class="proxy-top">
    <!-- 工具条：统计徽标 / 编排动作（代理节点选择与主机勾选在左侧操作面板） -->
    <div class="panel top-toolbar">
      <div class="tt-row">
        <div class="tt-stats tt-stats-left">
          <span class="s-item"><b class="mono">{{ stats.workers }}</b> 节点</span>
          <span class="s-item"><b class="mono">{{ stats.hosts }}</b> 主机</span>
          <span class="s-item on"><b class="mono">{{ stats.proxied }}</b> 已代理</span>
          <span class="s-item"><b class="mono">{{ stats.unproxied }}</b> 待建</span>
          <span class="s-item socks5"><b class="mono">{{ stats.socks5 }}</b> SOCKS5</span>
          <span class="s-item"><b class="mono">{{ stats.links }}</b> 链路</span>
        </div>
      </div>
      <div class="tt-row tt-actions">
        <div class="tt-status">
          <el-tag size="small" :type="statusMeta.type">{{ statusMeta.label }}</el-tag>
          <span v-if="plan.status === 'running'" class="text-3">
            正在建立，不可修改（{{ progressDone }}/{{ progressTotal }}）
          </span>
          <span v-else-if="selectedPlannedEdge" class="text-3 ellipsis" :title="selectedPlannedEdge.probeTarget">
            已选中验证关系：{{ selectedPlannedEdge.probeTarget || selectedPlannedEdge.id }}
          </span>
          <span v-else-if="plan.error" class="tt-error ellipsis" :title="plan.error">{{ plan.error }}</span>
          <span v-else-if="!worker" class="text-3">在左侧选择单个代理节点后可编排</span>
        </div>
        <!-- 选中的验证关系：可直接改探测目标（host:port），不必删掉重建 -->
        <div v-if="selectedPlannedEdge && !locked" class="tt-probe">
          <span class="tt-probe-label">验证目标</span>
          <el-input
            v-model="probeEdit"
            size="small"
            class="tt-probe-input mono"
            placeholder="host:port"
            @keyup.enter="applyProbeEdit"
          />
          <el-button size="small" type="primary" plain @click="applyProbeEdit">应用</el-button>
        </div>
        <div class="tt-buttons">
          <el-button
            v-if="selectedPlannedEdge && !locked"
            size="small"
            type="danger"
            plain
            @click="deleteSelectedEdge"
          >删除验证关系</el-button>
          <el-button size="small" icon="el-icon-refresh" :loading="loading" @click="refreshGraph">刷新</el-button>
          <el-checkbox v-model="autoRefresh" size="small" @change="onAutoRefreshChange">自动刷新</el-checkbox>
          <el-button v-if="canOp" size="small" :disabled="!canEdit" @click="savePlan()">保存草稿</el-button>
          <el-button v-if="canDanger" size="small" type="primary" :disabled="!canEdit" @click="runPlan">
            开始建立
          </el-button>
          <el-button v-if="canDanger && running" size="small" type="danger" plain @click="abortRun">
            终止任务
          </el-button>
          <el-button v-if="canDanger" size="small" :disabled="!canRestore" @click="restorePlan">
            撤销本次改动
          </el-button>
        </div>
      </div>
    </div>

    <div class="top-body">
      <!-- 左侧：编排操作面板（选节点 → 勾主机 → 可选连通性验证） -->
      <aside class="panel host-rail">
        <div class="rail-head">
          <div class="rail-title">
            <span class="dot" />编排步骤
          </div>
          <div class="step">
            <span class="step-no">1</span>
            <span class="step-label">代理节点</span>
          </div>
          <el-select
            v-model="worker"
            size="small"
            placeholder="选择单个代理节点"
            :disabled="locked"
            @change="onWorkerChange"
          >
            <el-option label="全部代理节点（只读总览）" value="" />
            <el-option
              v-for="w in proxyWorkers"
              :key="w.name"
              :label="w.name + (w.online ? '' : '（离线）')"
              :value="w.name"
              :disabled="!w.online"
            />
          </el-select>
          <div v-if="!worker && onlineWorkers.length" class="rail-quick">
            <span class="rail-quick-label">选节点开始编排</span>
            <el-button
              v-for="w in onlineWorkers"
              :key="w.name"
              link
              size="small"
              type="primary"
              @click="pickWorker(w.name)"
            >{{ w.name }}</el-button>
          </div>
          <div v-if="!worker" class="rail-tip">选择单个代理节点后才能编排；画布当前展示全部节点的真实拓扑。</div>
        </div>

        <div class="rail-head">
          <div class="step">
            <span class="step-no">2</span>
            <span class="step-label">待建主机</span>
            <span class="text-3">{{ filteredHosts.length }}</span>
            <el-checkbox
              class="rail-all"
              :model-value="allChecked"
              :indeterminate="someChecked"
              :disabled="locked || !worker || !filteredHosts.length"
              @change="toggleAll"
            >全选</el-checkbox>
          </div>
          <el-input
            v-model="hostKeyword"
            size="small"
            clearable
            prefix-icon="el-icon-search"
            placeholder="搜索主机名 / IP"
          />
        </div>
        <div class="rail-list">
          <div
            v-for="h in filteredHosts"
            :key="h.hostId"
            class="rail-item"
            draggable="true"
            :title="'勾选或拖入右侧画布加入编排：' + (h.localIp || '')"
            @dragstart="onHostDragStart($event, h)"
          >
            <el-checkbox
              :model-value="isPlanned(h.hostId)"
              :disabled="locked || !worker"
              @change="(v) => toggleHost(h, v)"
            />
            <div class="ri-main">
              <div class="ri-name ellipsis">{{ h.hostname }}</div>
              <div class="ri-ip mono ellipsis">
                {{ h.localIp }}
                <span v-if="h.remoteIp && h.remoteIp !== h.localIp && h.remoteIp !== '-'">
                  · 出口 {{ h.remoteIp }}
                </span>
              </div>
            </div>
            <el-tag size="small" type="info">{{ platformLabel(h.os) }}</el-tag>
          </div>
          <div v-if="!filteredHosts.length" class="rail-empty">
            {{ hostKeyword ? '没有匹配的主机' : '暂无待建代理的主机' }}
          </div>
        </div>

        <div class="rail-form">
          <div class="step">
            <span class="step-no">3</span>
            <span class="step-label">连通性验证（可选）</span>
          </div>
          <div class="rf-row">
            <el-select
              v-model="probeForm.from"
              size="small"
              placeholder="源主机"
              :disabled="locked || !worker"
            >
              <el-option v-for="n in hostNodes" :key="n.id" :label="n.label" :value="n.id" />
            </el-select>
            <span class="rf-arrow">→</span>
            <el-select
              v-model="probeForm.to"
              size="small"
              placeholder="目标主机"
              :disabled="locked || !worker"
            >
              <el-option v-for="n in hostNodes" :key="n.id" :label="n.label" :value="n.id" />
            </el-select>
            <el-input v-model="probeForm.port" size="small" placeholder="端口" class="rf-port" />
            <el-button size="small" :disabled="!canAddProbe" @click="addProbeFromForm">添加</el-button>
          </div>
          <div class="rail-tip">
            验证「源主机经自己的代理能否连到目标主机的这个端口」；也可以在画布上从主机右侧圆点拖线到另一台主机。
          </div>
          <div class="rail-foot">勾选主机后点「开始建立」：逐台建立 SOCKS5 代理并验证连通性</div>
        </div>
      </aside>

      <!-- 右侧：编排画布 + 执行进度 -->
      <section class="panel canvas-wrap">
        <div v-if="running" class="lock-banner">
          <el-tag size="small" type="warning" effect="dark">正在建立</el-tag>
          <span class="lock-text">正在建立（{{ progressDone }}/{{ progressTotal }}），画布已锁定</span>
          <el-button size="small" type="danger" plain @click="abortRun">终止任务</el-button>
        </div>
        <proxy-top-graph
          ref="graph"
          class="canvas-graph"
          :graph="canvasGraph"
          :locked="locked"
          :focus="focusNodeId"
          @node-move="onNodeMove"
          @edge-create="onEdgeCreate"
          @edge-select="onEdgeSelect"
          @edge-delete="onEdgeDelete"
          @node-select="onNodeSelect"
          @drop-host="onDropHost"
        />
        <div v-if="progressEntries.length" class="progress-dock">
          <div class="pd-head">
            <span class="pd-title">建立进度</span>
            <el-tag size="small" :type="statusMeta.type">{{ statusMeta.label }}</el-tag>
            <span class="pd-sum text-3">{{ progressDone }} / {{ progressTotal }}</span>
          </div>
          <div class="pd-list">
            <div v-for="step in progressEntries" :key="step.key" class="pd-step">
              <span class="pd-dot" :class="step.status" />
              <span class="pd-kind">{{ step.kind === 'edge' ? '验证' : '主机' }}</span>
              <span class="pd-name ellipsis" :title="step.label">{{ step.label }}</span>
              <el-tag size="small" :type="step.meta.type">{{ step.meta.label }}</el-tag>
              <span v-if="step.rtt" class="pd-rtt mono">{{ step.rtt }}ms</span>
              <span v-if="step.error" class="pd-err ellipsis" :title="step.error">{{ step.error }}</span>
            </div>
          </div>
        </div>
      </section>
    </div>

    <!-- 建立结果面板：失败时列失败主机/验证关系与原因 -->
    <el-dialog
      title="建立结果"
      v-model="resultVisible"
      :width="isMobile ? '94%' : '640px'"
      :append-to-body="true"
    >
      <el-alert
        v-if="plan.status === 'failed'"
        type="error"
        :closable="false"
        show-icon
        title="建立失败，已停止剩余步骤"
        :description="plan.error || '请检查失败主机/验证关系的连通性、后门能力与代理节点端口区间'"
      />
      <el-alert
        v-else-if="plan.status === 'aborted'"
        type="warning"
        :closable="false"
        show-icon
        title="任务已终止"
      />
      <div class="result-list">
        <div v-for="item in failedEntries" :key="item.key" class="result-item">
          <span class="pd-dot failed" />
          <div class="ri-main">
            <div class="ri-name">{{ item.kind === 'edge' ? '验证' : '主机' }} · {{ item.label }}</div>
            <div class="pd-err">{{ item.error || '执行失败' }}</div>
          </div>
        </div>
        <div v-if="!failedEntries.length" class="text-3" style="padding: 8px 0">
          没有失败步骤。
        </div>
      </div>
      <template #footer>
        <el-button size="small" @click="resultVisible = false">关闭</el-button>
        <el-button size="small" @click="modifyPlan">修改后重试</el-button>
        <el-button size="small" type="warning" @click="restorePlan">撤销本次改动</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script>
import ProxyTopGraph from './ProxyTopGraph.vue'
import responsive from '@/mixins/responsive'
import { defaultProbePort } from './connect'
import {
  getProxyTopGraph,
  saveProxyTopPlan,
  runProxyTop,
  getProxyTopStatus,
  abortProxyTop,
  restoreProxyTop
} from '@/api/proxy'
import {
  proxyPlanNode,
  proxyPlanEdge,
  proxyTopPlanView,
  proxyTopStatusMeta,
  proxyTopStepMeta,
  normalizeProxyTopProgress
} from '@/api/normalize'

/** 执行状态轮询间隔（design §6.2：前端 1.5s 轮询）。 */
const POLL_INTERVAL = 1500
/** 自动刷新拉图间隔。 */
const AUTO_REFRESH_INTERVAL = 8000
/** 上次编排使用的代理节点（跨会话记忆，进入页面直接可编辑）。 */
const WORKER_PREF_KEY = 'xt_proxy_top_worker'

/** 验证目标必须是可解析的 host:port（端口 1–65535）。 */
function validProbeTarget(value) {
  const text = String(value || '').trim()
  const idx = text.lastIndexOf(':')
  if (idx <= 0) return false
  const host = text.slice(0, idx)
  const port = Number(text.slice(idx + 1))
  return !!host && Number.isInteger(port) && port >= 1 && port <= 65535
}

/** 读取上次编排使用的代理节点名；存储不可用时返回空串。 */
function readWorkerPref() {
  try {
    if (typeof window === 'undefined') return ''
    return window.localStorage.getItem(WORKER_PREF_KEY) || ''
  } catch (e) {
    return ''
  }
}

/** 记忆编排使用的代理节点；切换失败只影响下次进入的默认值。 */
function saveWorkerPref(name) {
  try {
    if (typeof window !== 'undefined') window.localStorage.setItem(WORKER_PREF_KEY, name || '')
  } catch (e) {
    /* 忽略 */
  }
}

/** 空图：首次加载前与切换节点时使用，保证画布始终拿到合法结构。 */
function emptyGraph() {
  return {
    workers: [],
    nodes: [],
    edges: [],
    unproxiedHosts: [],
    plan: proxyTopPlanView({}),
    stats: { workers: 0, hosts: 0, proxied: 0, unproxied: 0, socks5: 0, links: 0 }
  }
}

export default {
  name: 'ProxyTopPanel',
  components: { ProxyTopGraph },
  mixins: [responsive],
  props: {
    // 页签是否处于激活态：进入 TOP 页签时才拉图，避免转发页白拉一次。
    active: { type: Boolean, default: false }
  },
  data() {
    return {
      loading: false,
      loaded: false,
      saving: false,
      worker: '',
      graph: emptyGraph(),
      plan: proxyTopPlanView({}),
      // 本地是否有未保存的编排改动（拖入/移动/建边/删边后置位）
      dirty: false,
      hostKeyword: '',
      // 选中/聚焦状态交给画布组件的 props 与事件维护
      selectedEdgeId: '',
      focusNodeId: '',
      autoRefresh: false,
      autoTimer: null,
      pollTimer: null,
      // 连通性验证表单（与画布拖线等价）
      probeForm: { from: '', to: '', port: '' },
      // 选中计划边时工具条上的「验证目标」编辑框
      probeEdit: '',
      // 上一次选中的代理节点：切换时确认丢弃未保存改动、取消则回退
      lastWorker: '',
      resultVisible: false
    }
  },
  computed: {
    canDanger() {
      return this.$store.getters.hasPerm('proxy:danger')
    },
    // 保存草稿需要 proxy:op；持有 danger 的操作员天然包含 op 能力
    canOp() {
      return this.canDanger || this.$store.getters.hasPerm('proxy:op')
    },
    proxyWorkers() {
      return this.$store.getters.proxyNodes || []
    },
    // 在线代理节点：未选单节点时给出一键进入编辑上下文的入口
    onlineWorkers() {
      return this.proxyWorkers.filter((w) => w.online)
    },
    stats() {
      return this.graph.stats || emptyGraph().stats
    },
    plannedCount() {
      return (this.graph.nodes || []).filter((n) => n.planned).length
    },
    allChecked() {
      return this.filteredHosts.length > 0 && this.filteredHosts.every((h) => this.isPlanned(h.hostId))
    },
    someChecked() {
      return !this.allChecked && this.filteredHosts.some((h) => this.isPlanned(h.hostId))
    },
    // 验证关系两端的候选：画布上的全部主机节点（真实 + 待建）
    hostNodes() {
      return (this.graph.nodes || [])
        .filter((n) => n.kind === 'host')
        .map((n) => ({ id: n.id, label: (n.planned ? '待建 · ' : '') + n.name }))
    },
    canAddProbe() {
      const f = this.probeForm
      return !this.locked && !!this.worker && !!f.from && !!f.to && f.from !== f.to
    },
    locked() {
      return this.plan.status === 'running'
    },
    running() {
      return this.locked
    },
    // 编辑态：未执行、已选单个代理节点、且 plan 处于可保存状态
    canEdit() {
      if (this.locked || !this.worker) return false
      return ['draft', 'failed', 'aborted', ''].includes(this.plan.status || '')
    },
    // 恢复入口：执行过（成功/失败/中止）且当前有 plan 可回滚
    canRestore() {
      if (!this.worker) return false
      return ['success', 'failed', 'aborted'].includes(this.plan.status)
    },
    statusMeta() {
      return proxyTopStatusMeta(this.plan.status)
    },
    filteredHosts() {
      const k = String(this.hostKeyword || '').trim().toLowerCase()
      const list = this.graph.unproxiedHosts || []
      if (!k) return list
      return list.filter((h) => {
        return (
          String(h.hostname || '').toLowerCase().includes(k) ||
          String(h.localIp || '').toLowerCase().includes(k) ||
          String(h.remoteIp || '').toLowerCase().includes(k) ||
          String(h.listener || '').toLowerCase().includes(k)
        )
      })
    },
    // 当前选中的验证关系（只有计划边可删除，真实链路归「代理列表」管理）
    selectedPlannedEdge() {
      if (!this.selectedEdgeId) return null
      return (this.graph.edges || []).find((e) => e.id === this.selectedEdgeId && e.planned) || null
    },
    // 交给画布的执行态：沿图节点/边附带本轮运行状态（失败红边由画布渲染）
    canvasGraph() {
      const progress = this.plan.progress || {}
      const nodeProgress = progress.nodes || {}
      const edgeProgress = progress.edges || {}
      const nodes = (this.graph.nodes || []).map((n) => {
        const step = nodeProgress[n.id]
        return step ? { ...n, runStatus: step.status, runError: step.error } : n
      })
      const edges = (this.graph.edges || []).map((e) => {
        const step = edgeProgress[e.id]
        return step ? { ...e, status: step.status || e.status, runError: step.error, rtt: step.rtt } : e
      })
      return { ...this.graph, nodes, edges }
    },
    // 执行进度列表：优先按 progress.nodes/edges（图内 id 索引），steps 兜底
    progressEntries() {
      const progress = this.plan.progress || {}
      const nodeProgress = progress.nodes || {}
      const edgeProgress = progress.edges || {}
      const nodeById = new Map((this.graph.nodes || []).map((n) => [n.id, n]))
      const edgeById = new Map((this.graph.edges || []).map((e) => [e.id, e]))
      const seen = new Set()
      const entries = []
      const pushNode = (id, step) => {
        const node = nodeById.get(id) || {}
        seen.add('n:' + id)
        entries.push({
          key: 'n:' + id,
          kind: 'node',
          id,
          status: step.status,
          rtt: step.rtt,
          error: step.error,
          label: node.name
            ? (node.planned ? '[待建] ' : '') + node.name
            : step.label || step.title || id,
          meta: proxyTopStepMeta(step.status)
        })
      }
      const pushEdge = (id, step) => {
        const edge = edgeById.get(id) || {}
        seen.add('e:' + id)
        const fromName = (nodeById.get(edge.from) || {}).name || edge.from || ''
        const toName = (nodeById.get(edge.to) || {}).name || edge.to || ''
        const graphLabel = fromName && toName ? fromName + ' → ' + toName : ''
        entries.push({
          key: 'e:' + id,
          kind: 'edge',
          id,
          status: step.status,
          rtt: step.rtt,
          error: step.error,
          label: graphLabel || step.label || step.title || id,
          meta: proxyTopStepMeta(step.status)
        })
      }
      // 先按图内顺序排列，再追加图外的进度项（防御后端返回未知 id）
      ;(this.graph.nodes || []).forEach((n) => {
        if (nodeProgress[n.id]) pushNode(n.id, nodeProgress[n.id])
      })
      Object.keys(nodeProgress).forEach((id) => {
        if (!seen.has('n:' + id)) pushNode(id, nodeProgress[id])
      })
      ;(this.graph.edges || []).forEach((e) => {
        if (edgeProgress[e.id]) pushEdge(e.id, edgeProgress[e.id])
      })
      Object.keys(edgeProgress).forEach((id) => {
        if (!seen.has('e:' + id)) pushEdge(id, edgeProgress[id])
      })
      // 兜底：后端只给 steps 时按 steps 顺序渲染
      if (!entries.length && Array.isArray(progress.steps)) {
        progress.steps.forEach((step, index) => {
          const kind = step.kind === 'edge' ? 'edge' : 'node'
          entries.push({
            key: (step.stepId || step.id || 'step') + ':' + index,
            kind,
            id: step.id,
            status: step.status,
            rtt: step.rtt,
            error: step.error,
            label: step.label || step.title || step.id || '步骤 ' + (index + 1),
            meta: proxyTopStepMeta(step.status)
          })
        })
      }
      return entries
    },
    progressTotal() {
      return this.progressEntries.length
    },
    progressDone() {
      return this.progressEntries.filter((item) => item.status === 'success').length
    },
    failedEntries() {
      return this.progressEntries.filter((item) => item.status === 'failed')
    }
  },
  watch: {
    active: {
      handler(value) {
        if (value) this.ensureLoaded()
        else this.stopAutoRefresh()
      },
      immediate: true
    },
    // 选中计划边后把探测目标同步到工具条编辑框
    selectedEdgeId() {
      const edge = this.selectedPlannedEdge
      this.probeEdit = edge ? edge.probeTarget || edge.probe_target || '' : ''
    }
  },
  mounted() {
    window.addEventListener('keydown', this.onKeydown)
  },
  beforeUnmount() {
    window.removeEventListener('keydown', this.onKeydown)
    this.stopPoll()
    this.stopAutoRefresh()
  },
  methods: {
    /** 首次进入时拉图；之后每次进入都静默刷新一次，保证转发台账变化可见。 */
    ensureLoaded() {
      if (this.autoRefresh && !this.autoTimer) this.startAutoRefresh()
      this.restoreWorker()
      // 本地有未保存改动时不要用后端图覆盖（切页签来回不丢草稿）
      if (this.dirty && this.loaded) return
      this.loadGraph({ silent: this.loaded })
    },
    /**
     * 恢复编排上下文：优先沿用上次使用的在线节点。
     *
     * 只有一个在线代理节点时自动选中，避免「进页面发现保存/开始建立全是灰的，
     * 还要先去下拉框点一下」；多个在线节点时保留「全部」只读总览，由操作员选。
     */
    restoreWorker() {
      if (this.worker) {
        this.lastWorker = this.worker
        return
      }
      const online = this.onlineWorkers
      if (!online.length) return
      const saved = readWorkerPref()
      const hit = online.find((w) => w.name === saved)
      const picked = hit || (online.length === 1 ? online[0] : null)
      if (!picked) return
      this.worker = picked.name
      this.lastWorker = picked.name
      saveWorkerPref(picked.name)
    },
    /** 未选单节点时点「选节点开始编排」的快捷按钮。 */
    pickWorker(name) {
      if (!name || this.worker === name) return
      this.worker = name
      this.onWorkerChange()
    },
    /** 手动刷新：有未保存改动时先确认，避免静默丢弃本地编排。 */
    async refreshGraph() {
      if (this.dirty) {
        try {
          await this.$confirm('刷新会丢弃画布上未保存的编排改动，确认刷新？', '刷新确认', {
            type: 'warning',
            confirmButtonText: '确认刷新',
            cancelButtonText: '取消'
          })
        } catch (e) {
          return
        }
      }
      this.loadGraph()
    },
    async loadGraph(options = {}) {
      this.loading = true
      try {
        const data = await getProxyTopGraph(this.worker, { silent: !!options.silent })
        this.graph = data
        this.plan = data.plan
        this.loaded = true
        this.dirty = false
        if (this.selectedEdgeId && !(this.graph.edges || []).some((e) => e.id === this.selectedEdgeId)) {
          this.selectedEdgeId = ''
        }
        if (this.plan.status === 'running') this.schedulePoll()
        else this.stopPoll()
      } catch (e) {
        // 错误提示由请求层统一给出；保持当前图，避免把画布清空
      } finally {
        this.loading = false
      }
    },
    /** 切换编排的代理节点：有未保存改动先确认，确认后重置画布并记忆选择。 */
    async onWorkerChange() {
      // 正在建立时画布已锁定，节点选择也一并锁住（避免把执行中的图切走）
      if (this.locked) return
      if (this.dirty && this.loaded) {
        try {
          await this.$confirm('切换代理节点会丢弃画布上未保存的编排改动，确认切换？', '切换确认', {
            type: 'warning',
            confirmButtonText: '确认切换',
            cancelButtonText: '取消'
          })
        } catch (e) {
          // 取消：把下拉框退回切换前的节点
          this.worker = this.lastWorker || ''
          return
        }
      }
      this.lastWorker = this.worker
      saveWorkerPref(this.worker)
      this.stopPoll()
      this.selectedEdgeId = ''
      this.focusNodeId = ''
      this.plan = proxyTopPlanView({})
      this.graph = emptyGraph()
      this.loadGraph().then(() => {
        // 切换代理节点后图结构完全变化，重置画布视图
        this.$nextTick(() => {
          const graph = this.$refs.graph
          if (graph && typeof graph.fit === 'function') graph.fit()
        })
      })
    },
    onAutoRefreshChange(value) {
      if (value) this.startAutoRefresh()
      else this.stopAutoRefresh()
    },
    startAutoRefresh() {
      this.stopAutoRefresh()
      this.autoTimer = setInterval(() => {
        if (!this.active || this.locked || this.loading || this.dirty) return
        this.loadGraph({ silent: true })
      }, AUTO_REFRESH_INTERVAL)
    },
    stopAutoRefresh() {
      if (this.autoTimer) {
        clearInterval(this.autoTimer)
        this.autoTimer = null
      }
    },
    schedulePoll(delay = POLL_INTERVAL) {
      this.stopPoll()
      this.pollTimer = setTimeout(this.pollStatus, delay)
    },
    stopPoll() {
      if (this.pollTimer) {
        clearTimeout(this.pollTimer)
        this.pollTimer = null
      }
    },
    /** 轮询编排状态：running 时每 1.5s 拉一次，进入终态后停止并刷新图。 */
    async pollStatus() {
      this.pollTimer = null
      if (!this.worker) return
      try {
        const status = await getProxyTopStatus(this.worker, this.plan.id)
        this.plan = status
        if (status.status === 'running') {
          this.schedulePoll()
        } else {
          this.onRunFinished(status)
        }
      } catch (e) {
        // 静默轮询失败：任务仍处于 running 时退避重试
        if (this.plan.status === 'running') this.schedulePoll(POLL_INTERVAL * 2)
      }
    },
    onRunFinished(status) {
      if (status.status === 'success') {
        this.$message({ message: '建立完成', type: 'success' })
      } else if (status.status === 'failed') {
        this.resultVisible = true
      } else if (status.status === 'aborted') {
        this.$message({ message: '已终止', type: 'warning' })
      }
      this.loadGraph({ silent: true })
    },
    /** 生成本地草稿 id（仅用于本地图，不参与任何凭据/安全判定）。 */
    uid() {
      if (typeof crypto !== 'undefined' && crypto.randomUUID) return crypto.randomUUID()
      return Date.now().toString(36) + '-' + Math.random().toString(36).slice(2, 10)
    },
    /** 左侧列表的拖拽起点：把主机 JSON 塞进自定义类型，画布读同一类型。 */
    onHostDragStart(event, host) {
      if (this.locked) {
        event.preventDefault()
        return
      }
      const transfer = event && event.dataTransfer
      if (!transfer) return
      transfer.effectAllowed = 'copy'
      transfer.setData('x-proxy-host', JSON.stringify(host))
    },
    nodeById(id) {
      return (this.graph.nodes || []).find((n) => n.id === id) || null
    },
    isPlanned(hostId) {
      return (this.graph.nodes || []).some((n) => n.planned && (n.hostId || n.host_id) === hostId)
    },
    /** 从画布拖入主机（画布解析 dataTransfer 后回传 host + 画布坐标）。 */
    onDropHost(payload) {
      const data = payload || {}
      if (this.locked) {
        this.$message({ message: '正在建立，不可修改', type: 'warning' })
        return
      }
      if (!this.worker) {
        this.$message({ message: '请先在左侧选择单个代理节点，再拖入主机', type: 'warning' })
        return
      }
      const host = data.host || data
      if (!host || (!host.hostId && !host.host_id)) {
        this.$message({ message: '无法识别拖入的主机', type: 'warning' })
        return
      }
      this.addHost(host, Number(data.x) || 0, Number(data.y) || 0)
    },
    /** 勾选主机：在画布内自动铺开一个空位生成待建节点；取消勾选则移除。 */
    toggleHost(host, checked) {
      if (this.locked || !this.worker) return
      if (!checked) {
        this.removePlannedHost(host.hostId || host.host_id)
        return
      }
      const slot = this.nextPlannedSlot()
      this.addHost(host, slot.x, slot.y)
    },
    /**
     * 待建节点的落点：统一铺在已有拓扑下方，按 3 列排布。
     *
     * 之前从画布左上角 (120, 90) 开始铺，第一台待建主机会正好压在代理节点卡片上；
     * 现在以真实节点的最大 y 为基准往下排，既不遮挡已建拓扑，也保持阅读顺序。
     */
    nextPlannedSlot() {
      const nodes = this.graph.nodes || []
      const realMaxY = nodes
        .filter((n) => !n.planned)
        .reduce((max, n) => Math.max(max, Number(n.y) || 0), 90)
      const planned = nodes.filter((n) => n.planned).length
      return {
        x: 120 + (planned % 3) * 240,
        y: realMaxY + 150 + Math.floor(planned / 3) * 150
      }
    },
    toggleAll(checked) {
      for (const h of this.filteredHosts) {
        if (checked !== this.isPlanned(h.hostId)) this.toggleHost(h, checked)
      }
    },
    /** 移除一个待建主机节点及其验证关系（避免留下端点缺失的边）。 */
    removePlannedHost(hostId) {
      const node = (this.graph.nodes || []).find((n) => n.planned && (n.hostId || n.host_id) === hostId)
      if (!node) return
      const nodes = this.graph.nodes.filter((n) => n.id !== node.id)
      const edges = (this.graph.edges || []).filter((e) => !(e.planned && (e.from === node.id || e.to === node.id)))
      this.graph = { ...this.graph, nodes, edges }
      if (this.selectedEdgeId && !edges.some((e) => e.id === this.selectedEdgeId)) this.selectedEdgeId = ''
      if (this.probeForm.from === node.id) this.probeForm.from = ''
      if (this.probeForm.to === node.id) this.probeForm.to = ''
      this.dirty = true
    },
    addHost(host, x, y) {
      const node = proxyPlanNode(host, x, y, 'plan:' + this.uid())
      node.worker = this.worker
      // 同一主机重复拖入时只保留一个计划节点
      const exists = (this.graph.nodes || []).some(
        (n) => n.planned && (n.hostId === node.hostId || n.id === node.id)
      )
      if (exists) {
        this.$message({ message: '该主机已在画布中', type: 'info', duration: 1500 })
        return
      }
      this.graph = { ...this.graph, nodes: [...(this.graph.nodes || []), node] }
      this.focusNodeId = node.id
      this.dirty = true
    },
    /** 画布节点拖动结束：本地更新坐标（保存草稿时一并提交）。 */
    onNodeMove(payload) {
      if (this.locked) return
      const data = payload || {}
      const node = (this.graph.nodes || []).find((n) => n.id === data.id)
      if (!node) return
      node.x = Math.round(Number(data.x) || 0)
      node.y = Math.round(Number(data.y) || 0)
      this.dirty = true
    },
    /**
     * 建立一条验证关系（计划探测边，kind=probe）。
     *
     * 只允许主机之间；真实 attach/lateral 边由后端台账生成，不能手工新增。
     * probeTarget 为空时按目标平台取默认端口（Windows 445、Linux 22、其它 445）。
     */
    addProbeEdge(from, to, probeTarget) {
      if (this.locked || !this.worker) return false
      if (!from || !to || from.id === to.id) return false
      if (from.kind !== 'host' || to.kind !== 'host') {
        this.$message({ message: '只支持在主机之间建立验证关系', type: 'warning', duration: 2000 })
        return false
      }
      const duplicate = (this.graph.edges || []).some(
        (e) => e.planned && e.from === from.id && e.to === to.id
      )
      if (duplicate) {
        this.$message({ message: '这条验证关系已存在', type: 'info', duration: 1500 })
        return false
      }
      const edge = proxyPlanEdge(from, to, 'plan:e:' + this.uid(), probeTarget)
      this.graph = { ...this.graph, edges: [...(this.graph.edges || []), edge] }
      this.selectedEdgeId = edge.id
      this.dirty = true
      return true
    },
    /** 连通性验证表单：源主机 → 目标主机:端口。 */
    addProbeFromForm() {
      const from = this.nodeById(this.probeForm.from)
      const to = this.nodeById(this.probeForm.to)
      if (!from || !to) return
      const ip = to.localIp || (to.meta && to.meta.local_ip) || ''
      if (!ip) {
        this.$message({ message: '目标主机没有可用的内网地址，无法生成验证目标', type: 'warning' })
        return
      }
      const port = Number(this.probeForm.port) || defaultProbePort(to.os || (to.meta && to.meta.os))
      if (this.addProbeEdge(from, to, ip + ':' + port)) this.probeForm.port = ''
    },
    /** 画布拖线建边：与表单等价，走同一条去重与校验。 */
    onEdgeCreate(payload) {
      const data = payload || {}
      this.addProbeEdge(this.nodeById(data.from), this.nodeById(data.to), '')
    },
    onEdgeSelect(id) {
      this.selectedEdgeId = id || ''
    },
    /**
     * 修改选中验证关系的探测目标。
     *
     * 探测目标决定「从源主机经自己的代理探测哪个 host:port」，默认按目标平台
     * 生成（Windows 445 / Linux 22）；选中计划边后可在工具条直接改成别的端口。
     * 只改本地草稿，保存草稿或开始建立时才提交给 master。
     */
    applyProbeEdit() {
      const edge = this.selectedPlannedEdge
      if (!edge) return
      const target = String(this.probeEdit || '').trim()
      if (!validProbeTarget(target)) {
        this.$message({ message: '验证目标必须是 host:port（端口 1–65535）', type: 'error' })
        return
      }
      if (target === (edge.probeTarget || edge.probe_target || '')) return
      edge.probeTarget = target
      edge.probe_target = target
      edge.label = target
      this.dirty = true
      this.$message({ message: '验证目标已更新，保存草稿或开始建立后生效', type: 'success', duration: 2000 })
    },
    onEdgeDelete(id) {
      if (this.locked) return
      const edgeId = id || this.selectedEdgeId
      const edge = (this.graph.edges || []).find((e) => e.id === edgeId)
      if (!edge) return
      if (!edge.planned) {
        this.$message({ message: '真实代理链路不能删除，请到「代理列表」关闭对应转发', type: 'warning', duration: 2400 })
        return
      }
      this.graph = { ...this.graph, edges: (this.graph.edges || []).filter((e) => e.id !== edgeId) }
      if (this.selectedEdgeId === edgeId) this.selectedEdgeId = ''
      this.dirty = true
    },
    deleteSelectedEdge() {
      if (!this.selectedEdgeId) return
      this.onEdgeDelete(this.selectedEdgeId)
    },
    onNodeSelect(id) {
      this.focusNodeId = id || ''
      this.selectedEdgeId = ''
    },
    onKeydown(event) {
      if (event.key !== 'Delete' && event.key !== 'Backspace') return
      const target = event.target || {}
      const tag = (target.tagName || '').toUpperCase()
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target.isContentEditable) return
      if (!this.selectedEdgeId || this.locked) return
      event.preventDefault()
      this.deleteSelectedEdge()
    },
    /**
     * 本地图 -> 保存/执行的提交载荷。
     *
     * 节点全部提交（既有节点只为上报位置，master 合并草稿时会跳过已存在台账节点）；
     * 边只提交计划边（kind=probe）：真实 attach/lateral 边由 master 从台账重建，
     * 回存会在下一次 graph 合并时产生重复边。
     */
    buildPlanGraph() {
      const nodes = (this.graph.nodes || []).map((n) => ({
        id: n.id,
        kind: n.kind,
        worker: n.worker || this.worker,
        name: n.name,
        host_id: n.hostId || n.host_id || '',
        x: Math.round(Number(n.x) || 0),
        y: Math.round(Number(n.y) || 0),
        meta: n.meta || {},
        planned: !!n.planned
      }))
      const edges = (this.graph.edges || [])
        .filter((e) => e.planned)
        .map((e) => ({
          id: e.id,
          from: e.from,
          to: e.to,
          kind: e.kind,
          probe_target: e.probeTarget || e.probe_target || '',
          planned: true,
          status: 'pending',
          label: e.label || ''
        }))
      return { nodes, edges }
    },
    async savePlan(options = {}) {
      if (this.locked) {
        this.$message({ message: '正在建立，不可修改（请先终止任务）', type: 'warning' })
        return false
      }
      if (!this.worker) {
        this.$message({ message: '请先在左侧选择单个代理节点', type: 'warning' })
        return false
      }
      const graph = this.buildPlanGraph()
      if (!graph.nodes.length) {
        if (!options.silent) this.$message({ message: '画布为空，请先在左侧勾选待建主机', type: 'warning' })
        return false
      }
      const nodeIds = new Set(graph.nodes.map((n) => n.id))
      const dangling = graph.edges.find((e) => !nodeIds.has(e.from) || !nodeIds.has(e.to))
      if (dangling) {
        this.$message({ message: '存在端点缺失的验证关系，请删除后重试', type: 'error' })
        return false
      }
      this.saving = true
      try {
        const res = await saveProxyTopPlan({
          worker: this.worker,
          name: this.plan.name || '代理编排',
          graph
        })
        this.plan = {
          ...this.plan,
          id: res.planId || this.plan.id,
          name: (res.plan && res.plan.name) || this.plan.name || '代理编排',
          status: 'draft',
          error: '',
          // 保存草稿会让后端清空进度；本地同步清掉，避免残留上一轮执行进度
          progress: normalizeProxyTopProgress({})
        }
        if (!options.silent) this.$message({ message: '草稿已保存', type: 'success' })
        this.dirty = false
        return true
      } catch (e) {
        return false
      } finally {
        this.saving = false
      }
    },
    async runPlan() {
      if (!this.worker) {
        this.$message({ message: '请先在左侧选择单个代理节点', type: 'warning' })
        return
      }
      if (!this.canEdit) {
        this.$message({ message: '当前状态不可开始建立', type: 'warning' })
        return
      }
      const plannedNodes = (this.graph.nodes || []).filter((n) => n.planned)
      const plannedEdges = (this.graph.edges || []).filter((e) => e.planned)
      if (!plannedNodes.length && !plannedEdges.length) {
        this.$message({ message: '画布上没有待建主机或验证关系，请先在左侧勾选主机', type: 'warning' })
        return
      }
      // 只拦「填了但不是 host:port」的目标；留空交给后端按目标平台生成默认值
      const badEdge = plannedEdges.find((e) => {
        const target = String(e.probeTarget || e.probe_target || '').trim()
        return target && !validProbeTarget(target)
      })
      if (badEdge) {
        this.selectedEdgeId = badEdge.id
        this.$message({ message: '验证目标必须是 host:port，请先修正被选中的验证关系', type: 'error' })
        return
      }
      try {
        await this.$confirm(
          '开始建立会按图逐台创建 SOCKS5 代理并验证连通性，执行期间画布锁定。确认开始？',
          '开始建立',
          { type: 'warning', confirmButtonText: '确认执行', cancelButtonText: '取消' }
        )
      } catch (e) {
        return
      }
      // 先落草稿再执行，保证 master 执行的是画布上的最新编排
      const saved = await this.savePlan({ silent: true })
      if (!saved) return
      try {
        const res = await runProxyTop(this.worker, this.plan.id)
        this.plan = {
          ...this.plan,
          id: res.planId || this.plan.id,
          status: res.status || 'running',
          error: '',
          progress: normalizeProxyTopProgress({})
        }
        this.$message({ message: '已开始建立', type: 'success' })
        this.schedulePoll()
      } catch (e) {
        // 错误提示由请求层统一给出
      }
    },
    async abortRun() {
      try {
        await this.$confirm(
          '终止会取消剩余步骤，并尽力删除本次建立的资源、把图恢复为执行前状态。确认终止？',
          '终止任务',
          { type: 'warning', confirmButtonText: '确认终止', cancelButtonText: '取消' }
        )
      } catch (e) {
        return
      }
      this.stopPoll()
      try {
        await abortProxyTop(this.worker, this.plan.id)
        this.$message({ message: '已终止', type: 'warning' })
      } finally {
        await this.loadGraph({ silent: true })
      }
    },
    async restorePlan() {
      if (!this.worker) return
      try {
        await this.$confirm(
          '将删除本次建立的转发与级联，并把图恢复为执行前快照，确认撤销？',
          '撤销本次改动',
          { type: 'warning', confirmButtonText: '确认恢复', cancelButtonText: '取消' }
        )
      } catch (e) {
        return
      }
      this.resultVisible = false
      this.stopPoll()
      try {
        await restoreProxyTop(this.worker, this.plan.id)
        this.$message({ message: '已撤销本次改动', type: 'success' })
      } finally {
        await this.loadGraph({ silent: true })
      }
    },
    /** 失败结果面板里的「修改后重试」：关闭面板，画布已按 failed 状态解锁。 */
    modifyPlan() {
      this.resultVisible = false
      this.$message({ message: '可直接在左侧或画布上修改后重新建立', type: 'info', duration: 2200 })
    },
    platformLabel(os) {
      const text = String(os || '').toLowerCase()
      if (text.includes('windows')) return 'Windows'
      if (text.includes('linux')) return 'Linux'
      return os ? String(os) : '未知'
    }
  }
}
</script>

<style scoped>
.proxy-top {
  height: 100%;
  min-height: 0;
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.top-toolbar {
  flex: none;
  padding: 12px 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.tt-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px 18px;
}
.tt-stats-left {
  margin-left: 0;
}
.tt-stats {
  display: flex;
  align-items: center;
  gap: 16px;
  margin-left: auto;
  font-size: 12.5px;
  color: var(--c2-text-3);
}
.s-item b {
  font-size: 15px;
  color: var(--c2-text);
  margin-right: 2px;
}
.s-item.on b {
  color: var(--c2-primary);
}
.s-item.socks5 b {
  color: var(--c2-info);
}
.tt-actions {
  border-top: 1px dashed var(--c2-border);
  padding-top: 10px;
}
.tt-status {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  font-size: 12px;
}
.tt-error {
  color: var(--c2-danger);
  max-width: 420px;
}
/* 选中验证关系后的探测目标编辑行 */
.tt-probe {
  display: flex;
  align-items: center;
  gap: 6px;
}
.tt-probe-label {
  flex: none;
  font-size: 12px;
  color: var(--c2-text-3);
}
.tt-probe-input {
  width: 170px;
}
.tt-buttons {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
  margin-left: auto;
}
.top-body {
  flex: 1 1 auto;
  min-height: 0;
  display: flex;
  gap: 14px;
}
.host-rail {
  width: 300px;
  flex: none;
  display: flex;
  flex-direction: column;
  min-height: 0;
}
.rail-head {
  flex: none;
  padding: 12px;
  border-bottom: 1px solid var(--c2-border);
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.rail-title {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13.5px;
  font-weight: 600;
}
.rail-title .dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--c2-primary);
  box-shadow: 0 0 0 3px var(--c2-primary-a);
}
.rail-list {
  flex: 1 1 auto;
  min-height: 80px;
  overflow: auto;
  padding: 8px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.rail-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 10px;
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius-sm);
  background: var(--c2-panel-2);
  cursor: grab;
  transition: border-color 0.15s, background 0.15s;
}
.rail-item:hover {
  border-color: var(--c2-border-strong);
  background: var(--c2-hover);
}
.rail-item:active {
  cursor: grabbing;
}
.ri-main {
  flex: 1 1 auto;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.ri-name {
  font-size: 12.5px;
  color: var(--c2-text);
}
.ri-ip {
  font-size: 11px;
  color: var(--c2-text-2);
}
.rail-empty {
  padding: 28px 12px;
  text-align: center;
  color: var(--c2-text-3);
  font-size: 12.5px;
}
.rail-foot {
  flex: none;
  padding: 8px 12px;
  border-top: 1px solid var(--c2-border);
  font-size: 11.5px;
  color: var(--c2-text-3);
  line-height: 1.5;
}
.step {
  display: flex;
  align-items: center;
  gap: 8px;
}
.step-no {
  flex: none;
  width: 18px;
  height: 18px;
  border-radius: 50%;
  background: var(--c2-primary-a);
  color: var(--c2-primary);
  font-size: 11px;
  line-height: 18px;
  text-align: center;
}
.step-label {
  font-size: 12.5px;
  color: var(--c2-text);
}
.rail-all {
  margin-left: auto;
}
/* 未选单节点时的一键进入编辑上下文入口 */
.rail-quick {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 2px 8px;
}
.rail-quick-label {
  font-size: 11.5px;
  color: var(--c2-text-3);
}
.rail-tip {
  font-size: 11.5px;
  line-height: 1.5;
  color: var(--c2-text-3);
}
.rail-form {
  flex: none;
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px 12px 0;
  border-top: 1px solid var(--c2-border);
}
.rf-row {
  display: flex;
  align-items: center;
  gap: 6px;
}
.rf-row .el-select {
  flex: 1 1 0;
  min-width: 0;
}
.rf-arrow {
  flex: none;
  color: var(--c2-text-3);
}
.rf-port {
  flex: none;
  width: 76px;
}
.canvas-wrap {
  flex: 1 1 auto;
  min-width: 0;
  min-height: 420px;
  position: relative;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.canvas-graph {
  flex: 1 1 auto;
  min-height: 0;
}
.lock-banner {
  flex: none;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 14px;
  border-bottom: 1px solid var(--c2-warn-a);
  background: var(--c2-warn-a);
  font-size: 12.5px;
  color: var(--c2-warn);
}
.lock-text {
  flex: 1 1 auto;
  min-width: 0;
}
.progress-dock {
  position: absolute;
  left: 14px;
  right: 14px;
  bottom: 14px;
  max-height: 42%;
  display: flex;
  flex-direction: column;
  border: 1px solid var(--c2-border-light);
  border-radius: var(--c2-radius);
  background: rgba(12, 17, 24, 0.94);
  box-shadow: var(--c2-shadow);
  overflow: hidden;
}
.pd-head {
  flex: none;
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 12px;
  border-bottom: 1px solid var(--c2-border);
}
.pd-title {
  font-size: 13px;
  font-weight: 600;
}
.pd-sum {
  margin-left: auto;
  font-size: 12px;
}
.pd-list {
  flex: 1 1 auto;
  min-height: 0;
  overflow: auto;
  padding: 6px 12px 10px;
}
.pd-step {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 5px 0;
  border-bottom: 1px dashed var(--c2-border);
  font-size: 12px;
}
.pd-step:last-child {
  border-bottom: none;
}
.pd-kind {
  flex: none;
  color: var(--c2-text-3);
}
.pd-name {
  flex: 1 1 auto;
  min-width: 0;
  color: var(--c2-text);
}
.pd-rtt {
  flex: none;
  color: var(--c2-info);
  font-size: 11px;
}
.pd-err {
  flex: 0 1 40%;
  color: var(--c2-danger);
  font-size: 11px;
}
.pd-dot {
  flex: none;
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--c2-text-3);
}
.pd-dot.running {
  background: var(--c2-info);
  box-shadow: 0 0 0 3px var(--c2-info-a);
  animation: pd-pulse 1.1s ease-in-out infinite;
}
.pd-dot.success {
  background: var(--c2-primary);
}
.pd-dot.failed {
  background: var(--c2-danger);
  box-shadow: 0 0 0 3px var(--c2-danger-a);
  animation: pd-pulse 0.7s ease-in-out infinite;
}
.pd-dot.aborted,
.pd-dot.skipped {
  background: var(--c2-warn);
}
@keyframes pd-pulse {
  0%,
  100% {
    opacity: 1;
  }
  50% {
    opacity: 0.45;
  }
}
.result-list {
  margin-top: 12px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-height: 320px;
  overflow: auto;
}
.result-item {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  padding: 8px 10px;
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius-sm);
  background: var(--c2-panel-2);
}
@media (max-width: 1100px) {
  .proxy-top {
    height: auto;
  }
  .top-body {
    flex-direction: column;
  }
  .host-rail {
    width: 100%;
    max-height: 240px;
  }
  .canvas-wrap {
    min-height: 520px;
  }
  .tt-stats {
    margin-left: 0;
    width: 100%;
    justify-content: space-between;
    gap: 8px;
  }
  .tt-buttons {
    margin-left: 0;
  }
}
@media (max-width: 720px) {
  .tt-row {
    gap: 8px;
  }
  .tt-item {
    width: 100%;
  }
  .tt-item .el-select {
    width: 100% !important;
  }
  .progress-dock {
    max-height: 50%;
  }
}
</style>
