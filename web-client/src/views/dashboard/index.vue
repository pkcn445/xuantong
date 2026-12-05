<template>
  <div
    class="page dash"
    v-loading="firstLoad"
    element-loading-text="正在加载平台数据…"
    element-loading-background="rgba(8, 11, 17, 0.72)"
  >
    <div class="page-head">
      <div>
        <div class="page-title"><span class="bar" />平台总览</div>
        <div class="page-desc">
          master 节点 <span class="mono">{{ res.master ? res.master.ip : '-' }}</span> 实时汇总 ·
          资源每 5 秒、节点与统计每 15 秒刷新
          <span v-if="updatedText" class="mono dash-updated">· 更新于 {{ updatedText }}</span>
        </div>
      </div>
      <div class="toolbar">
        <el-switch v-model="autoRefresh" active-text="自动刷新" />
        <el-button size="small" icon="el-icon-refresh" @click="refresh">立即刷新</el-button>
      </div>
    </div>

    <el-alert
      v-if="overviewUnavailable.length"
      :title="'部分监听器节点不可达：' + overviewUnavailable.join('、')"
      type="warning"
      :closable="false"
      show-icon
    />

    <!-- 概览指标：四张卡结构一致（标签 / 数值 / 一行摘要），避免某张卡换行把整行撑高 -->
    <div class="grid grid-4">
      <stat-card
        label="Worker 节点"
        :value="stat.worker.total"
        unit="个"
        icon="el-icon-cpu"
        tone="primary"
        :sub="`在线 ${stat.worker.online} · 离线 ${stat.worker.offline}`"
      />

      <stat-card
        label="上线主机"
        :value="stat.host.total"
        unit="台"
        icon="el-icon-s-platform"
        tone="info"
        :sub="`在线 ${stat.host.online} · 离线 ${stat.host.offline}`"
      />

      <stat-card
        label="活跃会话"
        :value="stat.session"
        unit="个"
        icon="el-icon-connection"
        tone="purple"
        sub="处于休眠窗口内的受控主机"
      />

      <stat-card
        label="任务下发总数"
        :value="stat.command.total"
        unit="次"
        icon="el-icon-s-operation"
        tone="warn"
        :sub="`今日 ${stat.command.today} 次 · 已生成样本 ${stat.build} 份`"
      />
    </div>

    <!-- 资源监控 + 节点统计 -->
    <div class="grid grid-12 dash-row">
      <div class="panel span-8">
        <div class="panel-head">
          <div class="panel-title"><span class="dot" />平台资源监控</div>
          <div class="legend-note mono">
            {{ res.cpu ? res.cpu.model : '' }} · {{ res.cpu ? res.cpu.cores : 0 }} 核 /
            {{ res.cpu ? res.cpu.threads : 0 }} 线程
          </div>
        </div>
        <div class="panel-body res-body">
          <el-alert
            v-if="res.available === false"
            title="平台资源接口不可用"
            :description="res.error || '当前平台不支持 /proc 资源采样（仅 Linux）'"
            type="warning"
            :closable="false"
            show-icon
            style="margin-bottom: 14px"
          />
          <template v-if="res.available !== false">
            <div class="mini-grid">
              <div class="mini">
                <div class="m-label">CPU 使用率</div>
                <div class="m-value text-primary">
                  {{ res.cpu ? res.cpu.used : 0 }}<span class="m-unit">%</span>
                </div>
                <div class="m-meter">
                  <el-progress
                    :percentage="res.cpu ? Math.round(res.cpu.used || 0) : 0"
                    :stroke-width="4"
                    :show-text="false"
                    color="#12d89a"
                  />
                </div>
              </div>
              <div class="mini">
                <div class="m-label">内存使用</div>
                <div class="m-value text-info">
                  {{ res.mem ? ((res.mem.used || 0) / 1024).toFixed(1) : 0 }}<span class="m-unit">/ {{ res.mem ? ((res.mem.total || 0) / 1024).toFixed(0) : 0 }} GB</span>
                </div>
                <div class="m-meter">
                  <el-progress
                    :percentage="memPct"
                    :stroke-width="4"
                    :show-text="false"
                    color="#38bdf8"
                  />
                </div>
              </div>
              <div class="mini">
                <div class="m-label">磁盘占用</div>
                <div class="m-value text-warn">{{ diskPct }}<span class="m-unit">%</span></div>
                <div class="m-meter">
                  <el-progress
                    :percentage="diskPct"
                    :stroke-width="4"
                    :show-text="false"
                    color="#f5a524"
                  />
                </div>
              </div>
              <div class="mini">
                <div class="m-label">网络吞吐</div>
                <div class="m-value text-purple">
                  {{ res.net ? res.net.rx : 0 }}<span class="m-unit">KB/s ↓</span>
                </div>
                <div class="m-meter m-meter-text">
                  ↑ {{ res.net ? res.net.tx : 0 }} KB/s · {{ res.net ? res.net.iface : '-' }}
                </div>
              </div>
            </div>

            <div class="chart-wrap">
              <div class="cap">CPU / 内存 · 最近 30 次采样（5 秒一次）</div>
              <div class="chart-fill">
                <base-chart :option="resourceOption" fill />
              </div>
            </div>

            <div class="disk-list">
              <div class="cap">磁盘分区</div>
              <div v-if="(res.disks || []).length" class="disk-grid">
                <div v-for="d in res.disks || []" :key="d.mount" class="disk">
                  <span class="d-mount mono" :title="d.mount">{{ d.mount }}</span>
                  <el-progress
                    class="d-bar"
                    :percentage="diskPctOf(d)"
                    :stroke-width="6"
                    :show-text="false"
                    :color="diskColor(d)"
                  />
                  <span class="d-val mono">{{ d.used.toFixed(0) }}G / {{ d.total.toFixed(0) }}G</span>
                  <span class="d-pct mono" :class="diskPctClass(d)">{{ diskPctOf(d) }}%</span>
                </div>
              </div>
              <div v-else class="empty-hint">暂无磁盘分区数据</div>
            </div>
          </template>
        </div>
      </div>

      <div class="panel span-4">
        <div class="panel-head">
          <div class="panel-title"><span class="dot" />Worker 节点统计</div>
          <span class="text-3" style="font-size: 12px">{{ stat.worker.total }} 个节点</span>
        </div>
        <div class="panel-body wt-body">
          <div class="pie-wrap">
            <base-chart :option="workerOption" :height="isMobile ? '168px' : '188px'" />
          </div>
          <div class="wt-list">
            <div v-for="t in typeStats" :key="t.kind" class="wt-item">
              <span class="wt-label">
                <el-icon :style="{ color: t.color }"><component :is="t.icon" /></el-icon>
                {{ t.label }}
              </span>
              <span class="wt-bar">
                <i :style="{ width: t.barPct + '%', background: t.color }" />
              </span>
              <span class="wt-count mono" :title="`在线 ${t.online} / 总数 ${t.total}`">
                <b>{{ t.online }}</b>/{{ t.total }}
              </span>
            </div>
          </div>
          <div class="hr" />
          <div class="worker-mini">
            <div class="cap cap-row">
              节点清单<span class="mono">{{ workers.length }}</span>
            </div>
            <div v-for="w in workers" :key="w.key || w.id" class="wm-item">
              <span class="dot" :class="w.status" />
              <span class="wm-name ellipsis">{{ w.name }}</span>
              <span class="wm-ip mono text-3">{{ w.ip }}</span>
              <span class="wm-load mono">{{ loadPct(w) }}</span>
            </div>
            <div v-if="!workers.length" class="empty-hint">暂无节点</div>
          </div>
        </div>
      </div>
    </div>

    <!-- 进程 + 趋势 -->
    <div class="grid grid-12 dash-row">
      <div class="panel span-8">
        <div class="panel-head">
          <div class="panel-title"><span class="dot" />进程监控 TOP 10</div>
          <span class="text-3" style="font-size: 12px">
            master 节点 {{ res.master ? res.master.uptime : '-' }} · 按 CPU 排序
          </span>
        </div>
        <div class="panel-body tight proc-body">
          <el-table :key="tableKey" :data="processes" size="small" style="width: 100%" empty-text="暂无进程数据">
            <el-table-column prop="pid" label="PID" width="70">
              <template #default="{ row }"><span class="mono">{{ row.pid }}</span></template>
            </el-table-column>
            <el-table-column prop="name" label="进程名称" min-width="110">
              <template #default="{ row }">
                <span class="mono" :class="xuantongProc(row.name) ? 'text-primary' : ''">{{ row.name }}</span>
              </template>
            </el-table-column>
            <el-table-column v-if="!isMobile" prop="cmd" label="命令行" min-width="180" show-overflow-tooltip>
              <template #default="{ row }"><span class="mono text-3">{{ row.cmd }}</span></template>
            </el-table-column>
            <el-table-column v-if="!isMobile" prop="user" label="用户" width="80" />
            <el-table-column prop="cpu" label="CPU%" width="70">
              <template #default="{ row }">
                <span class="mono" :class="row.cpu > 15 ? 'text-warn' : 'text-2'">{{ row.cpu.toFixed(1) }}%</span>
              </template>
            </el-table-column>
            <el-table-column prop="mem" label="内存%" width="70">
              <template #default="{ row }">
                <span class="mono text-2">{{ row.mem.toFixed(1) }}%</span>
              </template>
            </el-table-column>
          </el-table>
        </div>
      </div>

      <div class="panel span-4">
        <div class="panel-head">
          <div class="panel-title"><span class="dot" />近 7 日运营趋势</div>
          <span class="text-3" style="font-size: 12px">缺失日期留空</span>
        </div>
        <div class="panel-body trend-body">
          <div class="chart-wrap">
            <div class="cap">每日上线主机数与任务下发量</div>
            <div class="chart-fill">
              <base-chart :option="trendOption" fill />
            </div>
          </div>
          <div class="os-dist">
            <div class="cap">受控主机操作系统分布</div>
            <div class="os-list">
              <div v-for="(v, k) in osDist" :key="k" class="os-item">
                <span class="os-name">{{ k }}</span>
                <span class="os-bar"><i :style="{ width: osPct(k) + '%' }" /></span>
                <span class="os-num mono">{{ v }} 台</span>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script>
