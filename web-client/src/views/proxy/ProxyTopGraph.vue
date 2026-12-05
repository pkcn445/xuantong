<!--
  代理 TOP 画布。

  纯前端渲染，不依赖 ECharts 或其它图库：根容器 position:relative，节点是绝对定位的
  HTML 卡片，边是覆盖层内联 SVG 的三次贝塞尔 path；所有图形元素都放在 .ptg-world
  里，统一用 transform: translate + scale 做缩放/平移。

  连接线动画：
    活跃 / 执行中 / 横向边在「流动虚线」之外还有沿贝塞尔路径移动的发光粒子
    （SVG SMIL animateMotion），方向即流量方向；悬停/选中不打断动画。
    画布右上角「✦」按钮可关闭动效（写入 localStorage，跨会话记忆），
    同时尊重系统 prefers-reduced-motion（默认关闭）。

  与父组件（ProxyTopPanel）的约定接口：
  props:
    graph   { nodes: [], edges: [] }  图数据（见 design.md §6.1）
    locked  Boolean                   执行中锁定（不可拖动/连线/删除）
    focus   String                    可选高亮节点 id
  events:
    node-move   ({id, x, y})          节点拖动结束（已按 8px 网格吸附）
    edge-create ({from, to})          拖线建立计划边（两节点 id，本地已过滤自环/重复/反向）
    edge-select (id)                  选中边；传空串表示取消选中
    edge-delete (id)                  删除计划边（双击计划边或选中后按 Delete）
    node-select (id)                  选中节点；传空串表示取消选中
    drop-host   ({host, x, y})        从左侧列表拖入主机，x/y 为吸附后的节点左上角
  对外方法：
    fit()                             适配视图（缩放+平移到刚好容纳全部节点）
-->
<template>
  <div
    ref="root"
    class="proxy-top-graph"
    :class="{ 'is-locked': locked, 'is-linking': !!linking, 'is-motion-off': !motionOn }"
    tabindex="0"
    @dragover="onDragOver"
    @dragleave="onDragLeave"
    @drop="onDrop"
  >
    <div
      ref="viewport"
      class="ptg-viewport"
      :class="{ 'is-dragover': dragOver }"
      @pointerdown="onCanvasPointerDown"
      @wheel.prevent="onWheel"
      @dblclick="onCanvasDblClick"
    >
      <!-- 世界层：统一缩放/平移 -->
      <div class="ptg-world" :style="worldStyle">
        <!-- 边覆盖层 -->
        <svg class="ptg-edges" :width="worldSize.w" :height="worldSize.h" :viewBox="svgViewBox">
          <g v-for="edge in renderEdges" :key="edge.id" class="ptg-edge-group" :class="edge.classes">
            <!-- 活跃边底光：加宽一层半透明描边，让流动粒子有落脚的光带 -->
            <path
              v-if="edge.glow"
              class="ptg-edge-glow"
              :d="edge.d"
              vector-effect="non-scaling-stroke"
            />
            <path class="ptg-edge" :d="edge.d" vector-effect="non-scaling-stroke" />
            <!-- 沿路径移动的发光粒子：方向 = 数据流向（源 → 目标） -->
            <circle
              v-for="particle in edge.particles"
              :key="'p' + particle.key"
              class="ptg-edge-flow"
              :class="'flow-' + edge.tone"
              r="2.8"
            >
              <animateMotion
                :dur="particle.dur"
                :begin="particle.begin"
                repeatCount="indefinite"
                :path="edge.d"
              />
            </circle>
            <path
              class="ptg-edge-hit"
              :d="edge.d"
              @pointerdown.stop
              @pointerenter="showEdgeTip($event, edge.raw)"
              @pointermove="moveEdgeTip($event)"
              @pointerleave="hideEdgeTip"
              @click.stop="onEdgeClick(edge.raw)"
              @dblclick.stop="onEdgeDblClick(edge.raw)"
            />
            <template v-if="edge.failed">
              <circle class="ptg-edge-pulse" :cx="edge.from.x" :cy="edge.from.y" r="3.4" />
              <circle class="ptg-edge-pulse ptg-edge-pulse-b" :cx="edge.to.x" :cy="edge.to.y" r="3.4" />
            </template>
          </g>
          <!-- 拖线建边草稿：从源节点输出端口到鼠标/目标节点输入端口 -->
          <path v-if="linking" class="ptg-edge-draft" :d="draftPath" vector-effect="non-scaling-stroke" />
        </svg>

        <!-- 边标签：HTML 便于暗色主题下的文字与省略 -->
        <div
          v-for="edge in labelEdges"
          :key="'label-' + edge.id"
          class="ptg-edge-label"
          :class="edge.classes"
          :style="{ left: edge.labelPos.x + 'px', top: edge.labelPos.y + 'px' }"
          @pointerdown.stop
          @click.stop="onEdgeClick(edge.raw)"
          @dblclick.stop="onEdgeDblClick(edge.raw)"
        >
          {{ edge.label }}
        </div>

        <!-- 节点卡片 -->
        <div
          v-for="node in renderNodes"
          :key="node.id"
          class="ptg-node"
          :class="node.classes"
          :style="node.style"
          :title="node.name"
          @pointerdown.stop="onNodePointerDown($event, node.raw)"
          @click.stop
        >
          <div class="ptg-node-head">
            <span class="ptg-node-icon" v-html="node.icon" />
            <div class="ptg-node-info">
              <div class="ptg-node-name ellipsis">{{ node.name }}</div>
              <div v-if="node.localIp" class="ptg-node-ip mono">{{ node.localIp }}</div>
              <div v-if="node.publicAddr" class="ptg-node-sub mono ellipsis">{{ node.publicAddr }}</div>
              <div v-if="node.egressIp" class="ptg-node-sub ellipsis">
                出口 <b class="mono">{{ node.egressIp }}</b>
              </div>
            </div>
          </div>
          <div class="ptg-node-foot">
            <span v-if="node.portRange" class="ptg-tag mono">{{ node.portRange }}</span>
            <span v-if="node.listenPort" class="ptg-tag ptg-tag-port mono">:{{ node.listenPort }}</span>
            <span v-if="node.socks" class="ptg-tag ptg-tag-socks">SOCKS5</span>
            <span v-if="node.relay" class="ptg-tag ptg-tag-relay">横向中继</span>
          </div>
          <span class="ptg-status" :class="'st-' + node.statusKey">{{ node.statusLabel }}</span>
          <span v-if="locked" class="ptg-lock" title="编排任务执行中，画布已锁定">
            <el-icon><Lock /></el-icon>
          </span>
          <!-- 输入/输出端口：输出端口拖线建边，输入端口只做落点 -->
          <span class="ptg-port ptg-port-in" />
          <span
            class="ptg-port ptg-port-out"
            title="拖线到目标主机建立验证关系"
            @pointerdown.stop.prevent="onPortPointerDown($event, node.raw)"
          />
        </div>
      </div>

      <!-- 空图引导 -->
      <div v-if="!nodes.length" class="ptg-empty" @pointerdown.stop>
        <span class="ptg-empty-icon" v-html="emptyIcon" />
        <div class="ptg-empty-title">在左侧勾选待建主机（或拖入画布），开始建立代理</div>
        <div class="ptg-empty-sub">
          拖动节点排布位置 · 从节点右侧圆点拖线到目标主机建立验证关系 · 滚轮缩放、空白处拖拽平移
        </div>
      </div>

      <!-- 执行中锁定横幅 -->
      <div v-if="locked" class="ptg-lockbar">
        <el-icon><Lock /></el-icon>
        <span>编排任务执行中，画布已锁定（只读）</span>
      </div>

      <!-- 图例：图标 + 边状态（画布左下角） -->
      <div class="ptg-legend" @pointerdown.stop @dblclick.stop>
        <div class="ptg-legend-row">
          <span v-for="item in legendRoles" :key="item.role" class="ptg-lg-item">
            <i class="ptg-lg-ico" v-html="legendIcon(item.role)" />{{ item.label }}
          </span>
        </div>
        <div class="ptg-legend-row">
          <span v-for="item in legendEdges" :key="item.cls" class="ptg-lg-item">
            <i class="ptg-lg-line" :class="item.cls" />{{ item.label }}
          </span>
          <span v-if="motionOn" class="ptg-lg-hint">· 粒子方向 = 流量方向</span>
        </div>
      </div>

      <!-- 缩放 / 适配视图 / 连接线动效 -->
      <div class="ptg-zoom" @pointerdown.stop @dblclick.stop>
        <button class="ptg-ctrl" type="button" title="放大" @click="zoomBy(1)">+</button>
        <span class="ptg-zoom-pct mono">{{ zoomPercent }}</span>
        <button class="ptg-ctrl" type="button" title="缩小" @click="zoomBy(-1)">−</button>
        <button class="ptg-ctrl" type="button" title="适配视图" @click="fit">
          <el-icon><FullScreen /></el-icon>
        </button>
        <button
          class="ptg-ctrl ptg-ctrl-motion"
          :class="{ 'is-on': motionOn }"
          type="button"
          :title="motionOn ? '关闭连接线动效' : '开启连接线动效'"
          :aria-pressed="motionOn ? 'true' : 'false'"
          @click="toggleMotion"
        >✦</button>
      </div>

      <!-- 拖入提示 -->
      <div v-if="dragOver && !locked" class="ptg-drophint">释放鼠标，把主机放到画布</div>

      <!-- 边 hover tooltip -->
      <div v-if="tip" class="ptg-tip" :style="{ left: tip.x + 'px', top: tip.y + 'px' }">
        <div class="ptg-tip-title">{{ tip.title }}</div>
        <div v-for="(line, i) in tip.lines" :key="i" class="ptg-tip-line">{{ line }}</div>
      </div>
    </div>
  </div>
