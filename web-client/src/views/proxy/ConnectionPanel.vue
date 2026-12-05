<template>
  <el-dialog
    :model-value="visible"
    title="连接方式"
    width="720px"
    append-to-body
    destroy-on-close
    @update:model-value="$emit('update:visible', $event)"
  >
    <div v-if="conn" class="cp">
      <div class="cp-head">
        <el-tag size="small" :type="statusMeta.type">{{ statusMeta.label }}</el-tag>
        <el-tag v-if="conn.mode === 'socks5'" size="small" type="warning" effect="plain">SOCKS5</el-tag>
        <el-tag v-else size="small" type="info" effect="plain">端口转发</el-tag>
        <span class="mono cp-addr">{{ conn.accessAddr }}</span>
        <span v-if="conn.mode === 'port' && conn.target" class="text-3">→ {{ conn.target }}</span>
      </div>

      <el-alert
        v-if="conn.status === 'waiting'"
        type="warning"
        :closable="false"
        show-icon
        title="等待主机接入：后门连回代理节点后即可使用"
        description="通常几秒内完成；主机刚重启或出网受限时会更久。"
        style="margin: 10px 0"
      />
      <el-alert
        v-else-if="conn.status === 'bind_error'"
        type="error"
        :closable="false"
        show-icon
        title="监听端口异常：外部连接还进不来"
        :description="(conn.lastError || '端口被占用或绑定失败') + '；代理节点每 30 秒重试一次，可删除记录后换个端口重建。'"
        style="margin: 10px 0"
      />
      <el-alert
        v-else-if="conn.status === 'closed'"
        type="info"
        :closable="false"
        show-icon
        title="转发已关闭：监听端口已释放"
        description="这条记录只剩历史信息；需要继续使用请重新创建代理。"
        style="margin: 10px 0"
      />
      <el-alert
        v-if="conn.lastError && conn.status !== 'bind_error'"
        type="error"
        :closable="false"
        show-icon
        :title="conn.lastError"
        style="margin: 10px 0"
      />

      <div class="cp-row">
        <span class="cp-label">转发标识</span>
        <span class="mono">{{ conn.forwardId }}</span>
      </div>
      <div class="cp-row">
        <span class="cp-label">客户端凭据</span>
        <el-input :model-value="conn.clientKey" readonly class="mono cp-key" />
      </div>
      <div class="cp-tip">凭据只在本次展示中出现，关闭后需经「连接方式」重新取回（会留痕）。</div>

      <div v-for="c in usage.commands" :key="c.key" class="cp-cmd">
        <div class="cp-label">{{ c.label }}</div>
        <div class="cp-cmd-row">
          <el-input :model-value="c.cmd" type="textarea" :rows="2" readonly class="mono" />
          <el-button size="small" @click="copy(c.cmd)">复制</el-button>
        </div>
        <div v-if="c.note" class="cp-tip">{{ c.note }}</div>
      </div>
      <div v-if="usage.ticketMissing" class="cp-tip warn">
        无法生成换票命令：节点未自述数据面地址或隧道路由，请到「节点管理」对该代理节点执行一次探活后重试。
      </div>
      <ul class="cp-notes">
        <li v-for="n in usage.notes" :key="n">{{ n }}</li>
      </ul>

      <div class="cp-probe">
        <span class="cp-label">测试连通</span>
        <el-input
          v-model="target"
          size="small"
          placeholder="如 10.1.2.3:445"
          class="mono cp-target"
          :disabled="conn.mode === 'port'"
        />
        <el-button size="small" :loading="probe.loading" @click="onProbe">测试</el-button>
      </div>
      <div v-if="conn.mode === 'port'" class="cp-tip">固定目标转发只探测它自己的目标。</div>
      <div v-if="probe.message" class="cp-tip" :class="probe.ok ? 'ok' : 'err'">{{ probe.message }}</div>
    </div>

    <template #footer>
      <el-button size="small" @click="$emit('update:visible', false)">关闭</el-button>
    </template>
  </el-dialog>
</template>

<script>
import { socks5Usage, fixedUsage, forwardStatusMeta } from './connect'
import { copyText } from '@/utils/format'

// 展示层组件：不发请求、不写存储。凭据由父组件传入，关闭后由父组件清空。
export default {
  name: 'ConnectionPanel',
  props: {
    visible: { type: Boolean, default: false },
    // conn: { forwardId, mode, accessAddr, target, clientKey, authUrl, status, lastError, probeDefault }
    conn: { type: Object, default: null },
    // probe: { loading, ok, message }
    probe: { type: Object, default: () => ({ loading: false, ok: false, message: '' }) }
  },
  emits: ['update:visible', 'probe'],
  data() {
    return { target: '' }
  },
  computed: {
    statusMeta() {
      return forwardStatusMeta(this.conn && this.conn.status)
    },
    usage() {
      const c = this.conn || {}
      const input = {
        forwardId: c.forwardId,
        clientKey: c.clientKey,
        accessAddr: c.accessAddr,
        target: c.target,
        authUrl: c.authUrl
      }
      return c.mode === 'socks5' ? socks5Usage(input) : fixedUsage(input)
    }
  },
  watch: {
    conn: {
      handler(conn) {
        // 固定目标转发只能探测它自己的目标，输入框锁定为该目标
        this.target = conn ? (conn.mode === 'port' ? conn.target : conn.probeDefault) || '' : ''
      },
      immediate: true
    }
  },
  methods: {
    onProbe() {
      const target = String(this.target || '').trim()
      if (!target) {
        this.$message({ message: '请填写测试目标 host:port', type: 'warning' })
        return
      }
      this.$emit('probe', target)
    },
    async copy(text) {
      // 共用复制工具：有剪贴板 API 走 API，否则临时文本框 + execCommand。
      await copyText(text)
      this.$message({ message: '已复制', type: 'success' })
    }
  }
}
</script>

<style scoped>
.cp-head {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.cp-addr {
  font-size: 13px;
}
.cp-row {
  display: flex;
  align-items: center;
  gap: 10px;
  margin-top: 12px;
}
.cp-label {
  flex: none;
  font-size: 12.5px;
  color: var(--c2-text-3);
}
.cp-key {
  flex: 1 1 auto;
  min-width: 0;
}
.cp-cmd {
  margin-top: 14px;
}
.cp-cmd-row {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  margin-top: 4px;
}
.cp-cmd-row .el-textarea {
  flex: 1 1 auto;
  min-width: 0;
}
.cp-tip {
  margin-top: 4px;
  font-size: 11.5px;
  line-height: 1.5;
  color: var(--c2-text-3);
}
.cp-tip.warn {
  color: var(--c2-warn);
}
.cp-tip.ok {
  color: var(--c2-primary);
}
.cp-tip.err {
  color: var(--c2-danger);
}
.cp-notes {
  margin: 12px 0 0;
  padding-left: 18px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--c2-text-2);
}
.cp-probe {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 14px;
  padding-top: 12px;
  border-top: 1px dashed var(--c2-border);
}
.cp-target {
  width: 220px;
}
:deep(.el-dialog) {
  max-width: 94vw;
}
</style>