import StatCard from '@/components/StatCard.vue'
import BaseChart from '@/components/BaseChart.vue'
import responsive from '@/mixins/responsive'
import { getOverview, getSysInfo } from '@/api/dashboard'
import { WORKER_CATEGORY, workerCategoryTotals } from '@/utils/format'

const C = {
  primary: '#12d89a',
  info: '#38bdf8',
  warn: '#f5a524',
  danger: '#f2555a',
  purple: '#a78bfa'
}

const axis = {
  axisLine: { lineStyle: { color: '#27364a' } },
  axisLabel: { color: '#5f6f85', fontSize: 10 },
  axisTick: { show: false }
}

function pushHistory(arr, value, max = 30) {
  const n = Number(value)
  arr.push(isNaN(n) ? 0 : n)
  if (arr.length > max) arr.splice(0, arr.length - max)
}

function clockText(ts) {
  const d = ts ? new Date(ts * 1000) : null
  if (!d || isNaN(d.getTime())) return ''
  const p = (n) => String(n).padStart(2, '0')
  return `${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}

export default {
  name: 'Dashboard',
  components: { StatCard, BaseChart },
  mixins: [responsive],
  data() {
    return {
      autoRefresh: true,
      timerResources: null,
      timerOverview: null,
      // 聚合接口可能较慢（逐节点拉主机），避免轮询请求叠加
      overviewLoading: false,
      resourcesLoading: false,
      // 首屏遮罩：避免先闪一屏 0 值
      firstLoad: true,
      overviewUnavailable: [],
      updatedAt: 0,
      stat: {
        worker: { total: 0, online: 0, offline: 0, byKind: {} },
        host: { total: 0, online: 0, offline: 0 },
        session: 0,
        command: { today: 0, total: 0 },
        build: 0
      },
      osDist: {},
      trend: { days: [], hostsUp: [], cmdCount: [] },
      res: {
        available: true,
        error: '',
        disks: [],
        processes: [],
        cpu: {},
        mem: {},
        net: {},
        master: {}
      },
      workers: [],
      cpuHistory: [],
      memHistory: []
    }
  },
  computed: {
    updatedText() {
      return clockText(this.updatedAt)
    },
    diskPct() {
      const ds = this.res.disks || []
      if (!ds.length) return 0
      const used = ds.reduce((s, d) => s + (d.used || 0), 0)
      const total = ds.reduce((s, d) => s + (d.total || 0), 0)
      return total ? Math.round((used / total) * 100) : 0
    },
    memPct() {
      const m = this.res.mem || {}
      return m.total ? Math.round((m.used / m.total) * 100) : 0
    },
    processes() {
      return (this.res.processes || []).slice().sort((a, b) => (b.cpu || 0) - (a.cpu || 0)).slice(0, 10)
    },
    osTotal() {
      return Object.values(this.osDist || {}).reduce((s, v) => s + (Number(v) || 0), 0)
    },
    workerByCategory() {
      return workerCategoryTotals(this.stat.worker.byKind)
    },
    typeStats() {
      const totals = this.workerByCategory
      const colors = { listener: C.primary, nc: C.purple, terminal: C.warn, file: C.info, proxy: C.danger }
      return Object.keys(WORKER_CATEGORY).map((key) => {
        const cat = WORKER_CATEGORY[key]
        const total = totals[key] || 0
        const online = this.workers.filter((w) => cat.kinds.includes(w.kind) && w.online).length
        return {
          kind: key,
          label: cat.label,
          color: colors[key],
          icon: cat.icon,
          total,
          online,
          // 条形图表示该类节点的在线占比
          barPct: total ? Math.round((online / total) * 100) : 0
        }
      })
    },
    resourceOption() {
      const cpu = this.cpuHistory
      const mem = this.memHistory
      const x = cpu.map((_, i) => i)
      // 纵轴按采样峰值动态收敛（两条曲线共用同一刻度，便于对比）：
      // 平台常态占用很低时，固定 0-100% 会把曲线压在底部、看不出波动。
      const peak = cpu.concat(mem).reduce((m, v) => Math.max(m, Number(v) || 0), 0)
      const yMax = Math.max(20, Math.ceil(peak / 10) * 10)
      return {
        backgroundColor: 'transparent',
        grid: { left: 40, right: 42, top: 26, bottom: 12 },
        tooltip: {
          trigger: 'axis',
          backgroundColor: '#131b26',
          borderColor: '#27364a',
          textStyle: { color: '#e6ecf5', fontSize: 11 }
        },
        legend: {
          data: ['CPU %', '内存 %'],
          right: 6,
          top: 0,
          itemWidth: 10,
          itemHeight: 10,
          textStyle: { color: '#93a3b8', fontSize: 11 }
        },
        xAxis: { type: 'category', data: x, boundaryGap: false, ...axis, axisLabel: { show: false } },
        yAxis: [
          {
            type: 'value',
            max: yMax,
            ...axis,
            splitLine: { lineStyle: { color: 'rgba(39,54,74,.45)' } },
            axisLabel: { color: '#5f6f85', fontSize: 10, formatter: '{value}%' }
          },
          {
            type: 'value',
            max: yMax,
            ...axis,
            splitLine: { show: false },
            axisLabel: { color: '#5f6f85', fontSize: 10, formatter: '{value}%' }
          }
        ],
        series: [
          {
            name: 'CPU %',
            type: 'line',
            smooth: true,
            // 采样点少于 3 个时画不出线段，保留标记点避免首屏图表空白
            showSymbol: cpu.length < 3,
            symbolSize: 5,
            data: cpu,
            lineStyle: { width: 2, color: C.primary },
            areaStyle: {
              color: {
                type: 'linear',
                x: 0, y: 0, x2: 0, y2: 1,
                colorStops: [
                  { offset: 0, color: 'rgba(18,216,154,.34)' },
                  { offset: 1, color: 'rgba(18,216,154,0)' }
                ]
              }
            }
          },
          {
            name: '内存 %',
            type: 'line',
            yAxisIndex: 1,
            smooth: true,
            showSymbol: mem.length < 3,
            symbolSize: 5,
            data: mem,
            lineStyle: { width: 2, color: C.info, type: 'dashed' },
            areaStyle: {
              color: {
                type: 'linear',
                x: 0, y: 0, x2: 0, y2: 1,
                colorStops: [
                  { offset: 0, color: 'rgba(56,189,248,.24)' },
                  { offset: 1, color: 'rgba(56,189,248,0)' }
                ]
              }
            }
          }
        ]
      }
    },
    workerOption() {
      const data = this.typeStats.map((t) => ({ name: t.label, value: t.total, itemStyle: { color: t.color } }))
      return {
        backgroundColor: 'transparent',
        tooltip: {
          trigger: 'item',
          backgroundColor: '#131b26',
          borderColor: '#27364a',
          textStyle: { color: '#e6ecf5', fontSize: 11 },
          formatter: '{b}<br/>{c} 个 ({d}%)'
        },
        legend: { show: false },
        series: [
          {
            type: 'pie',
            radius: ['58%', '80%'],
            center: ['50%', '50%'],
            avoidLabelOverlap: true,
            label: {
              show: true,
              position: 'center',
              formatter: '{a|' + this.stat.worker.total + '}\n{b|节点总数}',
              rich: {
                a: { color: '#e6ecf5', fontSize: 24, fontWeight: 700, lineHeight: 30 },
                b: { color: '#5f6f85', fontSize: 11 }
              }
            },
            emphasis: { label: { show: true } },
            labelLine: { show: false },
            data
          }
        ]
      }
    },
    trendOption() {
      return {
        backgroundColor: 'transparent',
        grid: { left: 36, right: 36, top: 28, bottom: 24 },
        tooltip: {
          trigger: 'axis',
          backgroundColor: '#131b26',
          borderColor: '#27364a',
          textStyle: { color: '#e6ecf5', fontSize: 11 }
        },
        legend: {
          data: ['上线主机', '任务下发'],
          right: 4,
          top: 0,
          itemWidth: 10,
          itemHeight: 10,
          textStyle: { color: '#93a3b8', fontSize: 11 }
        },
        xAxis: { type: 'category', data: this.trend.days, ...axis },
        yAxis: [
          {
            type: 'value',
            minInterval: 1,
            ...axis,
            splitLine: { lineStyle: { color: 'rgba(39,54,74,.45)' } }
          },
          { type: 'value', minInterval: 1, ...axis, splitLine: { show: false } }
        ],
        series: [
          {
            name: '上线主机',
            type: 'bar',
            barWidth: 14,
            itemStyle: { color: C.primary, borderRadius: [3, 3, 0, 0] },
            data: this.trend.hostsUp
          },
          {
            name: '任务下发',
            type: 'line',
            yAxisIndex: 1,
            smooth: true,
            symbol: 'circle',
            symbolSize: 5,
            lineStyle: { width: 2, color: C.purple },
            itemStyle: { color: C.purple },
            data: this.trend.cmdCount
          }
        ]
      }
    }
  },
  created() {
    this.loadOverview()
    this.loadResources()
    this.$store.dispatch('ensureWorkers').then((list) => (this.workers = list || []))
  },
  mounted() {
    // 后台轮询静默失败：master 短暂不可达时不连续弹错误提示
    this.timerResources = setInterval(() => {
      if (this.autoRefresh && !this.resourcesLoading) this.loadResources(true)
    }, 5000)
    this.timerOverview = setInterval(() => {
      if (this.autoRefresh && !this.overviewLoading) this.loadOverview(true)
    }, 15000)
  },
  beforeUnmount() {
    clearInterval(this.timerResources)
    clearInterval(this.timerOverview)
  },
  methods: {
    async loadOverview(silent) {
      this.overviewLoading = true
      try {
        const res = await getOverview(silent)
        this.stat = res.stat
        this.osDist = res.osDist
        this.trend = res.trend
        this.overviewUnavailable = res.unavailable || []
        this.updatedAt = res.updatedAt || 0
        // 节点台账的 online/资源摘要只在 master 调用节点时才变化，
        // 随概览一起刷新，避免右侧节点统计长期停留在首次加载的状态。
        this.refreshWorkers(silent)
        return true
      } catch (e) {
        /* 错误提示由请求拦截器展示 */
        return false
      } finally {
        this.overviewLoading = false
        this.firstLoad = false
      }
    },
    async refreshWorkers(silent) {
      try {
        const list = await this.$store.dispatch('loadWorkers', { silent })
        this.workers = list || []
      } catch (e) {
        /* 保留旧列表，错误提示由请求拦截器展示 */
      }
    },
    async loadResources(silent) {
      this.resourcesLoading = true
      try {
        const res = await getSysInfo(silent)
        this.res = res
        if (res.available) {
          pushHistory(this.cpuHistory, res.cpu.used)
          pushHistory(this.memHistory, res.mem.total ? (res.mem.used / res.mem.total) * 100 : 0)
        }
        return true
      } catch (e) {
        this.res = { ...this.res, available: false, error: e.message || '资源接口不可用' }
        return false
      } finally {
        this.resourcesLoading = false
        this.firstLoad = false
      }
    },
    async refresh() {
      const results = await Promise.all([this.loadOverview(), this.loadResources()])
      if (results.every(Boolean)) {
        this.$message({ message: '数据已刷新', type: 'success', duration: 1500 })
      } else {
        this.$message({ message: '部分数据刷新失败，请查看提示', type: 'warning', duration: 2500 })
      }
    },
    diskPctOf(d) {
      if (!d || !d.total) return 0
      return Math.round((d.used / d.total) * 100)
    },
    diskColor(d) {
      const pct = this.diskPctOf(d)
      if (pct > 88) return C.danger
      if (pct > 75) return C.warn
      return C.info
    },
    diskPctClass(d) {
      const pct = this.diskPctOf(d)
      if (pct > 88) return 'text-danger'
      if (pct > 75) return 'text-warn'
      return 'text-info'
    },
    osPct(key) {
      const total = this.osTotal
      if (!total) return 0
      return Math.round(((this.osDist[key] || 0) / total) * 100)
    },
    xuantongProc(name) {
      return /xuantong|tunnel|builder/i.test(name || '')
    },
    loadPct(w) {
      const s = w.system || {}
      if (!s.mem_total) return '-'
      return Math.round((s.mem_used / s.mem_total) * 100) + '%'
    }
  }
}
</script>

<style scoped>
.dash-updated {
  color: var(--c2-text-4);
}

/* 同一行的两个面板等高，多余高度由内部弹性区块吸收，消除行间空洞 */
.dash-row {
  align-items: stretch;
}
.dash-row > .panel {
  display: flex;
  flex-direction: column;
}
.dash-row > .panel > .panel-body {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

.legend-note {
  font-size: 11.5px;
  color: var(--c2-text-3);
  max-width: 55%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* 小节标题 */
.cap {
  font-size: 11.5px;
  color: var(--c2-text-3);
  margin-bottom: 8px;
  display: flex;
  align-items: baseline;
  gap: 8px;
}
.cap-row {
  justify-content: space-between;
}
.empty-hint {
  font-size: 12px;
  color: var(--c2-text-4);
  padding: 10px 2px;
}

/* ---- 资源指标 ---- */
.mini-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 14px;
  margin-bottom: 14px;
}
.mini {
  display: flex;
  flex-direction: column;
  background: var(--c2-panel-2);
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius-sm);
  padding: 11px 13px;
}
.m-label {
  font-size: 11.5px;
  color: var(--c2-text-3);
}
.m-value {
  font-family: var(--c2-mono);
  font-size: 20px;
  font-weight: 700;
  margin: 4px 0 7px;
  line-height: 1;
}
.m-unit {
  font-size: 11px;
  color: var(--c2-text-3);
  font-weight: 400;
  margin-left: 3px;
}
/* 计量行贴底对齐：四张卡的进度条/说明文字落在同一基线 */
.m-meter {
  margin-top: auto;
  min-height: 14px;
  display: flex;
  align-items: flex-end;
}
.m-meter :deep(.el-progress) {
  width: 100%;
}
.m-meter-text {
  font-size: 11px;
  color: var(--c2-text-3);
  line-height: 14px;
}

/* ---- 图表 ---- */
.chart-wrap {
  flex: 1;
  min-height: 210px;
  display: flex;
  flex-direction: column;
  border-top: 1px solid var(--c2-border);
  padding-top: 12px;
}
.chart-fill {
  position: relative;
  flex: 1;
  min-height: 0;
}
.chart-fill :deep(.base-chart) {
  position: absolute;
  top: 0;
  left: 0;
  right: 0;
  bottom: 0;
}

/* ---- 磁盘分区 ---- */
.disk-list {
  border-top: 1px solid var(--c2-border);
  padding-top: 12px;
  margin-top: 12px;
}
.disk-grid {
  display: flex;
  flex-direction: column;
  gap: 9px;
}
.disk {
  display: flex;
  align-items: center;
  gap: 12px;
}
.d-mount {
  flex: none;
  width: 110px;
  font-size: 12px;
  color: var(--c2-text-2);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.d-bar {
  flex: 1;
  min-width: 60px;
}
.d-val {
  flex: none;
  width: 100px;
  text-align: right;
  font-size: 11.5px;
  color: var(--c2-text-3);
}
.d-pct {
  flex: none;
  width: 44px;
  text-align: right;
  font-size: 11.5px;
  font-weight: 700;
}

/* ---- 节点统计 ---- */
.pie-wrap {
  flex: none;
}
.wt-list {
  margin-top: 4px;
}
.wt-item {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 6px 2px;
  border-bottom: 1px dashed var(--c2-border);
}
.wt-item:last-child {
  border-bottom: none;
}
.wt-label {
  flex: none;
  width: 96px;
  font-size: 12px;
  color: var(--c2-text-2);
  display: flex;
  align-items: center;
  gap: 6px;
  white-space: nowrap;
}
.wt-bar {
  flex: 1;
  min-width: 40px;
  max-width: 140px;
  height: 5px;
  border-radius: 3px;
  background: var(--c2-border);
  overflow: hidden;
}
.wt-bar > i {
  display: block;
  height: 100%;
  border-radius: 3px;
}
.wt-count {
  flex: none;
  margin-left: auto;
  width: 40px;
  text-align: right;
  font-size: 11.5px;
  color: var(--c2-text-3);
}
.wt-count > b {
  color: var(--c2-text);
  font-weight: 700;
}
.worker-mini {
  flex: 1;
  min-height: 0;
  overflow: auto;
}
.wm-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 5px 2px;
  font-size: 12px;
}
.wm-item .dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex: none;
  background: var(--c2-text-4);
}
.wm-item .dot.online {
  background: var(--c2-primary);
}
.wm-name {
  flex: 1;
  min-width: 0;
  color: var(--c2-text-2);
}
.wm-ip {
  font-size: 11px;
}
.wm-load {
  font-size: 11px;
  color: var(--c2-text-3);
  width: 36px;
  text-align: right;
}

/* ---- 趋势面板 ---- */
.os-dist {
  border-top: 1px solid var(--c2-border);
  padding-top: 12px;
  margin-top: 12px;
}
.os-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.os-item {
  display: flex;
  align-items: center;
  gap: 10px;
}
.os-name {
  flex: none;
  width: 58px;
  font-size: 12px;
  color: var(--c2-text-2);
}
.os-bar {
  flex: 1;
  min-width: 30px;
  max-width: 140px;
  height: 5px;
  border-radius: 3px;
  background: var(--c2-border);
  overflow: hidden;
}
.os-bar > i {
  display: block;
  height: 100%;
  border-radius: 3px;
  background: var(--c2-primary);
}
.os-num {
  flex: none;
  margin-left: auto;
  width: 46px;
  text-align: right;
  font-size: 11.5px;
  color: var(--c2-text-3);
}

/* 进程表：面板被拉高时表格区域不留大片空白 */
.proc-body {
  overflow: auto;
}

@media (max-width: 1180px) {
  .mini-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 720px) {
  .legend-note {
    display: none;
  }
  .dash-updated {
    display: none;
  }
  .chart-wrap {
    min-height: 190px;
  }
}
@media (max-width: 420px) {
  .mini-grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .wt-label {
    width: 78px;
  }
}
</style>
