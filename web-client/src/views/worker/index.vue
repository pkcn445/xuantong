<template>
  <div class="page page-fill">
    <div class="page-head">
      <div>
        <div class="page-title"><span class="bar" />Worker 节点管理</div>
        <div class="page-desc">
          master 按台账展示监听器（http）、NC（nc）、终端（pty）、文件管理（file）、代理（proxy）五类节点；节点由操作员按 IP、gRPC 端口与 16 位接入密钥添加
        </div>
      </div>
      <div class="toolbar">
        <el-button size="small" icon="el-icon-refresh" @click="load">刷新</el-button>
        <el-button v-if="canManage" size="small" type="primary" icon="el-icon-plus" @click="openDialog">添加节点</el-button>
      </div>
    </div>

    <!-- 概览 -->
    <div class="grid grid-4">
      <stat-card
        label="节点总数"
        :value="stat.total"
        unit="个"
        icon="el-icon-cpu"
        tone="primary"
        :sub="`监听器 ${stat.byCategory.listener || 0} · NC ${stat.byCategory.nc || 0} · 终端 ${stat.byCategory.terminal || 0} · 文件管理 ${stat.byCategory.file || 0} · 代理 ${stat.byCategory.proxy || 0}`"
      />
      <stat-card label="在线节点" :value="stat.online" unit="个" icon="el-icon-link" tone="info" sub="最近一次调用成功" />
      <stat-card label="离线节点" :value="stat.offline" unit="个" icon="el-icon-warning-outline" tone="danger" sub="最近一次调用失败或尚未探活" />
      <stat-card label="终端节点" :value="stat.byCategory.terminal || 0" unit="个" icon="el-icon-connection" tone="purple" sub="承载超级终端会话" />
    </div>

    <!-- 列表 -->
    <div class="panel fill-panel">
      <div class="panel-head">
        <div class="panel-title"><span class="dot" />节点列表</div>
        <div class="toolbar">
          <el-input
            v-model="query.keyword"
            size="small"
            placeholder="搜索名称 / 地址 / 备注"
            prefix-icon="el-icon-search"
            style="width: 220px"
            clearable
            @input="filter"
          />
          <el-select v-model="query.category" size="small" placeholder="节点类型" clearable style="width: 160px" @change="filter">
            <el-option v-for="(c, key) in categories" :key="key" :label="c.label" :value="key" />
          </el-select>
          <el-select v-model="query.status" size="small" placeholder="状态" clearable style="width: 120px" @change="filter">
            <el-option label="在线" value="online" />
            <el-option label="离线" value="offline" />
          </el-select>
        </div>
      </div>

      <div class="fill-table">
        <el-table :key="tableKey" v-loading="loading" :data="paged" size="small" height="100%" style="width: 100%">
          <el-table-column label="节点" :min-width="isMobile ? 150 : 190">
            <template #default="{ row }">
              <div class="node-cell">
                <span class="dot" :class="row.status" />
                <div class="flex-1">
                  <div class="n-name">
                    {{ row.name }}
                    <el-tag
                      v-if="hasBuilder(row)"
                      size="small"
                      type="warning"
                      class="n-cap"
                      title="该节点自述具备载荷编译能力"
                    >编译</el-tag>
                    <el-tag
                      v-if="hasConsole(row)"
                      size="small"
                      type="success"
                      class="n-cap"
                      title="该节点自述提供节点控制台（升级后需探活一次刷新声明）"
                    >控制台</el-tag>
                  </div>
                  <div class="n-id mono">{{ meta(row.kind).label }} · {{ row.spec || '-' }} / {{ row.version || '-' }}</div>
                  <div v-if="!row.online && row.lastError" class="n-err ellipsis" :title="row.lastError">
                    {{ row.lastError }}
                  </div>
                </div>
              </div>
            </template>
          </el-table-column>

          <el-table-column v-if="!isMobile" label="拨号地址" width="160">
            <template #default="{ row }"><span class="mono">{{ row.addr || '-' }}</span></template>
          </el-table-column>

          <el-table-column v-if="!isMobile" label="节点类型" width="120">
            <template #default="{ row }">
              <el-tag size="small" :type="meta(row.kind).color">{{ meta(row.kind).label }}</el-tag>
            </template>
          </el-table-column>

          <el-table-column v-if="!isMobile" label="状态" width="80">
            <template #default="{ row }">
              <el-tooltip
                :content="row.online ? '最近一次调用成功' : row.lastError || '尚未探活'"
                placement="top"
              >
                <el-tag size="small" :type="row.online ? 'success' : 'info'">
                  {{ row.online ? '在线' : '离线' }}
                </el-tag>
              </el-tooltip>
            </template>
          </el-table-column>

          <el-table-column v-if="!isTablet" label="资源摘要" width="210">
            <template #default="{ row }">
              <div class="load-cell">
                <span class="mono text-3">
                  {{ row.system.cpu_cores || '-' }}C · load {{ row.system.load1 == null ? '-' : row.system.load1 }}
                </span>
                <span class="mono text-3">
                  内存 {{ memPct(row) }} · 磁盘 {{ diskText(row) }}
                </span>
              </div>
            </template>
          </el-table-column>

          <el-table-column v-if="!isTablet" label="最后在线" width="120">
            <template #default="{ row }">
              <span class="text-3 mono" style="font-size: 12px">{{ relativeTime(row.lastSeen) }}</span>
            </template>
          </el-table-column>

          <el-table-column v-if="!isTablet" label="备注" min-width="100">
            <template #default="{ row }">{{ row.remark || '-' }}</template>
          </el-table-column>

          <el-table-column label="操作" :width="isMobile ? 165 : 205" :fixed="isMobile ? false : 'right'">
            <template #default="{ row }">
              <el-button link size="small" @click="openDetail(row)">详情</el-button>
              <el-button link size="small" @click="test(row)">测试</el-button>
              <el-button v-if="canConsole(row)" link size="small" @click="openConsole(row)">控制台</el-button>
              <el-button v-if="canManage" link size="small" class="text-danger" @click="remove(row)">移除</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>

      <div class="pager">
        <el-pagination
          background
          layout="total, sizes, prev, pager, next"
          :total="filtered.length"
          v-model:current-page="page"
          v-model:page-size="pageSize"
          :page-sizes="[10, 20, 50, 100]"
        />
      </div>
    </div>

    <!-- 添加节点 -->
    <el-dialog title="添加 Worker 节点" v-model="dialogVisible" width="560px">
      <el-form ref="form" :model="form" :rules="rules" label-width="122px" size="small">
        <el-form-item label="节点 IP" prop="ip">
          <el-input v-model="form.ip" placeholder="如 10.10.12.11" />
        </el-form-item>
        <el-form-item label="gRPC 端口" prop="port">
          <el-input-number v-model="form.port" :min="1" :max="65535" controls-position="right" style="width: 100%" />
        </el-form-item>
        <el-form-item label="16 位接入密钥" prop="key">
          <el-input v-model="form.key" placeholder="worker 启动时终端输出的 16 位密钥" maxlength="16" show-password />
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="form.remark" placeholder="节点用途说明（可选）" />
        </el-form-item>
        <div class="type-hint">
          master 将现场拨号并用接入密钥鉴权，自动识别节点类型、实例名与公开端点；密钥只用于本次提交，不会在列表中回显。
        </div>
      </el-form>

      <template #footer><div>
        <el-button size="small" @click="dialogVisible = false">取消</el-button>
        <el-button size="small" type="primary" :loading="saving" @click="submit">保存节点</el-button>
      </div></template>
    </el-dialog>

    <!-- 节点详情 -->
    <el-drawer v-model="drawerVisible" :size="drawerSize" :title="detail.name || '节点详情'">      <div v-if="detail.name" class="drawer-body">
        <div class="dl">
          <dt>节点名称</dt><dd>{{ detail.name }}</dd>
          <dt>节点类型</dt>
          <dd><el-tag size="small" :type="meta(detail.kind).color">{{ meta(detail.kind).label }}</el-tag></dd>
          <dt>拨号地址</dt><dd class="mono">{{ detail.addr || '-' }}</dd>
          <dt>规范标识</dt><dd class="mono">{{ detail.spec || '-' }}</dd>
          <dt>版本</dt><dd class="mono">{{ detail.version || '-' }}</dd>
          <dt>状态</dt>
          <dd>
            <el-tag size="small" :type="detail.online ? 'success' : 'info'">
              {{ detail.online ? '在线' : '离线' }}
            </el-tag>
          </dd>
          <dt>最后在线</dt><dd class="mono">{{ detail.lastSeen || '-' }}</dd>
          <dt>最近错误</dt>
          <dd v-if="detail.online" class="text-3">无（最近一次调用成功）</dd>
          <dd v-else class="mono text-danger" style="word-break: break-all">{{ detail.lastError || '尚未探活' }}</dd>
          <dt>备注</dt><dd>{{ detail.remark || '-' }}</dd>
          <dt>探活结果</dt><dd>{{ probeText || '-' }}</dd>
        </div>

        <div class="drawer-sec">
          <div class="ds-title">资源摘要</div>
          <div class="spec-grid">
            <div class="spec"><span class="s-num mono">{{ detail.system.cpu_cores || '-' }}</span><span class="s-label">CPU 核</span></div>
            <div class="spec"><span class="s-num mono">{{ memText(detail.system) }}</span><span class="s-label">内存</span></div>
            <div class="spec"><span class="s-num mono">{{ diskText(detail) }}</span><span class="s-label">磁盘</span></div>
            <div class="spec"><span class="s-num mono">{{ uptimeText(detail.system) }}</span><span class="s-label">运行时长</span></div>
          </div>
        </div>

        <div v-if="detail.kind === 'file'" class="drawer-sec">
          <div class="ds-title">分区用量（{{ (detail.buckets || []).length }}）</div>
          <div class="mini-list">
            <div v-for="b in detail.buckets || []" :key="b.bucket" class="mini-row">
              <span class="mono flex-1">{{ b.bucket }}</span>
              <span class="text-3 mono">{{ b.count }} 个 · {{ formatSize(b.bytes) }}</span>
            </div>
            <div v-if="!(detail.buckets || []).length" class="text-3" style="font-size: 12px">暂无分区数据</div>
          </div>
        </div>

        <div v-if="detail.kind === 'listener'" class="drawer-sec">
          <div class="ds-title">主机与任务</div>
          <div class="spec-grid">
            <div class="spec"><span class="s-num mono">{{ detail.hostCount == null ? '-' : detail.hostCount }}</span><span class="s-label">在线主机</span></div>
            <div class="spec"><span class="s-num mono">{{ detail.taskCount == null ? '-' : detail.taskCount }}</span><span class="s-label">累计任务</span></div>
          </div>
        </div>

        <div v-if="detail.kind === 'nc'" class="drawer-sec">
          <div class="ds-title">反弹监听端口</div>
          <div class="nc-ports mono">
            {{ (detail.shellPorts || []).length ? (detail.shellPorts || []).join(' / ') : '-' }}
          </div>
          <div class="text-3" style="font-size: 12px; margin-top: 6px">
            操作员终端端点：<span class="mono">{{ detail.routePath || '-' }}</span>
          </div>
        </div>

        <div v-if="detail.kind === 'proxy'" class="drawer-sec">
          <div class="ds-title">端口转发</div>
          <div class="spec-grid">
            <div class="spec"><span class="s-num mono">{{ detail.portMin || '-' }}–{{ detail.portMax || '-' }}</span><span class="s-label">端口区间</span></div>
            <div class="spec"><span class="s-num mono">{{ detail.forwardBind || '-' }}</span><span class="s-label">绑定地址</span></div>
            <div class="spec"><span class="s-num mono">{{ detail.forwardPublicHost || '-' }}</span><span class="s-label">对外主机</span></div>
          </div>
          <div class="text-3" style="font-size: 12px; margin-top: 6px">
            隧道端点：<span class="mono">{{ detail.publicAddr || '-' }}{{ detail.routePath || '' }}</span>
          </div>
        </div>
      </div>
    </el-drawer>

    <!-- 监听器节点控制台（行式终端：help 自动执行、↑/↓ 历史） -->
    <worker-console-dialog v-model="consoleVisible" :worker="consoleWorker" />
  </div>
