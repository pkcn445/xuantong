<template>
  <div class="page page-fill">
    <div class="page-head">
      <div>
        <div class="page-title"><span class="bar" />主机管理</div>
        <div class="page-desc">
          受控主机按「入口根 → 内网子级」展示：直连主机回连监听器，内网主机经父级横向链路接入；
          NC 反弹主机在独立视图，两类主机状态语义不同
        </div>
      </div>
      <div class="toolbar">
        <el-button size="small" icon="el-icon-refresh" @click="refreshCurrent">刷新</el-button>
      </div>
    </div>

    <el-tabs v-model="activeTab" class="host-tabs fill-tabs">
      <el-tab-pane label="受控主机" name="host" class="host-pane">
        <!-- 监听器 / 筛选 / 统计 -->
        <div class="panel">
          <div class="panel-body listener-bar">
            <div class="lb-item">
              <span class="lb-label">监听器节点</span>
              <node-select
                v-model="listenerId"
                kind="listener"
                placeholder="请选择监听器节点"
                style="width: 280px"
                @change="onListenerChange"
              />
            </div>
            <div class="lb-item">
              <span class="lb-label">主机状态</span>
              <el-radio-group v-model="query.status" size="small" @change="onFilterChange">
                <el-radio-button value="">全部</el-radio-button>
                <el-radio-button value="online">在线</el-radio-button>
                <el-radio-button value="offline">离线</el-radio-button>
              </el-radio-group>
            </div>
            <div v-if="isTree" class="lb-item">
              <span class="lb-label">入口</span>
              <el-radio-group v-model="query.via" size="small" @change="onFilterChange">
                <el-radio-button value="">全部</el-radio-button>
                <el-radio-button value="direct">直连</el-radio-button>
                <el-radio-button value="lateral">内网</el-radio-button>
              </el-radio-group>
            </div>
            <div class="lb-item">
              <span class="lb-label">视图</span>
              <el-radio-group v-model="viewMode" size="small" @change="onViewModeChange">
                <el-radio-button value="tree">会话树</el-radio-button>
                <el-radio-button value="flat">平铺</el-radio-button>
              </el-radio-group>
            </div>
            <div class="lb-item">
              <el-switch v-model="autoRefresh" size="small" active-text="自动刷新" @change="onAutoRefreshChange" />
              <span class="refresh-meta mono">{{ lastLoadedText }}</span>
            </div>
            <div class="lb-item flex-1">
              <el-input
                v-model="query.keyword"
                size="small"
                placeholder="搜索 IP / 主机名 / 账户 / 备注"
                prefix-icon="el-icon-search"
                clearable
                style="max-width: 280px"
                @input="onKeywordInput"
              />
              <el-button v-if="hasFilters" link size="small" class="reset-filters" @click="resetFilters">
                清空筛选
              </el-button>
            </div>
            <div class="lb-stats">
              <span class="s-item"><b class="mono">{{ stat.all || 0 }}</b> 台主机</span>
              <span class="s-item on"><b class="mono">{{ stat.online || 0 }}</b> 在线</span>
              <span class="s-item off"><b class="mono">{{ stat.offline || 0 }}</b> 离线</span>
              <template v-if="isTree">
                <span class="s-item direct"><b class="mono">{{ stat.direct || 0 }}</b> 直连</span>
                <span class="s-item lateral"><b class="mono">{{ stat.lateral || 0 }}</b> 内网</span>
                <span class="s-item depth"><b class="mono">L{{ stat.maxDepth || 0 }}</b> 最深</span>
                <span class="s-item roots"><b class="mono">{{ stat.total || 0 }}</b> 入口</span>
              </template>
            </div>
          </div>
          <div class="entry-legend">
            <span class="lg"><i class="shape direct" />直连：直接回连监听器</span>
            <span class="lg"><i class="shape lateral" />内网：经父级横向链路接入（SMB / TCP）</span>
            <span class="lg muted">父级行可展开；点内网行的「父级」跳到上游主机</span>
          </div>
        </div>

        <!-- 会话列表 -->
        <div class="panel fill-panel">
          <div class="panel-head">
            <div class="panel-title">
              <span class="dot" />
              {{ isTree ? '会话列表' : '上线主机列表' }}
              <span class="title-sub" v-if="isTree">按入口根分组，内网主机挂在父级之下</span>
            </div>
            <div v-if="!isMobile" class="panel-tools">
              <span class="title-sub">双击行打开主机详情</span>
            </div>
          </div>

          <!-- 勾选后才出现的批量操作条：没有选择时不占位，减少常驻按钮噪音 -->
          <div v-if="selection.length" class="bulk-bar">
            <span class="bulk-text">
              已选 <b class="mono">{{ selection.length }}</b> 台主机
              <span v-if="onlineSelection.length < selection.length" class="bulk-sub">
                （{{ onlineSelection.length }} 台在线）
              </span>
            </span>
            <el-button
              size="small"
              type="danger"
              plain
              icon="el-icon-switch-button"
              :disabled="!onlineSelection.length"
              @click="batchOffline"
            >批量下线</el-button>
            <el-button size="small" type="danger" plain icon="el-icon-delete" @click="batchDelete">
              批量删除
            </el-button>
            <el-button size="small" link @click="clearSelection">取消选择</el-button>
          </div>

          <el-alert
            v-if="treeTruncated"
            type="warning"
            show-icon
            :closable="false"
            class="list-alert"
            title="主机数量超过会话树上限，已切换为平铺视图"
            description="平铺视图按主机分页；会话树用于还原父子关系，不适合超大主机集合。"
          />
          <el-alert
            v-else-if="isTree && treeDegraded"
            type="info"
            show-icon
            :closable="false"
            class="list-alert"
            title="链路明细暂不可用，已按主机上报的链路元数据展示"
            description="内网标识、父级与深度仍然有效；投递技术与目标地址可能显示为未知。"
          />

          <div class="fill-table">
            <el-table
              ref="table"
              :key="tableKey"
              v-loading="loading"
              :data="displayRows"
              size="small"
              height="100%"
              style="width: 100%"
              row-key="id"
              :tree-props="{ children: 'children' }"
              :indent="isMobile ? 28 : 44"
              :default-expand-all="isTree"
              :row-class-name="rowClassName"
              @row-dblclick="onRowDblClick"
              @selection-change="onSelectionChange"
            >
              <template #empty>
                <el-empty :description="emptyText" :image-size="84" />
              </template>

              <el-table-column v-if="!isMobile" type="selection" width="42" />

              <!-- 主机 / 角色（树表第一列） -->
              <el-table-column :label="isTree ? '主机 / 会话' : '主机'" :min-width="isMobile ? 210 : 280">
                <template #default="{ row }">
                  <div class="host-cell">
                    <span class="dot" :class="row.status" />
                    <div class="host-main">
                      <div class="host-line">
                        <span class="host-name text-2 ellipsis">{{ row.hostname }}</span>
                        <span class="role-chip" :class="row.entry">
                          <i class="rc-dot" />{{ hostEntryLabel(row) }}
                        </span>
                        <span v-if="row.context" class="ctx-chip" title="为表明父子路径而保留，自身不命中筛选">路径</span>
                        <span v-if="row.entry === 'lateral' && row.lateralLink && isTablet" class="tech-chip">
                          {{ lateralTechniqueLabel(row.lateralLink.technique) }}
                        </span>
                      </div>
                      <div class="host-sub mono">
                        <span class="addr">{{ hostAddrLabel(row) }}</span>
                        <span class="sep">·</span>
                        <span>PID {{ row.pid }}</span>
                        <template v-if="row.entry === 'lateral'">
                          <span class="sep">·</span>
                          <span class="parent-inline" :title="hostParentLabel(row)">父级 {{ hostParentLabel(row) }}</span>
                        </template>
                      </div>
                    </div>
                  </div>
                </template>
              </el-table-column>

              <!-- 入口路径：CS 风格的 pivot 列 -->
              <el-table-column v-if="!isTablet" label="入口路径" min-width="210">
                <template #default="{ row }">
                  <div v-if="row.entry === 'lateral'" class="entry-cell">
                    <div class="entry-route">
                      <span class="route-tech">{{ lateralTechniqueLabel(row.lateralLink && row.lateralLink.technique) }}</span>
                      <span class="mono route-link">{{ routeLabel(row) }}</span>
                      <span class="state-chip" :class="lateralState(row)">{{ lateralStateLabel(lateralState(row)) }}</span>
                    </div>
                    <div class="entry-parent">
                      <span class="text-3">父级</span>
                      <el-button link size="small" class="parent-link" @click.stop="goParent(row)">{{ parentShort(row) }}</el-button>
                      <span v-if="row.entryAddr" class="mono entry-addr">→ {{ row.entryAddr }}</span>
                    </div>
                  </div>
                  <div v-else class="entry-cell direct">
                    <div class="entry-route">
                      <span class="route-tech direct">直连</span>
                      <span class="mono route-link">{{ row.workerName }}</span>
                    </div>
                    <div class="entry-parent text-3">
                      <span>入口根</span>
                      <span v-if="childCount(row)" class="child-count">· {{ childCount(row) }} 个内网子级</span>
                    </div>
                  </div>
                </template>
              </el-table-column>

              <el-table-column v-if="!isTablet" label="系统 / 账户" width="158">
                <template #default="{ row }">
                  <div class="proc-cell">
                    <span class="text-2 ellipsis">{{ row.osVersion }}</span>
                    <span class="mono text-3 ellipsis">{{ row.username }} · {{ row.osType || '-' }}</span>
                  </div>
                </template>
              </el-table-column>

              <el-table-column v-if="!isTablet" label="最后心跳" width="158">
                <template #default="{ row }">
                  <div class="proc-cell">
                    <span class="mono text-2">{{ row.onlineAt }}</span>
                    <span class="mono text-3">{{ relativeTime(row.onlineAt) }}</span>
                  </div>
                </template>
              </el-table-column>

              <el-table-column v-if="!isMobile" label="睡眠倒计时" width="130">
                <template #default="{ row }">
                  <count-down :seconds="row.sleepSeconds" :running="row.online" />
                </template>
              </el-table-column>

              <el-table-column v-if="!isTablet" label="备注" min-width="110">
                <template #default="{ row }">
                  <el-input
                    v-if="remarkEditId === row.id"
                    :ref="(el) => setRemarkInput(el)"
                    v-model="remarkDraft"
                    size="small"
                    maxlength="80"
                    placeholder="备注（回车保存）"
                    @keyup.enter="commitRemark(row)"
                    @keyup.esc="cancelRemark"
                    @blur="commitRemark(row)"
                  />
                  <span
                    v-else
                    class="remark-tap"
                    :class="{ 'is-empty': !row.remark }"
                    title="点击编辑备注"
                    @click.stop="startRemark(row)"
                  >{{ row.remark || '点击填写备注' }}</span>
                </template>
              </el-table-column>

              <el-table-column label="状态" width="70">
                <template #default="{ row }">
                  <el-tag size="small" :type="row.online ? 'success' : 'info'">
                    {{ row.online ? '在线' : '离线' }}
                  </el-tag>
                </template>
              </el-table-column>

              <el-table-column label="操作" :width="isMobile ? 96 : 118" :fixed="isMobile ? false : 'right'">
                <template #default="{ row }">
                  <el-button link size="small" @click="goDetail(row)">详情</el-button>
                  <el-dropdown trigger="click" class="row-more" @command="(cmd) => onRowCommand(cmd, row)">
                    <el-button link size="small">更多</el-button>
                    <template #dropdown>
                      <el-dropdown-menu>
                        <el-dropdown-item v-if="row.entry === 'lateral'" command="parent">
                          跳到父级
                        </el-dropdown-item>
                        <el-dropdown-item command="offline" :disabled="!row.online">下线</el-dropdown-item>
                        <el-dropdown-item command="remove" divided :style="{ color: 'var(--c2-danger)' }">
                          删除主机
                        </el-dropdown-item>
                      </el-dropdown-menu>
                    </template>
                  </el-dropdown>
                </template>
              </el-table-column>
            </el-table>
          </div>

          <div class="pager">
            <span class="pager-total">
              共 <b class="mono">{{ stat.total || 0 }}</b>
              {{ isTree ? '个入口根' : '台主机' }}
              <template v-if="isTree"> · 本页 {{ stat.pageHosts || 0 }} 台</template>
            </span>
            <el-pagination
              background
              layout="sizes, prev, pager, next"
              :total="stat.total || 0"
              :current-page="page"
              :page-size="pageSize"
              :page-sizes="pageSizes"
              @current-change="onPageChange"
              @size-change="onSizeChange"
            />
          </div>
        </div>
      </el-tab-pane>

      <el-tab-pane label="NC 反弹主机" name="nc" lazy>
        <nc-host-panel ref="ncPanel" />
      </el-tab-pane>

      <el-tab-pane label="网络拓扑" name="topology" lazy>
        <topology-graph ref="topoPanel" :active="activeTab === 'topology'" />
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<script>
import NodeSelect from '@/components/NodeSelect.vue'
import CountDown from '@/components/CountDown.vue'
import NcHostPanel from '@/views/host/NcHostPanel.vue'
import TopologyGraph from '@/components/TopologyGraph.vue'
import responsive from '@/mixins/responsive'
import { listHostSessionTree, listHostsPage, exitHost, removeHost, setRemark } from '@/api/hosts'
import {
  hostAddrLabel,
  hostEntryLabel,
  hostParentLabel,
  lateralStateLabel,
  lateralTechniqueLabel
} from '@/api/normalize'
import { relativeTime } from '@/utils/format'

