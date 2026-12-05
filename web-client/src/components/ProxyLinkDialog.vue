<template>
  <!--
    节点级联（原「互联通道」）管理。

    上游节点 = 提供 SOCKS5 出口的代理节点，本节点 = 使用该出口接力的代理节点。
    真正的上游转发创建、端口推荐与凭据流转都在 master 侧编排；前端只提交
    「本节点 + 上游节点 + 名称/备注」，从不接收、保存或展示任何凭据。
  -->
  <el-dialog
    :model-value="modelValue"
    title="节点级联"
    :width="isMobile ? '94%' : '780px'"
    :append-to-body="true"
    @update:model-value="$emit('update:modelValue', $event)"
  >
    <el-alert
      type="info"
      :closable="false"
      show-icon
      style="margin-bottom: 12px"
      title="节点级联让本节点把外部连接接力到上游代理节点的 SOCKS5 出口；创建时平台会在上游节点建一条 SOCKS5 转发并把凭据加密下发到本节点，页面与日志都不会出现凭据。"
    />

    <div class="ld-bar">
      <span class="ld-label">本节点</span>
      <node-select
        v-model="form.worker"
        kind="proxy"
        placeholder="请选择下游代理节点"
        style="width: 260px"
        @change="load"
      />
      <el-button size="small" icon="el-icon-refresh" :loading="loading" @click="load">刷新</el-button>
    </div>

    <el-table v-loading="loading" :data="links" size="small" border empty-text="该节点暂无级联">
      <el-table-column prop="name" label="级联名称" min-width="130" show-overflow-tooltip />
      <el-table-column prop="peerAddr" label="上游出口" min-width="170" show-overflow-tooltip>
        <template #default="{ row }"><span class="mono">{{ row.peerAddr || '-' }}</span></template>
      </el-table-column>
      <el-table-column v-if="!isTablet" prop="peerForwardId" label="上游转发" min-width="150" show-overflow-tooltip>
        <template #default="{ row }"><span class="mono text-3">{{ row.peerForwardId || '-' }}</span></template>
      </el-table-column>
      <el-table-column label="状态" width="92">
        <template #default="{ row }">
          <el-tooltip v-if="row.lastError" :content="row.lastError" placement="top">
            <el-tag size="small" :type="row.status === 'error' ? 'danger' : 'success'">{{ row.statusLabel }}</el-tag>
          </el-tooltip>
          <el-tag v-else size="small" :type="row.status === 'error' ? 'danger' : 'success'">{{ row.statusLabel }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column v-if="!isMobile" label="流量" width="120">
        <template #default="{ row }">
          <span class="mono text-3">{{ formatFlow(row) }}</span>
        </template>
      </el-table-column>
      <el-table-column v-if="!isTablet" label="创建时间" width="150">
        <template #default="{ row }"><span class="mono text-3">{{ row.createdAtText }}</span></template>
      </el-table-column>
      <el-table-column v-if="canDanger" label="操作" width="84" fixed="right">
        <template #default="{ row }">
          <el-button link size="small" class="text-danger" @click="remove(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <template v-if="canDanger">
      <el-divider content-position="left">创建节点级联</el-divider>
      <div class="ld-create">
        <el-form label-width="96px" size="small" class="ld-form">
          <el-form-item label="上游节点">
            <el-select v-model="createForm.peerWorker" filterable placeholder="请选择上游代理节点" style="width: 100%">
              <el-option
                v-for="w in peerOptions"
                :key="w.name"
                :label="w.name + (w.online ? '' : '（离线）')"
                :value="w.name"
                :disabled="!w.online"
              />
            </el-select>
          </el-form-item>
          <el-form-item label="名称">
            <el-input v-model="createForm.name" placeholder="可选，默认由节点生成" />
          </el-form-item>
          <el-form-item label="备注">
            <el-input v-model="createForm.remark" placeholder="可选" />
          </el-form-item>
        </el-form>
        <div class="ld-create-action">
          <el-button
            type="primary"
            size="small"
            :loading="creating"
            :disabled="!canCreate"
            @click="create"
          >创建级联</el-button>
          <div class="text-3 ld-tip">
            创建会同时在上游节点建一条 SOCKS5 转发；失败时平台回滚已建资源。
          </div>
        </div>
      </div>
    </template>

    <template #footer>
      <el-button size="small" @click="$emit('update:modelValue', false)">关闭</el-button>
    </template>
  </el-dialog>
</template>

<script>
import NodeSelect from '@/components/NodeSelect.vue'
import responsive from '@/mixins/responsive'
import {
  listProxyUpstreamLinks,
  createProxyUpstreamLink,
  removeProxyUpstreamLink
} from '@/api/proxy'
import { formatSize } from '@/utils/format'

export default {
  name: 'ProxyLinkDialog',
  components: { NodeSelect },
  mixins: [responsive],
  props: {
    modelValue: { type: Boolean, default: false },
    // 打开弹窗时默认选中的本节点（来自列表页当前筛选的代理节点）。
    worker: { type: String, default: '' }
  },
  emits: ['update:modelValue', 'changed'],
  data() {
    return {
      loading: false,
      creating: false,
      links: [],
      form: { worker: '' },
      createForm: { peerWorker: '', name: '', remark: '' }
    }
  },
  computed: {
    // 互联通道的创建/删除是危险操作档
    canDanger() {
      return this.$store.getters.hasPerm('proxy:danger')
    },
    proxyWorkers() {
      return this.$store.getters.proxyNodes || []
    },
    // 上游节点必须在线且不能与本节点是同一台节点
    peerOptions() {
      return this.proxyWorkers.filter((w) => w.name !== this.form.worker)
    },
    canCreate() {
      return !!this.form.worker && !!this.createForm.peerWorker && this.createForm.peerWorker !== this.form.worker
    }
  },
  watch: {
    modelValue: {
      handler(visible) {
        if (visible) {
          if (!this.form.worker) {
            this.form.worker = this.defaultWorker()
          }
          this.createForm.peerWorker = ''
          this.load()
        }
      },
      // 弹窗可能是「初始即打开」挂载（父组件直接传 modelValue=true）
      immediate: true
    },
    worker(value) {
      if (value && value !== this.form.worker) {
        this.form.worker = value
      }
    }
  },
  methods: {
    /** 默认本节点：优先父组件传入，其次第一个在线代理节点。 */
    defaultWorker() {
      if (this.worker) return this.worker
      const online = this.proxyWorkers.find((w) => w.online) || this.proxyWorkers[0]
      return online ? online.name : ''
    },
    async load() {
      if (!this.form.worker) {
        this.links = []
        return
      }
      this.loading = true
      try {
        this.links = await listProxyUpstreamLinks(this.form.worker)
      } finally {
        this.loading = false
      }
    },
    /** 通道行流量展示：入 + 出，缺失时显示 '-'。 */
    formatFlow(row) {
      const total = (Number(row.bytesIn) || 0) + (Number(row.bytesOut) || 0)
      return total ? formatSize(total) : '-'
    },
    async create() {
      if (!this.canCreate) return
      this.creating = true
      try {
        await createProxyUpstreamLink({
          worker: this.form.worker,
          peerWorker: this.createForm.peerWorker,
          name: String(this.createForm.name || '').trim(),
          remark: String(this.createForm.remark || '').trim()
        })
        this.$message({ message: '节点级联已创建', type: 'success' })
        this.createForm.peerWorker = ''
        this.createForm.name = ''
        this.createForm.remark = ''
        await this.load()
        // 通知父组件（TOP 面板）刷新图/统计
        this.$emit('changed', { worker: this.form.worker })
      } finally {
        this.creating = false
      }
    },
    async remove(row) {
      try {
        await this.$confirm(
          `确认删除节点级联「${row.name || row.id}」？上游节点上对应的 SOCKS5 转发会一并清理。`,
          '删除节点级联',
          { type: 'warning', confirmButtonText: '确认删除', cancelButtonText: '取消' }
        )
      } catch (e) {
        return
      }
      await removeProxyUpstreamLink(this.form.worker, row.id)
      this.$message({ message: '节点级联已删除', type: 'success' })
      await this.load()
      this.$emit('changed', { worker: this.form.worker })
    }
  }
}
</script>

<style scoped>
.ld-bar {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}
.ld-label {
  font-size: 12.5px;
  color: var(--c2-text-3);
  white-space: nowrap;
}
.ld-create {
  display: flex;
  align-items: flex-start;
  gap: 16px;
  flex-wrap: wrap;
}
.ld-form {
  flex: 1 1 360px;
  min-width: 260px;
}
.ld-create-action {
  flex: 0 0 auto;
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding-top: 2px;
}
.ld-tip {
  max-width: 200px;
  font-size: 11.5px;
  line-height: 1.5;
}
@media (max-width: 720px) {
  .ld-create-action {
    width: 100%;
  }
  .ld-tip {
    max-width: none;
  }
}
</style>
