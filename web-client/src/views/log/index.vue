<template>
  <div class="page page-fill">
    <div class="page-head">
      <div>
        <div class="page-title"><span class="bar" />执行日志</div>
        <div class="page-desc">
          全平台变更操作审计：时间精确到秒，记录操作人、来源 IP、操作、目标与结果；只读查询不入日志
        </div>
      </div>
      <div class="toolbar">
        <el-switch v-model="autoRefresh" active-text="自动刷新" @change="toggleAuto" />
        <el-button size="small" icon="el-icon-refresh" @click="load">刷新</el-button>
        <el-button v-if="canClearLog" size="small" type="danger" icon="el-icon-delete" @click="clearAll">
          清空日志
        </el-button>
      </div>
    </div>

    <div class="panel fill-panel">
      <div class="panel-head">
        <div class="panel-title"><span class="dot" />筛选</div>
        <div class="toolbar filter-bar">
          <el-input
            v-model="query.keyword"
            size="small"
            placeholder="搜索详情 / 目标 / 结果"
            prefix-icon="el-icon-search"
            clearable
            style="width: 220px"
            @keyup.enter="applyFilter"
          />
          <el-select
            v-model="query.action"
            size="small"
            placeholder="操作类型"
            clearable
            style="width: 160px"
            @change="applyFilter"
          >
            <el-option v-for="a in actions" :key="a.value" :label="a.label" :value="a.value" />
          </el-select>
          <el-input
            v-model="query.username"
            size="small"
            placeholder="操作人"
            clearable
            style="width: 140px"
            @keyup.enter="applyFilter"
          />
          <!-- 手机端拆成两个单值选择器，避免 646px 的双月面板溢出 -->
          <template v-if="isMobile">
            <el-date-picker
              v-model="startTime"
              size="small"
              type="datetime"
              value-format="timestamp"
              placeholder="开始时间"
            />
            <el-date-picker
              v-model="endTime"
              size="small"
              type="datetime"
              value-format="timestamp"
              placeholder="结束时间"
            />
          </template>
          <el-date-picker
            v-else
            v-model="timeRange"
            size="small"
            type="datetimerange"
            value-format="timestamp"
            range-separator="至"
            start-placeholder="开始时间"
            end-placeholder="结束时间"
            style="width: 360px"
          />
          <el-button size="small" type="primary" icon="el-icon-search" @click="applyFilter">查询</el-button>
          <el-button size="small" @click="resetFilter">重置</el-button>
        </div>
      </div>

      <div class="fill-table">
        <el-table v-if="!isTablet" :key="tableKey" v-loading="loading" :data="items" size="small" height="100%" empty-text=" " style="width: 100%">
          <el-table-column label="时间" width="172">
            <template #default="{ row }">
              <span class="mono text-3">{{ row.timeText }}</span>
            </template>
          </el-table-column>

          <el-table-column label="操作人" width="120">
            <template #default="{ row }">
              <span>{{ row.username || '-' }}</span>
            </template>
          </el-table-column>

          <el-table-column label="来源 IP" width="142">
            <template #default="{ row }">
              <span class="mono text-3">{{ row.ip || '-' }}</span>
            </template>
          </el-table-column>

          <el-table-column label="操作" width="132">
            <template #default="{ row }">
              <el-tag size="small" :type="actionTagType(row)">{{ row.actionLabel || '历史记录' }}</el-tag>
            </template>
          </el-table-column>

          <el-table-column label="目标" min-width="180">
            <template #default="{ row }">
              <router-link
                v-if="row.targetType === 'host' && row.targetId"
                :to="'/host/' + row.targetId"
                class="target-link mono"
              >
                {{ displayTarget(row) }}
              </router-link>
              <span v-else class="mono ellipsis">{{ displayTarget(row) }}</span>
            </template>
          </el-table-column>

          <el-table-column label="详情" min-width="280">
            <template #default="{ row }">
              <span class="detail-text">{{ row.content || '-' }}</span>
            </template>
          </el-table-column>

          <el-table-column label="结果" width="88" fixed="right">
            <template #default="{ row }">
              <el-tooltip :content="row.message || (row.result ? '成功' : '失败')" placement="top">
                <el-tag size="small" :type="row.result ? 'success' : 'danger'">
                  {{ row.result ? '成功' : '失败' }}
                </el-tag>
              </el-tooltip>
            </template>
          </el-table-column>

          <template #empty>
            <div class="empty-tip">
              <el-icon><Tickets /></el-icon>
              <span>暂无执行日志</span>
            </div>
          </template>
        </el-table>
      </div>

      <!-- 平板及以下用卡片代替宽表格 -->
      <div v-if="isTablet" v-loading="loading" class="log-cards">
        <div v-for="row in items" :key="row.id" class="log-card">
          <div class="lc-head">
            <el-tag size="small" :type="actionTagType(row)">{{ row.actionLabel || '历史记录' }}</el-tag>
            <span class="lc-time mono">{{ row.timeText }}</span>
            <el-tag size="small" :type="row.result ? 'success' : 'danger'" class="lc-res">
              {{ row.result ? '成功' : '失败' }}
            </el-tag>
          </div>
          <div class="lc-meta">
            <span>{{ row.username || '-' }}</span>
            <span class="lc-dot">·</span>
            <span class="mono">{{ row.ip || '-' }}</span>
            <span class="lc-dot">·</span>
            <router-link
              v-if="row.targetType === 'host' && row.targetId"
              :to="'/host/' + row.targetId"
              class="target-link mono"
            >
              {{ displayTarget(row) }}
            </router-link>
            <span v-else class="mono">{{ displayTarget(row) }}</span>
          </div>
          <div v-if="row.content" class="lc-detail">{{ row.content }}</div>
          <div v-if="row.message" class="lc-msg">{{ row.message }}</div>
        </div>
      </div>

      <div v-if="isTablet && !loading && !items.length" class="empty-tip">
        <el-icon><Tickets /></el-icon>
        <span>暂无执行日志</span>
      </div>

      <div class="pager">
        <el-pagination
          background
          layout="total, sizes, prev, pager, next, jumper"
          :total="total"
          v-model:current-page="query.page"
          v-model:page-size="query.pageSize"
          :page-sizes="[20, 50, 100, 200]"
          @current-change="onPageChange"
          @size-change="onSizeChange"
        />
      </div>
    </div>
  </div>
