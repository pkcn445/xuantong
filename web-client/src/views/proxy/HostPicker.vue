<template>
  <div class="host-picker">
    <el-select
      :model-value="modelValue"
      filterable
      clearable
      :loading="loading"
      placeholder="搜索主机名 / IP"
      style="width: 100%"
      @update:model-value="onSelect"
    >
      <el-option-group v-for="g in optionGroups" :key="g.listener" :label="g.label">
        <el-option
          v-for="h in g.hosts"
          :key="h.id"
          :label="h.hostname + ' · ' + h.localIp"
          :value="h.id"
          :disabled="!!h.disabledReason"
        >
          <div class="hp-opt">
            <span class="hp-name">{{ h.hostname }}</span>
            <span class="mono hp-ip">{{ h.localIp }}</span>
            <el-tag size="small" type="info">{{ osLabel(h.osType) }}</el-tag>
            <span v-if="h.entry === 'lateral'" class="hp-leaf">内网 L{{ h.depth }}</span>
            <span v-if="h.disabledReason" class="hp-reason">{{ h.disabledReason }}</span>
          </div>
        </el-option>
        <el-option v-if="g.error" disabled value="" :label="g.error" />
      </el-option-group>
    </el-select>
    <div v-if="hint" class="form-tip">{{ hint }}</div>
    <div v-else-if="!loading && !flatHosts.length" class="form-tip">暂无在线主机</div>
  </div>
</template>

<script>
import { listOnlineHostsAllListeners } from '@/api/hostGroups'

// 后门能力 -> 缺失时的可读原因。提示性门控：最终仍由 master 校验兜底。
const CAP_REASONS = {
  socks5: ['proxy_socks_v1', '后门不支持 SOCKS5 动态目标，需重新编译'],
  stream: ['proxy_stream_key_v1', '后门不支持代理面流密钥，需重新编译'],
  relay: ['proxy_relay_v1', '后门不支持经横向链路中转，需重新编译']
}

export default {
  name: 'HostPicker',
  props: {
    modelValue: { type: String, default: '' },
    // socks | port：决定能力门控；worker / upstream 不需要主机。
    scenario: { type: String, default: 'socks' },
    // 监听器节点列表（来自台账），组件自己按在线状态并行拉取主机。
    listeners: { type: Array, default: () => [] }
  },
  emits: ['update:modelValue', 'change', 'loaded'],
  data() {
    return { loading: false, groups: [] }
  },
  computed: {
    optionGroups() {
      return this.groups.map((g) => ({
        listener: g.listener,
        label: g.listener + (g.online ? `（${g.hosts.length} 台在线）` : ''),
        error: g.error,
        hosts: (g.hosts || []).map((h) => ({ ...h, disabledReason: this.gateReason(h) }))
      }))
    },
    flatHosts() {
      return this.optionGroups.flatMap((g) => g.hosts.map((h) => ({ ...h, listener: g.listener })))
    },
    selected() {
      return this.flatHosts.find((h) => h.id === this.modelValue) || null
    },
    hint() {
      if (this.modelValue && !this.selected && !this.loading) {
        return '该主机不在线或已下线，无法为它创建代理；可改选其它在线主机。'
      }
      if (this.selected && this.selected.entry === 'lateral') {
        return '内网主机：代理隧道将经父级横向链路中转到代理节点。'
      }
      return ''
    }
  },
  watch: {
    scenario() {
      // 换场景后能力门控可能变化：已选主机不再满足时清空选择。
      if (this.selected && this.selected.disabledReason) this.onSelect('')
    }
  },
  mounted() {
    this.reload()
  },
  methods: {
    async reload() {
      this.loading = true
      try {
        this.groups = await listOnlineHostsAllListeners(this.listeners)
      } catch (e) {
        this.groups = []
      } finally {
        this.loading = false
      }
      this.$emit('loaded', this.flatHosts)
    },
    gateReason(host) {
      const caps = host.capsList || []
      const need = []
      if (this.scenario === 'socks') need.push(CAP_REASONS.socks5)
      need.push(CAP_REASONS.stream)
      if (host.entry === 'lateral') need.push(CAP_REASONS.relay)
      const miss = need.find(([cap]) => !caps.includes(cap))
      return miss ? miss[1] : ''
    },
    onSelect(id) {
      const value = id || ''
      this.$emit('update:modelValue', value)
      this.$emit('change', this.flatHosts.find((h) => h.id === value) || null)
    },
    osLabel(os) {
      const text = String(os || '').toLowerCase()
      if (text.includes('windows')) return 'Windows'
      if (text.includes('linux')) return 'Linux'
      return os ? String(os) : '未知'
    }
  }
}
</script>

<style scoped>
.hp-opt {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.hp-name {
  flex: 0 1 auto;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.hp-ip {
  font-size: 11.5px;
  color: var(--c2-text-3);
}
.hp-leaf {
  flex: none;
  font-size: 11px;
  color: var(--c2-info);
}
.hp-reason {
  flex: none;
  margin-left: auto;
  font-size: 11px;
  color: var(--c2-warn);
}
.form-tip {
  margin-top: 4px;
  font-size: 11.5px;
  line-height: 1.5;
  color: var(--c2-text-3);
}
</style>