</template>

<script>
import {
  PROXY_TOP_EDGE_CLASS,
  PROXY_TOP_NODE_H,
  PROXY_TOP_NODE_W,
  proxyTopEdgeClass,
  proxyTopEdgeMid,
  proxyTopEdgePath,
  proxyTopIconSvg,
  proxyTopNodeOs,
  proxyTopNodeOnline,
  proxyTopNodeRole,
  proxyTopNodeStatus
} from '@/api/proxyTopIcons'

/** 节点拖动 / 落点的网格吸附步长（px，世界坐标）。 */
const SNAP = 8

/** 画布缩放范围。 */
const SCALE_MIN = 0.25
const SCALE_MAX = 2.5

/** 节点状态 → 角标文案。 */
const NODE_STATUS_LABELS = {
  online: '在线',
  offline: '离线',
  forwarding: '转发中',
  waiting: '等待接入',
  failed: '失败',
  planned: '待建',
  pending: '待执行',
  running: '执行中',
  success: '成功',
  locked: '已锁定',
  draft: '草稿',
  active: '活跃',
  aborted: '已终止'
}

/** 边状态 → tooltip 文案。 */
const EDGE_STATUS_LABELS = {
  active: '活跃',
  pending: '待执行',
  running: '执行中',
  success: '成功',
  failed: '失败',
  lateral: '横向链路',
  planned: '计划'
}

/** 边类型 → 兜底文案（边没有 label 且不是探测边时用）。 */
const EDGE_KIND_LABELS = {
  attach: '代理接入',
  lateral: '横向链路',
  probe: '连通探测',
  upstream: '互联通道'
}

/** 连接线动效偏好键：关闭后不再渲染流动粒子，静态线型保留。 */
const MOTION_PREF_KEY = 'xt_proxy_top_motion'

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

/** 流动粒子的速度（世界坐标 px/秒）；执行中的边更快，体现「正在建立」。 */
const FLOW_SPEED = { active: 110, running: 190, lateral: 130 }

/** 图例：图标角色。 */
const LEGEND_ROLES = [
  { role: 'worker', label: '代理节点' },
  { role: 'host', label: '已代理主机' },
  { role: 'planned', label: '计划主机' },
  { role: 'socks', label: 'SOCKS5 出口' },
  { role: 'relay', label: '横向下级' },
  { role: 'failed', label: '失败节点' },
  { role: 'tower', label: '互联塔' }
]

/** 图例：边状态（class 与画布上同源）。 */
const LEGEND_EDGES = [
  { cls: PROXY_TOP_EDGE_CLASS.active, label: '活跃' },
  { cls: PROXY_TOP_EDGE_CLASS.planned, label: '计划' },
  { cls: PROXY_TOP_EDGE_CLASS.running, label: '执行中' },
  { cls: PROXY_TOP_EDGE_CLASS.success, label: '成功' },
  { cls: PROXY_TOP_EDGE_CLASS.failed, label: '失败' },
  { cls: PROXY_TOP_EDGE_CLASS.lateral, label: '横向' }
]

