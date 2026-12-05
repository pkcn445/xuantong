<!--
  网络拓扑画布（主机管理 · 网络拓扑 Tab）。

  纯前端自绘渲染：分层树布局与等距 3D 图标来自 api/normalize.js。根容器
  position:relative，节点是绝对定位的 HTML（立体图标 + 标签），边是覆盖层内联
  SVG 的三次贝塞尔 path；所有图形元素都放在 .htg-world 里，统一用
  transform: translate + scale 做缩放 / 平移。

  动画特效（画布右上角「✦」可整体关闭，写 localStorage 跨会话记忆，并尊重系统
  prefers-reduced-motion）：
    ① 活跃链路：常亮 + 呼吸底光 + 沿贝塞尔路径移动的发光粒子（方向 = 投递方向）；
    ② 待接入链路：虚线「蚂蚁线」流动 + 慢速粒子；
    ③ 在线节点：角色色呼吸光晕；待接入目标：旋转虚线环；
    ④ 首次渲染 / 刷新新增：节点错峰淡入；刷新时新增或在线态翻转的节点闪一下；
    ⑤ 悬停节点 / 链路：抬起图标 + 详情摘要卡片。
-->
<template>
  <div class="topology" :class="{ 'is-motion-off': !motionOn }">
    <!-- 工具条：监听器 / 聚焦 / 定位 / 刷新 / 统计 -->
    <div class="panel">
      <div class="panel-body topo-bar">
        <div class="lb-item">
          <span class="lb-label">监听器节点</span>
          <node-select
            v-model="worker"
            kind="listener"
            placeholder="全部监听器节点"
            style="width: 230px"
            @change="load"
          />
        </div>
        <div class="lb-item">
          <span class="lb-label">聚焦</span>
          <el-radio-group v-model="focus" size="small">
            <el-radio-button value="all">全部</el-radio-button>
            <el-radio-button value="direct">仅直连</el-radio-button>
            <el-radio-button value="lateral">仅内网</el-radio-button>
          </el-radio-group>
        </div>
        <div class="lb-item topo-locate">
          <el-input
            v-model="keyword"
            size="small"
            clearable
            prefix-icon="el-icon-search"
            placeholder="定位主机 / IP / 备注"
            style="width: 200px"
            @input="onKeywordInput"
          />
          <span v-if="keywordTrim" class="locate-hint">命中 <b class="mono">{{ matchCount }}</b> 台</span>
        </div>
        <div class="lb-item">
          <el-button size="small" icon="el-icon-refresh" :loading="loading" @click="load">刷新</el-button>
          <el-switch v-model="autoRefresh" size="small" active-text="自动刷新" @change="onAutoRefreshChange" />
          <span class="refresh-meta mono">{{ lastLoadedText }}</span>
        </div>
        <div class="lb-stats">
          <span class="s-item"><b class="mono">{{ stat.hosts || 0 }}</b> 台主机</span>
          <span class="s-item on"><b class="mono">{{ stat.online || 0 }}</b> 在线</span>
          <span class="s-item direct"><b class="mono">{{ stat.direct || 0 }}</b> 直连</span>
          <span class="s-item lateral"><b class="mono">{{ stat.leaves || 0 }}</b> 内网</span>
          <span class="s-item depth"><b class="mono">L{{ stat.max_depth || 0 }}</b> 最深</span>
          <span class="s-item"><b class="mono">{{ stat.links || 0 }}</b> 条链路</span>
          <span class="s-item active"><b class="mono">{{ stat.active_links || 0 }}</b> 活跃</span>
          <span class="s-item pending"><b class="mono">{{ stat.pending || 0 }}</b> 待接入</span>
        </div>
      </div>
      <div class="topo-hint">
        <span class="hint-title">图标即角色</span>
        <span class="hi"><i class="ico" v-html="icon('direct')"></i>3D 显示器 = 直连入口</span>
        <span class="hi"><i class="ico" v-html="icon('lateral')"></i>3D 机柜 = 内网主机</span>
        <span class="hi"><i class="ico" v-html="icon('orphan')"></i>悬浮模块 = 孤儿内网</span>
        <span class="hi"><i class="ico" v-html="icon('target')"></i>靶盘 = 待接入目标</span>
        <span class="hi muted">角标实心球 = 在线，虚线环 = 离线 / 待接入；边标签 = 传输 · 投递技术</span>
      </div>
    </div>

    <!-- 提示条：被跳过的节点 / 规模截断 -->
    <el-alert
      v-if="truncated"
      type="warning"
      show-icon
      :closable="false"
      class="topo-alert"
      title="节点规模超过上限，已省略图形数据"
      description="请在上方选择单个监听器节点后重试。"
    />
    <el-alert
      v-else-if="skipped.length"
      type="info"
      show-icon
      :closable="false"
      class="topo-alert"
      title="部分节点的数据未能采集或已降级"
      :description="skipped.join('；')"
    />

    <!-- 关系图 -->
    <div class="panel topo-panel">
      <div class="panel-body tight topo-canvas">
        <div
          ref="viewport"
          class="htg-viewport"
          :class="{ 'is-panning': !!pan }"
          @pointerdown="onCanvasPointerDown"
          @wheel.prevent="onWheel"
          @dblclick="onCanvasDblClick"
        >
          <!-- 世界层：统一缩放 / 平移 -->
          <div class="htg-world" :style="worldStyle">
            <!-- 边覆盖层 -->
            <svg
              class="htg-edges"
              :width="world.w"
              :height="world.h"
              :viewBox="'0 0 ' + world.w + ' ' + world.h"
              aria-hidden="true"
            >
              <defs>
                <marker id="htg-arrow-active" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto">
                  <path d="M0 0 L10 5 L0 10 z" fill="#12d89a" />
                </marker>
                <marker id="htg-arrow-pending" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto">
                  <path d="M0 0 L10 5 L0 10 z" fill="#38bdf8" />
                </marker>
                <marker id="htg-arrow-offline" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto">
                  <path d="M0 0 L10 5 L0 10 z" fill="#f5a524" />
                </marker>
                <marker id="htg-arrow-orphaned" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto">
                  <path d="M0 0 L10 5 L0 10 z" fill="#f5a524" />
                </marker>
                <marker id="htg-arrow-closed" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto">
                  <path d="M0 0 L10 5 L0 10 z" fill="#5f6f85" />
                </marker>
                <marker id="htg-arrow-expired" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto">
                  <path d="M0 0 L10 5 L0 10 z" fill="#5f6f85" />
                </marker>
              </defs>
              <g v-for="edge in renderEdges" :key="edge.id" class="htg-edge-group" :class="edge.classes">
                <!-- 活跃边底光：加宽半透明描边，衬托流动粒子 -->
                <path v-if="edge.glow" class="htg-edge-glow" :d="edge.path" />
                <path
                  class="htg-edge"
                  :d="edge.path"
                  :style="{ stroke: edge.style.color, strokeWidth: edge.style.width + 'px', strokeDasharray: edge.dash }"
                  :marker-end="edge.marker"
                />
                <!-- 沿路径移动的发光粒子：方向 = 投递方向（父级 -> 子级） -->
                <circle
                  v-for="pt in edge.particles"
                  :key="'p-' + edge.id + '-' + pt.key"
                  class="htg-edge-flow"
                  :class="'flow-' + pt.tone"
                  r="2.8"
                >
                  <animateMotion :dur="pt.dur" :begin="pt.begin" repeatCount="indefinite" :path="edge.path" />
                </circle>
                <path
                  class="htg-edge-hit"
                  :d="edge.path"
                  @pointerenter="showEdgeTip($event, edge.raw)"
                  @pointermove="moveTip"
                  @pointerleave="hideTip"
                />
              </g>
            </svg>

            <!-- 边标签：HTML 便于暗色主题下的文字与省略 -->
            <div
              v-for="edge in labelEdges"
              :key="'el-' + edge.id"
              class="htg-edge-label"
              :class="['is-' + edge.state, edge.dim ? 'is-dim' : '']"
              :style="{ left: edge.labelX + 'px', top: edge.labelY + 'px' }"
            >{{ edge.label }}</div>

            <!-- 节点：立体图标 + 标签 -->
            <div
              v-for="node in renderNodes"
              :key="node.id"
              class="htg-node"
              :class="node.classes"
              :style="node.style"
              @pointerenter="showNodeTip($event, node)"
              @pointermove="moveTip"
              @pointerleave="hideTip"
              @click="onNodeClick(node)"
            >
              <span v-if="node.online && !node.isTarget" class="htg-halo" />
              <span v-if="node.isTarget" class="htg-target-ring" />
              <span class="htg-icon" v-html="node.icon"></span>
              <div class="htg-label" :class="node.placement">
                <div class="htg-label-main">
                  <span class="htg-name ellipsis">{{ node.name }}</span>
                  <span class="htg-role" :class="'role-' + node.roleKey">{{ node.roleLabel }}</span>
                  <span v-if="!node.online && !node.isTarget" class="htg-offline">离线</span>
                </div>
                <div v-if="node.addr && node.addr !== node.name" class="htg-addr mono">{{ node.addr }}</div>
              </div>
            </div>
          </div>

          <!-- 空态引导 -->
          <div v-if="!hasData" class="htg-empty" @pointerdown.stop>
            <el-empty :description="emptyText" :image-size="84" />
            <div v-if="!worker && !loading" class="htg-empty-guide">选择单个监听器节点可查看该节点下的拓扑</div>
          </div>

          <!-- 定位关键字无命中 -->
          <div v-if="hasData && keywordTrim && !matchCount" class="htg-nomatch">
            没有匹配「{{ keywordTrim }}」的主机
          </div>

          <!-- 刷新失败提示：保留上次成功结果，不把画布清空 -->
          <div v-if="loadError" class="htg-error">{{ loadError }} · 已保留上次成功结果</div>

          <!-- 缩放 / 适配视图 / 动效开关 -->
          <div class="htg-zoom" @pointerdown.stop @dblclick.stop>
            <button class="htg-ctrl" type="button" title="放大" @click="zoomBy(1)">+</button>
            <span class="htg-zoom-pct mono">{{ zoomPercent }}</span>
            <button class="htg-ctrl" type="button" title="缩小" @click="zoomBy(-1)">−</button>
            <button class="htg-ctrl" type="button" title="适配视图（双击空白处同效）" @click="fit">
              <el-icon><FullScreen /></el-icon>
            </button>
            <button
              class="htg-ctrl htg-ctrl-motion"
              :class="{ 'is-on': motionOn }"
              type="button"
              :title="motionOn ? '关闭动画特效' : '开启动画特效'"
              :aria-pressed="motionOn ? 'true' : 'false'"
              @click="toggleMotion"
            >✦</button>
          </div>

          <!-- 节点 / 链路悬停详情 -->
          <div v-if="tip" class="htg-tip" :style="{ left: tip.x + 'px', top: tip.y + 'px' }" v-html="tip.html"></div>
        </div>
      </div>

      <div v-if="hasData" class="topo-legend">
        <span class="lg"><i class="ico" v-html="icon('direct')"></i>直连主机（回连监听器）</span>
        <span class="lg"><i class="ico" v-html="icon('lateral')"></i>内网主机（经父级链路）</span>
        <span class="lg"><i class="ico" v-html="icon('orphan')"></i>孤儿内网（父级链路已断）</span>
        <span class="lg"><i class="ico" v-html="icon('target')"></i>投递目标（未接入）</span>
        <span class="lg"><i class="ico" v-html="icon('direct', false)"></i>离线（保留角色实体，仅换配色）</span>
        <span class="lg"><i class="line active"></i>活跃链路</span>
        <span class="lg"><i class="line pending"></i>待接入</span>
        <span class="lg"><i class="line closed"></i>已关闭 / 过期</span>
        <span v-if="motionOn" class="lg motion">✦ 粒子方向 = 投递方向</span>
      </div>
    </div>
  </div>