</template>

<script>
import StatCard from '@/components/StatCard.vue'
import WorkerConsoleDialog from './WorkerConsoleDialog.vue'
import responsive from '@/mixins/responsive'
import { listWorkers, addWorker, probeWorker, removeWorker } from '@/api/workers'
import { tsToStr } from '@/api/normalize'
import { WORKER_TYPE, WORKER_CATEGORY, workerCategoryKey, relativeTime, formatSize } from '@/utils/format'

function calcStat(list) {
  const byCategory = { listener: 0, nc: 0, terminal: 0, file: 0, proxy: 0 }
  list.forEach((w) => {
    const key = workerCategoryKey(w.kind)
    if (key) byCategory[key] = (byCategory[key] || 0) + 1
  })
  return {
    total: list.length,
    online: list.filter((w) => w.online).length,
    offline: list.filter((w) => !w.online).length,
    byCategory
  }
}

export default {
  name: 'WorkerManage',
  components: { StatCard, WorkerConsoleDialog },
  mixins: [responsive],
  data() {
    return {
      loading: false,
      saving: false,
      all: [],
      consoleVisible: false,
      consoleWorker: null,
      stat: { total: 0, online: 0, offline: 0, byCategory: { listener: 0, nc: 0, terminal: 0, file: 0, proxy: 0 } },
      query: { keyword: '', category: '', status: '' },
      page: 1,
      pageSize: 10,
      dialogVisible: false,
      drawerVisible: false,
      detail: {},
      probeText: '',
      form: this.emptyForm(),
      rules: {
        ip: [
          { required: true, message: '请输入节点 IP', trigger: 'blur' },
          {
            pattern: /^((25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)\.){3}(25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)$/,
            message: 'IP 地址格式不正确',
            trigger: 'blur'
          }
        ],
        port: [{ required: true, message: '请输入 gRPC 端口', trigger: 'change' }],
        key: [
          { required: true, message: '请输入 16 位接入密钥', trigger: 'blur' },
          { pattern: /^[A-Za-z0-9]{16}$/, message: '接入密钥必须为 16 位字母或数字', trigger: 'blur' }
        ]
      }
    }
  },
  computed: {
    // 节点管理危险操作档：添加与移除节点（改动台账，误操作影响面大）
    canManage() {
      return this.$store.getters.hasPerm('worker:danger')
    },
    categories() {
      return WORKER_CATEGORY
    },
    filtered() {
      const k = (this.query.keyword || '').trim().toLowerCase()
      return this.all.filter((w) => {
        if (this.query.category && workerCategoryKey(w.kind) !== this.query.category) return false
        if (this.query.status && w.status !== this.query.status) return false
        if (!k) return true
        return (
          String(w.name || '').toLowerCase().includes(k) ||
          String(w.addr || '').toLowerCase().includes(k) ||
          String(w.remark || '').toLowerCase().includes(k)
        )
      })
    },
    paged() {
      const start = (this.page - 1) * this.pageSize
      return this.filtered.slice(start, start + this.pageSize)
    },
    /** 详情抽屉宽度：窄屏铺满，桌面按固定宽度。 */
    drawerSize() {
      if (this.isMobile) return '94%'
      return '460px'
    }
  },
  watch: {
    pageSize() {
      this.page = 1
    }
  },
  created() {
    this.load()
  },
  methods: {
    async load() {
      this.loading = true
      try {
        const list = await listWorkers()
        this.all = list
        this.stat = calcStat(list)
        this.$store.commit('SET_WORKERS', list)
        // 移除/过滤后当前页可能已超出总页数，回到最后一页避免空白列表
        const pages = Math.max(1, Math.ceil(this.filtered.length / this.pageSize))
        if (this.page > pages) this.page = pages
      } finally {
        this.loading = false
      }
    },
    filter() {
      this.page = 1
    },
    emptyForm() {
      return { ip: '', port: 7910, key: '', remark: '' }
    },
    openDialog() {
      this.form = this.emptyForm()
      this.dialogVisible = true
      this.$nextTick(() => this.$refs.form && this.$refs.form.clearValidate())
    },
    submit() {
      this.$refs.form.validate(async (valid) => {
        if (!valid) return
        this.saving = true
        try {
          try {
            await addWorker({ ...this.form })
          } catch (e) {
            // 失败原因（指纹不匹配等）由请求层弹出；保持弹窗打开便于修改后重试
            return
          }
          this.$message({ message: '节点已添加，台账已刷新', type: 'success' })
          this.dialogVisible = false
          this.load()
        } finally {
          this.saving = false
        }
      })
    },
    async test(row) {
      try {
        const res = await probeWorker(row.kind, row.name)
        this.probeText = this.probeSummary(res)
        this.$message({ message: this.probeText, type: 'success', duration: 4000 })
      } catch (e) {
        // 探活失败会写回台账的 last_error，刷新后即可看到离线原因
        this.probeText = ''
      } finally {
        await this.load().catch(() => {})
      }
    },
    async remove(row) {
      try {
        await this.$confirm(`确认从台账移除节点「${row.name}」？对端进程不会被通知。`, '移除确认', {
          type: 'warning',
          confirmButtonText: '确认移除',
          cancelButtonText: '取消'
        })
      } catch (e) {
        return
      }
      await removeWorker(row.kind, row.name)
      this.$message({ message: '节点已移除', type: 'success' })
      this.load()
    },
    async openDetail(row) {
      this.detail = { ...row }
      this.probeText = ''
      this.drawerVisible = true
      try {
        const res = await probeWorker(row.kind, row.name)
        this.probeText = this.probeSummary(res)
        this.detail = {
          ...row,
          online: true,
          status: 'online',
          lastError: '',
          lastSeen: tsToStr(Math.floor(Date.now() / 1000)),
          hostCount: res.host_count,
          taskCount: res.task_count,
          uptimeSeconds: res.uptime_seconds,
          system: (res.detail && res.detail.system) || row.system || {},
          buckets: (res.detail && res.detail.buckets) || row.buckets || []
        }
        // 探活会写回台账（last_seen/last_error），同步刷新列表
        this.load().catch(() => {})
      } catch (e) {
        // 探活失败：详情显示离线原因，列表在 load 后显示同一错误
        this.detail = {
          ...this.detail,
          online: false,
          status: 'offline',
          lastError: (e && e.message) || row.lastError || ''
        }
        this.probeText = '探活失败'
        this.load().catch(() => {})
      }
    },
    probeSummary(res) {
      const parts = []
      if (res.version) parts.push('版本 ' + res.version)
      if (res.uptime_seconds != null) parts.push('运行 ' + Math.round(res.uptime_seconds / 60) + ' 分钟')
      if (res.host_count != null) parts.push('主机 ' + res.host_count)
      if (res.task_count != null) parts.push('任务 ' + res.task_count)
      return (res.message || '探活成功') + (parts.length ? ' · ' + parts.join(' · ') : '')
    },
    meta(kind) {
      return WORKER_TYPE[kind] || { label: kind || '-', short: kind || '-', color: 'info' }
    },
    /**
     * 节点是否自述具备载荷编译能力。
     *
     * 依据是台账里节点的 meta_json.features：节点升级后要先探活一次，
     * features 才会刷新。声明只用于提前提示，不阻断生成。
     */
    hasBuilder(row) {
      return (row.features || []).indexOf('builder_v1') >= 0
    },
    /**
     * 节点是否自述提供控制台（console_v1）。
     *
     * 同 hasBuilder：features 只在探活/添加时刷新，徽标缺失不代表节点
     * 不可用——控制台按钮不做特征硬门槛，未实现时由弹窗内的降级提示兜底。
     */
    hasConsole(row) {
      return (row.features || []).indexOf('console_v1') >= 0
    },
    /**
     * 控制台入口的显示口径：监听器类别 + worker:danger 档（命令内容由
     * 节点开发者自定义，master 无法预知风险，按最高档把守）。
     */
    canConsole(row) {
      return row.kind === 'listener' && this.canManage
    },
    openConsole(row) {
      this.consoleWorker = { ...row }
      this.consoleVisible = true
    },
    memPct(row) {
      const s = row.system || {}
      if (!s.mem_total) return '-'
      return Math.round((s.mem_used / s.mem_total) * 100) + '%'
    },
    memText(system) {
      const s = system || {}
      if (!s.mem_total) return '-'
      return Math.round(s.mem_used / 1024) + '/' + Math.round(s.mem_total / 1024) + 'G'
    },
    diskText(row) {
      const s = (row && row.system) || {}
      if (!s.disk_total) return '-'
      return Math.round(s.disk_used) + '/' + Math.round(s.disk_total) + 'G'
    },
    uptimeText(system) {
      const s = system || {}
      if (!s.uptime_seconds) return '-'
      const h = Math.floor(s.uptime_seconds / 3600)
      return h > 0 ? h + 'h' : Math.round(s.uptime_seconds / 60) + 'm'
    },
    relativeTime,
    formatSize
  }
}
</script>

