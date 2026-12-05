<template>
  <el-dialog
    v-model="visible"
    :title="title"
    :width="dialogWidth"
    :fullscreen="isMobile"
    :top="isMobile ? '0' : '6vh'"
    append-to-body
    :close-on-click-modal="false"
    custom-class="process-browser-dialog"
    @closed="onClosed"
  >
    <div class="pb-head">
      <div class="pb-host">
        <span class="pb-dot" :class="{ online: host.online }" />
        <span class="pb-hostname">{{ host.hostname || '-' }}</span>
        <el-tag size="small" :type="host.online ? 'success' : 'info'">
          {{ host.online ? '在线' : '离线' }}
        </el-tag>
        <span class="text-3 mono">{{ host.osType || '-' }} · {{ host.cpu || '-' }}</span>
        <span class="text-3">后门 PID <b class="mono">{{ host.pid || '-' }}</b></span>
      </div>
      <div class="pb-meta">
        <el-tag size="small" :type="format === 'v2' ? 'success' : 'info'">{{ format || '—' }}</el-tag>
        <span class="text-3">快照 {{ snapshotText }}</span>
        <span class="text-3">
          共 {{ totalCount }} 个进程
          <span v-if="truncated">（已截断，展示 {{ rows.length }} 条）</span>
        </span>
      </div>
    </div>

    <div v-if="hasNotice" class="pb-alerts">
      <el-alert v-if="errorText" :title="errorText" type="error" :closable="false" show-icon />
      <el-alert
        v-if="!host.online"
        title="主机离线：仅展示最近一次快照，刷新与危险操作不可用。"
        type="warning"
        :closable="false"
        show-icon
      />
      <el-alert
        v-if="legacyMode"
        title="该后门只回报旧版进程列表（PID/名称），没有父进程信息，进程树不可用；重新生成后门后可查看完整字段并使用全部操作。"
        type="info"
        :closable="false"
        show-icon
      />
      <el-alert
        v-if="snapshotError"
        :title="'主机回报进程采集失败：' + snapshotError"
        type="error"
        :closable="false"
        show-icon
      />
      <el-alert v-if="gateText" :title="gateText" type="warning" :closable="false" show-icon />
    </div>

    <div class="pb-toolbar">
      <el-button
        size="small"
        icon="el-icon-refresh"
        :loading="refreshing"
        :disabled="!host.online"
        @click="refresh"
      >刷新</el-button>
      <el-radio-group v-model="viewMode" size="small">
        <el-radio-button value="list" :disabled="!treeAvailable">列表</el-radio-button>
        <el-radio-button value="tree" :disabled="!treeAvailable">进程树</el-radio-button>
      </el-radio-group>
      <el-input
        v-model="keyword"
        size="small"
        clearable
        placeholder="搜索 PID / 名称 / 用户 / 路径"
        class="pb-search"
      />
      <span v-if="keyword" class="pb-count">筛选出 {{ filteredRows.length }} / {{ rows.length }} 条</span>
      <span v-if="refreshing" class="pb-tip">已下发 0xA2，等待主机心跳回报…</span>
      <span v-if="viewMode === 'tree'" class="pb-tip">树视图为观察视图，注入/克隆/终止请切回列表</span>
    </div>

    <!-- 进程树：观察视图，按 PPID 建树并高亮后门进程链 -->
    <el-tree
      v-if="viewMode === 'tree'"
      ref="tree"
      :key="tableKey + '-tree'"
      v-loading="loading"
      :data="treeData"
      :props="{ label: 'name', children: 'children' }"
      :default-expanded-keys="expandedKeys"
      :expand-on-click-node="false"
      node-key="pid"
      :empty-text="emptyText"
      class="pb-tree"
    >
      <template #default="{ data }">
        <span class="pb-tree-node" :class="{ beacon: isBeacon(data.row) }">
          <span class="mono pb-tree-pid">{{ data.pid }}</span>
          <span class="pb-tree-name" :title="data.name">{{ data.name }}</span>
          <el-tag v-if="isBeacon(data.row)" size="small" type="success" class="pb-beacon">Beacon</el-tag>
          <span v-if="!isTablet" class="text-3 mono pb-tree-user">{{ data.user || '-' }}</span>
        </span>
      </template>
    </el-tree>

    <el-table
      v-else
      ref="table"
      :key="tableKey + '-proc'"
      v-loading="loading"
      :data="filteredRows"
      :empty-text="emptyText"
      size="small"
      highlight-current-row
      :max-height="tableHeight"
      :row-class-name="rowClass"
      style="width: 100%"
    >
      <el-table-column prop="pid" label="PID" :width="isMobile ? 76 : 84" sortable />
      <el-table-column v-if="!isMobile" prop="ppid" label="PPID" :width="isMobile ? 76 : 84" sortable>
        <template #default="{ row }">{{ row.ppid >= 0 ? row.ppid : '-' }}</template>
      </el-table-column>
      <el-table-column prop="name" label="进程" :min-width="isMobile ? 120 : 180" sortable>
        <template #default="{ row }">
          <span class="pb-proc">
            <span class="mono pb-name" :title="row.name">{{ row.name || '-' }}</span>
            <el-tag v-if="isBeacon(row)" size="small" type="success" class="pb-beacon">Beacon</el-tag>
          </span>
        </template>
      </el-table-column>
      <el-table-column v-if="!isTablet" prop="user" label="用户" min-width="140" sortable show-overflow-tooltip>
        <template #default="{ row }">{{ row.user || '-' }}</template>
      </el-table-column>
      <el-table-column v-if="!isTablet" prop="arch" label="架构" width="80">
        <template #default="{ row }">{{ row.arch || '-' }}</template>
      </el-table-column>
      <el-table-column v-if="!isTablet" prop="session" label="会话" width="80">
        <template #default="{ row }">{{ row.session >= 0 ? row.session : '-' }}</template>
      </el-table-column>
      <el-table-column v-if="!isTablet" prop="path" label="路径" min-width="220" sortable show-overflow-tooltip>
        <template #default="{ row }"><span class="mono">{{ row.path || '-' }}</span></template>
      </el-table-column>
      <el-table-column
        v-if="hasRowActions"
        label="操作"
        width="124"
        align="center"
        :fixed="isMobile ? false : 'right'"
      >
        <template #default="{ row }">
          <div class="pb-acts">
            <el-button
              v-if="canInject"
              link
              size="small"
              class="pb-act pb-act--inject"
              :disabled="!canInjectRow(row)"
              @click="injectRow(row)"
            >注入</el-button>
            <el-button
              v-if="canClone"
              link
              size="small"
              class="pb-act pb-act--clone"
              :disabled="!canCloneRow(row)"
              @click="cloneRow(row)"
            >克隆</el-button>
            <el-button
              v-if="canKill"
              link
              size="small"
              class="pb-act pb-act--kill"
              :disabled="!canKillRow(row)"
              @click="killRow(row)"
            >终止</el-button>
          </div>
        </template>
      </el-table-column>
    </el-table>

    <template #footer><span class="pb-footer">
      <span class="pb-footer-tip">
        {{ canDanger
          ? '列表为最近一次快照；操作列只显示本主机平台与后门能力支持的项。'
          : '列表为最近一次快照；当前账号缺少主机危险操作权限，仅可查看进程。' }}
      </span>
      <el-button size="small" @click="visible = false">关闭</el-button>
    </span></template>
  </el-dialog>

  <!-- 文件管理节点选择：注入/克隆的产物落点由操作员在这里指定 -->
  <el-dialog
    v-model="pick.visible"
    :title="pickTitle"
    width="460px"
    append-to-body
    :close-on-click-modal="false"
    custom-class="pb-pick-dialog"
  >
    <div class="pb-pick">
      <p class="pb-pick-target">
        目标进程：PID <b class="mono">{{ pick.row ? pick.row.pid : '-' }}</b>
        <span class="mono">{{ pick.row && pick.row.name }}</span>
      </p>
      <el-form label-width="92px" size="small">
        <el-form-item label="文件管理节点" required>
          <node-select
            v-model="pick.fileworker"
            kind="file"
            placeholder="选择文件管理节点"
            empty-text="尚无已添加的文件管理节点"
          />
        </el-form-item>
      </el-form>
      <p class="pb-pick-tip">{{ pickTip }}</p>
    </div>
    <template #footer>
      <el-button size="small" @click="pick.visible = false">取消</el-button>
      <el-button size="small" type="primary" :loading="picking" @click="confirmPick">生成并下发</el-button>
    </template>
  </el-dialog>