</template>

<script>
import NodeSelect from '@/components/NodeSelect.vue'
import { fetchTopologyGraph } from '@/api/topology'
import {
  buildTopologyScene,
  topologyIconSvg,
  topologyNodeTip,
  topologyEdgeTip
} from '@/api/normalize'
import responsive from '@/mixins/responsive'

/** 动效偏好键：关闭后不再渲染流动粒子，静态线型与状态角标保留。 */
const MOTION_PREF_KEY = 'xt_host_topology_motion'

/** 画布缩放范围。 */
const SCALE_MIN = 0.2
const SCALE_MAX = 2.5

/** 拓扑自动刷新周期。 */
const AUTO_REFRESH_MS = 30000

/** 流动粒子速度（世界坐标 px/秒）：待接入边更慢，体现「还没接上」。 */
const FLOW_SPEED = { active: 105, pending: 58 }

/** 读取动效偏好：默认开启；未显式设置时跟随系统「减少动效」。 */
function readMotionPreference() {
  try {
    if (typeof window === 'undefined') return true
    const saved = window.localStorage.getItem(MOTION_PREF_KEY)
    if (saved === '0') return false
    if (saved === '1') return true
    if (typeof window.matchMedia === 'function' && window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      return false
    }
  } catch (e) {
    // 隐私模式等拿不到 localStorage：按默认开启处理
  }
  return true
}