</template>

<script>
import responsive from '@/mixins/responsive'
import { listOptLogs, clearOptLogs } from '@/api/logs'
import { listWorkers } from '@/api/workers'
import { listAllHosts } from '@/api/hosts'

export default {
  name: 'ExecutionLog',
  mixins: [responsive],
  data() {
    return {
      loading: false,
      // 请求序号：筛选/翻页/自动刷新并发时，只采用最后一次请求的结果
      loadSeq: 0,
      items: [],
      total: 0,
      actions: [],
      hostNames: {},
      query: { page: 1, pageSize: 50, keyword: '', username: '', action: '' },
      startTime: null,
      endTime: null,
      autoRefresh: true,
      timer: null
    }
  },
  computed: {
    // 清空执行日志要危险操作档
    canClearLog() {
      return this.$store.getters.hasPerm('log:danger')
    },
    // 桌面端双月区间选择器与手机端两个单值选择器共用同一份时间状态
    timeRange: {
      get() {
        return this.startTime || this.endTime ? [this.startTime, this.endTime] : []
      },
      set(v) {
        this.startTime = v && v[0] != null ? v[0] : null
        this.endTime = v && v[1] != null ? v[1] : null
      }
    }
  },
  created() {
    this.loadHostNames()
    this.load()
    if (this.autoRefresh) this.startAuto()
  },
  beforeUnmount() {
    this.stopAuto()
  },
  methods: {
    async load(silent) {
      // 不再“正在加载就丢弃请求”：用户点查询时若恰好有自动刷新在飞，
      // 丢弃会让本次筛选看起来无效。用序号保证旧响应不覆盖新响应。
      const seq = ++this.loadSeq
      this.loading = true
      try {
        const range = this.timeRange || []
        const res = await listOptLogs(
          {
            page: this.query.page,
            pageSize: this.query.pageSize,
            keyword: this.query.keyword,
            username: this.query.username,
            action: this.query.action,
            start: range[0] ? Math.floor(range[0] / 1000) : 0,
            end: range[1] ? Math.floor(range[1] / 1000) : 0
          },
          silent
        )
        if (seq !== this.loadSeq) return
        this.items = res.items
        this.total = res.total
        if (res.actions.length) this.actions = res.actions
      } catch (e) {
        /* 错误提示由拦截器展示 */
      } finally {
        if (seq === this.loadSeq) this.loading = false
      }
    },
    applyFilter() {
      this.query.page = 1
      this.load()
    },
    resetFilter() {
      this.query = { page: 1, pageSize: this.query.pageSize, keyword: '', username: '', action: '' }
      this.startTime = null
      this.endTime = null
      this.load()
    },
    onPageChange(page) {
      this.query.page = page
      this.load()
    },
    onSizeChange(size) {
      this.query.pageSize = size
      this.query.page = 1
      this.load()
    },
    toggleAuto(on) {
      if (on) this.startAuto()
      else this.stopAuto()
    },
    startAuto() {
      this.stopAuto()
      this.timer = setInterval(() => {
        if (this.loading) return
        // 只在第一页自动刷新：用户在翻页查看历史记录时不能把他拽回第一页。
        if (this.query.page !== 1) return
        this.load(true)
      }, 5000)
    },
    stopAuto() {
      if (this.timer) {
        clearInterval(this.timer)
        this.timer = null
      }
    },
    async clearAll() {
      try {
        await this.$confirm('确认清空全部执行日志？清空后不可恢复，但会留下本次清空操作的记录。', '清空执行日志', {
          type: 'warning',
          confirmButtonText: '清空',
          cancelButtonText: '取消'
        })
      } catch (e) {
        return
      }
      try {
        await clearOptLogs()
      } catch (e) {
        return
      }
      this.$message({ message: '执行日志已清空', type: 'success' })
      this.query.page = 1
      await this.load()
    },
    async loadHostNames() {
      try {
        const workers = await listWorkers('listener')
        const lists = await Promise.all(
          workers.map((w) => listAllHosts(w.name).catch(() => []))
        )
        const map = {}
        lists.forEach((hosts) => {
          ;(hosts || []).forEach((h) => {
            if (!h.id) return
            map[h.id] = h.remark || h.hostname || h.localIp || h.id
          })
        })
        this.hostNames = map
      } catch (e) {
        /* 主机名只用于展示，失败时回退目标标识 */
      }
    },
    displayTarget(row) {
      if (row.targetType === 'host') {
        return this.hostNames[row.targetId] || row.targetName || this.shortId(row.targetId) || '-'
      }
      return row.targetName || row.targetId || '-'
    },
    shortId(id) {
      const s = String(id || '')
      return s.length > 12 ? s.slice(0, 8) + '…' : s
    },
    actionTagType(row) {
      if (row.action === 'login_failed') return 'danger'
      if (row.targetType === 'host') return ''
      if (row.targetType === 'worker') return 'warning'
      if (row.targetType === 'user') return 'info'
      return ''
    }
  }
}
</script>