</template>

<script>
import responsive from '@/mixins/responsive'
import NodeSelect from '@/components/NodeSelect.vue'
import { getProcessSnapshot, injectShellcode, cloneProcess, killProcess, getTaskLog } from '@/api/hosts'
import { parseProcessSnapshot, tsToStr, buildProcessTree, processAncestorPids } from '@/api/normalize'

const CRITICAL_WINDOWS_PROCS = ['csrss.exe', 'wininit.exe', 'lsass.exe', 'services.exe', 'winlogon.exe', 'smss.exe']

export default {
  name: 'ProcessBrowserDialog',
  mixins: [responsive],
  components: { NodeSelect },
  props: {
    host: {
      type: Object,
      default: () => ({})
    }
  },
  data() {
    return {
      visible: false,
      loading: false,
      refreshing: false,
      // viewMode：列表 / 进程树。v2 快照可用时默认树视图。
      viewMode: 'list',
      rows: [],
      format: '',
      processAt: 0,
      total: 0,
      truncated: false,
      snapshotError: '',
      keyword: '',
      errorText: '',
      pollTimer: null,
      pollAttempt: 0,
      pollMax: 12,
      baselineTaskIds: new Set(),
      baselineAt: 0,
      requestSeq: 0,
      viewportHeight: typeof window !== 'undefined' ? window.innerHeight : 800,
      // pick 是「文件管理节点选择」弹窗的状态：注入与克隆共用。
      pick: { visible: false, mode: 'inject', row: null, fileworker: '' },
      picking: false
    }
  },
  computed: {
    // 危险操作档：注入 Shellcode 与终止进程
    canDanger() {
      return this.$store.getters.hasPerm('host:danger')
    },
    capsList() {
      if (Array.isArray(this.host.capsList)) return this.host.capsList
      return String(this.host.caps || '')
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean)
    },
    isWindows() {
      return String(this.host.osType || '').toLowerCase().indexOf('win') >= 0
    },
    isAmd64() {
      return String(this.host.cpu || '').toLowerCase() === 'amd64'
    },
    canInject() {
      if (!this.canDanger || !this.host.online) return false
      return this.isWindows && this.isAmd64 && this.capsList.indexOf('proc_inject_v1') >= 0
    },
    canClone() {
      if (!this.canDanger || !this.host.online) return false
      return this.isWindows && this.isAmd64 && this.capsList.indexOf('proc_clone_v1') >= 0
    },
    canKill() {
      return this.canDanger && !!this.host.online && this.capsList.indexOf('proc_kill_v1') >= 0
    },
    // 操作列只渲染本主机真正支持的动作：不支持的项（如 Linux 主机的注入/克隆）
    // 每行都画成置灰按钮只会占列宽、制造噪音，改为整列隐藏并由 gateText 说明原因。
    hasRowActions() {
      return this.canInject || this.canClone || this.canKill
    },
    hasNotice() {
      return !!(
        this.errorText ||
        !this.host.online ||
        this.legacyMode ||
        this.snapshotError ||
        this.gateText
      )
    },
    legacyMode() {
      return this.format === 'legacy'
    },
    snapshotText() {
      return this.processAt ? tsToStr(Math.floor(this.processAt / 1000)) : '-'
    },
    totalCount() {
      return this.total || this.rows.length
    },
    tableHeight() {
      // Element UI 的 max-height 只接受数字或 px 字符串，vh 不会参与表体高度计算，
      // 表体会被根节点裁切且无法滚动；这里按视口高度换算成像素值。
      const h = this.viewportHeight || 800
      if (this.isMobile) return Math.max(220, Math.round(h * 0.52))
      return Math.max(240, Math.min(Math.round(h * 0.6), h - 320))
    },
    dialogWidth() {
      if (this.isMobile) return '94%'
      return this.isTablet ? '92%' : '1080px'
    },
    title() {
      return '进程浏览器 · ' + (this.host.hostname || '')
    },
    filteredRows() {
      const kw = String(this.keyword || '').trim().toLowerCase()
      if (!kw) return this.rows
      return this.rows.filter(
        (r) =>
          String(r.pid).indexOf(kw) >= 0 ||
          String(r.name || '').toLowerCase().indexOf(kw) >= 0 ||
          String(r.user || '').toLowerCase().indexOf(kw) >= 0 ||
          String(r.path || '').toLowerCase().indexOf(kw) >= 0
      )
    },
    // 树视图需要父进程信息：只有 v2 快照带 PPID，旧格式快照禁用树视图。
    treeAvailable() {
      return this.format === 'v2' && this.rows.length > 0
    },
    // 后门进程及其祖先链的 PID 集合：命中即高亮并默认展开。
    beaconChain() {
      return processAncestorPids(this.rows, this.host.pid)
    },
    treeData() {
      const kw = String(this.keyword || '').trim().toLowerCase()
      let rows = this.filteredRows
      if (kw) {
        // 命中项连同祖先链一起保留，其余收起。
        const chain = new Set()
        rows.forEach((r) => {
          processAncestorPids(this.rows, r.pid).forEach((pid) => chain.add(pid))
        })
        rows = this.rows.filter((r) => chain.has(String(r.pid)))
      }
      return buildProcessTree(rows)
    },
    // 默认展开：后门进程链上的节点。
    expandedKeys() {
      return Array.from(this.beaconChain)
    },    emptyText() {
      if (this.keyword) return '没有匹配的进程'
      if (this.loading) return '加载中…'
      if (!this.host.online) return '主机离线且暂无进程快照'
      if (this.refreshing) return '已下发 0xA2，等待主机回报…'
      return '暂无进程快照，点击刷新获取'
    },
    gateText() {
      if (!this.canDanger || !this.host.online) return ''
      const hidden = []
      if (!this.isWindows || !this.isAmd64) {
        hidden.push('注入、克隆（仅 Windows x64 后门支持）')
      } else {
        if (this.capsList.indexOf('proc_inject_v1') < 0) {
          hidden.push('注入（后门缺少 proc_inject_v1）')
        }
        if (this.capsList.indexOf('proc_clone_v1') < 0) {
          hidden.push('克隆（后门缺少 proc_clone_v1）')
        }
      }
      if (this.capsList.indexOf('proc_kill_v1') < 0) {
        hidden.push('终止（后门缺少 proc_kill_v1）')
      }
      if (!hidden.length) return ''
      if (!this.hasRowActions) return '本机没有可用的进程操作：' + hidden.join('、')
      return '操作列已隐藏不可用项：' + hidden.join('、')
    },
    // 台账里的文件管理节点：注入与克隆的产物落点从这里选。
    fileNodes() {
      const all = this.$store.state.workers || []
      return all.filter((w) => w.kind === 'file')
    },
    pickTitle() {
      return this.pick.mode === 'clone' ? '克隆进程 · 选择载荷落点' : '注入 Shellcode · 选择载荷落点'
    },
    pickTip() {
      const pid = this.pick.row ? this.pick.row.pid : '-'
      if (this.pick.mode === 'clone') {
        return `将在所选节点上现场编译一份 Windows 载荷并推送，随后以该 PID 的映像克隆出新进程并注入载荷（目标主机上会新增一个同名进程）。目标 PID：${pid}`
      }
      return `将在所选节点上现场编译一份 Windows 载荷并推送，随后由后端从该节点取回并注入 PID ${pid} 进程内（不会新建进程）。`
    }
  },
  watch: {
    // 树数据到达后显式展开后门进程链：el-tree 的 default-expanded-keys
    // 只在数据就绪时生效，异步加载的快照拿不到它。
    treeData() {
      this.expandBeaconChain()
    }
  },
  mounted() {
    window.addEventListener('resize', this.syncViewportHeight)
  },
  beforeUnmount() {
    window.removeEventListener('resize', this.syncViewportHeight)
    this.stopPolling()
    this.requestSeq++
  },
  methods: {
    syncViewportHeight() {
      this.viewportHeight = window.innerHeight
    },
    open() {
      this.visible = true
      this.rows = []
      this.format = ''
      this.processAt = 0
      this.total = 0
      this.truncated = false
      this.snapshotError = ''
      this.keyword = ''
      this.errorText = ''
      this.viewMode = 'list'
      this.stopPolling()
      this.requestSeq++
      this.loadCache().then(() => {
        if (this.host.online && !this.rows.length) this.refresh()
      })
    },
    onClosed() {
      this.stopPolling()
      this.requestSeq++
    },
    stopPolling() {
      if (this.pollTimer) clearTimeout(this.pollTimer)
      this.pollTimer = null
    },
    async loadCache(silent = true) {
      if (!this.host.id) return
      this.loading = true
      try {
        const res = await getProcessSnapshot(this.host.id, false, silent)
        this.applySnapshot(res)
        if (silent) this.errorText = ''
      } catch (e) {
        if (!silent) this.errorText = (e && e.message) || '进程快照加载失败'
      } finally {
        this.loading = false
      }
    },
    applySnapshot(res) {
      const snap = parseProcessSnapshot(res)
      this.rows = snap.rows
      this.format = snap.format || 'legacy'
      this.processAt = snap.processAt
      this.total = snap.total
      this.truncated = !!snap.truncated
      this.snapshotError = snap.error || ''
      // v2 快照带父进程信息，默认进树视图；旧格式回落列表。
      this.viewMode = this.format === 'v2' ? 'tree' : 'list'
    },
    async refresh() {
      if (!this.host.online || this.refreshing || !this.host.id) return
      this.stopPolling()
      this.refreshing = true
      this.errorText = ''
      const seq = ++this.requestSeq
      try {
        const baseline = await getTaskLog(this.host.id, true)
        if (seq !== this.requestSeq) return
        this.baselineTaskIds = new Set(
          (baseline || []).filter((t) => t.type === '0xA2').map((t) => t.id)
        )
        const res = await getProcessSnapshot(this.host.id, true, false)
        if (seq !== this.requestSeq) return
        this.baselineAt = Number(res && res.process_at) || 0
        if (res && (res.process_json || res.data)) this.applySnapshot(res)
        this.pollMax = this.pollLimit()
        this.pollAttempt = 0
        this.schedulePoll(seq)
      } catch (e) {
        if (seq === this.requestSeq) {
          this.refreshing = false
          this.errorText = (e && e.message) || '刷新失败'
        }
      }
    },
    pollLimit() {
      const sleep = Number(this.host.sleepSeconds) || 10
      return Math.min(60, Math.max(12, Math.ceil((sleep + 30) / 2.5)))
    },
    schedulePoll(seq) {
      this.pollTimer = setTimeout(() => this.poll(seq), 2500)
    },
    async poll(seq) {
      if (seq !== this.requestSeq || !this.host.id) return
      if (this.pollAttempt++ >= this.pollMax) {
        this.refreshing = false
        this.errorText = '刷新超时：主机未在预期时间内回报进程列表，请稍后重试'
        return
      }
      try {
        const logs = await getTaskLog(this.host.id, true)
        if (seq !== this.requestSeq) return
        const fresh = (logs || []).find(
          (t) => t.type === '0xA2' && t.status === 'done' && !this.baselineTaskIds.has(t.id)
        )
        if (fresh) {
          // 后门先回报任务结果，约 1 秒后再发进程快照。
          setTimeout(async () => {
            if (seq !== this.requestSeq) return
            await this.loadCache(true)
            this.refreshing = false
            this.$emit('success')
          }, 1200)
          return
        }
      } catch (e) {
        // 静默重试
      }
      // 新 worker 的快速路径：worker 接收时间前进。
      try {
        const res = await getProcessSnapshot(this.host.id, false, true)
        if (seq !== this.requestSeq) return
        const at = Number(res && res.process_at) || 0
        if (at > this.baselineAt) {
          this.applySnapshot(res)
          this.refreshing = false
          this.$emit('success')
          return
        }
      } catch (e) {
        // 静默重试
      }
      if (seq === this.requestSeq) this.schedulePoll(seq)
    },
    isBeacon(row) {
      const self = String(this.host.pid || '')
      if (!self || self === '0') return false
      return String(row.pid) === self
    },
    /** 展开后门进程及其祖先链，并高亮后门节点。 */
    expandBeaconChain() {
      this.$nextTick(() => {
        const tree = this.$refs.tree
        if (!tree || typeof tree.getNode !== 'function') return
        this.beaconChain.forEach((pid) => {
          const node = tree.getNode(pid)
          if (node && typeof node.expand === 'function') node.expand()
        })
        const self = String(this.host.pid || '')
        if (self && this.beaconChain.has(self) && typeof tree.setCurrentKey === 'function') {
          tree.setCurrentKey(self)
        }
      })
    },
    rowClass({ row }) {
      return this.isBeacon(row) ? 'beacon-row' : ''
    },
    /**
     * 行级目标校验：口径与 master 的 validateTargetPID / KillProcess 一致。
     * 后门自身进程、Windows 的 PID 4（System）与 Linux 的 PID 1 一律拒绝，
     * 前端先置灰，避免点下去才被后端驳回。
     */
    isTargetRow(row) {
      if (!row) return false
      const pid = Number(row.pid)
      if (!(pid > 0)) return false
      if (this.isBeacon(row)) return false
      if (this.isWindows && pid === 4) return false
      if (!this.isWindows && pid === 1) return false
      return true
    },
    canInjectRow(row) {
      return this.canInject && this.isTargetRow(row)
    },
    canCloneRow(row) {
      return this.canClone && this.isTargetRow(row)
    },
    canKillRow(row) {
      return this.canKill && this.isTargetRow(row)
    },
    /**
     * 打开「文件管理节点选择」弹窗。
     *
     * 注入与克隆的载荷由监听器现场生成并推送到操作员选定的节点，
     * 因此必须先选落点再下发——产物落在哪台文件节点上，操作员要能自己决定。
     */
    openPick(row, mode) {
      this.pick.mode = mode
      this.pick.row = row
      this.pick.fileworker = this.defaultFileNode()
      this.pick.visible = true
    },
    defaultFileNode() {
      const nodes = this.fileNodes
      const online = nodes.find((w) => w.online)
      if (online) return online.id
      return nodes.length ? nodes[0].id : ''
    },
    injectRow(row) {
      if (!this.canInjectRow(row)) return
      this.openPick(row, 'inject')
    },
    cloneRow(row) {
      if (!this.canCloneRow(row)) return
      this.openPick(row, 'clone')
    },
    async confirmPick() {
      const row = this.pick.row
      const mode = this.pick.mode
      const fileworker = this.pick.fileworker
      if (!row) return
      if (!fileworker) {
        this.$message({ message: '请先选择文件管理节点', type: 'warning' })
        return
      }
      this.picking = true
      try {
        const res =
          mode === 'clone'
            ? await cloneProcess(this.host.id, row.pid, fileworker)
            : await injectShellcode(this.host.id, row.pid, fileworker)
        this.pick.visible = false
        this.$message({
          message: (res && res.message) || '已受理，结果请在主机执行日志与主机任务日志查看',
          type: 'success'
        })
        this.$emit('success')
      } catch (e) {
        // 请求拦截器已提示
      } finally {
        this.picking = false
      }
    },
    async killRow(row) {
      if (!this.canKillRow(row)) return
      const name = row.name || '未知进程'
      const critical =
        this.isWindows && CRITICAL_WINDOWS_PROCS.indexOf(String(row.name || '').toLowerCase()) >= 0
      const warning = critical ? ' 警告：该进程属于 Windows 关键系统进程，终止可能导致主机蓝屏或重启。' : ''
      try {
        await this.$confirm(
          `确认终止 PID ${row.pid}（${name}）？此操作不可恢复。${warning}`,
          '终止进程',
          { type: 'error', confirmButtonText: '确认终止', cancelButtonText: '取消' }
        )
      } catch (e) {
        return
      }
      try {
        const res = await killProcess(this.host.id, row.pid)
        this.$message({ message: (res && res.message) || '终止任务已下发', type: 'success' })
        this.$emit('success')
        setTimeout(() => {
          if (this.visible && this.host.online) this.refresh()
        }, 1500)
      } catch (e) {
        // 请求拦截器已提示
      }
    }
  }
}
</script>

