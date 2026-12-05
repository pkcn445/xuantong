<template>
  <div class="nc-panel">
    <!-- NC 节点选择与筛选 -->
    <div class="panel">
      <div class="panel-body listener-bar">
        <div class="lb-item">
          <span class="lb-label">NC 节点</span>
          <node-select
            v-model="nodeId"
            kind="nc"
            placeholder="请选择 NC 节点"
            style="width: 320px"
            @change="onNodeChange"
          />
        </div>
        <div class="lb-item">
          <span class="lb-label">主机状态</span>
          <el-radio-group v-model="query.status" size="small" @change="filter">
            <el-radio-button value="">全部</el-radio-button>
            <el-radio-button value="online">在线</el-radio-button>
            <el-radio-button value="offline">离线</el-radio-button>
          </el-radio-group>
        </div>
        <div class="lb-item flex-1">
          <el-input
            v-model="query.keyword"
            size="small"
            placeholder="搜索反弹 IP / 备注 / 占用者"
            prefix-icon="el-icon-search"
            clearable
            style="max-width: 300px"
            @input="filter"
          />
        </div>
        <div class="lb-stats">
          <span class="s-item"><b class="mono">{{ all.length }}</b> 条记录</span>
          <span class="s-item on"><b class="mono">{{ onlineCount }}</b> 在线</span>
          <span class="s-item off"><b class="mono">{{ all.length - onlineCount }}</b> 离线</span>
        </div>
      </div>
    </div>

    <!-- 反弹主机列表 -->
    <div class="panel fill-panel">
      <div class="panel-head">
        <div class="panel-title"><span class="dot" />NC 反弹主机</div>
        <div class="toolbar">
          <el-button size="small" icon="el-icon-refresh" :loading="loading" @click="load">刷新</el-button>
        </div>
      </div>

      <div class="fill-table">
        <el-table
          :key="tableKey"
          v-loading="loading"
          :data="paged"
          size="small"
          height="100%"
          style="width: 100%"
          row-key="id"
          empty-text="暂无 NC 反弹主机"
        >
          <el-table-column label="反弹 IP" :width="isMobile ? 156 : 180">
            <template #default="{ row }">
              <div class="ip-cell">
                <span class="dot" :class="row.status" />
                <div class="flex-1" style="min-width: 0">
                  <div class="mono nowrap">{{ row.remoteIp }}:{{ row.remotePort }}</div>
                  <div v-if="isTablet" class="mono text-3" style="font-size: 11px">
                    监听 {{ row.listenPort }}
                  </div>
                  <div
                    v-if="isMobile"
                    class="text-3 ellipsis remark-tap"
                    style="font-size: 11px"
                    @click="editRemark(row)"
                  >
                    {{ row.remark || '点击填写备注' }}
                  </div>
                </div>
              </div>
            </template>
          </el-table-column>

          <el-table-column v-if="!isTablet" label="监听端口" width="94">
            <template #default="{ row }"><span class="mono text-2">{{ row.listenPort }}</span></template>
          </el-table-column>

          <el-table-column label="上线时间" :width="isMobile ? 156 : 176">
            <template #default="{ row }">
              <div class="proc-cell">
                <span class="mono text-2">{{ row.connectedAtText }}</span>
                <span class="mono text-3">{{ relativeTime(row.connectedAtText) }}</span>
              </div>
            </template>
          </el-table-column>

          <el-table-column v-if="!isMobile" label="备注" min-width="120">
            <template #default="{ row }">
              <el-input
                v-model="row.remark"
                size="small"
                placeholder="点击填写备注"
                @blur="saveRemark(row)"
              />
            </template>
          </el-table-column>

          <el-table-column v-if="!isMobile" label="终端占用" width="120">
            <template #default="{ row }">
              <span class="mono text-3">{{ row.occupiedBy || '-' }}</span>
            </template>
          </el-table-column>

          <el-table-column label="状态" width="70">
            <template #default="{ row }">
              <el-tag size="small" :type="row.alive ? 'success' : 'info'">
                {{ row.alive ? '在线' : '离线' }}
              </el-tag>
            </template>
          </el-table-column>

          <el-table-column label="操作" :width="isMobile ? 110 : 132" :fixed="isMobile ? false : 'right'">
            <template #default="{ row }">
              <el-button v-if="row.alive" link size="small" @click="openTerminal(row)">终端</el-button>
              <el-button v-if="row.alive" link size="small" @click="offline(row)">下线</el-button>
              <el-button v-if="!row.alive" link size="small" class="text-danger" @click="remove(row)">删除</el-button>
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
          :page-sizes="[10, 20, 50]"
        />
      </div>
    </div>

    <nc-terminal-dialog
      :value="terminalVisible"
      :worker="nodeId"
      :host="terminalHost"
      @input="terminalVisible = $event"
    />
  </div>
</template>

<script>
import NodeSelect from '@/components/NodeSelect.vue'
import NcTerminalDialog from '@/components/NcTerminalDialog.vue'
import responsive from '@/mixins/responsive'
import { listNcHosts, setNcRemark, closeNcHost, removeNcHost } from '@/api/nc'
import { relativeTime } from '@/utils/format'

