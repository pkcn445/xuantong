<template>
  <el-dialog
    v-model="visible"
    :title="title"
    :width="dialogWidth"
    :fullscreen="isMobile"
    :top="isMobile ? '0' : '8vh'"
    append-to-body
    :close-on-click-modal="false"
    custom-class="plugin-runtime-dialog"
    @closed="onClosed"
  >
    <div class="pr-head">
      <div class="pr-host">
        <span class="pr-dot" :class="{ online: host.online }" />
        <span class="pr-hostname">{{ host.hostname || '-' }}</span>
        <el-tag size="small" :type="host.online ? 'success' : 'info'">
          {{ host.online ? '在线' : '离线' }}
        </el-tag>
        <span class="text-3 mono">{{ host.osType || '-' }} · {{ host.cpu || '-' }}</span>
      </div>
      <div class="pr-meta">
        <span class="text-3">插件不设固定执行时限，长跑插件由这里观测与终止</span>
      </div>
    </div>

    <el-alert
      v-if="gateText"
      :title="gateText"
      type="warning"
      :closable="false"
      show-icon
      class="pr-alert"
    />
    <el-alert
      v-if="errorText"
      :title="errorText"
      type="error"
      :closable="false"
      show-icon
      class="pr-alert"
    />

    <div class="pr-toolbar">
      <el-button
        size="small"
        icon="el-icon-refresh"
        :loading="refreshing"
        :disabled="!canQuery"
        @click="refresh"
      >刷新</el-button>
      <span v-if="refreshing" class="pr-tip">已下发 0xAB list，等待主机心跳回报…</span>
      <span class="text-3">0xA8 任务结果附「（插件编号 #N）」，可据此与下表对应</span>
    </div>

    <el-table
      :key="tableKey"
      v-loading="refreshing"
      :data="rows"
      :empty-text="emptyText"
      size="small"
      :max-height="tableHeight"
      style="width: 100%"
    >
      <el-table-column prop="id" label="编号" :width="isMobile ? 70 : 80" />
      <el-table-column prop="kind" label="类型" :width="isMobile ? 70 : 90" />
      <el-table-column label="入口 / 执行方式" min-width="140">
        <template #default="{ row }">
          <span class="mono">{{ row.entry || '-' }}</span>
        </template>
      </el-table-column>
      <el-table-column label="启动时间" :width="isMobile ? 150 : 170">
        <template #default="{ row }">{{ timeText(row.startedAt) }}</template>
      </el-table-column>
      <el-table-column label="阶段" :width="isMobile ? 100 : 110">
        <template #default="{ row }">
          <el-tag size="small" :type="row.phase === 'entry' ? 'warning' : 'success'">
            {{ phaseText(row.phase) }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column label="已收输出" :width="isMobile ? 90 : 100">
        <template #default="{ row }">{{ sizeText(row.outputBytes) }}</template>
      </el-table-column>
      <el-table-column v-if="canKill" label="操作" :width="isMobile ? 80 : 90">
        <template #default="{ row }">
          <el-button size="small" type="danger" link @click="kill(row)">终止</el-button>
        </template>
      </el-table-column>
    </el-table>

    <div v-if="loadedOnce && !rows.length && !refreshing" class="pr-empty-tip text-3">
      没有运行中的插件。插件结束后原 0xA8 任务可在主机执行日志/任务日志查看结果。
    </div>
  </el-dialog>
</template>

<script>
import responsive from '@/mixins/responsive'
import { listHostPlugins, killHostPlugin, getTaskLog } from '@/api/hosts'
import { tsToStr } from '@/api/normalize'

export default {
  name: 'PluginRuntimeDialog',
  mixins: [responsive],
  props: {
    host: {
      type: Object,
      default: () => ({})
    }
  },
  data() {
    return {
      visible: false,
      rows: [],
      refreshing: false,
      loadedOnce: false,
      errorText: '',
      pollTimer: null,
      pollAttempt: 0,
      pollMax: 12,
      baselineTaskIds: new Set(),
      requestSeq: 0,
      tableKey: 0
    }
  },
  computed: {
    capsList() {
      if (Array.isArray(this.host.capsList)) return this.host.capsList
      return String(this.host.caps || '')
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean)
    },
    hasCtlCap() {
      return this.capsList.indexOf('plugin_ctl_v1') >= 0
    },
    canQuery() {
      return !!this.host.id && !!this.host.online && this.hasCtlCap
    },
    canKill() {
      return this.canQuery && this.$store.getters.hasPerm('host:danger')
    },
    gateText() {
      if (!this.host.online) return '主机离线：无法查询或终止运行中插件。'
      if (!this.hasCtlCap) {
        return '该后门未上报 plugin_ctl_v1：需重新生成并部署后门后才能列出与终止运行中插件。'
      }
      if (!this.$store.getters.hasPerm('host:view')) return '当前账号没有主机查看权限。'
      return ''
    },
    dialogWidth() {
      if (this.isMobile) return '94%'
      return this.isTablet ? '92%' : '960px'
    },
    tableHeight() {
      const h = (typeof window !== 'undefined' && window.innerHeight) || 800
      if (this.isMobile) return Math.max(220, Math.round(h * 0.5))
      return Math.max(240, Math.min(Math.round(h * 0.55), h - 320))
    },
    title() {
      return '运行中插件 · ' + (this.host.hostname || '')
    },
    emptyText() {
      if (this.refreshing) return '已下发 0xAB list，等待主机回报…'
      if (this.errorText) return '加载失败'
      if (!this.loadedOnce) return '尚未获取运行中插件'
      return '没有运行中的插件'
    }
  },
  beforeUnmount() {
    this.stopPolling()
    this.requestSeq++
  },
  methods: {
    timeText(sec) {
      return sec ? tsToStr(sec) : '-'
    },
    phaseText(phase) {
      if (phase === 'entry') return '入口执行中'
      if (phase === 'async') return '异步回调'
      return '运行中'
    },
    sizeText(n) {
      const v = Number(n) || 0
      if (v < 1024) return v + ' B'
      if (v < 1024 * 1024) return (v / 1024).toFixed(1) + ' KiB'
      return (v / 1024 / 1024).toFixed(1) + ' MiB'
    },
    open() {
      this.visible = true
      this.rows = []
      this.errorText = ''
      this.loadedOnce = false
      this.refreshing = false
      this.stopPolling()
      this.requestSeq++
      if (this.canQuery) this.refresh()
    },
    onClosed() {
      this.stopPolling()
      this.requestSeq++
    },
    stopPolling() {
      if (this.pollTimer) clearTimeout(this.pollTimer)
      this.pollTimer = null
    },
    async refresh() {
      if (!this.canQuery || this.refreshing) return
      this.stopPolling()
      this.refreshing = true
      this.errorText = ''
      const seq = ++this.requestSeq
      try {
        const baseline = await getTaskLog(this.host.id, true)
        if (seq !== this.requestSeq) return
        this.baselineTaskIds = new Set(
          (baseline || []).filter((t) => t.type === '0xAB').map((t) => t.id)
        )
        await listHostPlugins(this.host.id)
        if (seq !== this.requestSeq) return
        this.pollMax = this.pollLimit()
        this.pollAttempt = 0
        this.schedulePoll(seq)
      } catch (e) {
        if (seq === this.requestSeq) {
          this.refreshing = false
          this.errorText = (e && e.message) || '下发插件列表任务失败'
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
        this.errorText = '获取超时：主机未在预期时间内回报插件列表，请稍后到任务日志查看 0xAB 结果'
        return
      }
      try {
        const logs = await getTaskLog(this.host.id, true)
        if (seq !== this.requestSeq) return
        const fresh = (logs || []).find(
          (t) =>
            t.type === '0xAB' &&
            t.status === 'done' &&
            t.content === 'list' &&
            !this.baselineTaskIds.has(t.id)
        )
        if (fresh) {
          this.applyResult(fresh.result)
          this.refreshing = false
          return
        }
      } catch (e) {
        // 静默重试
      }
      if (seq === this.requestSeq) this.schedulePoll(seq)
    },
    applyResult(result) {
      let doc = null
      try {
        doc = JSON.parse(String(result || ''))
      } catch (e) {
        doc = null
      }
      if (!doc || !Array.isArray(doc.running)) {
        this.errorText = '主机回报的插件列表无法解析，请到任务日志查看 0xAB 结果'
        return
      }
      this.rows = doc.running.map((r) => ({
        id: r.id,
        kind: r.kind || '',
        entry: r.entry || '',
        startedAt: Number(r.started_at) || 0,
        phase: r.phase || 'running',
        outputBytes: Number(r.output_bytes) || 0,
        pid: Number(r.pid) || 0
      }))
      this.loadedOnce = true
      this.tableKey++
    },
    async kill(row) {
      const label = '插件 #' + row.id + '（' + (row.kind || '-') + (row.entry ? ' · ' + row.entry : '') + '）'
      try {
        await this.$confirm(
          `确认终止运行中${label}？终止是发信号，插件的终态与已收集输出请看原 0xA8 任务结果。`,
          '终止插件',
          { type: 'warning', confirmButtonText: '终止', cancelButtonText: '取消' }
        )
      } catch (e) {
        return
      }
      try {
        const res = await killHostPlugin(this.host.id, row.id)
        const base = (res && res.message) || '终止请求已受理'
        this.$message({
          // 终止是发信号：提示去看日志里的终态，不在这里声称插件已终止。
          message: base + '；插件终态请到主机执行日志与任务日志查看',
          type: 'success'
        })
        // 给后门一个心跳周期完成终止，再刷新列表（不在此处声称插件已终止）。
        setTimeout(() => {
          if (this.visible && this.canQuery) this.refresh()
        }, 4000)
      } catch (e) {
        // 拦截器已提示
      }
    }
  }
}
</script>

<style scoped>
.pr-head {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 10px;
}
.pr-host {
  display: flex;
  align-items: center;
  gap: 8px;
}
.pr-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #5f6f85;
}
.pr-dot.online {
  background: #37c98a;
}
.pr-hostname {
  font-weight: 600;
}
.pr-alert {
  margin-bottom: 8px;
}
.pr-toolbar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  margin-bottom: 8px;
}
.pr-tip {
  color: #d9a441;
  font-size: 12px;
}
.pr-empty-tip {
  margin-top: 8px;
  font-size: 12px;
}
</style>