<style scoped>
.filter-bar {
  flex-wrap: wrap;
  gap: 8px;
  justify-content: flex-end;
}
.detail-text {
  white-space: pre-wrap;
  word-break: break-all;
  color: var(--c2-text-2);
}
.target-link {
  color: var(--c2-primary);
  text-decoration: none;
}
.target-link:hover {
  text-decoration: underline;
}
.pager {
  display: flex;
  justify-content: flex-end;
  padding: 12px 16px;
  border-top: 1px solid var(--c2-border);
}
.empty-tip {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 40px 0;
  color: var(--c2-text-3);
  font-size: 12.5px;
}

/* 手机端日志卡片 */
.log-cards {
  display: flex;
  flex-direction: column;
}
.log-card {
  padding: 12px 14px;
  border-bottom: 1px solid var(--c2-border);
}
.log-card:last-child {
  border-bottom: none;
}
.lc-head {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.lc-time {
  font-size: 11.5px;
  color: var(--c2-text-3);
}
.lc-res {
  margin-left: auto;
}
.lc-meta {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px 6px;
  margin-top: 7px;
  font-size: 12px;
  color: var(--c2-text-2);
}
.lc-dot {
  color: var(--c2-text-4);
}
.lc-detail {
  margin-top: 8px;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--c2-text-2);
  white-space: pre-wrap;
  word-break: break-all;
}
.lc-msg {
  margin-top: 6px;
  font-size: 11.5px;
  color: var(--c2-text-3);
}

@media (max-width: 720px) {
  .filter-bar {
    justify-content: flex-start;
  }
  .filter-bar > .el-button {
    flex: 1 1 auto;
  }
  .pager {
    justify-content: center;
    padding: 10px 12px;
  }
}
</style>
