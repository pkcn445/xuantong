<template>
  <div class="page page-fill">
    <div class="page-head">
      <div>
        <div class="page-title"><span class="bar" />代理管理</div>
        <div class="page-desc">
          把内网服务搬到你本机：选一台已控主机建立代理，再用「连接方式」里的命令连接
        </div>
      </div>
      <div class="toolbar">
        <template v-if="activeTab === 'list'">
          <el-button v-if="canDanger" size="small" type="primary" icon="el-icon-plus" @click="openCreate()">新建代理</el-button>
          <el-dropdown v-if="canDanger" trigger="click" @command="onAdvanced">
            <el-button size="small">高级<i class="el-icon-arrow-down el-icon--right" /></el-button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="link">节点级联</el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
          <el-button size="small" icon="el-icon-refresh" :loading="loading" @click="load()">刷新</el-button>
        </template>
      </div>
    </div>

    <el-tabs v-model="activeTab" class="proxy-tabs fill-tabs">
      <!-- ============ 代理列表 ============ -->
      <el-tab-pane label="代理列表" name="list" class="proxy-pane">
        <div class="panel">
          <div class="panel-body listener-bar">
            <div class="lb-item">
              <span class="lb-label">代理节点</span>
              <el-select v-model="nodeId" size="small" style="width: 260px" @change="onNodeChange">
                <el-option label="全部代理节点" value="" />
                <el-option
                  v-for="w in proxyNodes"
                  :key="w.name"
                  :label="w.name + (w.online ? '' : '（离线）')"
                  :value="w.name"
                />
              </el-select>
            </div>
            <div class="lb-item">
              <span class="lb-label">状态</span>
              <el-radio-group v-model="query.status" size="small" @change="filter">
                <el-radio-button value="">全部</el-radio-button>
                <el-radio-button value="forwarding">转发中</el-radio-button>
                <el-radio-button value="waiting">等待主机接入</el-radio-button>
                <el-radio-button value="bind_error">端口异常</el-radio-button>
                <el-radio-button value="closed">已关闭</el-radio-button>
              </el-radio-group>
            </div>
            <div class="lb-item flex-1">
              <el-input
                v-model="query.keyword"
                size="small"
                placeholder="搜索地址 / 目标 / 主机 / 节点 / 备注"
                prefix-icon="el-icon-search"
                clearable
                style="max-width: 320px"
                @input="filter"
              />
            </div>
            <div class="lb-stats">
              <span class="s-item"><b class="mono">{{ all.length }}</b> 条代理</span>
              <span class="s-item on"><b class="mono">{{ forwardingCount }}</b> 转发中</span>
              <span class="s-item"><b class="mono">{{ waitingCount }}</b> 等待</span>
              <span class="s-item bind-warn"><b class="mono">{{ bindErrorCount }}</b> 端口异常</span>
              <span class="s-item socks5"><b class="mono">{{ socks5Count }}</b> SOCKS5</span>
              <span class="s-item off"><b class="mono">{{ closedCount }}</b> 已关闭</span>
            </div>
          </div>
        </div>

        <el-alert
          v-for="e in nodeErrors"
          :key="e.worker"
          type="warning"
          :closable="false"
          show-icon
          :title="'代理节点 ' + e.worker + ' 读取失败：' + e.message"
        />

        <div class="panel fill-panel">
          <div class="panel-head">
            <div class="panel-title"><span class="dot" />代理列表</div>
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
            >
              <template #empty>
                <div class="empty-box">
                  <template v-if="!proxyNodes.length">
                    <div class="empty-title">还没有代理节点</div>
                    <div class="empty-sub">先到「节点管理」添加一个代理节点（IP、gRPC 端口、16 位接入密钥）</div>
                    <el-button size="small" @click="goWorkers">去节点管理</el-button>
                  </template>
                  <template v-else-if="!all.length">
                    <div class="empty-title">还没有代理</div>
                    <div class="empty-sub">选一台已控主机，建立进入内网或访问指定服务的代理</div>
                    <el-button v-if="canDanger" size="small" type="primary" @click="openCreate()">新建代理</el-button>
                  </template>
                  <template v-else>
                    <div class="empty-title">没有匹配的代理</div>
                    <el-button size="small" @click="clearFilter">清除筛选</el-button>
                  </template>
                </div>
              </template>

              <el-table-column label="状态" :width="isMobile ? 108 : 128">
                <template #default="{ row }">
                  <el-tooltip :content="statusMeta(row).explain" placement="top">
                    <el-tag size="small" :type="statusMeta(row).type">{{ statusMeta(row).label }}</el-tag>
                  </el-tooltip>
                  <el-button
                    v-if="row.status === 'waiting' || row.status === 'bind_error'"
                    link
                    size="small"
                    class="diag-link"
                    @click="openDiagnose(row)"
                  >诊断</el-button>
                </template>
              </el-table-column>

              <el-table-column label="访问入口" min-width="240">
                <template #default="{ row }">
                  <div class="cell-main">
                    <span class="mono nowrap addr-text">{{ row.publicAddr || ('端口 ' + row.listenPort) }}</span>
                    <el-tag v-if="row.socks5" size="small" type="warning" effect="plain">SOCKS5</el-tag>
                    <el-tag v-else size="small" type="info" effect="plain">端口转发</el-tag>
                  </div>
                  <div class="cell-sub mono cell-sub-row">
                    <span class="ellipsis">{{ row.worker }}</span>
                    <el-popover placement="bottom-start" :width="320" trigger="click">
                      <template #reference>
                        <el-button link size="small" class="info-btn" title="详情">详情</el-button>
                      </template>
                      <div class="detail-pop">
                        <div><span>转发标识</span><b class="mono">{{ row.id }}</b></div>
                        <div><span>创建时间</span><b class="mono">{{ row.createdAtText }}（{{ relativeTime(row.createdAtText) }}）</b></div>
                        <div><span>创建人</span><b>{{ row.createdBy || '-' }}</b></div>
                        <div v-if="row.connectedAtText && row.connectedAtText !== '-'"><span>最近连上</span><b class="mono">{{ row.connectedAtText }}</b></div>
                        <div v-if="row.disconnectedAtText && row.disconnectedAtText !== '-'"><span>最近断开</span><b class="mono">{{ row.disconnectedAtText }}</b></div>
                        <div><span>模式 / 出口 / 传输</span><b>{{ row.modeLabel }} / {{ row.exitLabel }} / {{ row.relayLabel }}</b></div>
                        <div v-if="row.lastError"><span>最近错误</span><b class="text-danger">{{ row.lastError }}</b></div>
                      </div>
                    </el-popover>
                  </div>
                  <div v-if="isMobile" class="cell-sub ellipsis remark-tap" @click="editRemark(row)">
                    {{ row.remark || '点击填写备注' }}
                  </div>
                </template>
              </el-table-column>

              <el-table-column label="通向" min-width="190">
                <template #default="{ row }">
                  <div class="cell-main">
                    <span v-if="row.socks5" class="text-2">动态目标（客户端指定）</span>
                    <span v-else class="mono text-2">{{ row.target }}</span>
                  </div>
                  <div class="cell-sub">
                    {{ exitText(row) }}
                    <span v-if="row.relayTransport === 'lateral'" class="relay-flag">横向中继</span>
                  </div>
                </template>
              </el-table-column>

              <el-table-column label="主机" min-width="160">
                <template #default="{ row }">
                  <template v-if="row.hostId">
                    <div class="cell-main">
                      <el-button link size="small" class="host-link" @click="goHost(row)">{{ row.hostName }}</el-button>
                    </div>
                    <div class="cell-sub mono">{{ row.hostIp }} · {{ row.listenerWorker || '-' }}</div>
                  </template>
                  <span v-else class="text-3">无主机（节点本机 / 级联）</span>
                </template>
              </el-table-column>

              <el-table-column v-if="!isMobile" label="连接 / 流量" width="124">
                <template #default="{ row }">
                  <div class="cell-main mono">{{ row.activeConns }} 连接</div>
                  <div class="cell-sub mono">{{ bytesText(row) }}</div>
                </template>
              </el-table-column>

              <el-table-column v-if="!isMobile" label="备注" min-width="130">
                <template #default="{ row }">
                  <el-input
                    v-model="row.remark"
                    size="small"
                    placeholder="点击填写备注"
                    @focus="remarkEditing = true"
                    @blur="onRemarkBlur(row)"
                  />
                </template>
              </el-table-column>

              <el-table-column label="操作" :width="isMobile ? 150 : 214" :fixed="isMobile ? false : 'right'">
                <template #default="{ row }">
                  <el-button v-if="canDanger" link size="small" type="primary" @click="openConn(row)">连接方式</el-button>
                  <el-button link size="small" @click="quickProbe(row)">测试连通</el-button>
                  <el-dropdown trigger="click" @command="(cmd) => onRowCommand(cmd, row)">
                    <el-button link size="small">更多<i class="el-icon-arrow-down el-icon--right" /></el-button>
                    <template #dropdown>
                      <el-dropdown-menu>
                        <el-dropdown-item command="diagnose">诊断</el-dropdown-item>
                        <el-dropdown-item
                          v-if="canDanger && row.status === 'waiting' && row.exitMode === 'beacon'"
                          command="redispatch"
                        >重新下发</el-dropdown-item>
                        <el-dropdown-item v-if="canDanger" command="clone">复制为新代理</el-dropdown-item>
                        <el-dropdown-item v-if="canOp && row.status !== 'closed'" command="close" divided>关闭</el-dropdown-item>
                        <el-dropdown-item
                          v-if="canDanger && (row.status === 'closed' || row.status === 'bind_error')"
                          command="remove"
                          class="text-danger"
                        >删除</el-dropdown-item>
                      </el-dropdown-menu>
                    </template>
                  </el-dropdown>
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
      </el-tab-pane>

      <!-- ============ 拓扑编排 ============ -->
      <el-tab-pane label="拓扑编排" name="top" class="proxy-pane top-pane">
        <proxy-top-panel :active="activeTab === 'top'" />
      </el-tab-pane>
    </el-tabs>

    <proxy-link-dialog v-model="linkVisible" :worker="nodeId" @changed="onLinkChanged" />

    <!-- 新建代理：先选场景，再按场景要什么填什么 -->
    <el-dialog
      title="新建代理"
      v-model="dialogVisible"
      :width="isMobile ? '94%' : '680px'"
      :append-to-body="true"
    >
      <el-form label-width="104px" size="small">
        <el-form-item label="使用场景">
          <div class="scenario-grid">
            <div
              v-for="s in scenarios"
              :key="s.key"
              class="scenario-card"
              :class="{ active: form.scenario === s.key }"
              role="button"
              tabindex="0"
              @click="onScenarioChange(s.key)"
              @keydown.enter="onScenarioChange(s.key)"
            >
              <div class="sc-title">{{ s.title }}</div>
              <div class="sc-desc">{{ s.desc }}</div>
            </div>
          </div>
        </el-form-item>

        <el-form-item v-show="needsHost" label="通过哪台主机">
          <host-picker
            ref="hostPicker"
            v-model="form.hostId"
            :scenario="form.scenario"
            :listeners="listeners"
            @change="onHostChange"
            @loaded="onHostsLoaded"
          />
        </el-form-item>

        <el-form-item v-if="form.scenario === 'worker' || form.scenario === 'upstream'" label="目标模式">
          <el-radio-group v-model="form.mode" @change="onModeChange">
            <el-radio-button value="socks5">SOCKS5 动态目标</el-radio-button>
            <el-radio-button value="port">固定目标</el-radio-button>
          </el-radio-group>
        </el-form-item>

        <el-form-item v-if="form.exitMode === 'upstream'" label="级联通道">
          <el-select
            v-model="form.upstreamLinkId"
            :loading="linkLoading"
            clearable
            placeholder="选择已有级联通道"
            style="width: 100%"
          >
            <el-option
              v-for="l in linkOptions"
              :key="l.id"
              :label="(l.name || l.id) + ' → ' + (l.peerAddr || '上游')"
              :value="l.id"
            />
          </el-select>
          <div class="form-tip">
            没有可用通道？
            <el-button link type="primary" size="small" @click="linkVisible = true">去创建节点级联</el-button>
          </div>
        </el-form-item>

        <el-form-item label="代理节点">
          <node-select
            v-model="form.worker"
            kind="proxy"
            placeholder="请选择代理节点"
            style="width: 100%"
            @change="onFormWorkerChange"
          />
        </el-form-item>

        <el-form-item label="监听端口">
          <div class="port-row">
            <el-input-number
              v-model="form.listenPort"
              :min="formPortMin || 1"
              :max="formPortMax || 65535"
              :controls="false"
              placeholder="外部访问端口"
              style="width: 150px"
              @blur="onPortBlur"
            />
            <el-button size="small" :loading="recommending" @click="recommendPort">重新推荐</el-button>
            <span v-if="formPortMin" class="text-3 port-range">区间 {{ formPortMin }}–{{ formPortMax }}</span>
          </div>
          <div v-if="portError" class="form-error">{{ portError }}</div>
          <div v-else-if="portOk" class="form-ok">端口可用</div>
        </el-form-item>

        <el-form-item v-if="form.mode === 'port'" label="要访问的地址">
          <el-input v-model="form.target" placeholder="如 10.1.2.3:3389" />
          <div class="form-tip">内网里要访问的服务地址，流量由所选主机（或代理节点）拨出</div>
        </el-form-item>

        <el-form-item label="备注">
          <el-input v-model="form.remark" placeholder="可选" />
        </el-form-item>

        <el-form-item label="高级">
          <el-collapse v-model="advancedOpen">
            <el-collapse-item name="adv" title="出口方式与传输方式">
              <el-form-item label="出口方式">
                <el-select v-model="form.exitMode" style="width: 100%" @change="onExitModeChange">
                  <el-option v-for="e in exitOptions" :key="e.value" :label="e.label" :value="e.value" />
                </el-select>
              </el-form-item>
              <el-form-item label="传输方式">
                <el-select v-model="form.relayTransport" style="width: 100%">
                  <el-option label="直拨（后门直接连代理节点）" value="direct" />
                  <el-option label="经横向链路（仅内网叶子）" value="lateral" :disabled="!isLeafHost" />
                </el-select>
                <div class="form-tip">内网叶子由平台自动改走横向链路，一般不用手动选</div>
              </el-form-item>
            </el-collapse-item>
          </el-collapse>
          <div class="form-tip">最终组合：{{ effectiveText }}</div>
        </el-form-item>

        <el-form-item v-if="accessHint" label="外部访问">
          <span class="mono text-2">{{ accessHint }}</span>
        </el-form-item>
      </el-form>
      <template #footer><span>
        <el-button size="small" @click="dialogVisible = false">取消</el-button>
        <el-button size="small" type="primary" :loading="creating" :disabled="createDisabled" @click="submitCreate">创建</el-button>
      </span></template>
    </el-dialog>

    <!-- 连接方式：访问地址、凭据、可复制命令与连通性测试 -->
    <connection-panel
      :visible="connVisible"
      :conn="conn"
      :probe="probe"
      @update:visible="onConnVisible"
      @probe="runProbe"
    />

    <!-- 诊断：为什么还在等待主机接入 -->
    <el-drawer v-model="diagVisible" title="诊断" size="420px" append-to-body>
      <div v-if="diagRow" class="diag">
        <div class="diag-row"><span>代理节点</span><b class="mono">{{ diagRow.worker }}</b></div>
        <div class="diag-row"><span>访问入口</span><b class="mono">{{ diagRow.publicAddr }}</b></div>
        <div class="diag-row"><span>主机</span><b>{{ diagRow.hostName }} · {{ diagRow.hostIp }}</b></div>
        <el-skeleton v-if="diagLoading" :rows="4" animated style="margin-top: 12px" />
        <template v-else-if="diagResult">
          <el-alert
            :type="diagType"
            :title="diagResult.conclusion"
            :closable="false"
            show-icon
            style="margin: 12px 0"
          />
          <div v-for="c in diagResult.checks" :key="c.label" class="diag-check">
            <span class="dc-dot" :class="c.state" />
            <span class="dc-label">{{ c.label }}</span>
            <span class="dc-detail">{{ c.detail }}</span>
          </div>
          <div v-if="diagResult.actions.length" class="diag-actions">
            <el-button v-for="a in diagResult.actions" :key="a.key" size="small" @click="onDiagAction(a.key)">{{ a.label }}</el-button>
          </div>
        </template>
      </div>
    </el-drawer>
  </div>