/** 记忆动效偏好；存储失败只影响跨会话记忆，不影响本次会话。 */
function saveMotionPreference(on) {
  try {
    if (typeof window !== 'undefined') window.localStorage.setItem(MOTION_PREF_KEY, on ? '1' : '0')
  } catch (e) {
    /* 忽略 */
  }
}

/** Unix 毫秒 -> HH:MM:SS（刷新时间提示）。 */
function clockText(ts) {
  const d = new Date(ts || 0)
  if (!ts) return ''
  const pad = (n) => String(n).padStart(2, '0')
  return pad(d.getHours()) + ':' + pad(d.getMinutes()) + ':' + pad(d.getSeconds())
}

export default {
  name: 'TopologyGraph',
  components: { NodeSelect },
  mixins: [responsive],
  props: {
    // active 为 false 时停止轮询（Tab 切走即停）。
    active: { type: Boolean, default: true }
  },
  data() {
    return {
      worker: '',
      loading: false,
      autoRefresh: true,
      // focus 只改变呈现，不重新请求数据：非聚焦角色淡化但保留位置。
      focus: 'all',
      // keyword 是本机定位：只淡化不删节点，回车/输入后自动居中首个命中。
      keyword: '',
      timer: null,
      lastLoadedAt: 0,
      loadError: '',
      // 视图变换：世界坐标 * scale + (tx, ty) = 视口坐标
      view: { w: 960, h: 560 },
      scale: 1,
      tx: 0,
      ty: 0,
      pan: null,
      tip: null,
      // 数据刷新后「新增 / 在线态翻转」的节点 id，闪一下提示变化（几秒后清空）。
      freshIds: [],
      hasFitted: false,
      motionOn: readMotionPreference(),
      graph: { nodes: [], edges: [], stats: {}, skipped: [], truncated: false }
    }
  },
  computed: {
    stat() {
      return this.graph.stats || {}
    },
    skipped() {
      return Array.isArray(this.graph.skipped) ? this.graph.skipped : []
    },
    truncated() {
      return !!this.graph.truncated
    },
    hasData() {
      return !this.truncated && (this.graph.nodes || []).length > 0
    },
    keywordTrim() {
      return String(this.keyword || '').trim()
    },
    /** 画布场景：坐标、角色、淡化状态、边路径与标签（纯函数，便于单测）。 */
    scene() {
      return buildTopologyScene(this.graph, { focus: this.focus, keyword: this.keywordTrim })
    },
    matchCount() {
      if (!this.keywordTrim) return 0
      return this.scene.nodes.filter((n) => n.matched).length
    },
    lastLoadedText() {
      return this.lastLoadedAt ? '更新于 ' + clockText(this.lastLoadedAt) : '未刷新'
    },
    emptyText() {
      if (this.loading) return '加载中…'
      if (this.worker) return '该监听器节点下暂无主机'
      return '暂无主机与横向链路数据'
    },
    world() {
      const b = this.scene.bounds || {}
      return { w: Math.max(1000, b.maxX || 1200), h: Math.max(560, b.maxY || 640) }
    },
    worldStyle() {
      return {
        transform: `translate(${this.tx}px, ${this.ty}px) scale(${this.scale})`,
        transformOrigin: '0 0'
      }
    },
    zoomPercent() {
      return Math.round(this.scale * 100) + '%'
    },
    /** 节点渲染模型：class / 位置 / 错峰入场延迟都在这里算好，模板只做展示。 */
    renderNodes() {
      return this.scene.nodes.map((node) => {
        const classes = [
          'role-' + node.roleKey,
          node.isTarget ? 'is-target' : '',
          node.online ? 'is-online' : 'is-offline',
          node.dim ? 'is-dim' : '',
          this.keywordTrim && node.matched ? 'is-match' : '',
          this.freshIds.indexOf(node.id) >= 0 ? 'is-fresh' : ''
        ].filter(Boolean)
        return Object.assign({}, node, {
          classes,
          style: {
            left: node.x + 'px',
            top: node.y + 'px',
            width: node.iconSize + 'px',
            height: node.iconSize + 'px',
            // 入场 stagger：最多延后 420ms，避免大图里末尾节点等太久。
            '--htg-delay': Math.min(node.index * 35, 420) + 'ms'
          }
        })
      })
    },
    /** 边渲染模型：状态 class、箭头 marker、线型与粒子参数。 */
    renderEdges() {
      return this.scene.edges.map((edge) => {
        const classes = [
          'state-' + edge.state,
          edge.dim ? 'is-dim' : '',
          edge.state === 'active' ? 'is-active' : '',
          edge.state === 'pending' ? 'is-pending' : ''
        ].filter(Boolean)
        return Object.assign({}, edge, {
          classes,
          marker: 'url(#htg-arrow-' + this.markerKey(edge.state) + ')',
          dash: this.dashOf(edge.style.type),
          // 活跃边恒定加一层呼吸底光；粒子只在动效开启时渲染。
          glow: edge.state === 'active',
          particles: this.particlesOf(edge)
        })
      })
    },
    labelEdges() {
      return this.renderEdges.filter((e) => e.showLabel && e.label)
    }
  },
  watch: {
    active(val) {
      if (val) {
        this.load()
        this.startTimer()
      } else {
        this.stopTimer()
      }
    }
  },
  created() {
    this._boundMove = (e) => this.onPointerMove(e)
    this._boundUp = (e) => this.onPointerUp(e)
    this._pointerAttached = false
    // 是否已量到过非零视口（页签未激活时挂载会先量到 0，见 measureViewport）
    this._viewReady = false
    this._freshTimer = null
    this._keywordTimer = null
  },
  mounted() {
    this.measureViewport()
    if (typeof ResizeObserver !== 'undefined' && this.$refs.viewport) {
      this._resizeObserver = new ResizeObserver(() => this.measureViewport())
      this._resizeObserver.observe(this.$refs.viewport)
    }
    this.load()
    this.startTimer()
  },
  beforeUnmount() {
    this.stopTimer()
    this.detachPointer()
    if (this._freshTimer) clearTimeout(this._freshTimer)
    if (this._keywordTimer) clearTimeout(this._keywordTimer)
    if (this._resizeObserver) {
      this._resizeObserver.disconnect()
      this._resizeObserver = null
    }
  },
  methods: {
    /* ---------------- 数据 ---------------- */

    /**
     * 拉取聚合拓扑。
     *
     * 刷新失败时保留上次成功结果（只给可读错误），不把画布清空——操作员排障时
     * 最需要的是「上一次还能看到的拓扑」，而不是白屏。成功时对比上一次的主机
     * 状态，把新增 / 在线态翻转的节点标记成 is-fresh 闪一下。
     */
    async load() {
      this.loading = true
      try {
        const data = await fetchTopologyGraph(this.worker)
        const next = Object.assign(
          { nodes: [], edges: [], stats: {}, skipped: [], truncated: false },
          data || {}
        )
        const prev = this._prevNodes || null
        const prevIds = prev ? Array.from(prev.keys()) : []
        const nextIds = (next.nodes || []).map((n) => n && n.id).filter(Boolean)
        const overlap = prevIds.filter((id) => nextIds.indexOf(id) >= 0).length
        const fresh = []
        // 切换监听器范围会整张换图：用入场动画表达，不再逐点闪；同一范围刷新
        // 时才标记「新上线 / 新出现」的节点。
        if (prev && overlap > 0) {
          ;(next.nodes || []).forEach((n) => {
            if (!n || !n.id) return
            const old = prev.get(n.id)
            if (!old || !!old.online !== !!n.online) fresh.push(n.id)
          })
        }
        this._prevNodes = new Map(
          (next.nodes || []).filter((n) => n && n.id).map((n) => [n.id, n])
        )
        this.graph = next
        this.lastLoadedAt = Date.now()
        this.loadError = ''
        this.freshIds = fresh
        if (this._freshTimer) clearTimeout(this._freshTimer)
        if (fresh.length) {
          this._freshTimer = setTimeout(() => {
            this.freshIds = []
          }, 3200)
        }
        // 首次拿到数据或整体换图（切监听器）时适配视图；同一范围刷新保持当前视野。
        if (nextIds.length && (!this.hasFitted || overlap === 0)) {
          this.hasFitted = true
          this.$nextTick(() => this.fit())
        }
      } catch (e) {
        this.loadError = '拓扑数据刷新失败'
      } finally {
        this.loading = false
      }
    },
    startTimer() {
      this.stopTimer()
      if (!this.autoRefresh || !this.active) return
      this.timer = setInterval(() => {
        if (!this.active || this.loading || !this.autoRefresh) return
        if (typeof document !== 'undefined' && document.hidden) return
        this.load()
      }, AUTO_REFRESH_MS)
    },
    stopTimer() {
      if (this.timer) {
        clearInterval(this.timer)
        this.timer = null
      }
    },
    onAutoRefreshChange(val) {
      if (val) this.startTimer()
      else this.stopTimer()
    },

    /* ---------------- 视图变换 ---------------- */

    /** 记录视口尺寸（jsdom 下 clientWidth 为 0，给兜底值）。 */
    measureViewport() {
      const el = this.$refs.viewport
      const w = el && el.clientWidth ? el.clientWidth : 0
      const h = el && el.clientHeight ? el.clientHeight : 0
      this.view = { w: w || 960, h: h || 560 }
      // 页签未激活就挂载时先量到 0：拿到首个真实尺寸后补一次适配，避免右侧节点被裁。
      if (w > 0 && h > 0 && !this._viewReady) {
        this._viewReady = true
        if (this.scene.nodes.length) this.$nextTick(() => this.fit())
      }
    },
    viewportRect() {
      const el = this.$refs.viewport
      if (el && typeof el.getBoundingClientRect === 'function') {
        const rect = el.getBoundingClientRect()
        return { left: rect.left || 0, top: rect.top || 0 }
      }
      return { left: 0, top: 0 }
    },
    /** 适配视图：缩放 + 平移，把全部节点（含标签占位）装进视口。 */
    fit() {
      this.hasFitted = true
      const nodes = this.scene.nodes
      const view = this.view && this.view.w > 0 ? this.view : { w: 960, h: 560 }
      if (!nodes.length) {
        this.scale = 1
        this.tx = 0
        this.ty = 0
        return
      }
      const b = this.scene.bounds
      const pad = 40
      const scale = Math.min(
        1.15,
        Math.max(
          SCALE_MIN,
          Math.min((view.w - pad * 2) / Math.max(1, b.width), (view.h - pad * 2) / Math.max(1, b.height))
        )
      )
      this.scale = scale
      this.tx = pad + (view.w - pad * 2 - b.width * scale) / 2 - b.minX * scale
      this.ty = pad + (view.h - pad * 2 - b.height * scale) / 2 - b.minY * scale
    },
    /** 以视口坐标 (vx, vy) 为锚点缩放。 */
    zoomAt(factor, vx, vy) {
      const next = Math.min(SCALE_MAX, Math.max(SCALE_MIN, this.scale * factor))
      if (next === this.scale) return
      const wx = (vx - this.tx) / this.scale
      const wy = (vy - this.ty) / this.scale
      this.scale = next
      this.tx = vx - wx * next
      this.ty = vy - wy * next
    },
    zoomBy(dir) {
      this.zoomAt(dir > 0 ? 1.2 : 1 / 1.2, this.view.w / 2, this.view.h / 2)
    },
    /** 定位到指定节点（保持可读的缩放下限）。 */
    centerNode(node) {
      if (!node) return
      this.scale = Math.max(this.scale, 0.72)
      this.tx = this.view.w / 2 - node.x * this.scale
      this.ty = this.view.h / 2 - node.y * this.scale
    },
    onWheel(event) {
      const rect = this.viewportRect()
      const vx = (event && Number.isFinite(event.clientX) ? event.clientX : rect.left + this.view.w / 2) - rect.left
      const vy = (event && Number.isFinite(event.clientY) ? event.clientY : rect.top + this.view.h / 2) - rect.top
      this.zoomAt(event && event.deltaY < 0 ? 1.12 : 1 / 1.12, vx, vy)
    },
    /** 连接线动效开关：立即生效并记忆偏好（下次进入沿用）。 */
    toggleMotion() {
      this.motionOn = !this.motionOn
      saveMotionPreference(this.motionOn)
    },

    /* ---------------- 指针：平移画布 ---------------- */

    attachPointer() {
      if (this._pointerAttached) return
      window.addEventListener('pointermove', this._boundMove)
      window.addEventListener('pointerup', this._boundUp)
      this._pointerAttached = true
    },
    detachPointer() {
      if (!this._pointerAttached) return
      window.removeEventListener('pointermove', this._boundMove)
      window.removeEventListener('pointerup', this._boundUp)
      this._pointerAttached = false
    },
    /** 空白处按下：进入平移；节点 / 边 / 控件不处理。 */
    onCanvasPointerDown(event) {
      const target = event && event.target
      if (target && typeof target.closest === 'function') {
        const blocked = target.closest(
          '.htg-node, .htg-edge-hit, .htg-zoom, .htg-tip, .htg-empty, .htg-error, .htg-nomatch'
        )
        if (blocked) return
      }
      if (event && event.button != null && event.button !== 0) return
      if (event && typeof event.preventDefault === 'function') event.preventDefault()
      this.hideTip()
      this.pan = {
        startX: event && Number.isFinite(event.clientX) ? event.clientX : 0,
        startY: event && Number.isFinite(event.clientY) ? event.clientY : 0,
        originTx: this.tx,
        originTy: this.ty
      }
      this.attachPointer()
    },
    onPointerMove(event) {
      if (!this.pan) return
      const dx = (event && Number.isFinite(event.clientX) ? event.clientX : 0) - this.pan.startX
      const dy = (event && Number.isFinite(event.clientY) ? event.clientY : 0) - this.pan.startY
      this.tx = this.pan.originTx + dx
      this.ty = this.pan.originTy + dy
    },
    onPointerUp() {
      if (!this.pan) return
      this.pan = null
      this.detachPointer()
    },
    /** 空白处双击：适配视图（与右上角按钮等价）。 */
    onCanvasDblClick(event) {
      const target = event && event.target
      if (target && typeof target.closest === 'function') {
        const blocked = target.closest('.htg-node, .htg-edge-hit, .htg-zoom')
        if (blocked) return
      }
      this.fit()
    },

    /* ---------------- 交互 ---------------- */

    onNodeClick(node) {
      // 投递目标伪节点只是链路终点的可视化，没有主机详情可跳。
      if (!node || node.isTarget) return
      this.$router.push('/host/' + node.id)
    },
    onKeywordInput() {
      if (this._keywordTimer) clearTimeout(this._keywordTimer)
      this._keywordTimer = setTimeout(() => {
        this._keywordTimer = null
        if (!this.keywordTrim) return
        const hit = this.scene.nodes.find((n) => n.matched && !n.dim)
        if (hit) this.centerNode(hit)
      }, 220)
    },

    /* ---------------- tooltip ---------------- */

    tipPosition(event) {
      const rect = this.viewportRect()
      const cx = event && Number.isFinite(event.clientX) ? event.clientX : rect.left
      const cy = event && Number.isFinite(event.clientY) ? event.clientY : rect.top
      return {
        x: Math.min(cx - rect.left + 16, Math.max(8, this.view.w - 320)),
        y: Math.min(cy - rect.top + 16, Math.max(8, this.view.h - 140))
      }
    },
    showNodeTip(event, node) {
      if (!node) return
      this.tip = Object.assign(this.tipPosition(event), {
        html: topologyNodeTip(node.raw, {
          role: node.role,
          link: node.link,
          parentName: node.parentName,
          rootName: node.rootName
        })
      })
    },
    showEdgeTip(event, edge) {
      if (!edge) return
      this.tip = Object.assign(this.tipPosition(event), { html: topologyEdgeTip(edge) })
    },
    moveTip(event) {
      if (!this.tip) return
      const pos = this.tipPosition(event)
      this.tip.x = pos.x
      this.tip.y = pos.y
    },
    hideTip() {
      this.tip = null
    },

    /* ---------------- 渲染参数 ---------------- */

    // 图例与提示条复用图上节点的同一套图标，保证图例与图形永远对得上。
    icon(role, online = true) {
      return topologyIconSvg(role, { online })
    },
    markerKey(state) {
      return ['active', 'pending', 'offline', 'orphaned', 'closed', 'expired'].indexOf(state) >= 0
        ? state
        : 'closed'
    },
    dashOf(type) {
      if (type === 'dashed') return '6 5'
      if (type === 'dotted') return '2 4'
      return ''
    },
    /**
     * 沿边移动的发光粒子参数。
     *
     * 只有活跃 / 待接入链路有「数据在动」的语义；已关闭 / 过期链路保持静态。
     * begin 用负值把粒子均匀铺到路径各段，避免首帧只有一颗从起点出发。
     */
    particlesOf(edge) {
      if (!this.motionOn) return []
      const tone = edge.state === 'active' ? 'active' : edge.state === 'pending' ? 'pending' : ''
      if (!tone) return []
      const speed = FLOW_SPEED[tone]
      const dur = Math.min(6, Math.max(1.6, edge.length / speed))
      const count = tone === 'pending' ? (edge.length > 360 ? 2 : 1) : edge.length > 420 ? 3 : 2
      const list = []
      for (let i = 0; i < count; i++) {
        list.push({
          key: i,
          tone,
          dur: dur.toFixed(2) + 's',
          begin: '-' + ((dur * i) / count).toFixed(2) + 's'
        })
      }
      return list
    }
  }
}
</script>

