<template>
  <el-dialog
    title="NC 反弹接入"
    v-model="visible"
    width="680px"
    append-to-body
    @open="onOpen"
  >
    <el-alert
      title="凭据由 NC 节点铸发、单次使用且有效期有限。未带凭据的反弹连接不会被登记为主机。"
      type="info"
      :closable="false"
      show-icon
      style="margin-bottom: 12px"
    />

    <el-form label-width="110px" size="small">
      <el-form-item label="NC 节点">
        <node-select
          v-model="workerId"
          kind="nc"
          placeholder="选择 NC 监听器节点"
          style="width: 100%"
          @change="onWorkerChange"
        />
      </el-form-item>

      <el-form-item label="反弹端口">
        <el-select v-model="listenPort" placeholder="选择反弹监听端口" style="width: 100%">
          <el-option v-for="p in shellPorts" :key="p" :label="String(p)" :value="p" />
        </el-select>
        <div v-if="!shellPorts.length" class="text-3" style="font-size: 12px; margin-top: 4px">
          该节点未上报反弹端口，可能未升级或配置为空。
        </div>
      </el-form-item>

      <el-form-item label="受害端系统">
        <el-radio-group v-model="osType">
          <el-radio-button value="linux">Linux</el-radio-button>
          <el-radio-button value="windows">Windows</el-radio-button>
        </el-radio-group>
      </el-form-item>

      <el-form-item label="目标地址">
        <el-input v-model="host" placeholder="留空则取节点的公开地址" />
        <div class="text-3" style="font-size: 12px; margin-top: 4px">
          受害端要连接的 NC 节点地址（不含端口）。NAT 或多网卡部署下需手工填写。
        </div>
      </el-form-item>
    </el-form>

    <div class="bar-row" style="margin-top: 4px">
      <el-button
        type="primary"
        size="small"
        :loading="loading"
        :disabled="!workerId || !listenPort"
        @click="apply"
      >
        生成反弹命令
      </el-button>
      <el-button
        v-if="result.command"
        size="small"
        type="success"
        :loading="dispatching"
        @click="dispatch"
      >
        下发到本机
      </el-button>
      <span v-if="result.expires" class="text-3" style="font-size: 12px">
        凭据 {{ expiryText }} 过期，单次使用
      </span>
    </div>

    <div v-if="result.command" style="margin-top: 12px">
      <div class="text-3" style="font-size: 12px; margin-bottom: 4px">反弹命令（粘贴到受害端执行）</div>
      <el-input :model-value="result.command" type="textarea" :rows="3" readonly class="mono" />
      <div class="text-3" style="font-size: 12px; margin-top: 6px">
        凭据是命令的首行，NC 节点读到后会剥离它——凭据不会出现在操作员终端回显与节点日志里。
      </div>
    </div>
  </el-dialog>
</template>

<script>
import NodeSelect from '@/components/NodeSelect.vue'
import { createNcCredential } from '@/api/nc'
import { runCommand } from '@/api/hosts'
import { listWorkers } from '@/api/workers'

export default {
  name: 'NcReverseDialog',
  components: { NodeSelect },
  props: {
    // HostId 是目标受害主机：凭据命令可一键下发到这台主机。
    hostId: { type: String, default: '' }
  },
  data() {
    return {
      visible: false,
      loading: false,
      dispatching: false,
      workerId: '',
      listenPort: 0,
      osType: 'linux',
      host: '',
      shellPorts: [],
      result: { command: '', credential: '', expires: 0 }
    }
  },
  computed: {
    expiryText() {
      const remain = this.result.expires * 1000 - Date.now()
      if (remain <= 0) return '已'
      return `${Math.max(1, Math.ceil(remain / 60000))} 分钟内`
    }
  },
  methods: {
    open() {
      this.visible = true
    },
    async onOpen() {
      this.result = { command: '', credential: '', expires: 0 }
      this.host = ''
      await this.loadWorkers()
    },
    async loadWorkers() {
      try {
        const list = await listWorkers('nc')
        const ncNodes = (list || []).filter((w) => w.kind === 'nc')
        if (!this.workerId && ncNodes.length) {
          this.workerId = ncNodes[0].name
          this.onWorkerChange(ncNodes[0].name)
        } else if (this.workerId) {
          this.onWorkerChange(this.workerId)
        }
      } catch (e) {
        this.shellPorts = []
      }
    },
    async onWorkerChange(name) {
      this.shellPorts = []
      this.listenPort = 0
      try {
        const list = await listWorkers('nc')
        const node = (list || []).find((w) => w.kind === 'nc' && w.name === name)
        const ports = node && node.shellPorts
        if (Array.isArray(ports) && ports.length) {
          this.shellPorts = ports.map(Number).filter((p) => p > 0)
          this.listenPort = this.shellPorts[0]
        }
      } catch (e) {
        this.shellPorts = []
      }
    },
    async apply() {
      this.loading = true
      try {
        const res = await createNcCredential({
          worker: this.workerId,
          listenPort: this.listenPort,
          host: this.host,
          os: this.osType,
          subject: this.hostId || ''
        })
        if (res.message) {
          this.$message({ message: res.message, type: res.command ? 'success' : 'warning' })
        }
        this.result = res
      } finally {
        this.loading = false
      }
    },
    async dispatch() {
      if (!this.result.command) return
      this.dispatching = true
      try {
        const res = await runCommand(this.hostId, this.result.command)
        this.$message({ message: res.message || '任务已下达', type: 'success' })
      } finally {
        this.dispatching = false
      }
    }
  }
}
</script>