</template>

<script>
import NodeSelect from '@/components/NodeSelect.vue'
import ProxyTopPanel from './ProxyTopPanel.vue'
import ProxyLinkDialog from '@/components/ProxyLinkDialog.vue'
import ConnectionPanel from './ConnectionPanel.vue'
import HostPicker from './HostPicker.vue'
import responsive from '@/mixins/responsive'
import {
  listProxyForwards,
  createProxyForward,
  getProxyClientKey,
  closeProxyForward,
  removeProxyForward,
  setProxyRemark,
  redispatchProxyForward,
  recommendProxyPort,
  checkProxyPort,
  listProxyUpstreamLinks,
  probeProxyForward
} from '@/api/proxy'
import { getHost, getTaskLog } from '@/api/hosts'
import { relativeTime, formatSize } from '@/utils/format'
import { PROXY_EXIT_OPTIONS, proxyModeLabel, proxyExitLabel, proxyRelayLabel } from '@/api/normalize'
import { forwardStatusMeta, diagnoseForward, defaultProbePort } from './connect'

/** 列表静默刷新间隔；聚合视图下节点多时降频。 */
const AUTO_REFRESH_MS = 5000
const AUTO_REFRESH_AGGREGATE_MS = 10000
const AGGREGATE_SLOW_THRESHOLD = 5
/** 连接方式面板打开期间轮询转发状态：2 秒一次、最多 60 秒。 */
const CONN_POLL_MS = 2000
const CONN_POLL_MAX = 30