<style scoped>
.pb-pick-target {
  margin: 0 0 12px;
  font-size: 13px;
  color: var(--c2-text);
}
.pb-pick-tip {
  margin: 4px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--c2-text-2);
}
.pb-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px 16px;
  margin-bottom: 10px;
}
.pb-host {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.pb-hostname {
  font-size: 15px;
  font-weight: 600;
  color: var(--c2-text);
}
.pb-meta {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  font-size: 12px;
}
.pb-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  display: inline-block;
  background: var(--c2-danger);
}
.pb-dot.online {
  background: var(--c2-primary);
}

/* 提示条：多条同时出现时压成 12px 字号，别把表格挤下去 */
.pb-alerts {
  display: grid;
  gap: 6px;
  margin-bottom: 10px;
}
.pb-alerts :deep(.el-alert) {
  padding: 5px 10px;
}
.pb-alerts :deep(.el-alert__title) {
  font-size: 12px;
  line-height: 1.55;
}
.pb-alerts :deep(.el-alert__icon) {
  font-size: 14px;
  width: 14px;
  margin-right: 6px;
}

.pb-toolbar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  margin: 0 0 10px;
}
.pb-search {
  width: 300px;
  max-width: 100%;
}
.pb-count,
.pb-tip {
  font-size: 12px;
  color: var(--c2-text-3);
}