export default {
  name: 'ProxyTopGraph',
  props: {
    graph: { type: Object, default: () => ({ nodes: [], edges: [] }) },
    locked: { type: Boolean, default: false },
    focus: { type: String, default: '' }
  },
  emits: ['node-move', 'edge-create', 'edge-select', 'edge-delete', 'node-select', 'drop-host'],
  data() {
    return {
      // 视图变换：世界坐标 * scale + (tx, ty) = 视口坐标
      scale: 1,
      tx: 0,
      ty: 0,
      view: { w: 960, h: 560 },
      // 节点本地坐标（拖动中的实时位置；其余节点以图数据为准）
      positions: {},
      hasFitted: false,
      selectedNodeId: '',
      selectedEdgeId: '',
      // 交互会话：同一时刻只会有一种
      drag: null,
      pan: null,
      linking: null,
      dragOver: false,
      tip: null,
      // 连接线动效开关：默认开启（系统「减少动效」时默认关闭），可跨会话记忆
      motionOn: readMotionPreference(),
      legendRoles: LEGEND_ROLES,
      legendEdges: LEGEND_EDGES
    }
  },
  computed: {
    nodes() {
      const list = this.graph && Array.isArray(this.graph.nodes) ? this.graph.nodes : []
      return list.filter((n) => n && n.id)
    },
    edges() {
      const list = this.graph && Array.isArray(this.graph.edges) ? this.graph.edges : []
      return list.filter((e) => e && e.id)
    },
    nodeCount() {
      return this.nodes.length
    },
    // 每个节点的当前世界坐标（节点本地坐标优先，缺省 x/y 时按网格排布兜底）
    layoutNodes() {
      return this.nodes.map((node, index) => {
        const local = this.positions[node.id]
        const fallback = this.layoutFallback(node, index)
        const px = Number(node.x)
        const py = Number(node.y)
        return {
          raw: node,
          id: node.id,
          x: local ? local.x : Number.isFinite(px) ? px : fallback.x,
          y: local ? local.y : Number.isFinite(py) ? py : fallback.y
        }
      })
    },
    layoutMap() {
      const map = new Map()
      this.layoutNodes.forEach((n) => map.set(n.id, n))
      return map
    },
    worldSize() {
      let maxX = 0
      let maxY = 0
      this.layoutNodes.forEach((n) => {
        maxX = Math.max(maxX, n.x + PROXY_TOP_NODE_W)
        maxY = Math.max(maxY, n.y + PROXY_TOP_NODE_H)
      })
      return { w: Math.max(1200, maxX + 360), h: Math.max(720, maxY + 300) }
    },
    svgViewBox() {
      return `0 0 ${this.worldSize.w} ${this.worldSize.h}`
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
    emptyIcon() {
      return proxyTopIconSvg('planned', { online: true })
    },
    // 节点渲染模型：颜色/角标/标签都在这里算好，模板只做展示
    renderNodes() {
      return this.layoutNodes.map((ln) => {
        const node = ln.raw
        const meta = node.meta || {}
        const role = proxyTopNodeRole(node)
        // 失败/计划角色保留各自的配色，其余按在线状态换灰
        const online = role === 'failed' || role === 'planned' ? true : proxyTopNodeOnline(node)
        const statusKey = this.nodeStatusKey(node)
        const kind = String(node.kind || 'host')
        const portMin = meta.port_min || node.portMin
        const portMax = meta.port_max || node.portMax
        const lateralDepth = Number(meta.lateral_depth || node.lateralDepth) || 0
        const classes = [
          'ptg-node-' + (kind === 'worker' ? 'worker' : 'host'),
          'role-' + role,
          online ? 'is-online' : 'is-offline',
          statusKey === 'failed' ? 'is-failed' : '',
          role === 'planned' ? 'is-planned' : '',
          this.selectedNodeId === node.id ? 'is-selected' : '',
          this.focus && this.focus === node.id ? 'is-focus' : '',
          this.drag && this.drag.id === node.id ? 'is-dragging' : '',
          this.linking && this.linking.targetId === node.id ? 'is-link-target' : '',
          this.locked ? 'is-locked' : ''
        ].filter(Boolean)
        return {
          id: node.id,
          raw: node,
          style: {
            left: ln.x + 'px',
            top: ln.y + 'px',
            width: PROXY_TOP_NODE_W + 'px',
            height: PROXY_TOP_NODE_H + 'px'
          },
          classes,
          icon: proxyTopIconSvg(role, { online, os: proxyTopNodeOs(node) }),
          name: node.name || node.hostname || node.host_id || node.id,
          localIp: meta.local_ip || node.local_ip || node.localIp || '',
          publicAddr: meta.public_addr || node.public_addr || node.publicAddr || '',
          egressIp: meta.egress_ip || node.egress_ip || node.egressIp || '',
          portRange: portMin && portMax ? `端口 ${portMin}–${portMax}` : '',
          listenPort: meta.listen_port || node.listen_port || node.listenPort || '',
          socks: role === 'socks' || meta.mode === 'socks5' || node.mode === 'socks5',
          relay: meta.relay === 'lateral' || node.relay === 'lateral' || lateralDepth > 1,
          statusKey,
          statusLabel: NODE_STATUS_LABELS[statusKey] || statusKey || '在线'
        }
      })
    },
    // 边渲染模型：端点、path、中点、状态 class、标签
    renderEdges() {
      const list = []
      this.edges.forEach((edge) => {
        const fromNode = this.layoutMap.get(edge.from)
        const toNode = this.layoutMap.get(edge.to)
        if (!fromNode || !toNode) return
        const from = { x: fromNode.x + PROXY_TOP_NODE_W, y: fromNode.y + PROXY_TOP_NODE_H / 2 }
        const to = { x: toNode.x, y: toNode.y + PROXY_TOP_NODE_H / 2 }
        const status = this.edgeStatusKey(edge)
        const planned = edge.planned === true
        const failed = status === 'failed'
        const edgeClass = proxyTopEdgeClass(status, planned)
        const classes = [
          edgeClass,
          'edge-kind-' + (edge.kind || 'attach'),
          planned ? 'is-planned' : '',
          this.selectedEdgeId === edge.id ? 'is-selected' : '',
          failed ? 'is-failed' : ''
        ].filter(Boolean)
        const mid = proxyTopEdgeMid(from, to)
        const d = proxyTopEdgePath(from, to)
        // 动效 tone 与线色保持一致：执行中蓝、横向紫、活跃绿
        const tone = edgeClass === PROXY_TOP_EDGE_CLASS.running
          ? 'running'
          : edgeClass === PROXY_TOP_EDGE_CLASS.lateral
            ? 'lateral'
            : 'active'
        const flowing = [PROXY_TOP_EDGE_CLASS.active, PROXY_TOP_EDGE_CLASS.running, PROXY_TOP_EDGE_CLASS.lateral].includes(edgeClass)
        // 两节点横向间距很小时（常见于 worker→host 的短边），标签沿曲线中心会被
        // 节点卡片盖住；把它抬到节点上方（高于状态角标），长边则只略高于连线。
        const tight = to.x - from.x < 150
        const labelPos = { x: mid.x, y: mid.y - (tight ? PROXY_TOP_NODE_H / 2 + 28 : 13) }
        list.push({
          id: edge.id,
          raw: edge,
          from,
          to,
          d,
          mid,
          labelPos,
          classes,
          edgeClass,
          status,
          failed,
          tone,
          // 活跃类边恒定加一层底光；粒子只在动效开启时渲染
          glow: flowing,
          particles: flowing && this.motionOn ? this.edgeParticles(from, to, tone) : [],
          label: this.edgeLabel(edge)
        })
      })
      return list
    },
    labelEdges() {
      return this.renderEdges.filter((e) => e.label)
    },
    // 拖线草稿：命中目标节点时吸附到它的输入端口
    draftPath() {
      if (!this.linking) return ''
      const fromNode = this.layoutMap.get(this.linking.fromId)
      if (!fromNode) return ''
      const from = { x: fromNode.x + PROXY_TOP_NODE_W, y: fromNode.y + PROXY_TOP_NODE_H / 2 }
      let to = { x: this.linking.x, y: this.linking.y }
      if (this.linking.targetId) {
        const target = this.layoutMap.get(this.linking.targetId)
        if (target) to = { x: target.x, y: target.y + PROXY_TOP_NODE_H / 2 }
      }
      return proxyTopEdgePath(from, to)
    }
  },
  watch: {
    // 图数据变化（刷新/保存草稿/执行进度）时同步本地坐标；
    // 正在拖动的节点保留实时位置，避免回跳。
    graph: {
      deep: true,
      handler() {
        this.syncPositions()
      }
    },
    nodeCount(val) {
      if (val > 0 && !this.hasFitted) {
        this.$nextTick(() => this.fit())
      }
    },
    locked(val) {
      if (val) this.cancelInteractions()
    }
  },
  created() {
    // 指针在画布外也要跟随拖动/连线；键盘删除挂在 window 上，避免要求先聚焦画布。
    this._boundMove = (e) => this.onPointerMove(e)
    this._boundUp = (e) => this.onPointerUp(e)
    this._boundKeyDown = (e) => this.onKeyDown(e)
    this._pointerAttached = false
    // 是否已量到过非零视口（页签未激活时挂载会先量到 0，见 measureViewport）
    this._viewReady = false
  },
  mounted() {
    this.syncPositions()
    this.measureViewport()
    window.addEventListener('keydown', this._boundKeyDown)
    if (typeof ResizeObserver !== 'undefined' && this.$refs.viewport) {
      this._resizeObserver = new ResizeObserver(() => this.measureViewport())
      this._resizeObserver.observe(this.$refs.viewport)
    }
    if (this.nodes.length) {
      this.$nextTick(() => this.fit())
    }
  },
  beforeUnmount() {
    this.detachPointer()
    window.removeEventListener('keydown', this._boundKeyDown)
    if (this._resizeObserver) {
      this._resizeObserver.disconnect()
      this._resizeObserver = null
    }
  },
  methods: {
    /* ---------------- 视图变换 ---------------- */

    /** 记录视口尺寸（用于 fit/缩放按钮居中；jsdom 下 clientWidth 为 0，给兜底值）。 */
    measureViewport() {
      const el = this.$refs.viewport
      const w = el && el.clientWidth ? el.clientWidth : 0
      const h = el && el.clientHeight ? el.clientHeight : 0
      this.view = { w: w || 960, h: h || 560 }
      // 「拓扑编排」页签未激活时组件就挂载了：此时量到 0 会退回 960×560 兜底尺寸，
      // fit 出来的画布贴边、右侧节点被裁。拿到首个真实尺寸后补一次适配。
      if (w > 0 && h > 0 && !this._viewReady) {
        this._viewReady = true
        if (this.nodes.length) this.$nextTick(() => this.fit())
      }
    },
    /** 视口 DOMRect（世界坐标换算与 tooltip 定位共用）。 */
    viewportRect() {
      const el = this.$refs.viewport
      if (el && typeof el.getBoundingClientRect === 'function') {
        const rect = el.getBoundingClientRect()
        return { left: rect.left || 0, top: rect.top || 0 }
      }
      return { left: 0, top: 0 }
    },
    /** 客户端坐标 -> 世界坐标。 */
    toWorld(clientX, clientY) {
      const rect = this.viewportRect()
      const cx = Number.isFinite(clientX) ? clientX : 0
      const cy = Number.isFinite(clientY) ? clientY : 0
      return { x: (cx - rect.left - this.tx) / this.scale, y: (cy - rect.top - this.ty) / this.scale }
    },
    /** 网格吸附（8px）。 */
    snap(v) {
      return Math.round(v / SNAP) * SNAP
    },
    /** 适配视图：缩放+平移，把全部节点装进视口。 */
    fit() {
      this.hasFitted = true
      const nodes = this.layoutNodes
      const view = this.view && this.view.w > 0 ? this.view : { w: 960, h: 560 }
      if (!nodes.length) {
        this.scale = 1
        this.tx = 0
        this.ty = 0
        return
      }
      const pad = 64
      let minX = Infinity
      let minY = Infinity
      let maxX = -Infinity
      let maxY = -Infinity
      nodes.forEach((n) => {
        minX = Math.min(minX, n.x)
        minY = Math.min(minY, n.y)
        maxX = Math.max(maxX, n.x + PROXY_TOP_NODE_W)
        maxY = Math.max(maxY, n.y + PROXY_TOP_NODE_H)
      })
      const w = Math.max(1, maxX - minX)
      const h = Math.max(1, maxY - minY)
      const scale = Math.min(
        1.25,
        Math.max(SCALE_MIN, Math.min((view.w - pad * 2) / w, (view.h - pad * 2) / h))
      )
      this.scale = scale
      this.tx = (view.w - w * scale) / 2 - minX * scale
      this.ty = (view.h - h * scale) / 2 - minY * scale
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
    /** 缩放按钮：以视口中心缩放，dir>0 放大。 */
    zoomBy(dir) {
      this.zoomAt(dir > 0 ? 1.2 : 1 / 1.2, this.view.w / 2, this.view.h / 2)
    },
    /** 连接线动效开关：立即生效并记忆偏好（下次进入沿用）。 */
    toggleMotion() {
      this.motionOn = !this.motionOn
      saveMotionPreference(this.motionOn)
    },
    /**
     * 沿边移动的发光粒子参数。
     *
     * 数量与速度按边状态区分（执行中更快，视觉上区分「已在线」与「正在建立」）；
     * begin 用负值把粒子均匀铺到路径各段，避免首帧只有一颗从起点出发。
     */
    edgeParticles(from, to, tone) {
      const length = Math.hypot(to.x - from.x, to.y - from.y) * 1.12
      const speed = FLOW_SPEED[tone] || FLOW_SPEED.active
      const dur = Math.min(6, Math.max(1.1, length / speed))
      // 长边多铺一颗粒子，短边保持两颗，避免稀疏/拥挤
      const count = tone === 'running' ? 3 : length > 420 ? 3 : 2
      const list = []
      for (let i = 0; i < count; i++) {
        list.push({
          key: i,
          dur: dur.toFixed(2) + 's',
          begin: '-' + ((dur * i) / count).toFixed(2) + 's'
        })
      }
      return list
    },
    /** 滚轮缩放：以鼠标位置为锚点。 */
    onWheel(event) {
      const rect = this.viewportRect()
      const vx = (event && Number.isFinite(event.clientX) ? event.clientX : rect.left + this.view.w / 2) - rect.left
      const vy = (event && Number.isFinite(event.clientY) ? event.clientY : rect.top + this.view.h / 2) - rect.top
      this.zoomAt(event && event.deltaY < 0 ? 1.12 : 1 / 1.12, vx, vy)
    },

    /* ---------------- 坐标同步 ---------------- */

    /** 从图数据重建本地坐标表（保留正在拖动的节点）。 */
    syncPositions() {
      const dragging = this.drag ? this.drag.id : ''
      const next = {}
      this.nodes.forEach((node, index) => {
        if (dragging && node.id === dragging && this.positions[node.id]) {
          next[node.id] = this.positions[node.id]
          return
        }
        const fallback = this.layoutFallback(node, index)
        const px = Number(node.x)
        const py = Number(node.y)
        next[node.id] = {
          x: Number.isFinite(px) ? px : fallback.x,
          y: Number.isFinite(py) ? py : fallback.y
        }
      })
      // 切换代理节点会整张换图：旧节点一个都不在了就重新适配视图，
      // 只新增/移动个别节点（拖入主机、保存草稿）时保持当前视图不跳。
      const ids = Object.keys(next)
      const known = this._knownNodeIds || []
      const overlap = ids.filter((id) => known.includes(id)).length
      if (known.length && ids.length && overlap === 0) {
        this.hasFitted = true
        this.$nextTick(() => this.fit())
      }
      this._knownNodeIds = ids
      this.positions = next
    },
    /** 图数据没有 x/y 时的兜底布局：三列网格。 */
    layoutFallback(node, index) {
      const col = index % 3
      const row = Math.floor(index / 3)
      return {
        x: 120 + col * (PROXY_TOP_NODE_W + 70),
        y: 100 + row * (PROXY_TOP_NODE_H + 80)
      }
    },
    /** 按 id 取节点的当前世界坐标。 */
    nodePoint(id) {
      const node = this.layoutMap.get(id)
      return node ? { x: node.x, y: node.y } : { x: 0, y: 0 }
    },
    /** 按 id 取原始图节点。 */
    rawNode(id) {
      return this.nodes.find((n) => n.id === id) || null
    },
    /** 命中节点（点在节点矩形内），返回 layoutNode。 */
    hitNode(wx, wy, excludeId) {
      const list = this.layoutNodes
      for (let i = list.length - 1; i >= 0; i--) {
        const n = list[i]
        if (n.id === excludeId) continue
        if (wx >= n.x && wx <= n.x + PROXY_TOP_NODE_W && wy >= n.y && wy <= n.y + PROXY_TOP_NODE_H) {
          return n
        }
      }
      return null
    },

    /* ---------------- 指针会话 ---------------- */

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
    /** 取消进行中的拖动/平移/连线（锁定、Esc、失焦时调用）。 */
    cancelInteractions() {
      const wasDragging = !!this.drag
      this.drag = null
      this.pan = null
      this.linking = null
      this.detachPointer()
      if (wasDragging) this.syncPositions()
    },
    /** 空白处按下：取消选中并进入平移；点在节点/边/控件上不处理。 */
    onCanvasPointerDown(event) {
      const target = event && event.target
      if (target && typeof target.closest === 'function') {
        const blocked = target.closest(
          '.ptg-node, .ptg-edge-hit, .ptg-edge-label, .ptg-legend, .ptg-zoom, .ptg-lockbar, .ptg-empty, .ptg-tip'
        )
        if (blocked) return
      }
      if (event && event.button != null && event.button !== 0) return
      if (this.linking) {
        this.cancelInteractions()
        return
      }
      if (this.$refs.root && typeof this.$refs.root.focus === 'function') this.$refs.root.focus()
      this.clearSelection()
      this.pan = {
        startX: event && Number.isFinite(event.clientX) ? event.clientX : 0,
        startY: event && Number.isFinite(event.clientY) ? event.clientY : 0,
        originTx: this.tx,
        originTy: this.ty,
        moved: false
      }
      this.attachPointer()
    },
    /** 空白处双击：取消选中（design §7）。 */
    onCanvasDblClick(event) {
      const target = event && event.target
      if (target && typeof target.closest === 'function') {
        const blocked = target.closest('.ptg-node, .ptg-edge-hit, .ptg-edge-label, .ptg-legend, .ptg-zoom')
        if (blocked) return
      }
      this.clearSelection()
    },
    /** 节点按下：选中并进入拖动。 */
    onNodePointerDown(event, node) {
      if (this.locked) return
      this.selectedNodeId = node.id
      this.selectedEdgeId = ''
      this.$emit('node-select', node.id)
      if (event && event.button != null && event.button !== 0) return
      const p = this.toWorld(event && event.clientX, event && event.clientY)
      const pos = this.nodePoint(node.id)
      this.drag = {
        id: node.id,
        offsetX: p.x - pos.x,
        offsetY: p.y - pos.y,
        startX: p.x,
        startY: p.y,
        moved: false
      }
      this.attachPointer()
    },
    /** 输出端口按下：开始拖线建边。 */
    onPortPointerDown(event, node) {
      if (this.locked) return
      const point = this.nodePoint(node.id)
      this.selectedNodeId = node.id
      this.linking = {
        fromId: node.id,
        x: point.x + PROXY_TOP_NODE_W,
        y: point.y + PROXY_TOP_NODE_H / 2,
        targetId: ''
      }
      this.attachPointer()
    },
    /** window pointermove：拖动/平移/连线统一入口。 */
    onPointerMove(event) {
      const p = this.toWorld(event && event.clientX, event && event.clientY)
      if (this.drag) {
        const x = this.snap(p.x - this.drag.offsetX)
        const y = this.snap(p.y - this.drag.offsetY)
        this.positions[this.drag.id] = { x, y }
        if (Math.abs(p.x - this.drag.startX) > 3 || Math.abs(p.y - this.drag.startY) > 3) {
          this.drag.moved = true
        }
        return
      }
      if (this.pan) {
        const dx = (event && event.clientX ? event.clientX : 0) - this.pan.startX
        const dy = (event && event.clientY ? event.clientY : 0) - this.pan.startY
        this.tx = this.pan.originTx + dx
        this.ty = this.pan.originTy + dy
        if (Math.abs(dx) > 3 || Math.abs(dy) > 3) this.pan.moved = true
        return
      }
      if (this.linking) {
        this.linking.x = p.x
        this.linking.y = p.y
        const hit = this.hitNode(p.x, p.y, this.linking.fromId)
        this.linking.targetId =
          hit && this.canCreateEdge(this.rawNode(this.linking.fromId), hit.raw) ? hit.id : ''
      }
    },
    /** window pointerup：结束拖动/平移/连线并按需要发事件。 */
    onPointerUp(event) {
      if (this.drag) {
        const drag = this.drag
        const pos = this.positions[drag.id]
        this.drag = null
        this.detachPointer()
        if (drag.moved && pos) {
          this.$emit('node-move', { id: drag.id, x: pos.x, y: pos.y })
        }
        return
      }
      if (this.pan) {
        this.pan = null
        this.detachPointer()
        return
      }
      if (this.linking) {
        const fromId = this.linking.fromId
        const p = this.toWorld(event && event.clientX, event && event.clientY)
        const hit = this.hitNode(p.x, p.y, fromId)
        const canCreate = hit && this.canCreateEdge(this.rawNode(fromId), hit.raw)
        this.linking = null
        this.detachPointer()
        if (canCreate) this.$emit('edge-create', { from: fromId, to: hit.id })
      }
    },

    /* ---------------- 边 / 节点选择与删除 ---------------- */

    clearSelection() {
      if (this.selectedEdgeId) {
        this.selectedEdgeId = ''
        this.$emit('edge-select', '')
      }
      if (this.selectedNodeId) {
        this.selectedNodeId = ''
        this.$emit('node-select', '')
      }
    },
    onEdgeClick(edge) {
      if (!edge || !edge.id) return
      this.selectedEdgeId = edge.id
      this.selectedNodeId = ''
      this.$emit('edge-select', edge.id)
    },
    /** 计划边双击删除；真实边双击只选中。 */
    onEdgeDblClick(edge) {
      if (!edge) return
      if (!this.locked && edge.planned === true) {
        this.selectedEdgeId = ''
        this.$emit('edge-delete', edge.id)
        return
      }
      this.onEdgeClick(edge)
    },
    /** 全局键盘：Delete/Backspace 删除选中的计划边，Esc 取消当前交互。 */
    onKeyDown(event) {
      if (this.isEditableTarget(event && event.target)) return
      const key = event && event.key
      if (key === 'Escape') {
        this.cancelInteractions()
        this.clearSelection()
        return
      }
      if (key !== 'Delete' && key !== 'Backspace') return
      if (this.locked || !this.selectedEdgeId) return
      const edge = this.edges.find((e) => e.id === this.selectedEdgeId)
      if (!edge || edge.planned !== true) return
      if (event && typeof event.preventDefault === 'function') event.preventDefault()
      this.selectedEdgeId = ''
      this.$emit('edge-delete', edge.id)
    },
    /** 输入控件里的按键不当作画布快捷键。 */
    isEditableTarget(target) {
      if (!target) return false
      const tag = String(target.tagName || '').toUpperCase()
      return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target.isContentEditable === true
    },

    /* ---------------- 建边合法性（本地过滤） ---------------- */

    /**
     * 计划边规则：只允许主机之间的探测边（design §6.1 的 kind=probe）。
     *
     * 真实 attach / lateral 边由后端台账生成，不能手工新增；因此本地还要过滤
     * 自环、同向重复与「非主机到主机」的连线（例如 worker→host 的归属边）。
     */
    canCreateEdge(fromNode, toNode) {
      if (!fromNode || !toNode) return false
      if (!fromNode.id || !toNode.id) return false
      if (fromNode.id === toNode.id) return false
      if (this.edgeExists(fromNode.id, toNode.id)) return false
      const fromKind = String(fromNode.kind || 'host')
      const toKind = String(toNode.kind || 'host')
      if (fromKind !== 'host' || toKind !== 'host') return false
      return true
    },
    edgeExists(fromId, toId) {
      return this.edges.some((e) => e.from === fromId && e.to === toId)
    },

    /* ---------------- 左侧主机列表拖入 ---------------- */

    onDragOver(event) {
      if (this.locked) return
      const dt = event && event.dataTransfer
      const types = dt && dt.types ? Array.from(dt.types) : []
      if (!types.includes('x-proxy-host')) return
      if (typeof event.preventDefault === 'function') event.preventDefault()
      if (dt) dt.dropEffect = 'copy'
      this.dragOver = true
    },
    onDragLeave(event) {
      const related = event && event.relatedTarget
      if (related && this.$refs.viewport && this.$refs.viewport.contains(related)) return
      this.dragOver = false
    },
    /** 拖入主机：按画布坐标（吸附）发 drop-host，新节点以落点为中心。 */
    onDrop(event) {
      if (typeof event.preventDefault === 'function') event.preventDefault()
      this.dragOver = false
      if (this.locked) return
      const dt = event && event.dataTransfer
      if (!dt || typeof dt.getData !== 'function') return
      let raw = ''
      try {
        raw = dt.getData('x-proxy-host') || ''
      } catch (e) {
        raw = ''
      }
      if (!raw) return
      let host = null
      try {
        host = JSON.parse(raw)
      } catch (e) {
        host = null
      }
      if (!host || typeof host !== 'object') return
      const p = this.toWorld(event && event.clientX, event && event.clientY)
      const x = Math.max(0, this.snap(p.x - PROXY_TOP_NODE_W / 2))
      const y = Math.max(0, this.snap(p.y - PROXY_TOP_NODE_H / 2))
      this.$emit('drop-host', { host, x, y })
    },

    /* ---------------- 状态 / 标签推导 ---------------- */

    nodeStatusKey(node) {
      const explicit = proxyTopNodeStatus(node)
      if (explicit) return explicit
      const meta = node.meta || {}
      if (meta.planned === true) return 'planned'
      if (String(node.kind || '') === 'worker') {
        return proxyTopNodeOnline(node) ? 'online' : 'offline'
      }
      if (meta.forward_id) return 'forwarding'
      return 'pending'
    },
    edgeStatusKey(edge) {
      const progress = edge.progress || {}
      const explicit = edge.status || edge.plan_status || progress.status
      if (explicit) return String(explicit)
      if (edge.planned === true) return 'pending'
      return 'active'
    },
    /** 边标签：优先用后端给的 label，其次按类型与探测目标兜底。 */
    edgeLabel(edge) {
      if (!edge) return ''
      if (edge.label) return String(edge.label)
      const kind = String(edge.kind || '')
      const probeTarget = edge.probe_target || edge.probeTarget || ''
      if (kind === 'lateral') return '横向链路'
      if (kind === 'probe') return probeTarget ? '探测 ' + probeTarget : '计划探测'
      if (kind === 'upstream') return '互联通道'
      if (edge.planned === true) return '计划连接'
      return ''
    },

    /* ---------------- tooltip ---------------- */

    showEdgeTip(event, edge) {
      const rect = this.viewportRect()
      const cx = event && Number.isFinite(event.clientX) ? event.clientX : rect.left
      const cy = event && Number.isFinite(event.clientY) ? event.clientY : rect.top
      this.tip = {
        x: cx - rect.left + 16,
        y: cy - rect.top + 16,
        title: this.edgeLabel(edge) || EDGE_KIND_LABELS[edge.kind] || '代理链路',
        lines: this.edgeTipLines(edge)
      }
    },
    moveEdgeTip(event) {
      if (!this.tip) return
      const rect = this.viewportRect()
      const cx = event && Number.isFinite(event.clientX) ? event.clientX : rect.left
      const cy = event && Number.isFinite(event.clientY) ? event.clientY : rect.top
      this.tip.x = cx - rect.left + 16
      this.tip.y = cy - rect.top + 16
    },
    hideEdgeTip() {
      this.tip = null
    },
    /** tooltip 明细：状态 / 探测目标 / RTT / 错误。 */
    edgeTipLines(edge) {
      const lines = []
      if (!edge) return lines
      const status = this.edgeStatusKey(edge)
      if (EDGE_STATUS_LABELS[status]) lines.push('状态：' + EDGE_STATUS_LABELS[status])
      if (edge.probe_target || edge.probeTarget) lines.push('探测目标：' + (edge.probe_target || edge.probeTarget))
      const progress = edge.progress || {}
      const rtt = Number(edge.rtt != null ? edge.rtt : progress.rtt) || 0
      if (rtt > 0) lines.push('RTT：' + rtt + ' ms')
      const error = edge.runError || edge.error || progress.error || ''
      if (error) lines.push('错误：' + error)
      return lines
    },
    /** 图例缩略图与画布节点同源。 */
    legendIcon(role) {
      return proxyTopIconSvg(role, { small: true, online: true })
    }
  }
}
</script>

<style scoped>
.proxy-top-graph {
  position: relative;
  width: 100%;
  height: 100%;
  min-height: 420px;
  overflow: hidden;
  border-radius: var(--c2-radius);
  background:
    radial-gradient(circle at 28% 18%, rgba(56, 189, 248, 0.07), transparent 58%),
    radial-gradient(circle at 78% 82%, rgba(18, 216, 154, 0.05), transparent 55%),
    var(--c2-bg-1);
  outline: none;
}
.proxy-top-graph:focus-visible {
  box-shadow: 0 0 0 2px var(--c2-info-a);
}
.ptg-viewport {
  position: absolute;
  inset: 0;
  overflow: hidden;
  cursor: grab;
  /* 细网格底纹，便于感知画布坐标（不引图片资源） */
  background-image:
    linear-gradient(rgba(56, 189, 248, 0.045) 1px, transparent 1px),
    linear-gradient(90deg, rgba(56, 189, 248, 0.045) 1px, transparent 1px);
  background-size: 40px 40px;
  touch-action: none;
}
.ptg-viewport.is-dragover {
  box-shadow: inset 0 0 0 2px var(--c2-info);
  background-color: rgba(56, 189, 248, 0.05);
}
.ptg-world {
  position: absolute;
  top: 0;
  left: 0;
  width: 0;
  height: 0;
  transform-origin: 0 0;
  will-change: transform;
}
.ptg-edges {
  position: absolute;
  top: 0;
  left: 0;
  overflow: visible;
  pointer-events: none;
}

/* ---------------- 边 ---------------- */

.ptg-edge {
  fill: none;
  stroke-linecap: round;
  stroke-linejoin: round;
  transition: stroke 0.2s;
}
.ptg-edge-hit {
  fill: none;
  stroke: transparent;
  stroke-width: 16;
  pointer-events: stroke;
  cursor: pointer;
}
.ptg-edge-group .ptg-edge {
  stroke: var(--c2-text-3);
  stroke-width: 1.8;
}
/* 活跃边底光：加宽 + 模糊的呼吸光带，衬托沿路径流动的粒子 */
.ptg-edge-glow {
  fill: none;
  stroke: var(--c2-primary);
  stroke-width: 7;
  opacity: 0.16;
  filter: blur(2.4px);
  pointer-events: none;
  animation: ptg-glow-breathe 2.6s ease-in-out infinite;
}
.edge-running .ptg-edge-glow {
  stroke: var(--c2-info);
  opacity: 0.2;
}
.edge-lateral .ptg-edge-glow {
  stroke: var(--c2-purple);
}
/* 沿路径移动的发光粒子：方向 = 流量方向；半径是世界坐标，缩放时同步变化 */
.ptg-edge-flow {
  color: var(--c2-primary);
  fill: currentColor;
  opacity: 0.95;
  pointer-events: none;
  filter: drop-shadow(0 0 3px currentColor) drop-shadow(0 0 7px currentColor);
}
.ptg-edge-flow.flow-running {
  color: var(--c2-info);
}
.ptg-edge-flow.flow-lateral {
  color: var(--c2-purple);
}
/* 执行中：蓝色流动 */
.edge-running .ptg-edge {
  stroke: var(--c2-info);
  stroke-width: 2.4;
  stroke-dasharray: 3 9;
  filter: drop-shadow(0 0 3px rgba(56, 189, 248, 0.55));
  animation: ptg-flow 0.7s linear infinite;
}
/* 待执行：灰色虚线 */
.edge-pending .ptg-edge {
  stroke: var(--c2-text-3);
  stroke-width: 1.6;
  stroke-dasharray: 5 5;
}
/* 计划边：蓝色虚线（与真实待执行边区分） */
.edge-planned .ptg-edge {
  stroke: var(--c2-info);
  stroke-width: 1.7;
  stroke-dasharray: 7 5;
  animation: ptg-flow 2.4s linear infinite;
}
/* 活跃：绿色流动（与粒子同向） */
.edge-active .ptg-edge {
  stroke: var(--c2-primary);
  stroke-width: 2;
  stroke-dasharray: 10 7;
  animation: ptg-flow 1.2s linear infinite;
}
/* 成功：绿色常亮 */
.edge-success .ptg-edge {
  stroke: var(--c2-primary);
  stroke-width: 2.4;
  filter: drop-shadow(0 0 4px rgba(18, 216, 154, 0.5));
}
/* 横向链路：紫色点划 */
.edge-lateral .ptg-edge {
  stroke: var(--c2-purple);
  stroke-width: 2;
  stroke-dasharray: 4 4;
  animation: ptg-flow 1.8s linear infinite;
}
/* 失败：红色加粗 + 流动 + 抖动，两端脉冲 */
.edge-failed .ptg-edge {
  stroke: var(--c2-danger);
  stroke-width: 3;
  stroke-dasharray: 9 5;
  filter: drop-shadow(0 0 5px rgba(242, 85, 90, 0.6));
  animation: ptg-flow 0.9s linear infinite, ptg-edge-shake 0.45s ease-in-out infinite;
}
/* 选中边加亮 */
.ptg-edge-group.is-selected .ptg-edge {
  filter: drop-shadow(0 0 5px rgba(230, 236, 245, 0.65));
  stroke-width: 2.8;
}
.ptg-edge-pulse {
  fill: var(--c2-danger);
  opacity: 0.9;
  animation: ptg-pulse 1.2s ease-out infinite;
}
.ptg-edge-pulse-b {
  animation-delay: 0.6s;
}
.ptg-edge-draft {
  fill: none;
  stroke: var(--c2-info);
  stroke-width: 1.8;
  stroke-dasharray: 6 6;
  animation: ptg-flow 0.8s linear infinite;
}

/* 边标签 */
.ptg-edge-label {
  position: absolute;
  z-index: 3;
  transform: translate(-50%, -50%);
  max-width: 220px;
  padding: 1px 7px;
  border: 1px solid var(--c2-border);
  border-radius: 4px;
  background: rgba(8, 11, 17, 0.84);
  color: var(--c2-text-2);
  font-family: var(--c2-mono);
  font-size: 10.5px;
  line-height: 15px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  cursor: pointer;
  user-select: none;
}
.ptg-edge-label.edge-planned {
  color: var(--c2-info);
  border-color: rgba(56, 189, 248, 0.4);
}
.ptg-edge-label.edge-running {
  color: var(--c2-info);
  border-color: rgba(56, 189, 248, 0.5);
}
.ptg-edge-label.edge-success {
  color: var(--c2-primary);
  border-color: var(--c2-primary-b);
}
.ptg-edge-label.edge-failed {
  color: var(--c2-danger);
  border-color: rgba(242, 85, 90, 0.55);
  background: rgba(40, 12, 14, 0.9);
}
.ptg-edge-label.edge-lateral {
  color: var(--c2-purple);
  border-color: rgba(167, 139, 250, 0.4);
}

/* ---------------- 节点 ---------------- */

.ptg-node {
  position: absolute;
  z-index: 2;
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 8px 10px;
  box-sizing: border-box;
  border: 1px solid var(--c2-border-light);
  border-radius: 10px;
  background: linear-gradient(160deg, var(--c2-panel-2), var(--c2-panel));
  box-shadow: 0 6px 18px rgba(0, 0, 0, 0.4);
  color: var(--c2-text);
  user-select: none;
  cursor: grab;
  transition: border-color 0.18s, box-shadow 0.18s;
}
.ptg-node-worker {
  border-color: rgba(56, 189, 248, 0.42);
}
.ptg-node-host {
  border-color: rgba(18, 216, 154, 0.3);
}
.ptg-node:hover {
  border-color: var(--c2-border-strong);
}
.ptg-node.is-selected {
  z-index: 4;
  border-color: var(--c2-primary);
  box-shadow: 0 0 0 2px var(--c2-primary-a), 0 6px 18px rgba(0, 0, 0, 0.45);
}
.ptg-node.is-focus {
  z-index: 4;
  border-color: var(--c2-info);
  box-shadow: 0 0 0 2px var(--c2-info-a), 0 0 22px rgba(56, 189, 248, 0.35);
}
.ptg-node.is-planned {
  border-style: dashed;
  border-color: var(--c2-info);
  background: linear-gradient(160deg, rgba(22, 32, 45, 0.92), rgba(17, 24, 35, 0.86));
}
.ptg-node.is-failed {
  border-color: var(--c2-danger);
  box-shadow: 0 0 0 2px var(--c2-danger-a), 0 0 20px rgba(242, 85, 90, 0.28);
  animation: ptg-node-shake 0.5s ease-in-out 3;
}
.ptg-node.is-offline {
  opacity: 0.82;
}
.ptg-node.is-dragging {
  z-index: 5;
  cursor: grabbing;
  border-color: var(--c2-primary);
  box-shadow: 0 0 0 2px var(--c2-primary-b), 0 12px 28px rgba(0, 0, 0, 0.55);
}
.ptg-node.is-link-target {
  border-color: var(--c2-info);
  box-shadow: 0 0 0 2px var(--c2-info-a), 0 0 22px rgba(56, 189, 248, 0.4);
}
.ptg-node.is-locked {
  cursor: not-allowed;
}
.ptg-node-head {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  min-width: 0;
}
.ptg-node-icon {
  flex: none;
  width: 42px;
  height: 42px;
  display: block;
}
/* v-html 注入的 SVG 不带 scope 属性，需要用 :deep 命中 */
.ptg-node-icon :deep(svg) {
  width: 42px;
  height: 42px;
  display: block;
}
.ptg-node-info {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 1px;
  line-height: 15px;
}
.ptg-node-name {
  font-size: 13px;
  font-weight: 600;
  color: var(--c2-text);
  line-height: 17px;
}
.ptg-node-ip {
  font-size: 11px;
  color: var(--c2-info);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.ptg-node-sub {
  font-size: 11px;
  color: var(--c2-text-3);
}
.ptg-node-sub b {
  color: var(--c2-text-2);
  font-weight: 500;
}
.ptg-node-foot {
  display: flex;
  align-items: center;
  gap: 4px;
  margin-top: auto;
  min-height: 16px;
  overflow: hidden;
}
.ptg-tag {
  padding: 0 5px;
  border: 1px solid var(--c2-border);
  border-radius: 3px;
  background: var(--c2-panel-3);
  color: var(--c2-text-3);
  font-size: 10px;
  line-height: 15px;
  white-space: nowrap;
}
.ptg-tag-port {
  color: var(--c2-info);
  border-color: rgba(56, 189, 248, 0.35);
}
.ptg-tag-socks {
  color: var(--c2-purple);
  border-color: rgba(167, 139, 250, 0.42);
  background: var(--c2-purple-a);
}
.ptg-tag-relay {
  color: var(--c2-warn);
  border-color: rgba(245, 165, 36, 0.4);
  background: var(--c2-warn-a);
}
.ptg-status {
  position: absolute;
  top: -9px;
  right: 10px;
  padding: 0 7px;
  border: 1px solid var(--c2-border-light);
  border-radius: 999px;
  background: var(--c2-panel-3);
  color: var(--c2-text-2);
  font-size: 10px;
  line-height: 16px;
  letter-spacing: 0.2px;
  white-space: nowrap;
}
.ptg-status.st-online,
.ptg-status.st-forwarding,
.ptg-status.st-active,
.ptg-status.st-success {
  color: var(--c2-primary);
  border-color: var(--c2-primary-b);
  background: var(--c2-primary-a);
}
.ptg-status.st-waiting,
.ptg-status.st-pending,
.ptg-status.st-planned {
  color: var(--c2-info);
  border-color: rgba(56, 189, 248, 0.35);
  background: var(--c2-info-a);
}
.ptg-status.st-running {
  color: var(--c2-info);
  border-color: rgba(56, 189, 248, 0.5);
  background: var(--c2-info-a);
  animation: ptg-status-blink 1s ease-in-out infinite;
}
.ptg-status.st-failed,
.ptg-status.st-aborted {
  color: var(--c2-danger);
  border-color: rgba(242, 85, 90, 0.5);
  background: var(--c2-danger-a);
}
.ptg-status.st-offline {
  color: var(--c2-text-3);
}
.ptg-lock {
  position: absolute;
  top: -9px;
  left: 10px;
  width: 18px;
  height: 18px;
  display: flex;
  align-items: center;
  justify-content: center;
  border: 1px solid rgba(245, 165, 36, 0.55);
  border-radius: 50%;
  background: var(--c2-warn-a);
  color: var(--c2-warn);
  font-size: 11px;
}
.ptg-port {
  position: absolute;
  top: 50%;
  width: 12px;
  height: 12px;
  transform: translateY(-50%);
  box-sizing: border-box;
  border: 2px solid var(--c2-info);
  border-radius: 50%;
  background: var(--c2-panel);
  opacity: 0;
  transition: opacity 0.15s, box-shadow 0.15s;
  z-index: 2;
}
.ptg-port-in {
  left: -7px;
}
.ptg-port-out {
  right: -7px;
  cursor: crosshair;
  background: var(--c2-panel-2);
}
.ptg-node:hover .ptg-port,
.ptg-node.is-selected .ptg-port,
.ptg-node.is-link-target .ptg-port {
  opacity: 1;
}
.ptg-port-out:hover {
  box-shadow: 0 0 0 4px var(--c2-info-a);
}
.is-linking .ptg-port-in {
  opacity: 0.9;
  animation: ptg-port-pulse 1s ease-in-out infinite;
}

/* ---------------- 空态 / 锁定 / 图例 / 缩放 / tooltip ---------------- */

.ptg-empty {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 24px;
  text-align: center;
  pointer-events: none;
}
.ptg-empty-icon {
  display: block;
  opacity: 0.4;
  filter: saturate(0.7);
}
.ptg-empty-icon :deep(svg) {
  width: 64px;
  height: 64px;
  display: block;
}
.ptg-empty-title {
  font-size: 14px;
  color: var(--c2-text-2);
}
.ptg-empty-sub {
  max-width: 520px;
  font-size: 12px;
  line-height: 1.7;
  color: var(--c2-text-3);
}
.ptg-lockbar {
  position: absolute;
  top: 12px;
  left: 50%;
  transform: translateX(-50%);
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 3px 12px;
  border: 1px solid rgba(245, 165, 36, 0.5);
  border-radius: 999px;
  background: rgba(50, 34, 8, 0.85);
  color: var(--c2-warn);
  font-size: 12px;
  pointer-events: none;
  z-index: 6;
}
.ptg-legend {
  position: absolute;
  left: 12px;
  bottom: 12px;
  max-width: calc(100% - 96px);
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding: 7px 10px;
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius);
  background: rgba(8, 11, 17, 0.82);
  backdrop-filter: blur(4px);
  z-index: 4;
  cursor: default;
}
.ptg-legend-row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 14px;
}
.ptg-lg-item {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  color: var(--c2-text-3);
  font-size: 11px;
  white-space: nowrap;
}
.ptg-lg-ico {
  display: inline-block;
  width: 20px;
  height: 20px;
  flex: none;
}
.ptg-lg-ico :deep(svg) {
  width: 20px;
  height: 20px;
  display: block;
}
.ptg-lg-line {
  display: inline-block;
  width: 20px;
  height: 0;
  border-top-width: 2px;
  border-top-style: solid;
  flex: none;
}
.ptg-lg-line.edge-active {
  border-top-color: var(--c2-primary);
}
.ptg-lg-line.edge-pending {
  border-top-color: var(--c2-text-3);
  border-top-style: dashed;
}
.ptg-lg-line.edge-planned {
  border-top-color: var(--c2-info);
  border-top-style: dashed;
}
.ptg-lg-line.edge-running {
  border-top-color: var(--c2-info);
}
.ptg-lg-line.edge-success {
  border-top-color: var(--c2-primary);
  box-shadow: 0 0 4px var(--c2-primary);
}
.ptg-lg-line.edge-failed {
  border-top-color: var(--c2-danger);
  border-top-width: 3px;
}
.ptg-lg-line.edge-lateral {
  border-top-color: var(--c2-purple);
  border-top-style: dotted;
}
.ptg-zoom {
  position: absolute;
  top: 12px;
  right: 12px;
  display: flex;
  align-items: center;
  gap: 4px;
  padding: 4px;
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius);
  background: rgba(17, 24, 35, 0.9);
  z-index: 4;
}
.ptg-ctrl {
  width: 26px;
  height: 24px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 0;
  border: 1px solid transparent;
  border-radius: var(--c2-radius-sm);
  background: transparent;
  color: var(--c2-text-2);
  font-size: 14px;
  line-height: 1;
  cursor: pointer;
  transition: border-color 0.15s, color 0.15s, background 0.15s;
}
.ptg-ctrl:hover {
  border-color: var(--c2-border-light);
  background: var(--c2-panel-2);
  color: var(--c2-primary);
}
/* 动效开关：开启时高亮，关闭时置灰（title 提示当前可执行动作） */
.ptg-ctrl-motion {
  font-size: 13px;
  color: var(--c2-text-3);
}
.ptg-ctrl-motion.is-on {
  border-color: var(--c2-primary-b);
  background: var(--c2-primary-a);
  color: var(--c2-primary);
}
/* 动效开启时补充「方向 = 流量方向」提示，关闭时不误导 */
.ptg-lg-hint {
  color: var(--c2-text-3);
  font-size: 11px;
}
.ptg-zoom-pct {
  min-width: 38px;
  text-align: center;
  color: var(--c2-text-3);
  font-size: 11px;
  user-select: none;
}
.ptg-drophint {
  position: absolute;
  top: 50%;
  left: 50%;
  transform: translate(-50%, -50%);
  padding: 8px 18px;
  border: 1px dashed var(--c2-info);
  border-radius: var(--c2-radius);
  background: rgba(8, 11, 17, 0.88);
  color: var(--c2-info);
  font-size: 13px;
  pointer-events: none;
  z-index: 5;
}
.ptg-tip {
  position: absolute;
  z-index: 20;
  max-width: 300px;
  padding: 6px 9px;
  border: 1px solid var(--c2-border-light);
  border-radius: var(--c2-radius-sm);
  background: rgba(9, 14, 21, 0.96);
  box-shadow: var(--c2-shadow);
  pointer-events: none;
}
.ptg-tip-title {
  margin-bottom: 2px;
  color: var(--c2-text);
  font-size: 12px;
  font-weight: 600;
  word-break: break-all;
}
.ptg-tip-line {
  color: var(--c2-text-2);
  font-size: 11px;
  line-height: 16px;
  word-break: break-all;
}
.ptg-tip-line:first-of-type {
  color: var(--c2-text-3);
}