/** 新建代理的场景：每个场景固定一组（mode, exit_mode），高级项里可再覆盖。 */
const SCENARIOS = [
  {
    key: 'socks',
    title: '进入主机内网',
    desc: 'SOCKS5 动态代理：像 VPN 一样访问这台主机能到达的任何地址',
    mode: 'socks5',
    exitMode: 'beacon'
  },
  {
    key: 'port',
    title: '访问指定服务',
    desc: '端口转发：把内网某个 地址:端口 映射到代理节点的一个端口（RDP / SSH / Web）',
    mode: 'port',
    exitMode: 'beacon'
  },
  {
    key: 'worker',
    title: '代理节点直出',
    desc: '代理节点自己就在目标网络里，不需要主机',
    mode: 'socks5',
    exitMode: 'worker'
  },
  {
    key: 'upstream',
    title: '多节点级联',
    desc: '高级：经另一台代理节点的出口接力',
    mode: 'socks5',
    exitMode: 'upstream'
  }
]

/** 新建代理弹窗的初始表单。 */
function emptyForm() {
  return {
    scenario: 'socks',
    worker: '',
    hostId: '',
    listenPort: null,
    target: '',
    remark: '',
    mode: 'socks5',
    exitMode: 'beacon',
    relayTransport: 'direct',
    upstreamLinkId: ''
  }
}