<style scoped>
.topology {
  display: flex;
  flex-direction: column;
  gap: 14px;
  height: 100%;
  min-height: 0;
}
.topology > .panel:first-child {
  flex: none;
}

/* ---------------- 工具条 ---------------- */

.topo-bar {
  display: flex;
  align-items: center;
  gap: 16px;
  flex-wrap: wrap;
}
.lb-item {
  display: flex;
  align-items: center;
  gap: 8px;
}
.lb-label {
  color: var(--c2-text-3);
  font-size: 12px;
  white-space: nowrap;
}
.topo-locate .locate-hint {
  font-size: 11.5px;
  color: var(--c2-text-3);
  white-space: nowrap;
}
.topo-locate .locate-hint b {
  color: var(--c2-info);
}
.refresh-meta {
  font-size: 11px;
  color: var(--c2-text-3);
  white-space: nowrap;
}
.lb-stats {
  display: flex;
  gap: 14px;
  margin-left: auto;
  flex-wrap: wrap;
}
.s-item {
  color: var(--c2-text-3);
  font-size: 12px;
  white-space: nowrap;
}
.s-item b {
  color: var(--c2-text);
  font-size: 14px;
}
.s-item.on b,
.s-item.active b,
.s-item.direct b {
  color: var(--c2-primary);
}
.s-item.lateral b,
.s-item.depth b {
  color: var(--c2-purple);
}
.s-item.pending b {
  color: var(--c2-info);
}
.topo-hint {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 16px;
  padding: 10px 16px 12px;
  border-top: 1px solid var(--c2-border);
  font-size: 12px;
  color: var(--c2-text-2);
}
.topo-hint .hint-title {
  color: var(--c2-text-3);
}
.topo-hint .hi {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.topo-hint .hi.muted {
  color: var(--c2-text-3);
}
.topo-alert {
  margin-bottom: 12px;
}

/* ---------------- 画布 ---------------- */

.topo-panel {
  flex: 1 1 auto;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.topo-canvas {
  flex: 1 1 auto;
  min-height: 340px;
  position: relative;
  overflow: hidden;
}
.htg-viewport {
  position: absolute;
  inset: 0;
  overflow: hidden;
  cursor: grab;
  touch-action: none;
  user-select: none;
  /* 细网格底纹便于感知画布坐标（纯 CSS，不引图片资源） */
  background-image:
    linear-gradient(rgba(56, 189, 248, 0.04) 1px, transparent 1px),
    linear-gradient(90deg, rgba(56, 189, 248, 0.04) 1px, transparent 1px);
  background-size: 40px 40px;
  background-color: var(--c2-bg-1);
}
.htg-viewport.is-panning {
  cursor: grabbing;
}
.htg-world {
  position: absolute;
  top: 0;
  left: 0;
  width: 0;
  height: 0;
  transform-origin: 0 0;
  will-change: transform;
}
.htg-edges {
  position: absolute;
  top: 0;
  left: 0;
  overflow: visible;
  pointer-events: none;
}

/* ---------------- 边 ---------------- */

.htg-edge {
  fill: none;
  stroke-linecap: round;
  stroke-linejoin: round;
  transition: opacity 0.22s;
}
.htg-edge-hit {
  fill: none;
  stroke: transparent;
  stroke-width: 16;
  pointer-events: stroke;
  cursor: pointer;
}
/* 活跃边底光：加宽 + 模糊的呼吸光带，衬托沿路径流动的粒子 */
.htg-edge-glow {
  fill: none;
  stroke: var(--c2-primary);
  stroke-width: 8;
  opacity: 0.16;
  filter: blur(2.6px);
  pointer-events: none;
  animation: htg-glow-breathe 2.8s ease-in-out infinite;
}
/* 待接入：虚线本身继续流动（蚂蚁线），方向 = 投递方向 */
.htg-edge-group.state-pending .htg-edge {
  animation: htg-dash 1.8s linear infinite;
}
/* 新边淡入；不用 fill-mode，动画结束后交还状态样式（淡化 / 不透明度） */
.htg-edge-group {
  animation: htg-edge-in 0.5s ease-out;
}
.htg-edge-group.is-dim {
  opacity: 0.2;
}
.htg-edge-group.is-dim .htg-edge-glow {
  animation: none;
  opacity: 0.05;
}
/* 沿路径移动的发光粒子：半径是世界坐标，缩放时同步变化 */
.htg-edge-flow {
  color: var(--c2-primary);
  fill: currentColor;
  opacity: 0.95;
  pointer-events: none;
  filter: drop-shadow(0 0 3px currentColor) drop-shadow(0 0 7px currentColor);
}
.htg-edge-flow.flow-pending {
  color: var(--c2-info);
}

/* 边标签 */
.htg-edge-label {
  position: absolute;
  z-index: 1;
  transform: translate(-50%, -50%);
  max-width: 240px;
  padding: 0 6px;
  border: 1px solid var(--c2-border);
  border-radius: 4px;
  background: rgba(8, 11, 17, 0.86);
  color: var(--c2-text-2);
  font-family: var(--c2-mono);
  font-size: 10px;
  line-height: 15px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  pointer-events: none;
}
.htg-edge-label.is-active {
  color: var(--c2-primary);
  border-color: var(--c2-primary-b);
}
.htg-edge-label.is-pending {
  color: var(--c2-info);
  border-color: rgba(56, 189, 248, 0.4);
}
.htg-edge-label.is-orphaned,
.htg-edge-label.is-offline {
  color: var(--c2-warn);
  border-color: rgba(245, 165, 36, 0.38);
}
.htg-edge-label.is-dim {
  opacity: 0.3;
}

/* ---------------- 节点 ---------------- */

.htg-node {
  position: absolute;
  z-index: 2;
  transform: translate(-50%, -50%);
  cursor: pointer;
  /* backwards：入场动画开始前保持起始帧，结束后交还基础样式，
     否则 fill-mode: both 会把 opacity 锁死在 1，聚焦淡化不生效。 */
  animation: htg-node-in 0.42s cubic-bezier(0.22, 0.68, 0.3, 1) backwards;
  animation-delay: var(--htg-delay, 0ms);
  transition: opacity 0.22s;
}
.htg-node.is-target {
  cursor: default;
}
.htg-node.is-dim {
  opacity: 0.26;
}
.htg-node.is-fresh {
  z-index: 3;
}
.htg-icon {
  position: relative;
  display: block;
  width: 100%;
  height: 100%;
  filter: drop-shadow(0 6px 10px rgba(0, 0, 0, 0.45));
  transition: transform 0.18s ease, filter 0.18s ease;
}
/* v-html 注入的 SVG 不带 scope 属性，需要 :deep 才能命中。 */
.htg-icon :deep(svg) {
  width: 100%;
  height: 100%;
  display: block;
}
.htg-node:hover .htg-icon {
  transform: translateY(-2px) scale(1.06);
}
.htg-node.is-match .htg-icon {
  filter: drop-shadow(0 0 7px rgba(56, 189, 248, 0.85)) drop-shadow(0 6px 10px rgba(0, 0, 0, 0.45));
}
.htg-node.is-fresh .htg-icon {
  animation: htg-fresh 1.4s ease-out 2;
}
/* 在线节点：角色色呼吸光晕 */
.htg-halo {
  position: absolute;
  left: 50%;
  top: 50%;
  width: 132%;
  height: 132%;
  transform: translate(-50%, -50%);
  border-radius: 50%;
  background: radial-gradient(circle, var(--htg-halo) 0%, transparent 64%);
  opacity: 0.5;
  pointer-events: none;
  animation: htg-breathe 3.4s ease-in-out infinite;
}
.htg-node.role-direct .htg-halo {
  --htg-halo: rgba(18, 216, 154, 0.34);
}
.htg-node.role-lateral .htg-halo {
  --htg-halo: rgba(167, 139, 250, 0.32);
}
.htg-node.role-orphan .htg-halo {
  --htg-halo: rgba(245, 165, 36, 0.3);
}
/* 待接入目标：旋转虚线环，表达「还在等接入」 */
.htg-target-ring {
  position: absolute;
  left: 50%;
  top: 50%;
  width: 120%;
  height: 120%;
  transform: translate(-50%, -50%);
  border-radius: 50%;
  border: 1px dashed rgba(56, 189, 248, 0.55);
  pointer-events: none;
  animation: htg-spin 12s linear infinite;
}

/* 节点标签 */
.htg-label {
  position: absolute;
}
.htg-label.bottom {
  top: calc(100% + 2px);
  left: 50%;
  transform: translateX(-50%);
  text-align: center;
}
.htg-label.right {
  left: calc(100% + 8px);
  top: 50%;
  transform: translateY(-50%);
  text-align: left;
}
.htg-label-main {
  display: flex;
  align-items: center;
  gap: 5px;
  white-space: nowrap;
}
.htg-label.bottom .htg-label-main {
  justify-content: center;
}
.htg-name {
  max-width: 200px;
  font-size: 12px;
  font-weight: 600;
  color: var(--c2-text);
}
.htg-role {
  flex: none;
  padding: 0 4px;
  border: 1px solid transparent;
  border-radius: 3px;
  font-size: 9.5px;
  line-height: 14px;
}
.htg-role.role-direct {
  color: var(--c2-primary);
  background: var(--c2-primary-a);
  border-color: var(--c2-primary-b);
}
.htg-role.role-lateral {
  color: #c4b5fd;
  background: rgba(167, 139, 250, 0.16);
  border-color: rgba(167, 139, 250, 0.36);
}
.htg-role.role-orphan {
  color: var(--c2-warn);
  background: var(--c2-warn-a);
  border-color: rgba(245, 165, 36, 0.36);
}
.htg-role.role-target {
  color: var(--c2-info);
  background: var(--c2-info-a);
  border-color: rgba(56, 189, 248, 0.34);
}
.htg-offline {
  flex: none;
  padding: 0 4px;
  border: 1px solid var(--c2-border);
  border-radius: 3px;
  font-size: 9.5px;
  line-height: 14px;
  color: var(--c2-text-3);
}
.htg-addr {
  max-width: 220px;
  margin-top: 1px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 10px;
  color: var(--c2-text-3);
}

/* ---------------- 画布浮层 ---------------- */

.htg-empty {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 6px;
}
.htg-empty-guide {
  font-size: 12px;
  color: var(--c2-text-3);
}
.htg-nomatch {
  position: absolute;
  top: 14px;
  left: 50%;
  transform: translateX(-50%);
  padding: 4px 12px;
  border: 1px solid rgba(56, 189, 248, 0.35);
  border-radius: 999px;
  background: rgba(12, 17, 24, 0.9);
  color: var(--c2-info);
  font-size: 12px;
}
.htg-error {
  position: absolute;
  top: 12px;
  left: 12px;
  max-width: calc(100% - 24px);
  padding: 6px 10px;
  border: 1px solid rgba(242, 85, 90, 0.4);
  border-radius: 6px;
  background: rgba(40, 12, 14, 0.92);
  color: var(--c2-danger);
  font-size: 12px;
}
.htg-zoom {
  position: absolute;
  right: 14px;
  bottom: 14px;
  z-index: 10;
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 5px 6px;
  border: 1px solid var(--c2-border);
  border-radius: 8px;
  background: rgba(12, 17, 24, 0.88);
  backdrop-filter: blur(4px);
}
.htg-ctrl {
  width: 24px;
  height: 24px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  border: 1px solid transparent;
  border-radius: 5px;
  background: transparent;
  color: var(--c2-text-2);
  font-size: 14px;
  line-height: 1;
  cursor: pointer;
}
.htg-ctrl:hover {
  background: var(--c2-hover);
  border-color: var(--c2-border-light);
  color: var(--c2-text);
}
.htg-zoom-pct {
  min-width: 40px;
  text-align: center;
  font-size: 11px;
  color: var(--c2-text-3);
}
/* 动效开关：开启时高亮，关闭时置灰（title 提示当前可执行动作） */
.htg-ctrl-motion {
  font-size: 13px;
  color: var(--c2-text-3);
}
.htg-ctrl-motion.is-on {
  color: var(--c2-info);
  text-shadow: 0 0 8px rgba(56, 189, 248, 0.6);
}
.htg-tip {
  position: absolute;
  z-index: 20;
  max-width: 320px;
  padding: 9px 11px;
  border: 1px solid var(--c2-border-light);
  border-radius: 7px;
  background: rgba(12, 17, 24, 0.97);
  box-shadow: var(--c2-shadow);
  color: var(--c2-text-2);
  font-size: 12px;
  line-height: 18px;
  pointer-events: none;
  white-space: normal;
  word-break: break-all;
}
.htg-tip :deep(b) {
  color: var(--c2-text);
}
.htg-tip :deep(.htg-tip-hint) {
  color: var(--c2-text-3);
  font-size: 11px;
}

/* ---------------- 图例 ---------------- */

.topo-legend {
  display: flex;
  gap: 18px;
  flex-wrap: wrap;
  padding: 10px 16px 12px;
  border-top: 1px solid var(--c2-border);
  flex: none;
}
.lg {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  color: var(--c2-text-3);
  font-size: 12px;
}
.lg.motion {
  color: var(--c2-info);
  margin-left: auto;
}
.ico {
  width: 20px;
  height: 20px;
  display: inline-block;
  flex: none;
}
/* v-html 注入的 SVG 不带 scope 属性，需要 :deep 才能命中。 */
.ico :deep(svg) {
  width: 100%;
  height: 100%;
  display: block;
}
.lg .line {
  width: 18px;
  height: 0;
  border-top-width: 2px;
  display: inline-block;
}
.lg .line.active {
  border-top-style: solid;
  border-top-color: #12d89a;
}
.lg .line.pending {
  border-top-style: dashed;
  border-top-color: #38bdf8;
}
.lg .line.closed {
  border-top-style: dotted;
  border-top-color: #5f6f85;
}

/* ---------------- 关键帧 ---------------- */

@keyframes htg-edge-in {
  from {
    opacity: 0;
  }
  to {
    opacity: 1;
  }
}
@keyframes htg-node-in {
  from {
    opacity: 0;
    transform: translate(-50%, -38%) scale(0.84);
  }
  to {
    opacity: 1;
    transform: translate(-50%, -50%) scale(1);
  }
}
@keyframes htg-breathe {
  0%,
  100% {
    opacity: 0.32;
    transform: translate(-50%, -50%) scale(0.94);
  }
  50% {
    opacity: 0.62;
    transform: translate(-50%, -50%) scale(1.06);
  }
}
@keyframes htg-spin {
  to {
    transform: translate(-50%, -50%) rotate(360deg);
  }
}
@keyframes htg-glow-breathe {
  0%,
  100% {
    opacity: 0.1;
  }
  50% {
    opacity: 0.24;
  }
}
@keyframes htg-dash {
  to {
    stroke-dashoffset: -22;
  }
}
@keyframes htg-fresh {
  0% {
    filter: drop-shadow(0 0 0 rgba(56, 189, 248, 0));
  }
  30% {
    filter: drop-shadow(0 0 11px rgba(56, 189, 248, 0.95));
  }
  100% {
    filter: drop-shadow(0 0 0 rgba(56, 189, 248, 0));
  }
}

/* 画布「✦」动效开关：关掉后保留静态线型、光晕与状态图标 */
.is-motion-off .htg-node,
.is-motion-off .htg-halo,
.is-motion-off .htg-target-ring,
.is-motion-off .htg-edge-glow,
.is-motion-off .htg-edge,
.is-motion-off .htg-edge-group,
.is-motion-off .htg-node.is-fresh .htg-icon {
  animation: none !important;
}
.is-motion-off .htg-edge-flow {
  display: none;
}

/* 尊重系统降低动效偏好：默认不跑流动 / 呼吸 / 旋转动画 */
@media (prefers-reduced-motion: reduce) {
  .htg-node,
  .htg-icon,
  .htg-halo,
  .htg-target-ring,
  .htg-edge-glow,
  .htg-edge,
  .htg-edge-group {
    animation: none !important;
  }
  .htg-edge-flow {
    display: none;
  }
}

@media (max-width: 1100px) {
  .lb-stats {
    margin-left: 0;
    width: 100%;
  }
}
@media (max-width: 720px) {
  .topo-bar {
    gap: 10px;
  }
  .lb-item {
    width: 100%;
    flex-wrap: wrap;
    gap: 6px;
  }
  .lb-stats {
    margin-left: 0;
    width: 100%;
    justify-content: space-between;
    gap: 8px;
  }
  .topo-hint {
    gap: 8px;
    padding: 8px 12px;
  }
  .topo-canvas {
    min-height: 440px;
  }
  .lg.motion {
    margin-left: 0;
  }
}
</style>