/* ---------------- 动画 ---------------- */

@keyframes ptg-flow {
  to {
    stroke-dashoffset: -40;
  }
}
/* 活跃边底光的呼吸：让「隧道在线」的链路即使不盯粒子也能看出在动 */
@keyframes ptg-glow-breathe {
  0%,
  100% {
    opacity: 0.1;
  }
  50% {
    opacity: 0.28;
  }
}
@keyframes ptg-edge-shake {
  0%,
  100% {
    transform: translateX(0);
  }
  25% {
    transform: translateX(-1.5px);
  }
  75% {
    transform: translateX(1.5px);
  }
}
@keyframes ptg-node-shake {
  0%,
  100% {
    transform: translateX(0);
  }
  25% {
    transform: translateX(-2px);
  }
  75% {
    transform: translateX(2px);
  }
}
@keyframes ptg-pulse {
  0% {
    opacity: 0.9;
    r: 3.4;
  }
  100% {
    opacity: 0;
    r: 9;
  }
}
@keyframes ptg-port-pulse {
  0%,
  100% {
    box-shadow: 0 0 0 0 var(--c2-info-a);
  }
  50% {
    box-shadow: 0 0 0 5px var(--c2-info-a);
  }
}
@keyframes ptg-status-blink {
  0%,
  100% {
    opacity: 1;
  }
  50% {
    opacity: 0.55;
  }
}

@media (max-width: 992px) {
  .ptg-legend {
    max-width: calc(100% - 24px);
  }
  .ptg-empty-sub {
    max-width: 92%;
  }
}

/* 画布「✦」动效开关：关掉后保留静态线型与底光，不再跑流动/呼吸/抖动动画 */
.is-motion-off .ptg-edge,
.is-motion-off .ptg-edge-glow,
.is-motion-off .ptg-edge-draft,
.is-motion-off .ptg-edge-pulse,
.is-motion-off .ptg-status,
.is-motion-off .ptg-node.is-failed,
.is-motion-off .is-linking .ptg-port-in {
  animation: none !important;
}
.is-motion-off .ptg-edge-glow {
  opacity: 0.08;
}

/* 尊重系统降低动效偏好：只保留静态线型，不跑流动/抖动动画 */
@media (prefers-reduced-motion: reduce) {
  .ptg-edge,
  .ptg-edge-glow,
  .ptg-edge-draft,
  .ptg-edge-pulse,
  .ptg-status,
  .ptg-node.is-failed,
  .is-linking .ptg-port-in {
    animation: none !important;
  }
}
</style>