/** 探测失败原因；旧代理节点对固定目标转发仍按原语义拒绝，补一句升级提示。 */
function probeErrorText(e) {
  const msg = (e && e.message) || '探测失败'
  return msg.includes('不是 SOCKS5 转发') ? msg + '（固定目标转发的探测需升级代理节点）' : msg
}

/** 校验目标地址必须是 host:port（SOCKS5 模式不需要固定目标）。 */
function validTarget(target) {
  const text = String(target || '').trim()
  if (!text || text.includes('|')) return false
  const i = text.lastIndexOf(':')
  if (i <= 0) return false
  const port = Number(text.slice(i + 1))
  return Number.isInteger(port) && port >= 1 && port <= 65535
}

export default {
  name: 'ProxyManage',
  components: { NodeSelect, ProxyTopPanel, ProxyLinkDialog, ConnectionPanel, HostPicker },
  mixins: [responsive],
  data() {
    return {
      // 页签：list（代理列表）/ top（拓扑编排）
      activeTab: 'list',
      // 节点级联弹窗
      linkVisible: false,
      loading: false,
      // 代理节点筛选：空串表示全部代理节点
      nodeId: '',
      all: [],
      nodeErrors: [],
      query: { keyword: '', status: '' },
      page: 1,
      pageSize: 10,
      autoTimer: null,
      remarkEditing: false,

      // 新建代理
      dialogVisible: false,
      creating: false,
      form: emptyForm(),
      advancedOpen: [],
      selectedHost: null,
      hostListener: '',
      recommending: false,
      checkingPort: false,
      portError: '',
      portOk: false,
      checkedPort: 0,
      recommendPortMin: 0,
      recommendPortMax: 0,
      linkLoading: false,
      linkOptions: [],

      // 连接方式面板：conn 只在内存里，关闭即清空
      connVisible: false,
      conn: null,
      probe: { loading: false, ok: false, message: '' },
      connTimer: null,
      connPolls: 0,

      // 诊断抽屉
      diagVisible: false,
      diagLoading: false,
      diagRow: null,
      diagResult: null
    }
  },
  computed: {
    scenarios() {
      return SCENARIOS
    },
    exitOptions() {
      return PROXY_EXIT_OPTIONS
    },
    // 危险操作档：创建、移除、重新下发、取回凭据、节点级联增删
    canDanger() {
      return this.$store.getters.hasPerm('proxy:danger')
    },
    // 常规操作档：备注与关闭
    canOp() {
      return this.canDanger || this.$store.getters.hasPerm('proxy:op')
    },
    proxyNodes() {
      return this.$store.getters.proxyNodes || []
    },
    listeners() {
      return this.$store.getters.listeners || []
    },
    needsHost() {
      return this.form.exitMode === 'beacon'
    },
    isLeafHost() {
      return !!(this.selectedHost && this.selectedHost.entry === 'lateral')
    },
    effectiveText() {
      return [proxyModeLabel(this.form.mode), proxyExitLabel(this.form.exitMode), proxyRelayLabel(this.form.relayTransport)].join(' · ')
    },
    // 弹窗里选择的代理节点（与列表筛选可能不同）
    formWorker() {
      return this.$store.getters.workerByName(this.form.worker) || null
    },
    formPortMin() {
      return this.recommendPortMin || Number(this.formWorker && this.formWorker.portMin) || 0
    },
    formPortMax() {
      return this.recommendPortMax || Number(this.formWorker && this.formWorker.portMax) || 0
    },
    accessHint() {
      if (!this.form.listenPort) return ''
      const node = this.formWorker
      if (!node) return ''
      const host = node.forwardPublicHost || node.publicAddr || ''
      const ip = String(host).replace(/:\d+$/, '')
      return ip ? ip + ':' + this.form.listenPort : ''
    },
    // 端口不可用（或未校验通过）时禁用创建；其余必填项在提交时兜底提示
    createDisabled() {
      return this.creating || !!this.portError || !this.form.listenPort || this.checkingPort
    },
    autoRefreshMs() {
      return !this.nodeId && this.proxyNodes.length > AGGREGATE_SLOW_THRESHOLD
        ? AUTO_REFRESH_AGGREGATE_MS
        : AUTO_REFRESH_MS
    },
    diagType() {
      const level = (this.diagResult && this.diagResult.level) || 'info'
      if (level === 'ok') return 'success'
      if (level === 'warn') return 'warning'
      if (level === 'error') return 'error'
      return 'info'
    },
    forwardingCount() {
      return this.all.filter((r) => r.status === 'forwarding').length
    },
    waitingCount() {
      return this.all.filter((r) => r.status === 'waiting').length
    },
    bindErrorCount() {
      return this.all.filter((r) => r.status === 'bind_error').length
    },
    closedCount() {
      return this.all.filter((r) => r.status === 'closed').length
    },
    socks5Count() {
      return this.all.filter((r) => r.socks5).length
    },
    filtered() {
      const k = (this.query.keyword || '').trim().toLowerCase()
      return this.all.filter((r) => {
        if (this.query.status && r.status !== this.query.status) return false
        if (!k) return true
        return (
          String(r.publicAddr || '').toLowerCase().includes(k) ||
          String(r.target || '').toLowerCase().includes(k) ||
          String(r.hostName || '').toLowerCase().includes(k) ||
          String(r.hostIp || '').toLowerCase().includes(k) ||
          String(r.listenerWorker || '').toLowerCase().includes(k) ||
          String(r.worker || '').toLowerCase().includes(k) ||
          String(r.modeLabel || '').toLowerCase().includes(k) ||
          String(r.exitLabel || '').toLowerCase().includes(k) ||
          String(r.upstreamLinkName || '').toLowerCase().includes(k) ||
          String(r.remark || '').toLowerCase().includes(k)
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
    },
    autoRefreshMs() {
      this.startAutoRefresh()
    }
  },
  async created() {
    await this.$store.dispatch('ensureWorkers').catch(() => [])
    this.startAutoRefresh()
    await this.load()
    this.openFromQuery()
  },
  beforeUnmount() {
    this.stopAutoRefresh()
    this.stopConnPoll()
  },
  methods: {
    /** 拉取所选范围（全部或单个代理节点）的转发；单节点失败不影响其余节点。 */
    async load(options = {}) {
      const nodes = this.proxyNodes
      if (!nodes.length) {
        this.all = []
        this.nodeErrors = []
        return
      }
      const names = this.nodeId ? [this.nodeId] : nodes.map((w) => w.name)
      if (!options.silent) this.loading = true
      try {
        const results = await Promise.allSettled(names.map((n) => listProxyForwards(n)))
        const rows = []
        const errors = []
        results.forEach((r, i) => {
          if (r.status === 'fulfilled') {
            rows.push(...(r.value || []))
          } else {
            errors.push({ worker: names[i], message: (r.reason && r.reason.message) || '节点不可用' })
          }
        })
        rows.forEach((row) => {
          row.remarkSaved = row.remark || ''
        })
        this.all = rows
        this.nodeErrors = errors
        if (!options.keepPage) {
          this.page = 1
        } else if (this.page > 1 && (this.page - 1) * this.pageSize >= this.filtered.length) {
          // 关闭/删除后当前页可能已经空了：回退到最后一页，避免表格空白
          this.page = Math.max(1, Math.ceil(this.filtered.length / this.pageSize))
        }
      } finally {
        this.loading = false
      }
    },
    onNodeChange() {
      this.all = []
      this.nodeErrors = []
      this.load()
    },
    filter() {
      this.page = 1
    },
    clearFilter() {
      this.query = { keyword: '', status: '' }
      this.page = 1
    },
    startAutoRefresh() {
      this.stopAutoRefresh()
      this.autoTimer = setInterval(() => {
        if (this.activeTab !== 'list') return
        if (typeof document !== 'undefined' && document.visibilityState !== 'visible') return
        if (this.dialogVisible || this.connVisible || this.diagVisible || this.linkVisible) return
        if (this.loading || this.remarkEditing) return
        this.load({ silent: true, keepPage: true })
      }, this.autoRefreshMs)
    },
    stopAutoRefresh() {
      if (this.autoTimer) {
        clearInterval(this.autoTimer)
        this.autoTimer = null
      }
    },
    statusMeta(row) {
      return forwardStatusMeta(row.status)
    },
    exitText(row) {
      if (row.exitMode === 'worker') return '代理节点本机拨出'
      if (row.exitMode === 'upstream') return '级联 → ' + (row.upstreamLinkName || '上游节点')
      return '经主机后门拨出'
    },
    bytesText(row) {
      return formatSize((row.bytesIn || 0) + (row.bytesOut || 0))
    },
    goHost(row) {
      if (!row.hostId) return
      this.$router.push('/host/' + row.hostId)
    },
    goWorkers() {
      this.$router.push('/worker')
    },
    async saveRemark(row) {
      const remark = String(row.remark || '').trim()
      if (remark === String(row.remarkSaved || '')) return
      await setProxyRemark(row.worker, row.id, remark)
      row.remarkSaved = remark
      this.$message({ message: remark ? '备注已保存' : '备注已清空', type: 'success', duration: 1200 })
    },
    onRemarkBlur(row) {
      this.remarkEditing = false
      this.saveRemark(row)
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
    onRowCommand(command, row) {
      if (command === 'diagnose') this.openDiagnose(row)
      else if (command === 'redispatch') this.redispatch(row)
      else if (command === 'clone') this.openCreate({ from: row })
      else if (command === 'close') this.closeForward(row)
      else if (command === 'remove') this.removeForward(row)
    },
    onAdvanced(command) {
      if (command === 'link') this.linkVisible = true
    },
    onLinkChanged() {
      this.load({ silent: true, keepPage: true })
    },
    async closeForward(row) {
      const target = row.socks5 ? 'SOCKS5 动态代理' : row.target
      try {
        await this.$confirm(
          `确认关闭「${row.publicAddr} → ${target}」？该操作会释放监听端口并关闭后门隧道。`,
          '关闭转发',
          { type: 'warning', confirmButtonText: '确认关闭', cancelButtonText: '取消' }
        )
      } catch (e) {
        return
      }
      await closeProxyForward(row.worker, row.id)
      this.$message({ message: '转发已关闭', type: 'success' })
      this.load({ keepPage: true })
    },
    async removeForward(row) {
      try {
        await this.$confirm('确认删除该转发记录？该操作不可恢复。', '删除确认', {
          type: 'warning',
          confirmButtonText: '确认删除',
          cancelButtonText: '取消'
        })
      } catch (e) {
        return
      }
      await removeProxyForward(row.worker, row.id)
      this.$message({ message: '记录已删除', type: 'success' })
      this.load({ keepPage: true })
    },
    async redispatch(row) {
      try {
        await this.$confirm(
          '将重新向该主机的后门下发 0xB5。仅在主机进程重启、转发处于等待主机接入时使用。',
          '重新下发',
          { type: 'warning', confirmButtonText: '确认下发', cancelButtonText: '取消' }
        )
      } catch (e) {
        return
      }
      await redispatchProxyForward(row.worker, row.id)
      this.$message({ message: '已重新下发，等待主机接入', type: 'success' })
      this.load({ keepPage: true })
    },

    // ---------- 新建代理 ----------
    scenarioOf(row) {
      if (row.exitMode === 'upstream') return 'upstream'
      if (row.exitMode === 'worker') return 'worker'
      return row.socks5 ? 'socks' : 'port'
    },
    resetPortState() {
      this.portError = ''
      this.portOk = false
      this.checkedPort = 0
      this.recommendPortMin = 0
      this.recommendPortMax = 0
      this.form.listenPort = null
    },
    applyScenario(key) {
      const s = SCENARIOS.find((x) => x.key === key) || SCENARIOS[0]
      this.form.mode = s.mode
      this.form.exitMode = s.exitMode
      this.form.relayTransport = 'direct'
      if (s.exitMode !== 'upstream') this.form.upstreamLinkId = ''
      if (s.mode === 'socks5') this.form.target = ''
      if (s.exitMode !== 'beacon') this.clearHost()
    },
    clearHost() {
      this.form.hostId = ''
      this.hostListener = ''
      this.selectedHost = null
    },
    /**
     * 打开新建代理弹窗。
     *
     * options.from：以某条转发预填（复制为新代理）；options.hostId：预选主机（主机详情入口）。
     */
    openCreate(options = {}) {
      if (!this.proxyNodes.length) {
        this.$message.error('还没有代理节点，请先到「节点管理」添加')
        return
      }
      const from = options.from || null
      const first = this.proxyNodes.find((w) => w.online) || this.proxyNodes[0]
      const scenario = options.scenario || (from ? this.scenarioOf(from) : 'socks')
      const picker = this.$refs.hostPicker
      this.form = { ...emptyForm(), scenario, worker: (from && from.worker) || this.nodeId || first.name }
      this.applyScenario(scenario)
      if (from) {
        this.form.mode = from.socks5 ? 'socks5' : 'port'
        this.form.target = from.socks5 ? '' : from.target
        this.form.hostId = from.hostId || ''
        this.hostListener = from.listenerWorker || ''
        if (from.exitMode === 'upstream') this.form.upstreamLinkId = from.upstreamLinkId || ''
      }
      if (options.hostId) this.form.hostId = options.hostId
      this.selectedHost = null
      this.advancedOpen = []
      this.linkOptions = []
      this.resetPortState()
      this.dialogVisible = true
      if (this.form.exitMode === 'upstream') this.loadLinks()
      this.recommendPort()
      // 弹窗已挂载过：重新拉一次主机，刷新在线状态与门控
      if (picker) picker.reload()
    },
    onScenarioChange(key) {
      this.form.scenario = key
      this.applyScenario(key)
      if (this.form.exitMode === 'upstream') this.loadLinks()
    },
    onHostChange(host) {
      this.selectedHost = host || null
      this.hostListener = host ? host.listener : ''
      if (!this.isLeafHost) this.form.relayTransport = 'direct'
    },
    onHostsLoaded(hosts) {
      const id = this.form.hostId
      if (!id) return
      const found = (hosts || []).find((h) => h.id === id)
      if (found) {
        this.selectedHost = found
        this.hostListener = found.listener
        return
      }
      this.$message({ message: '该主机不在线，无法为它创建代理；可改选其它在线主机', type: 'warning' })
    },
    /** 切换弹窗内代理节点：重置端口校验、重新推荐端口，按需加载级联通道。 */
    async onFormWorkerChange() {
      this.resetPortState()
      if (this.form.exitMode === 'upstream') this.loadLinks()
      await this.recommendPort()
    },
    onModeChange() {
      if (this.form.mode === 'socks5') this.form.target = ''
    },
    onExitModeChange() {
      if (this.form.exitMode === 'upstream') this.loadLinks()
      else this.form.upstreamLinkId = ''
      if (this.form.exitMode !== 'beacon') this.clearHost()
    },
    async loadLinks() {
      if (!this.form.worker) {
        this.linkOptions = []
        return
      }
      this.linkLoading = true
      try {
        this.linkOptions = await listProxyUpstreamLinks(this.form.worker)
      } catch (e) {
        this.linkOptions = []
      } finally {
        this.linkLoading = false
      }
    },
    /** 推荐端口：失败时保留手填能力，但行内给出原因。 */
    async recommendPort() {
      if (!this.form.worker) return
      this.recommending = true
      this.portError = ''
      try {
        const res = await recommendProxyPort(this.form.worker)
        this.recommendPortMin = res.portMin
        this.recommendPortMax = res.portMax
        if (res.port) {
          this.form.listenPort = res.port
          this.checkedPort = res.port
          this.portOk = true
        }
      } catch (e) {
        // 请求层已提示；允许操作员手填端口后由失焦校验兜底
      } finally {
        this.recommending = false
      }
    },
    /** 端口输入框失焦：向代理节点确认该端口是否可绑定。 */
    async onPortBlur() {
      const port = Number(this.form.listenPort) || 0
      if (!port || !this.form.worker) return
      if (this.checkedPort === port && !this.portError) return
      await this.verifyPort(port)
    },
    async verifyPort(port) {
      this.checkingPort = true
      try {
        const res = await checkProxyPort(this.form.worker, port)
        this.recommendPortMin = res.portMin || this.recommendPortMin
        this.recommendPortMax = res.portMax || this.recommendPortMax
        this.checkedPort = port
        if (res.available) {
          this.portError = ''
          this.portOk = true
        } else {
          this.portOk = false
          this.portError = res.reason || `端口 ${port} 不可用，请重新推荐`
        }
      } catch (e) {
        this.portOk = false
        this.portError = '端口校验失败，请重试'
      } finally {
        this.checkingPort = false
      }
    },
    async submitCreate() {
      const worker = this.form.worker
      const mode = this.form.mode || 'socks5'
      const exitMode = this.form.exitMode || 'beacon'
      const listenPort = Number(this.form.listenPort) || 0
      if (!worker) {
        this.$message.error('请选择代理节点')
        return
      }
      if (!listenPort) {
        this.$message.error('请填写监听端口')
        return
      }
      if (this.formPortMin && (listenPort < this.formPortMin || listenPort > this.formPortMax)) {
        this.$message.error(`监听端口必须在 ${this.formPortMin}–${this.formPortMax} 之间`)
        return
      }
      if (exitMode === 'beacon' && !this.form.hostId) {
        this.$message.error('请选择一台在线主机')
        return
      }
      if (exitMode === 'upstream' && !this.form.upstreamLinkId) {
        this.$message.error('请选择一条级联通道作为上游出口')
        return
      }
      const target = String(this.form.target || '').trim()
      if (mode === 'port' && !validTarget(target)) {
        this.$message.error('目标地址必须为 host:port')
        return
      }
      this.creating = true
      try {
        // 提交前再校验一次端口（探测与创建存在竞态，创建仍以真实绑定为准）
        const probe = await checkProxyPort(worker, listenPort)
        if (!probe.available) {
          this.portOk = false
          this.portError = probe.reason || `端口 ${listenPort} 不可用，请重新推荐`
          this.$message.error(this.portError)
          return
        }
        const res = await createProxyForward({
          worker,
          listener_worker: exitMode === 'beacon' ? this.hostListener : '',
          host_id: exitMode === 'beacon' ? this.form.hostId : '',
          listen_port: listenPort,
          target: mode === 'socks5' ? '' : target,
          mode,
          exit_mode: exitMode,
          upstream_link_id: exitMode === 'upstream' ? this.form.upstreamLinkId : '',
          relay_transport: this.form.relayTransport || 'direct',
          remark: String(this.form.remark || '').trim()
        })
        this.dialogVisible = false
        this.$message({ message: '代理已创建', type: 'success' })
        // 只在单节点筛选下切到创建所在节点；聚合视图保持「全部」
        if (this.nodeId && worker !== this.nodeId) this.nodeId = worker
        this.showConn({
          worker,
          forwardId: res.forward_id || '',
          mode: res.mode || mode,
          accessAddr: res.public_addr || '',
          target: res.target || (mode === 'socks5' ? '-' : target),
          clientKey: res.client_key || '',
          authUrl: res.clientKeyAuthUrl || '',
          status: exitMode === 'beacon' ? 'waiting' : 'forwarding',
          lastError: '',
          probeDefault: this.defaultProbeTarget({
            socks5: mode === 'socks5',
            target: mode === 'socks5' ? '' : target,
            hostIp: this.selectedHost && this.selectedHost.localIp,
            hostOs: this.selectedHost && this.selectedHost.osType
          })
        })
        this.load()
      } finally {
        this.creating = false
      }
    },

    // ---------- 连接方式 ----------
    /** 默认探测目标：SOCKS5 取主机内网地址 + 平台端口；固定目标转发只能探测它自己的目标。 */
    defaultProbeTarget({ socks5, target, hostIp, hostOs }) {
      if (!socks5) return target || ''
      return hostIp && hostIp !== '-' ? hostIp + ':' + defaultProbePort(hostOs) : ''
    },
    probeDefault(row) {
      if (!row) return ''
      return this.defaultProbeTarget({
        socks5: !!(row.socks5 || row.mode === 'socks5'),
        target: row.target,
        hostIp: row.hostIp,
        hostOs: row.hostOs
      })
    },
    showConn(conn) {
      this.conn = conn
      this.probe = { loading: false, ok: false, message: '' }
      this.connVisible = true
      this.startConnPoll()
    },
    /** 行操作「连接方式」：经审计的取回接口拿到凭据后再展示。 */
    async openConn(row) {
      try {
        const res = await getProxyClientKey(row.worker, row.id)
        this.showConn({
          worker: row.worker,
          forwardId: res.forwardId || row.id,
          mode: row.socks5 ? 'socks5' : 'port',
          accessAddr: row.publicAddr,
          target: row.target,
          clientKey: res.clientKey,
          authUrl: res.authUrl,
          status: row.status,
          lastError: row.lastError,
          probeDefault: this.probeDefault(row)
        })
      } catch (e) {
        // 错误提示由请求层统一给出。
      }
    },
    onConnVisible(visible) {
      this.connVisible = visible
      if (visible) return
      // 关闭即清空：凭据不留在组件状态里
      this.stopConnPoll()
      this.conn = null
      this.probe = { loading: false, ok: false, message: '' }
    },
    startConnPoll() {
      this.stopConnPoll()
      this.connPolls = 0
      if (!this.conn || this.conn.status !== 'waiting') return
      this.connTimer = setInterval(() => this.pollConn(), CONN_POLL_MS)
    },
    stopConnPoll() {
      if (this.connTimer) {
        clearInterval(this.connTimer)
        this.connTimer = null
      }
    },
    async pollConn() {
      const conn = this.conn
      if (!conn || !this.connVisible || conn.status !== 'waiting' || this.connPolls >= CONN_POLL_MAX) {
        this.stopConnPoll()
        return
      }
      this.connPolls++
      try {
        const rows = await listProxyForwards(conn.worker)
        const row = (rows || []).find((r) => r.id === conn.forwardId)
        if (!row) {
          this.stopConnPoll()
          return
        }
        this.conn = { ...conn, status: row.status, lastError: row.lastError }
        const i = this.all.findIndex((r) => r.id === row.id && r.worker === row.worker)
        if (i >= 0) this.all.splice(i, 1, row)
        if (row.status !== 'waiting') this.stopConnPoll()
      } catch (e) {
        // 静默：下一轮再试
      }
    },
    async runProbe(target) {
      if (!this.conn) return
      // 固定目标转发只能探测它自己的目标
      const want = this.conn.mode === 'port' ? this.conn.target : target
      this.probe = { loading: true, ok: false, message: '' }
      try {
        const res = await probeProxyForward(this.conn.worker, this.conn.forwardId, want)
        this.probe = { loading: false, ok: true, message: `可达：${res.target}（${res.rttMs} ms）` }
      } catch (e) {
        this.probe = { loading: false, ok: false, message: probeErrorText(e) }
      }
    },
    /** 行操作「测试连通」：SOCKS5 填目标后探测；固定目标转发直接探测它自己的目标。 */
    async quickProbe(row) {
      const fixed = !(row.socks5 || row.mode === 'socks5')
      let target = this.probeDefault(row)
      if (!fixed) {
        try {
          const { value } = await this.$prompt('经这条代理探测哪个目标？', '测试连通', {
            confirmButtonText: '测试',
            cancelButtonText: '取消',
            inputValue: target,
            inputPlaceholder: '如 10.1.2.3:445',
            inputPattern: /^.+:\d{1,5}$/,
            inputErrorMessage: '请填写 host:port'
          })
          target = String(value || '').trim()
        } catch (e) {
          return
        }
      }
      if (!target) {
        this.$message({ message: '该转发没有可探测的目标地址', type: 'warning' })
        return
      }
      try {
        const res = await probeProxyForward(row.worker, row.id, target)
        this.$message({ message: `可达：${res.target}（${res.rttMs} ms）`, type: 'success' })
      } catch (e) {
        this.$message({ message: probeErrorText(e), type: 'error' })
      }
    },

    // ---------- 诊断 ----------
    async openDiagnose(row) {
      this.diagRow = row
      this.diagResult = null
      this.diagVisible = true
      this.diagLoading = true
      const [hostRes, logRes] = await Promise.allSettled([
        row.hostId ? getHost(row.hostId, row.listenerWorker) : Promise.resolve(null),
        row.hostId ? getTaskLog(row.hostId, true) : Promise.resolve([])
      ])
      const worker = this.$store.getters.workerByName(row.worker)
      this.diagResult = diagnoseForward({
        forward: row,
        host: hostRes.status === 'fulfilled' ? hostRes.value : null,
        taskLog: logRes.status === 'fulfilled' ? logRes.value : null,
        workerOnline: !!(worker && worker.online)
      })
      this.diagLoading = false
    },
    onDiagAction(key) {
      const row = this.diagRow
      if (!row) return
      if (key === 'redispatch') this.redispatch(row)
      else if (key === 'remove') this.removeForward(row)
      else if (key === 'test') this.quickProbe(row)
      else if (key === 'tasklog') this.goHost(row)
    },

    // ---------- 主机详情入口 ----------
    openFromQuery() {
      const query = (this.$route && this.$route.query) || {}
      if (query.create !== '1') return
      const hostId = String(query.host || '')
      if (this.$router && typeof this.$router.replace === 'function') {
        this.$router.replace({ path: '/proxy' })
      }
      this.openCreate({ hostId })
    },
    relativeTime
  }
}
</script>

<style scoped>
.proxy-tabs {
  flex: 1 1 auto;
  min-height: 0;
}
.proxy-tabs :deep(.el-tabs__header) {
  margin-bottom: 14px;
}
/* 列表页签：筛选条固定，列表面板吸收剩余高度 */
.proxy-tabs :deep(.proxy-pane) {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.proxy-tabs :deep(.proxy-pane > .panel:first-child) {
  flex: none;
}
/* 编排页签：面板自身铺满 */
.proxy-tabs :deep(.top-pane) {
  height: 100%;
  min-height: 0;
  gap: 0;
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
.lb-label {
  font-size: 12.5px;
  color: var(--c2-text-3);
  white-space: nowrap;
}
/* 搜索项保底宽度：宽屏下不被右侧统计挤压 */
.lb-item.flex-1 {
  flex: 1 1 240px;
  min-width: 240px;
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
.s-item.socks5 b {
  color: var(--c2-info);
}
.s-item.bind-warn b {
  color: var(--c2-warn);
}
.s-item.off b {
  color: var(--c2-text-3);
}
.cell-main {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  line-height: 1.4;
}
.cell-sub {
  font-size: 11.5px;
  line-height: 1.4;
  color: var(--c2-text-3);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.cell-sub-row {
  display: flex;
  align-items: center;
  gap: 8px;
}
.cell-sub-row > .ellipsis {
  flex: 1 1 auto;
  min-width: 0;
}
.addr-text {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
}
.diag-link {
  margin-left: 4px;
}
.info-btn {
  flex: none;
  font-size: 11.5px;
}
.host-link {
  font-size: 12.5px;
}
.relay-flag {
  margin-left: 6px;
  color: var(--c2-info);
}
.remark-tap {
  cursor: pointer;
}
.detail-pop > div {
  display: flex;
  gap: 10px;
  padding: 3px 0;
  font-size: 12px;
  line-height: 1.5;
}
.detail-pop span {
  flex: none;
  width: 96px;
  color: var(--c2-text-3);
}
.detail-pop b {
  min-width: 0;
  word-break: break-all;
  font-weight: 400;
}
.empty-box {
  padding: 28px 12px;
  text-align: center;
}
.empty-title {
  font-size: 14px;
  color: var(--c2-text);
}
.empty-sub {
  margin: 6px 0 12px;
  font-size: 12.5px;
  color: var(--c2-text-3);
}
.pager {
  display: flex;
  justify-content: flex-end;
  padding: 12px 16px;
  border-top: 1px solid var(--c2-border);
}
.scenario-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
  width: 100%;
}
.scenario-card {
  padding: 8px 10px;
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius-sm);
  background: var(--c2-panel-2);
  cursor: pointer;
  transition: border-color 0.15s, background 0.15s;
}
.scenario-card:hover {
  border-color: var(--c2-border-strong);
}
.scenario-card.active {
  border-color: var(--c2-primary);
  background: var(--c2-primary-a);
}
.sc-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--c2-text);
}
.sc-desc {
  margin-top: 2px;
  font-size: 11.5px;
  line-height: 1.45;
  color: var(--c2-text-3);
}
.form-tip {
  width: 100%;
  margin-top: 4px;
  font-size: 11.5px;
  line-height: 1.5;
  color: var(--c2-text-3);
}
.form-error {
  width: 100%;
  margin-top: 4px;
  font-size: 12px;
  color: var(--c2-danger);
}
.form-ok {
  width: 100%;
  margin-top: 4px;
  font-size: 12px;
  color: var(--c2-primary);
}
.port-row {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.port-range {
  font-size: 11.5px;
}
.diag-row {
  display: flex;
  gap: 10px;
  padding: 4px 0;
  font-size: 12.5px;
}
.diag-row span {
  flex: none;
  width: 72px;
  color: var(--c2-text-3);
}
.diag-row b {
  min-width: 0;
  font-weight: 400;
  word-break: break-all;
}
.diag-check {
  display: flex;
  align-items: baseline;
  gap: 8px;
  padding: 5px 0;
  border-bottom: 1px dashed var(--c2-border);
  font-size: 12px;
}
.dc-dot {
  flex: none;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--c2-text-4);
}
.dc-dot.ok {
  background: var(--c2-primary);
}
.dc-dot.bad {
  background: var(--c2-danger);
}
.dc-label {
  flex: none;
  color: var(--c2-text-2);
}
.dc-detail {
  min-width: 0;
  color: var(--c2-text-3);
  word-break: break-all;
}
.diag-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 14px;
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
  .lb-item .el-select {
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
  .scenario-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