export default {
  name: 'NcHostPanel',
  components: { NodeSelect, NcTerminalDialog },
  mixins: [responsive],
  data() {
    return {
      loading: false,
      nodeId: '',
      all: [],
      query: { keyword: '', status: '' },
      page: 1,
      pageSize: 10,
      terminalVisible: false,
      terminalHost: {}
    }
  },
  computed: {
    onlineCount() {
      return this.all.filter((h) => h.alive).length
    },
    filtered() {
      const k = (this.query.keyword || '').trim().toLowerCase()
      return this.all.filter((h) => {
        if (this.query.status && h.status !== this.query.status) return false
        if (!k) return true
        return (
          String(h.remoteIp || '').toLowerCase().includes(k) ||
          String(h.remark || '').toLowerCase().includes(k) ||
          String(h.occupiedBy || '').toLowerCase().includes(k) ||
          String(h.connectedAtText || '').toLowerCase().includes(k)
        )
      })
    },
    paged() {
      const start = (this.page - 1) * this.pageSize
      return this.filtered.slice(start, start + this.pageSize)
    }
  },
  watch: {
    pageSize() {
      this.page = 1
    }
  },
  async created() {
    const workers = await this.$store.dispatch('ensureWorkers').catch(() => [])
    const nodes = (workers || []).filter((w) => w.kind === 'nc')
    if (nodes.length) {
      this.nodeId = (nodes.find((w) => w.online) || nodes[0]).id
    }
    this.load()
  },
  methods: {
    async load() {
      if (!this.nodeId) {
        this.all = []
        return
      }
      this.loading = true
      try {
        this.all = await listNcHosts(this.nodeId)
        this.page = 1
      } finally {
        this.loading = false
      }
    },
    onNodeChange() {
      // 切换节点时先清空，避免请求失败时把上一节点的记录展示在当前节点下。
      this.all = []
      this.load()
    },
    filter() {
      this.page = 1
    },
    async saveRemark(row) {
      const remark = String(row.remark || '').trim()
      await setNcRemark(this.nodeId, row.id, remark)
      this.$message({
        message: remark ? '备注已保存' : '备注已清空',
        type: 'success',
        duration: 1200
      })
    },
    async editRemark(row) {
      try {
        const { value } = await this.$prompt('输入备注（留空可清除）', '修改备注', {
          confirmButtonText: '保存',
          cancelButtonText: '取消',
          inputValue: row.remark || '',
          inputPlaceholder: '备注'
        })
        row.remark = value || ''
        await this.saveRemark(row)
      } catch (e) {
        /* 取消修改 */
      }
    },
    async offline(row) {
      try {
        await this.$confirm(
          `确认下线「${row.remoteIp}:${row.remotePort}」？该操作会关闭对应的反弹 shell。`,
          '下线确认',
          { type: 'warning', confirmButtonText: '确认下线', cancelButtonText: '取消' }
        )
      } catch (e) {
        return
      }
      await closeNcHost(this.nodeId, row.id)
      this.$message({ message: '主机已下线', type: 'success' })
      this.load()
    },
    async remove(row) {
      try {
        await this.$confirm(
          `确认删除「${row.remoteIp}:${row.remotePort}」这条离线记录？该操作不可恢复。`,
          '删除确认',
          { type: 'warning', confirmButtonText: '确认删除', cancelButtonText: '取消' }
        )
      } catch (e) {
        return
      }
      await removeNcHost(this.nodeId, row.id)
      this.$message({ message: '记录已删除', type: 'success' })
      this.load()
    },
    openTerminal(row) {
      this.terminalHost = row
      this.terminalVisible = true
    },
    relativeTime
  }
}
</script>

<style scoped>
/* NC 页签铺满：筛选条固定，反弹主机列表吸收剩余高度 */
.nc-panel {
  display: flex;
  flex-direction: column;
  gap: 14px;
  height: 100%;
  min-height: 0;
}
.nc-panel > .panel:first-child {
  flex: none;
}
.listener-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 18px;
}
.lb-item {
  display: flex;
  align-items: center;
  gap: 9px;
}
/* 搜索项保底宽度：宽屏下不被右侧统计挤压 */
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
.s-item.off b {
  color: var(--c2-text-3);
}
.ip-cell {
  display: flex;
  align-items: center;
  gap: 8px;
}
.ip-cell .dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex: none;
  background: var(--c2-text-4);
}
.ip-cell .dot.online {
  background: var(--c2-primary);
  box-shadow: 0 0 0 2px var(--c2-primary-a);
}
.remark-tap {
  cursor: pointer;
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
  justify-content: flex-end;
  padding: 12px 16px;
  border-top: 1px solid var(--c2-border);
}

@media (max-width: 1100px) {
  .lb-item.flex-1 {
    flex: 1 1 100%;
  }
  .lb-item.flex-1 .el-input {
    width: 100% !important;
    max-width: none !important;
  }
}

@media (max-width: 720px) {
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
  .pager {
    justify-content: center;
    padding: 10px 12px;
  }
}
</style>