/* 进程名不换行：行高才稳定，超长省略，悬停看全名 */
.pb-proc {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
}
.pb-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.pb-beacon {
  flex: none;
}

/* 行内操作：与全局表格操作列同款的文字按钮，按动作着色、单行不换行 */
.pb-acts {
  display: flex;
  align-items: center;
  justify-content: center;
  white-space: nowrap;
}
.pb-acts .el-button {
  height: 20px;
  padding: 0;
  border: 0;
  background: transparent;
  font-size: 12px;
  font-weight: 500;
  line-height: 20px;
}
.pb-acts .el-button.pb-act--inject {
  color: var(--c2-warn);
}
.pb-acts .el-button.pb-act--clone {
  color: var(--c2-info);
}
.pb-acts .el-button.pb-act--kill {
  color: var(--c2-danger);
}
.pb-acts .el-button.pb-act--inject:not(.is-disabled):hover,
.pb-acts .el-button.pb-act--inject:not(.is-disabled):focus {
  background: transparent;
  color: #ffc76a;
}
.pb-acts .el-button.pb-act--clone:not(.is-disabled):hover,
.pb-acts .el-button.pb-act--clone:not(.is-disabled):focus {
  background: transparent;
  color: #8ad8ff;
}
.pb-acts .el-button.pb-act--kill:not(.is-disabled):hover,
.pb-acts .el-button.pb-act--kill:not(.is-disabled):focus {
  background: transparent;
  color: #ff8388;
}
/* 文本按钮的禁用态：保持无底无边，只降透明度，避免出现灰色方块 */
.pb-acts .el-button.is-disabled,
.pb-acts .el-button.is-disabled:hover,
.pb-acts .el-button.is-disabled:focus {
  background: transparent;
  border: 0;
  color: var(--c2-text-3);
  opacity: 0.55;
  cursor: not-allowed;
}

.pb-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  width: 100%;
}
.pb-footer-tip {
  font-size: 12px;
  color: var(--c2-text-3);
}
:deep(.beacon-row td) {
  background: rgba(18, 216, 154, 0.08) !important;
}
/* 进程树：观察视图 */
.pb-tree {
  background: transparent;
  max-height: 62vh;
  overflow: auto;
  padding: 4px 0;
}
.pb-tree-node {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  width: 100%;
}
.pb-tree-node.beacon {
  background: rgba(18, 216, 154, 0.1);
  border-radius: 3px;
  padding: 1px 4px;
}
.pb-tree-pid {
  color: var(--c2-text-3);
  font-size: 12px;
  min-width: 52px;
}
.pb-tree-name {
  color: var(--c2-text-1);
  font-size: 13px;
}
.pb-tree-user {
  font-size: 12px;
  margin-left: 8px;
}
@media (max-width: 768px) {
  .pb-search {
    width: 100%;
  }
  .pb-footer {
    flex-wrap: wrap;
  }
}
</style>