function emptyStat() {
  return { total: 0, all: 0, online: 0, offline: 0, direct: 0, lateral: 0, maxDepth: 0, pageHosts: 0 }
}

export default {
  name: 'HostManage',
  components: { NodeSelect, CountDown, NcHostPanel, TopologyGraph },
  mixins: [responsive],
  data() {
    return {
      // 支持 #/host?tab=nc 直接落到 NC 反弹主机视图（方便分享/排障）。
      activeTab: this.$route && this.$route.query.tab === 'nc' ? 'nc' : 'host',
      loading: false,
      listenerId: '',
      // viewMode：tree = 会话树（入口根分页），flat = 平铺（主机分页）。
      viewMode: 'tree',
      // treeRows 是入口根（children 为内网子级）；rows 是平铺主机。
      treeRows: [],
      rows: [],
      selection: [],
      // selectedIds 跨刷新保留勾选：自动刷新 / 翻页后按 id 恢复（行对象会换）。
      selectedIds: [],
      stat: emptyStat(),
      treeTruncated: false,
      treeDegraded: false,
      query: { keyword: '', status: '', via: '' },
      page: 1,
      pageSize: 10,
      // 自动刷新：默认关闭，操作员按需开启（编辑备注 / 弹窗/ 页面隐藏时自动暂停）。
      autoRefresh: false,
      lastLoadedAt: 0,
      timer: null,
      // 备注点击编辑：同一时刻只编辑一行；空白或未改动时静默还原，不整表刷新。
      remarkEditId: '',
      remarkDraft: '',
      remarkOriginal: '',
      applyingSelection: false,
      // keywordTimer 是搜索框的防抖句柄；reqSeq 用于丢弃过期响应。
      keywordTimer: null,
      reqSeq: 0
    }
  },
  computed: {
    isTree() {
      return this.viewMode === 'tree'
    },
    displayRows() {
      return this.isTree ? this.treeRows : this.rows
    },
    onlineSelection() {
      return this.selection.filter((row) => row && row.online)
    },
    hasFilters() {
      return !!(this.query.keyword || this.query.status || (this.isTree && this.query.via))
    },
    lastLoadedText() {
      if (!this.lastLoadedAt) return '未刷新'
      const d = new Date(this.lastLoadedAt)
      const pad = (n) => String(n).padStart(2, '0')
      return '更新于 ' + pad(d.getHours()) + ':' + pad(d.getMinutes()) + ':' + pad(d.getSeconds())
    },
    pageSizes() {
      return this.isTree ? [5, 10, 20, 50] : [10, 20, 50, 100]
    },
    tableKey() {
      // 断点变化时列会增删，必须重建表格，避免表头与单元格错位；
      // 切换视图/节点也要重建，保证树表按新数据重新展开。
      return `${this.viewMode}-${this.listenerId}-${this.isMobile ? 'm' : 'd'}${this.isTablet ? 't' : 'd'}`
    },
    emptyText() {
      if (this.loading) return '加载中…'
      if (!this.listenerId) return '请选择监听器节点'
      if (this.query.keyword || this.query.status || this.query.via) return '没有命中筛选条件的主机'
      return this.isTree ? '该监听器节点下暂无主机' : '该监听器节点下暂无上线主机'
    }
  },
  async created() {
    const workers = await this.$store.dispatch('ensureWorkers')
    const listeners = workers.filter((w) => w.kind === 'listener')
    if (listeners.length) {
      this.listenerId = (listeners.find((w) => w.online) || listeners[0]).id
    }
    this.load()
    this.startTimer()
  },
  watch: {
    activeTab(val) {
      // 自动刷新只在本页签可见时跑，切走停表，切回来再恢复。
      if (val === 'host') this.startTimer()
      else this.stopTimer()
    }
  },
  beforeUnmount() {
    if (this.keywordTimer) clearTimeout(this.keywordTimer)
    this.stopTimer()
  },
  methods: {
    relativeTime,
    hostAddrLabel,
    hostEntryLabel,
    hostParentLabel,
    lateralStateLabel,
    lateralTechniqueLabel,
    hostLabel(row) {
      const addr = hostAddrLabel(row)
      return addr && addr !== '-' ? `${row.hostname}（${addr}）` : row.hostname
    },
    childCount(row) {
      return Array.isArray(row.children) ? row.children.length : 0
    },
    lateralState(row) {
      return (row.lateralLink && row.lateralLink.state) || (row.lateral && row.lateral.state) || ''
    },
    routeLabel(row) {
      const link = row.lateralLink || row.lateral || {}
      const transport = String(link.transport || '').toUpperCase()
      const direction = link.direction || ''
      return [transport, direction].filter(Boolean).join(' · ') || '链路'
    },
    parentShort(row) {
      const parent = row.lateralParent
      if (parent && (parent.hostname || parent.local_ip)) {
        return parent.hostname && parent.hostname !== '-' ? parent.hostname : parent.local_ip
      }
      const id = (parent && parent.id) || (row.lateral && row.lateral.parent_host_id) || ''
      return id ? id.slice(0, 8) : '未知'
    },
    rowClassName({ row }) {
      const cls = []
      if (row.entry === 'lateral') cls.push('row-lateral')
      if (row.context) cls.push('row-context')
      if (!row.online) cls.push('row-offline')
      if (row.entry !== 'lateral') cls.push('row-direct')
      return cls.join(' ')
    },
    refreshCurrent() {
      if (this.activeTab === 'nc') {
        if (this.$refs.ncPanel) this.$refs.ncPanel.load()
        return
      }
      // 网络拓扑页签的刷新按钮交给画布自己（保留聚焦 / 缩放与动效状态）。
      if (this.activeTab === 'topology') {
        if (this.$refs.topoPanel) this.$refs.topoPanel.load()
        return
      }
      this.load()
    },
    async load() {
      if (!this.listenerId) {
        this.treeRows = []
        this.rows = []
        this.stat = emptyStat()
        return
      }
      const seq = ++this.reqSeq
      this.loading = true
      try {
        if (this.isTree) {
          const res = await listHostSessionTree(this.listenerId, {
            page: this.page,
            pageSize: this.pageSize,
            keyword: this.query.keyword,
            status: this.query.status,
            via: this.query.via
          })
          if (seq !== this.reqSeq) return
          this.treeTruncated = !!res.truncated
          this.treeDegraded = !!res.degraded
          this.stat = {
            total: res.total,
            all: res.all,
            online: res.online,
            offline: res.offline,
            direct: res.direct,
            lateral: res.lateral,
            maxDepth: res.maxDepth,
            pageHosts: res.pageHosts
          }
          this.treeRows = res.items
          if (res.truncated) {
            // 会话树不适合超大主机集合：自动回退平铺，避免半棵树。
            this.viewMode = 'flat'
            this.page = 1
            this.pageSize = 20
            this.clearSelection()
            this.notifyWarning('主机过多，已切换平铺视图')
            return this.load()
          }
          this.afterLoad()
          this.clampPage(res)
          return
        }
        const res = await listHostsPage(this.listenerId, {
          page: this.page,
          pageSize: this.pageSize,
          keyword: this.query.keyword,
          status: this.query.status,
          via: this.query.via
        })
        if (seq !== this.reqSeq) return
        this.treeTruncated = false
        this.treeDegraded = false
        this.rows = res.items
        this.stat = {
          total: res.total,
          all: res.all,
          online: res.online,
          offline: res.offline,
          direct: 0,
          lateral: 0,
          maxDepth: 0,
            pageHosts: res.items.length
        }
        this.afterLoad()
        this.clampPage(res)
      } catch (e) {
        // 请求层已给出可读提示；保留上一次列表，避免自动刷新失败时清空正在看的主机。
      } finally {
        if (seq === this.reqSeq) this.loading = false
      }
    },
    /** 数据落地后的公共收尾：记录刷新时间并按 id 恢复勾选。 */
    afterLoad() {
      this.lastLoadedAt = Date.now()
      if (this.selectedIds.length) this.$nextTick(() => this.applySelection())
    },
    clampPage(res) {
      if (!res) return
      // 删主机后当前页可能越界（末页被删空）：退回最后一页。
      if (res.total > 0 && this.page > 1 && this.page > Math.ceil(res.total / this.pageSize)) {
        this.page = Math.ceil(res.total / this.pageSize)
        this.load()
      }
    },
    notifyWarning(message) {
      this.$message({ message, type: 'warning', duration: 1800 })
    },
    onListenerChange() {
      // 切换监听器时先清空旧列表，避免请求失败时把上一个节点的主机显示在当前节点下
      this.clearSelection()
      this.treeRows = []
      this.rows = []
      this.stat = emptyStat()
      this.treeTruncated = false
      this.treeDegraded = false
      this.page = 1
      this.load()
    },
    onViewModeChange() {
      this.clearSelection()
      this.rows = []
      this.treeRows = []
      this.stat = emptyStat()
      this.treeTruncated = false
      this.treeDegraded = false
      this.page = 1
      this.pageSize = this.isTree ? 10 : 20
      this.load()
    },
    onFilterChange() {
      // 筛选变化后清空勾选，避免批量操作作用到被筛掉的隐藏主机。
      this.clearSelection()
      this.page = 1
      this.load()
    },
    onKeywordInput() {
      if (this.keywordTimer) clearTimeout(this.keywordTimer)
      this.keywordTimer = setTimeout(() => {
        this.clearSelection()
        this.page = 1
        this.load()
      }, 300)
    },
    resetFilters() {
      this.query = { keyword: '', status: '', via: '' }
      this.clearSelection()
      this.page = 1
      this.load()
    },
    onPageChange(page) {
      this.page = page
      this.load()
    },
    onSizeChange(size) {
      this.pageSize = size
      this.page = 1
      this.load()
    },

    /* ---------------- 勾选与批量操作 ---------------- */

    /**
     * 勾选变化。
     *
     * 自动刷新 / 翻页会重建行对象，selection 不能只存行引用：这里同步一份 id，
     * 数据刷新后按 id 在 applySelection 里恢复勾选（找不到的行自然失效）。
     */
    onSelectionChange(rows) {
      if (this.applyingSelection) return
      // 刷新数据时 el-table 会先清空内部选择再触发一次空 selection-change；
      // 此时不能让 selectedIds 丢掉，否则刷新后无法按 id 恢复勾选。
      if (!rows.length && this.selectedIds.length && this.loading) return
      this.selection = rows
      this.selectedIds = rows.map((r) => r.id)
    },
    /** 按 id 在当前页数据里恢复勾选（自动刷新、翻页后调用）。 */
    applySelection() {
      const table = this.$refs.table
      if (!table || typeof table.toggleRowSelection !== 'function') return
      if (!this.selectedIds.length) {
        this.selection = []
        return
      }
      const wanted = new Set(this.selectedIds)
      const rows = []
      const walk = (list) => {
        ;(list || []).forEach((row) => {
          if (wanted.has(row.id)) rows.push(row)
          if (Array.isArray(row.children) && row.children.length) walk(row.children)
        })
      }
      walk(this.displayRows)
      if (!rows.length) {
        this.selectedIds = []
        this.selection = []
        return
      }
      this.applyingSelection = true
      table.clearSelection()
      rows.forEach((row) => table.toggleRowSelection(row, true))
      this.selection = rows
      this.selectedIds = rows.map((r) => r.id)
      this.applyingSelection = false
    },
    clearSelection() {
      this.applyingSelection = true
      if (this.$refs.table && typeof this.$refs.table.clearSelection === 'function') {
        this.$refs.table.clearSelection()
      }
      this.applyingSelection = false
      this.selection = []
      this.selectedIds = []
    },

    /* ---------------- 备注：点击编辑，改动才保存 ---------------- */

    setRemarkInput(el) {
      if (el) this._remarkInput = el
    },
    startRemark(row) {
      this.remarkEditId = row.id
      this.remarkDraft = row.remark || ''
      this.remarkOriginal = row.remark || ''
      this.$nextTick(() => {
        if (this._remarkInput && typeof this._remarkInput.focus === 'function') this._remarkInput.focus()
      })
    },
    /** 回车 / 失焦提交：空白或未改动静默还原，不再弹警告、也不再整表刷新。 */
    async commitRemark(row) {
      if (this.remarkEditId !== row.id) return
      const next = String(this.remarkDraft || '').trim()
      const prev = String(this.remarkOriginal || '').trim()
      this.remarkEditId = ''
      this._remarkInput = null
      if (!next || next === prev) {
        row.remark = this.remarkOriginal || ''
        return
      }
      try {
        await setRemark(row.id, next)
        row.remark = next
        this.$message({ message: '备注已保存', type: 'success', duration: 1200 })
      } catch (e) {
        row.remark = this.remarkOriginal || ''
      }
    },
    cancelRemark() {
      this.remarkEditId = ''
      this._remarkInput = null
    },

    /* ---------------- 行操作 ---------------- */

    onRowCommand(command, row) {
      if (command === 'parent') this.goParent(row)
      else if (command === 'offline') this.offline(row)
      else if (command === 'remove') this.remove(row)
    },
    onRowDblClick(row, column, event) {
      if (!row || this.remarkEditId) return
      // 双击勾选框 / 按钮 / 备注等交互元素时不跳详情，避免误触。
      const target = event && event.target
      if (target && typeof target.closest === 'function') {
        if (target.closest('input, button, .el-checkbox, .el-dropdown, .remark-tap, .parent-link')) return
      }
      this.goDetail(row)
    },
    async offline(row) {
      try {
        await this.$confirm(`确认将主机「${this.hostLabel(row)}」下线？下线后该主机会话将被终止。`, '下线确认', {
          type: 'warning',
          confirmButtonText: '确认下线',
          cancelButtonText: '取消'
        })
      } catch (e) {
        return
      }
      await exitHost(row.id)
      this.$message({ message: '下线指令已下达', type: 'success' })
      this.load()
    },
    async remove(row) {
      try {
        await this.$confirm(`确认删除主机「${this.hostLabel(row)}」？该操作不可恢复。`, '删除确认', {
          type: 'warning',
          confirmButtonText: '确认删除',
          cancelButtonText: '取消'
        })
      } catch (e) {
        return
      }
      await removeHost(row.id)
      // 删掉的主机不能留在勾选集合里，否则刷新后 applySelection 会残留旧 id。
      this.selectedIds = this.selectedIds.filter((id) => id !== row.id)
      this.$message({ message: '主机已移除', type: 'success' })
      this.load()
    },
    async batchOffline() {
      const targets = this.onlineSelection
      if (!targets.length) return
      try {
        await this.$confirm(`确认将选中的 ${targets.length} 台在线主机下线？`, '批量下线确认', {
          type: 'warning',
          confirmButtonText: '确认下线',
          cancelButtonText: '取消'
        })
      } catch (e) {
        return
      }
      const results = await Promise.allSettled(targets.map((h) => exitHost(h.id)))
      const failed = results.filter((r) => r.status === 'rejected').length
      this.$message({ message: failed ? `已提交，${failed} 台失败` : '已批量下线', type: failed ? 'warning' : 'success' })
      this.load()
    },
    async batchDelete() {
      if (!this.selection.length) return
      try {
        await this.$confirm(`确认删除选中的 ${this.selection.length} 台主机？该操作不可恢复。`, '批量删除确认', {
          type: 'warning',
          confirmButtonText: '确认删除',
          cancelButtonText: '取消'
        })
      } catch (e) {
        return
      }
      const targets = this.selection.slice()
      const results = await Promise.allSettled(targets.map((h) => removeHost(h.id)))
      const failed = results.filter((r) => r.status === 'rejected').length
      this.selectedIds = this.selectedIds.filter((id) => !targets.some((h) => h.id === id))
      this.$message({ message: failed ? `已提交，${failed} 台失败` : '已批量删除', type: failed ? 'warning' : 'success' })
      this.load()
    },

    /* ---------------- 自动刷新 ---------------- */

    startTimer() {
      this.stopTimer()
      if (!this.autoRefresh || this.activeTab !== 'host' || !this.listenerId) return
      this.timer = setInterval(() => {
        // 正在加载、正在编辑备注、页面不可见时都不刷新，避免打断操作。
        if (this.loading || this.remarkEditId) return
        if (typeof document !== 'undefined' && document.hidden) return
        this.load()
      }, 30000)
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

    /* ---------------- 跳转 ---------------- */

    goDetail(row) {
      this.$router.push({ name: 'HostDetail', params: { id: row.id }, query: { worker: this.listenerId } })
    },
    goParent(row) {
      const parentId = (row.lateralParent && row.lateralParent.id) || (row.lateral && row.lateral.parent_host_id) || ''
      if (!parentId) {
        this.$message({ message: '未找到父级主机标识', type: 'info' })
        return
      }
      this.$router.push({ name: 'HostDetail', params: { id: parentId }, query: { worker: this.listenerId } })
    }
  }
}
</script>

<style scoped>
.host-tabs {
  flex: 1 1 auto;
  min-height: 0;
}
.host-tabs :deep(.el-tabs__header) {
  margin-bottom: 14px;
}
/* 受控主机页签：筛选条固定，列表面板吸收剩余高度 */
.host-tabs :deep(.host-pane) {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.host-tabs :deep(.host-pane > .panel:first-child) {
  flex: none;
}
.listener-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 16px;
}
.lb-item {
  display: flex;
  align-items: center;
  gap: 8px;
}
/* 搜索项保底宽度：宽屏下不会被右侧统计挤成一条缝 */
.lb-item.flex-1 {
  flex: 1 1 240px;
  min-width: 240px;
}
.lb-label {
  font-size: 12.5px;
  color: var(--c2-text-3);
  white-space: nowrap;
}
.lb-stats {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 14px;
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
.s-item.off b {
  color: var(--c2-text-3);
}
.s-item.direct b {
  color: var(--c2-primary);
}
.s-item.lateral b,
.s-item.depth b {
  color: var(--c2-purple);
}
.s-item.roots b {
  color: var(--c2-info);
}
.entry-legend {
  display: flex;
  flex-wrap: wrap;
  gap: 18px;
  padding: 0 16px 12px;
  border-top: 1px solid var(--c2-border);
  padding-top: 10px;
  font-size: 12px;
  color: var(--c2-text-2);
}
.entry-legend .lg {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.entry-legend .lg.muted {
  color: var(--c2-text-3);
}
.entry-legend .shape {
  width: 9px;
  height: 9px;
  display: inline-block;
}
.entry-legend .shape.direct {
  border-radius: 3px;
  background: var(--c2-primary);
}
.entry-legend .shape.lateral {
  border-radius: 50%;
  background: var(--c2-purple);
}
.title-sub {
  margin-left: 9px;
  font-size: 11.5px;
  font-weight: 400;
  color: var(--c2-text-3);
}
.panel-tools {
  display: flex;
  align-items: center;
  gap: 10px;
}
/* 自动刷新开关旁的最后刷新时间 */
.refresh-meta {
  font-size: 11px;
  color: var(--c2-text-3);
  white-space: nowrap;
}
.reset-filters {
  padding: 0;
  height: auto;
  font-size: 12px;
}
/* 勾选后出现的批量操作条 */
.bulk-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  padding: 8px 16px;
  border-bottom: 1px solid var(--c2-border);
  background: rgba(18, 216, 154, 0.05);
}
.bulk-text {
  font-size: 12.5px;
  color: var(--c2-text-2);
}
.bulk-text b {
  color: var(--c2-primary);
  font-size: 14px;
  margin: 0 1px;
}
.bulk-sub {
  color: var(--c2-text-3);
  font-size: 11.5px;
}
/* 备注：默认展示文本，点击才进入编辑 */
.remark-tap {
  display: inline-block;
  max-width: 100%;
  padding: 1px 2px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 12px;
  color: var(--c2-text-2);
  border-radius: 3px;
  cursor: pointer;
}
.remark-tap:hover {
  background: var(--c2-hover);
  color: var(--c2-text);
}
.remark-tap.is-empty {
  color: var(--c2-text-4);
}
.row-more {
  margin-left: 6px;
}
.list-alert {
  margin: 0 16px 10px;
}
.host-cell {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  min-width: 0;
}
.host-cell .dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex: none;
  margin-top: 6px;
  background: var(--c2-text-4);
}
.host-cell .dot.online {
  background: var(--c2-primary);
  box-shadow: 0 0 0 2px var(--c2-primary-a);
}
.host-main {
  min-width: 0;
  flex: 1;
}
.host-line {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.host-name {
  font-weight: 600;
  min-width: 0;
}
.role-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex: none;
  padding: 0 5px;
  height: 18px;
  border-radius: 4px;
  font-size: 10.5px;
  line-height: 18px;
  white-space: nowrap;
  border: 1px solid transparent;
}
.role-chip .rc-dot {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: currentColor;
}
.role-chip.direct {
  color: var(--c2-primary);
  background: var(--c2-primary-a);
  border-color: var(--c2-primary-b);
}
.role-chip.lateral {
  color: var(--c2-purple);
  background: var(--c2-purple-a);
  border-color: rgba(167, 139, 250, 0.32);
}
.tech-chip {
  flex: none;
  padding: 0 5px;
  height: 17px;
  line-height: 17px;
  border-radius: 3px;
  font-size: 10.5px;
  color: var(--c2-info);
  background: var(--c2-info-a);
}
.ctx-chip {
  flex: none;
  padding: 0 5px;
  height: 17px;
  line-height: 17px;
  border-radius: 3px;
  font-size: 10.5px;
  color: var(--c2-text-3);
  border: 1px dashed var(--c2-border-strong);
}
.host-sub {
  display: flex;
  align-items: center;
  gap: 5px;
  margin-top: 3px;
  font-size: 11px;
  color: var(--c2-text-3);
  min-width: 0;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}
.host-sub .addr {
  color: var(--c2-text-2);
}
.host-sub .sep {
  opacity: 0.6;
}
.parent-inline {
  overflow: hidden;
  text-overflow: ellipsis;
}
.entry-cell {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}
.entry-route {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  white-space: nowrap;
}
.route-tech {
  flex: none;
  font-size: 11px;
  color: var(--c2-purple);
}
.route-tech.direct {
  color: var(--c2-primary);
}
.route-link {
  font-size: 11px;
  color: var(--c2-text-2);
  overflow: hidden;
  text-overflow: ellipsis;
}
.state-chip {
  flex: none;
  font-size: 10.5px;
  line-height: 17px;
  height: 17px;
  padding: 0 5px;
  border-radius: 3px;
  color: var(--c2-text-3);
  border: 1px solid var(--c2-border);
}
.state-chip.active {
  color: var(--c2-primary);
  border-color: var(--c2-primary-b);
  background: var(--c2-primary-a);
}
.state-chip.pending {
  color: var(--c2-info);
  border-color: rgba(56, 189, 248, 0.3);
  background: var(--c2-info-a);
}
.state-chip.orphaned,
.state-chip.offline {
  color: var(--c2-warn);
  border-color: rgba(245, 165, 36, 0.3);
  background: var(--c2-warn-a);
}
.entry-parent {
  display: flex;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  min-width: 0;
  white-space: nowrap;
}
.entry-parent .parent-link {
  padding: 0;
  height: auto;
  font-size: 11.5px;
  color: var(--c2-info);
}
.entry-parent .entry-addr {
  color: var(--c2-text-3);
  font-size: 11px;
  overflow: hidden;
  text-overflow: ellipsis;
}
.child-count {
  color: var(--c2-purple);
}
.proc-cell {
  display: flex;
  flex-direction: column;
  line-height: 1.35;
  min-width: 0;
}
.proc-cell > span {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.proc-cell .mono {
  font-size: 11.5px;
}
.pager {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 16px;
  border-top: 1px solid var(--c2-border);
}
.pager-total {
  font-size: 12px;
  color: var(--c2-text-3);
}
.pager-total b {
  color: var(--c2-text);
}
:deep(.el-table__body tr.row-lateral > td.el-table__cell:first-child) {
  box-shadow: inset 3px 0 0 var(--c2-purple);
}
:deep(.el-table__body tr.row-direct > td.el-table__cell:first-child) {
  box-shadow: inset 3px 0 0 rgba(18, 216, 154, 0.45);
}
:deep(.el-table__body tr.row-lateral) {
  background: rgba(167, 139, 250, 0.035);
}
:deep(.el-table__body tr.row-context > td) {
  opacity: 0.66;
}
:deep(.el-table__body tr.row-offline .host-name) {
  color: var(--c2-text-2);
}

@media (max-width: 1100px) {
  /* 平板宽度下把搜索框放到独立一行，避免被筛选控件挤成一条缝 */
  .lb-item.flex-1 {
    flex: 1 1 100%;
  }
  .lb-item.flex-1 .el-input {
    width: 100% !important;
    max-width: none !important;
  }
}

@media (max-width: 720px) {
  .host-tabs :deep(.el-tabs__header) {
    margin-bottom: 10px;
  }
  .listener-bar {
    gap: 10px;
  }
  .lb-item {
    width: 100%;
    flex-wrap: wrap;
    gap: 6px;
  }
  .lb-item .node-select {
    width: 100% !important;
  }
  .lb-item .el-input {
    width: 100% !important;
    max-width: none !important;
  }
  .lb-stats {
    margin-left: 0;
    width: 100%;
    justify-content: space-between;
    gap: 8px;
  }
  .entry-legend {
    gap: 10px;
    padding: 10px 12px;
  }
  .pager {
    flex-wrap: wrap;
    justify-content: center;
    padding: 10px 12px;
  }
}
</style>
