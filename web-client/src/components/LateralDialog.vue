<template>
  <el-dialog v-model="visible" title="横向链路" width="760px" append-to-body>
    <div v-loading="loading">
      <el-alert
        v-if="hostLateral && hostLateral.link_id"
        type="info"
        :closable="false"
        show-icon
        style="margin-bottom: 10px"
        :title="`本机为内网主机：父级 ${hostLateral.parent_host_id} / 深度 ${hostLateral.depth} / ${hostLateral.transport} ${hostLateral.direction}`"
      />

      <el-table :data="links" size="small" border>
        <el-table-column prop="link_id" label="链路" min-width="150" show-overflow-tooltip />
        <el-table-column prop="parent_host_id" label="父级" min-width="150" show-overflow-tooltip />
        <el-table-column prop="child_host_id" label="子级" min-width="150" show-overflow-tooltip />
        <el-table-column label="传输" width="110">
          <template #default="{ row }">{{ row.transport }} / {{ row.direction }}</template>
        </el-table-column>
        <el-table-column prop="parent_addr" label="父级地址" min-width="170" show-overflow-tooltip />
        <el-table-column prop="state" label="状态" width="90" />
        <el-table-column label="操作" width="190">
          <template #default="{ row }">
            <el-button
              v-if="row.state === 'pending' || row.state === 'offline'"
              size="small"
              type="primary"
              plain
              @click="start(row)"
            >启动</el-button>
            <el-button
              v-if="row.state !== 'closed' && row.state !== 'expired'"
              size="small"
              type="warning"
              plain
              @click="close(row)"
            >断开</el-button>
            <el-button
              v-if="row.state === 'closed' || row.state === 'expired'"
              size="small"
              type="danger"
              plain
              @click="remove(row)"
            >删除</el-button>
          </template>
        </el-table-column>
      </el-table>

      <el-divider content-position="left">创建链路</el-divider>
      <template v-if="canCreate">
        <el-form :model="form" label-width="92px" size="small">
          <el-row :gutter="10">
            <el-col :span="12">
              <el-form-item label="目标主机"><el-input v-model="form.target_host" placeholder="目标 IP / 主机名" /></el-form-item>
            </el-col>
            <el-col :span="6">
              <el-form-item label="投递方式">
                <el-select v-model="form.technique">
                  <el-option label="手动投递" value="manual" />
                  <el-option v-if="canPsexec" label="psexec 自动" value="psexec" />
                  <el-option v-if="canSSH" label="ssh 自动" value="ssh" />
                </el-select>
              </el-form-item>
            </el-col>
            <el-col :span="6">
              <el-form-item label="方向">
                <el-select v-model="form.direction" :disabled="isAuto">
                  <el-option label="bind" value="bind" />
                  <el-option label="reverse" value="reverse" />
                </el-select>
              </el-form-item>
            </el-col>
          </el-row>
          <el-row :gutter="10">
            <el-col :span="12">
              <el-form-item v-if="effectiveTransport === 'smb'" label="管道名">
                <el-input v-model="form.pipe_name" placeholder="如 msagent_ab12" />
              </el-form-item>
              <el-form-item v-else label="端口">
                <el-input-number v-model="form.port" :min="1" :max="65535" controls-position="right" />
              </el-form-item>
            </el-col>
            <el-col :span="6">
              <el-form-item label="系统">
                <el-select v-model="form.os" :disabled="isAuto">
                  <el-option label="Windows" value="windows" />
                  <el-option label="Linux" value="linux" />
                </el-select>
              </el-form-item>
            </el-col>
            <el-col :span="6">
              <el-form-item label="架构">
                <el-select v-model="form.arch">
                  <el-option label="amd64" value="amd64" />
                  <el-option label="arm64" value="arm64" />
                  <el-option label="386" value="386" />
                </el-select>
              </el-form-item>
            </el-col>
          </el-row>

          <template v-if="isAuto">
            <el-row :gutter="10">
              <el-col :span="8">
                <el-form-item label="凭据形态">
                  <el-select v-model="form.cred_kind">
                    <el-option label="用户名口令" value="pw" />
                    <el-option v-if="canToken" label="当前模拟令牌" value="token" />
                  </el-select>
                </el-form-item>
              </el-col>
              <template v-if="form.cred_kind === 'pw'">
                <el-col :span="8">
                  <el-form-item label="用户名">
                    <el-input v-model="form.cred_username" placeholder="DOMAIN\\user" />
                  </el-form-item>
                </el-col>
                <el-col :span="8">
                  <el-form-item label="口令">
                    <el-input v-model="form.cred_password" type="password" show-password placeholder="即用即弃，不保存" />
                  </el-form-item>
                </el-col>
              </template>
            </el-row>
            <el-row v-if="form.cred_kind === 'pw' && credOptions.length" :gutter="10">
              <el-col :span="12">
                <el-form-item label="凭据本">
                  <el-select v-model="form.cred_ref" clearable placeholder="选取已存凭据（可选）">
                    <el-option v-for="c in credOptions" :key="c.id" :label="`${c.username}${c.remark ? '（' + c.remark + '）' : ''}`" :value="c.id" />
                  </el-select>
                </el-form-item>
              </el-col>
            </el-row>
            <el-row :gutter="10">
              <el-col :span="8">
                <el-form-item label="清理">
                  <el-select v-model="form.cleanup">
                    <el-option label="full（尽力清文件）" value="full" />
                    <el-option label="service（仅删服务）" value="service" />
                    <el-option label="none" value="none" />
                  </el-select>
                </el-form-item>
              </el-col>
              <el-col :span="8">
                <el-form-item label="自动启动">
                  <el-switch v-model="form.auto_start" />
                </el-form-item>
              </el-col>
              <el-col v-if="form.technique === 'ssh'" :span="8">
                <el-form-item label="SSH 端口">
                  <el-input-number v-model="form.ssh_port" :min="0" :max="65535" controls-position="right" />
                </el-form-item>
              </el-col>
            </el-row>
          </template>

          <el-form-item v-if="!isAuto" label="文件节点">
            <el-input v-model="form.fileworker" placeholder="叶子载荷落点文件节点名（可空，取最早添加的节点）" />
          </el-form-item>
          <el-button type="primary" size="small" :loading="creating" @click="submit">
            {{ isAuto ? '一键投递（受理后自动执行）' : '生成载荷并创建链路' }}
          </el-button>
          <span class="text-3" style="margin-left: 10px; font-size: 12px">
            {{ isAuto
              ? '受理即返回：父级拉取叶子载荷并投递到目标执行，成功后可自动下发 0xB6；终态见执行日志与任务日志。'
              : '创建后需把叶子载荷投递到目标并执行，再点「启动」下发 0xB6。' }}
          </span>
        </el-form>
      </template>
      <el-alert
        v-else
        type="warning"
        :closable="false"
        show-icon
        title="当前主机不能作为父级：需在线且后门上报 lateral_parent_v1（重新编译并部署带横向能力的后门）"
      />

      <el-divider content-position="left">凭据本（按文件管理节点）</el-divider>
      <el-form size="small" :inline="true">
        <el-form-item label="文件节点">
          <el-select v-model="credWorker" filterable style="width: 220px" placeholder="选择文件管理节点">
            <el-option v-for="w in fileNodes" :key="w.name" :label="w.name" :value="w.name" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="!credSupported">
          <span class="text-3" style="font-size: 12px">该节点未声明凭据本能力（升级节点并探活后可用）</span>
        </el-form-item>
      </el-form>
      <template v-if="credWorker">
        <el-table v-if="creds.length" :data="creds" size="small" border>
          <el-table-column prop="username" label="用户名" min-width="140" show-overflow-tooltip />
          <el-table-column prop="kind" label="类型" width="110">
            <template #default="{ row }">
              <span class="mono">{{ row.kind || 'pw' }}</span>
              <span v-if="row.kind && row.kind !== 'pw'" class="text-3" style="font-size: 11px"> · 暂不支持投递消费</span>
            </template>
          </el-table-column>
          <el-table-column prop="remark" label="备注" min-width="120" show-overflow-tooltip />
          <el-table-column prop="created_by" label="创建人" width="100" />
          <el-table-column label="使用" width="120">
            <template #default="{ row }">{{ row.use_count }} 次{{ row.last_used_at ? ' / 最近 ' + formatTime(row.last_used_at) : '' }}</template>
          </el-table-column>
          <el-table-column v-if="canDanger" label="操作" width="80">
            <template #default="{ row }">
              <el-button size="small" type="danger" plain @click="delCred(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
        <div v-else class="text-3" style="font-size: 12px; margin-bottom: 6px">暂无凭据记录</div>
        <el-form v-if="canDanger && credSupported" :inline="true" size="small">
          <el-form-item><el-input v-model="credForm.username" placeholder="用户名（DOMAIN\\user）" style="width: 180px" /></el-form-item>
          <el-form-item><el-input v-model="credForm.secret" type="password" show-password placeholder="口令（提交后不再回显）" style="width: 160px" /></el-form-item>
          <el-form-item><el-input v-model="credForm.remark" placeholder="备注（可选）" style="width: 120px" /></el-form-item>
          <el-form-item>
            <el-button size="small" type="primary" plain :loading="savingCred" @click="addCred">保存凭据</el-button>
          </el-form-item>
        </el-form>
      </template>
    </div>
    <template #footer><el-button @click="visible = false">关闭</el-button></template>
  </el-dialog>
