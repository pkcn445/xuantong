import { createStore } from 'vuex'
import { listWorkers } from '@/api/workers'
import { login as apiLogin, getInfo as apiGetInfo, logout as apiLogout, getVersion as apiGetVersion } from '@/api/auth'
import { getToken, setToken, removeToken } from '@/utils/auth'

// 首屏就按真实视口初始化断点：若等 Layout mounted 再写入，
// 页面组件会先用桌面态渲染 el-table 的条件列，之后切换断点会导致列头与单元格错位。
const initialWidth = typeof window !== 'undefined' ? window.innerWidth : 1280

export default createStore({
  state: {
    collapsed: false,
    // 视口断点：mobile < 992px（侧栏改为抽屉），tablet < 1280px（表格收起次要列）
    mobile: initialWidth < 992,
    tablet: initialWidth < 1280,
    sidebarOpen: false,
    token: getToken(),
    // 发布版本由 /version 公开接口刷新；初始值兜底，保证登录页/侧栏在接口失败时仍显示。
    version: '1.0.0',
    rpcProtocolVersion: '1.0.0',
    contractVersion: 'xt-worker-contract/v1',
    user: { name: '', role: '', roles: [], permissions: [] },
    workers: [],
    workersLoaded: false,
    workersLoadedAt: 0
  },
  getters: {
    // http_bind_worker：监听器节点，承载受控主机并具备后门编译能力。
    listeners: (s) => s.workers.filter((w) => w.kind === 'listener'),
    // fileworker：对象存储与文件中转
    fileNodes: (s) => s.workers.filter((w) => w.kind === 'file'),
    // pty_worker：终端节点，承载超级终端会话中继
    terminalNodes: (s) => s.workers.filter((w) => w.kind === 'pty'),
    // nc_worker：NC 节点（裸 TCP 反弹），独立类别，不并入监听器节点。
    ncNodes: (s) => s.workers.filter((w) => w.kind === 'nc'),
    // proxy_worker：端口转发代理节点（独立能力类别）
    proxyNodes: (s) => s.workers.filter((w) => w.kind === 'proxy'),
    onlineWorkers: (s) => s.workers.filter((w) => w.online),
    workerById: (s) => (id) => s.workers.find((w) => w.id === id || w.key === id),
    workerByName: (s) => (name) => s.workers.find((w) => w.name === name),
    /**
     * 权限点判定：hasPerm('host:op')。
     *
     * 权限点清单来自 /user/info（后端按操作员当前角色实时解析），
     * admin 的通配 "*" 已由后端展开成完整目录，前端直接查表即可。
     */
    hasPerm: (s) => (key) => {
      if (!key) return true
      const list = s.user.permissions || []
      return list.indexOf(key) >= 0
    },
    /** 持有任一给定权限点即放行（用于「查看或操作都算可见」这类判定）。 */
    hasAnyPerm: (s) => (keys) => {
      const list = s.user.permissions || []
      return (keys || []).some((k) => list.indexOf(k) >= 0)
    }
  },
  mutations: {
    SET_COLLAPSED: (s, v) => (s.collapsed = v),
    SET_VIEWPORT: (s, v) => {
      s.mobile = !!v.mobile
      s.tablet = !!v.tablet
      // 回到桌面宽度时收起抽屉，避免残留遮罩
      if (!s.mobile) s.sidebarOpen = false
    },
    SET_SIDEBAR_OPEN: (s, v) => (s.sidebarOpen = v),
    TOGGLE_SIDEBAR: (s) => (s.sidebarOpen = !s.sidebarOpen),
    SET_WORKERS: (s, list) => {
      s.workers = list
      s.workersLoaded = true
      s.workersLoadedAt = Date.now()
    },
    RESET_WORKERS: (s) => {
      s.workers = []
      s.workersLoaded = false
      s.workersLoadedAt = 0
    },
    SET_TOKEN: (s, token) => (s.token = token),
    SET_VERSION: (s, payload) => {
      if (payload.version) s.version = payload.version
      if (payload.rpcProtocolVersion) s.rpcProtocolVersion = payload.rpcProtocolVersion
      if (payload.contractVersion) s.contractVersion = payload.contractVersion
    },
    SET_USER: (s, user) => (s.user = user)
  },
  actions: {
    toggleCollapse({ commit, state }) {
      commit('SET_COLLAPSED', !state.collapsed)
    },
    async loadWorkers({ commit }, options) {
      const list = await listWorkers(undefined, options && options.silent)
      commit('SET_WORKERS', list)
      return list
    },
    async ensureWorkers({ state, dispatch }) {
      // 节点在线状态会变化：缓存超过 30 秒就重新拉取，避免各页下拉框
      // 长期使用过期的 online 状态（离线节点被禁用、在线节点选不到）。
      const ttl = 30 * 1000
      if (state.workersLoaded && Date.now() - state.workersLoadedAt < ttl) {
        return state.workers
      }
      await dispatch('loadWorkers')
      return state.workers
    },
    async login({ commit }, payload) {
      const data = await apiLogin({
        username: payload.username,
        password: payload.password,
        ip: '',
        // 图片验证码：服务端只在连续口令失败达阈值后才要求，未触发时空串。
        captcha_id: payload.captcha_id || '',
        captcha_code: payload.captcha_code || ''
      })
      if (!data.token) throw new Error('登录响应缺少令牌')
      setToken(data.token)
      commit('SET_TOKEN', data.token)
      return data
    },
    async loadVersion({ commit }) {
      const data = await apiGetVersion()
      commit('SET_VERSION', {
        version: data.version || '',
        rpcProtocolVersion: data.rpc_protocol_version || '',
        contractVersion: data.contract_version || ''
      })
      return data
    },
    async getInfo({ commit }) {
      const data = await apiGetInfo()
      const roles = data.roles || []
      commit('SET_USER', {
        name: data.name || '',
        role: roles[0] || '',
        roles,
        permissions: data.permissions || []
      })
      return data
    },
    async logout({ commit }) {
      try {
        await apiLogout()
      } catch (e) {
        /* 令牌可能已失效，仍然清理本地会话 */
      }
      removeToken()
      commit('SET_TOKEN', '')
      commit('SET_USER', { name: '', role: '', roles: [], permissions: [] })
      commit('RESET_WORKERS')
    },
    resetToken({ commit }) {
      removeToken()
      commit('SET_TOKEN', '')
      commit('SET_USER', { name: '', role: '', roles: [], permissions: [] })
      commit('RESET_WORKERS')
    }
  }
})