<style scoped>
.node-cell {
  display: flex;
  align-items: center;
  gap: 9px;
}
.node-cell .dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex: none;
  background: var(--c2-text-4);
}
.node-cell .dot.online {
  background: var(--c2-primary);
  box-shadow: 0 0 0 2px var(--c2-primary-a);
}
.n-name {
  font-size: 13px;
  color: var(--c2-text);
  line-height: 1.3;
  display: flex;
  align-items: center;
  gap: 6px;
}
.n-cap {
  flex: none;
  transform: scale(0.85);
  transform-origin: left center;
}
.n-id {
  font-size: 11px;
  color: var(--c2-text-3);
  margin-top: 2px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.n-err {
  font-size: 11px;
  color: var(--c2-danger);
  margin-top: 2px;
}
.load-cell {
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.pager {
  display: flex;
  justify-content: flex-end;
  padding: 12px 16px;
  border-top: 1px solid var(--c2-border);
}
.type-hint {
  font-size: 12px;
  color: var(--c2-text-3);
  margin: 2px 0 0 122px;
  line-height: 1.7;
}
.drawer-body {
  padding: 18px;
}
.drawer-sec {
  margin-top: 20px;
}
.ds-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--c2-text-2);
  margin-bottom: 10px;
  padding-left: 9px;
  border-left: 3px solid var(--c2-primary);
}
.spec-grid {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 8px;
}
.spec {
  background: var(--c2-panel-2);
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius-sm);
  padding: 9px;
  text-align: center;
}
.s-num {
  display: block;
  font-size: 15px;
  font-weight: 700;
  color: var(--c2-text);
}
.s-label {
  display: block;
  font-size: 11px;
  color: var(--c2-text-3);
  margin-top: 3px;
}
.mini-list {
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius-sm);
  overflow: hidden;
}
.nc-ports {
  padding: 10px 12px;
  font-size: 13px;
  color: var(--c2-text);
  background: var(--c2-panel-2);
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius-sm);
}
.mini-row {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 8px 11px;
  font-size: 12px;
  border-bottom: 1px solid var(--c2-border);
}
.mini-row:last-child {
  border-bottom: none;
}
.pin-text {
  font-size: 11px;
  word-break: break-all;
}

@media (max-width: 640px) {
  .pager {
    justify-content: center;
    padding: 10px 12px;
  }
  .spec-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .type-hint {
    margin-left: 0;
  }
}
</style>