</template>

<script>
import {
  listLateralLinks, createLateralLink, startLateralLink, closeLateralLink, removeLateralLink,
  execLateralLink
} from '@/api/lateral'
import { listCredentials, saveCredential, deleteCredential } from '@/api/files'
import { listWorkers } from '@/api/workers'

export default {
  name: 'LateralDialog',
  props: {
    host: { type: Object, default: () => ({}) }
  },
  data() {
    return {
      visible: false,
      loading: false,
      creating: false,
      savingCred: false,
      links: [],
      listenerNodes: [],
      fileNodes: [],
      credWorker: '',
      creds: [],
      credForm: { username: '', secret: '', remark: '' },
      form: {
        target_host: '',
        technique: 'manual',
        transport: 'tcp',
        direction: 'bind',
        pipe_name: '',
        port: 4444,
        os: 'linux',
        arch: 'amd64',
        fileworker: '',
        cred_kind: 'pw',
        cred_username: '',
        cred_password: '',
        cred_ref: '',
        cleanup: 'full',
        auto_start: true,
        ssh_port: 22
      }
    }
  },
  computed: {
    hostLateral() {
      return this.host && this.host.lateral ? this.host.lateral : null
    },
    isWindows() {
      return String(this.host.osType || '').toLowerCase().indexOf('win') >= 0
    },
    caps() {
      return String(this.host.caps || '').split(',').map((s) => s.trim())
    },
    canCreate() {
      return !!this.host.online && this.caps.indexOf('lateral_parent_v1') >= 0
    },
    canPsexec() {
      return this.isWindows && this.caps.indexOf('lateral_exec_psexec_v1') >= 0
    },
    canSSH() {
      return !this.isWindows && this.caps.indexOf('lateral_exec_ssh_v1') >= 0
    },
    canToken() {
      return this.isWindows && this.caps.indexOf('token_ops_v1') >= 0
    },
    isAuto() {
      return this.form.technique === 'psexec' || this.form.technique === 'ssh'
    },
    effectiveTransport() {
      if (!this.isAuto) return this.form.transport
      return this.form.technique === 'psexec' ? 'smb' : 'tcp'
    },
    effectiveOS() {
      if (!this.isAuto) return this.form.os
      return this.form.technique === 'psexec' ? 'windows' : 'linux'
    },
    /**
     * 凭据本是否可用：文件节点自述 cred_store_v1 才支持。
     *
     * 凭据本是平台级资产（持有方是文件节点），因此门槛看文件节点的能力
     * 特征，而不是父级所属监听器的。
     */
    credSupported() {
      const w = this.fileNodes.find((n) => n.name === this.credWorker)
      const feats = (w && w.features) || []
      return feats.indexOf('cred_store_v1') >= 0
    },
    canDanger() {
      return this.$store.getters.hasPerm('host:danger')
    },
    /**
     * 可选取的凭据：只给口令形态。
     *
     * v1 的投递消费只吃口令——哈希与私钥虽可存，但 0xB8 消费不了，
     * 放进下拉框只会让操作员选到必然失败的条目。
     */
    credOptions() {
      return this.creds.filter((c) => !c.kind || c.kind === 'pw')
    }
  },
  watch: {
    'form.technique'(v) {
      if (v === 'psexec') {
        this.form.transport = 'smb'
        this.form.os = 'windows'
      } else if (v === 'ssh') {
        this.form.transport = 'tcp'
        this.form.os = 'linux'
      } else {
        this.form.transport = this.isWindows ? 'smb' : 'tcp'
        this.form.os = this.isWindows ? 'windows' : 'linux'
      }
    },
    credWorker(v) {
      if (v) this.loadCreds()
    }
  },
  methods: {
    async open() {
      this.visible = true
      this.form.os = this.isWindows ? 'windows' : 'linux'
      this.form.transport = this.isWindows ? 'smb' : 'tcp'
      this.form.arch = String(this.host.cpu || 'amd64')
      this.form.technique = 'manual'
      await Promise.all([this.load(), this.loadListeners(), this.loadFileNodes()])
    },
    async load() {
      this.loading = true
      try {
        const all = await listLateralLinks({})
        const hostID = this.host.id
        const ownLink = this.hostLateral && this.hostLateral.link_id
        this.links = (all || []).filter((l) =>
          l.parent_host_id === hostID || l.child_host_id === hostID || l.link_id === ownLink
        )
      } finally {
        this.loading = false
      }
    },
    async loadListeners() {
      try {
        this.listenerNodes = await listWorkers('listener', true)
      } catch (e) {
        this.listenerNodes = []
      }
    },
    /** 加载文件管理节点列表（凭据本的持有方）。 */
    async loadFileNodes() {
      try {
        this.fileNodes = await listWorkers('file', true)
      } catch (e) {
        this.fileNodes = []
      }
      // 默认选中第一个在线文件节点：凭据本只在文件节点上。
      if (!this.credWorker && this.fileNodes.length) {
        const online = this.fileNodes.find((n) => n.online) || this.fileNodes[0]
        this.credWorker = online.name
        await this.loadCreds()
      }
    },
    async loadCreds() {
      if (!this.credWorker) {
        this.creds = []
        return
      }
      try {
        this.creds = await listCredentials(this.credWorker)
      } catch (e) {
        this.creds = []
      }
    },
    formatTime(ts) {
      if (!ts) return ''
      const d = new Date(ts * 1000)
      const p = (n) => String(n).padStart(2, '0')
      return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
    },
    async submit() {
      if (!this.form.target_host) {
        this.$message({ message: '请填写目标主机', type: 'warning' })
        return
      }
      if (this.isAuto) {
        await this.submitExec()
        return
      }
      this.creating = true
      try {
        const res = await createLateralLink({
          parent_host_id: this.host.id,
          transport: this.form.transport,
          direction: this.form.direction,
          target_host: this.form.target_host,
          pipe_name: this.form.pipe_name,
          port: this.form.port,
          os: this.form.os,
          arch: this.form.arch,
          fileworker: this.form.fileworker,
          remark: ''
        })
        const data = (res && res.data) || {}
        this.$message({
          message: data.object_key
            ? `载荷已生成：${data.filename || data.object_key}`
            : (res && res.message) || '链路已创建',
          type: 'success'
        })
        await this.load()
      } finally {
        this.creating = false
      }
    },
    async submitExec() {
      if (this.form.cred_kind === 'pw' && !this.form.cred_ref &&
        (!this.form.cred_username || !this.form.cred_password)) {
        this.$message({ message: '请填写内联凭据或在凭据本选取', type: 'warning' })
        return
      }
      // 凭据引用向**所选文件节点**解析（master 侧口径）：引用凭据本时，
      // 投递的文件节点必须与凭据本所在节点一致，否则解析不到该凭据。
      const fileworker = this.form.cred_ref ? this.credWorker : this.form.fileworker
      if (this.form.cred_ref && !fileworker) {
        this.$message({ message: '请先选择凭据本所在的文件管理节点', type: 'warning' })
        return
      }
      this.creating = true
      try {
        const payload = {
          parent_host_id: this.host.id,
          technique: this.form.technique,
          transport: this.effectiveTransport,
          direction: this.form.direction,
          target_host: this.form.target_host,
          pipe_name: this.form.pipe_name,
          port: this.form.port,
          os: this.effectiveOS,
          arch: this.form.arch,
          fileworker: fileworker,
          cleanup: this.form.cleanup,
          auto_start: this.form.auto_start,
          ssh_port: this.form.ssh_port,
          credential: {
            kind: this.form.cred_kind,
            username: this.form.cred_username,
            password: this.form.cred_password,
            cred_ref: this.form.cred_ref
          }
        }
        const res = await execLateralLink(payload)
        this.$message({ message: (res && res.message) || '横向投递已受理', type: 'success' })
        this.form.cred_password = ''
        await this.load()
      } finally {
        this.creating = false
      }
    },
    async addCred() {
      if (!this.credForm.username || !this.credForm.secret) {
        this.$message({ message: '请填写用户名与口令', type: 'warning' })
        return
      }
      this.savingCred = true
      try {
        await saveCredential({ fileworker: this.credWorker, ...this.credForm })
        this.$message({ message: '凭据已保存（明文不再回显）', type: 'success' })
        this.credForm = { username: '', secret: '', remark: '' }
        await this.loadCreds()
      } finally {
        this.savingCred = false
      }
    },
    async delCred(row) {
      await deleteCredential(row.id, this.credWorker)
      this.$message({ message: '凭据已删除', type: 'success' })
      await this.loadCreds()
    },
    async start(row) {
      const res = await startLateralLink(row.link_id, row.parent_host_id || this.host.id, row.worker)
      this.$message({ message: (res && res.message) || '链路任务已下发', type: 'success' })
      await this.load()
    },
    async close(row) {
      const res = await closeLateralLink(row.link_id, row.parent_host_id || this.host.id, row.worker)
      this.$message({ message: (res && res.message) || '链路已撤销', type: 'success' })
      await this.load()
    },
    async remove(row) {
      const res = await removeLateralLink(row.link_id, row.parent_host_id || this.host.id, row.worker)
      this.$message({ message: (res && res.message) || '链路记录已删除', type: 'success' })
      await this.load()
    }
  }
}
</script>
