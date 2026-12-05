import { createRouter, createWebHashHistory } from 'vue-router'
import Layout from '@/layout/index.vue'
import store from '@/store'
import { createAuthGuard } from './guard'

const routes = [
  {
    path: '/login',
    name: 'Login',
    component: () => import('@/views/login/index.vue'),
    meta: { title: '登录', hidden: true }
  },
  {
    path: '/',
    component: Layout,
    redirect: '/dashboard',
    children: [
      {
        path: 'dashboard',
        name: 'Dashboard',
        component: () => import('@/views/dashboard/index.vue'),
        meta: { title: '仪表盘', icon: 'el-icon-data-line', perm: 'dashboard:view' }
      },
      {
        path: 'worker',
        name: 'Worker',
        component: () => import('@/views/worker/index.vue'),
        meta: { title: '节点管理', icon: 'el-icon-cpu', perm: 'worker:view' }
      },
      {
        path: 'host',
        name: 'Host',
        component: () => import('@/views/host/index.vue'),
        meta: { title: '主机管理', icon: 'el-icon-s-platform', perm: 'host:view' }
      },
      {
        path: 'host/:id',
        name: 'HostDetail',
        component: () => import('@/views/host/detail.vue'),
        meta: { title: '主机详情', activeMenu: '/host', hidden: true, perm: 'host:view' }
      },
      {
        path: 'proxy',
        name: 'Proxy',
        component: () => import('@/views/proxy/index.vue'),
        meta: { title: '代理管理', icon: 'el-icon-share', perm: 'proxy:view' }
      },
      {
        path: 'implant',
        name: 'Implant',
        component: () => import('@/views/implant/index.vue'),
        meta: { title: '后门生成器', icon: 'el-icon-magic-stick', perm: 'implant:view' }
      },
      {
        path: 'file',
        name: 'File',
        component: () => import('@/views/file/index.vue'),
        meta: { title: '文件管理', icon: 'el-icon-folder-opened', perm: 'file:view' }
      },
      {
        path: 'log',
        name: 'ExecutionLog',
        component: () => import('@/views/log/index.vue'),
        meta: { title: '执行日志', icon: 'el-icon-tickets', perm: 'log:view' }
      },
      {
        path: 'mcp',
        name: 'McpManage',
        component: () => import('@/views/mcp/index.vue'),
        meta: { title: 'MCP 服务管理', icon: 'el-icon-connection', perm: 'mcp:view' }
      },
      {
        path: 'user',
        name: 'UserManage',
        component: () => import('@/views/user/index.vue'),
        meta: { title: '用户管理', icon: 'el-icon-user', perm: 'user:manage' }
      },
      {
        path: 'role',
        name: 'RoleManage',
        component: () => import('@/views/role/index.vue'),
        meta: { title: '角色管理', icon: 'el-icon-s-check', perm: 'role:manage' }
      }
    ]
  },
  { path: '/:pathMatch(.*)*', redirect: '/dashboard' }
]

const router = createRouter({
  history: createWebHashHistory(),
  routes,
  scrollBehavior: () => ({ top: 0 })
})

// 重新发版后，浏览器可能仍拿着旧 index.html/入口包，此时点击未访问过的菜单
// 会去加载已被新构建删除的旧 chunk，动态 import 报
// “Failed to fetch dynamically imported module”。这里整页刷新一次拿新入口；
// 短时间内再次失败则不再刷新，避免构建/网络异常时陷入刷新死循环。
const CHUNK_RELOAD_KEY = 'xt_chunk_reload_at'
const CHUNK_RELOAD_COOLDOWN = 10000

function isChunkLoadError(err) {
  const msg = String((err && (err.message || err)) || '')
  return /Failed to fetch dynamically imported module|error loading dynamically imported module|Importing a module script failed|Unable to preload CSS/i.test(msg)
}

router.onError((err) => {
  if (!isChunkLoadError(err)) return
  let last = 0
  try {
    last = Number(sessionStorage.getItem(CHUNK_RELOAD_KEY) || 0)
    if (Date.now() - last < CHUNK_RELOAD_COOLDOWN) {
      console.error('[router] 前端资源加载失败，已自动刷新过，不再重试：', err)
      return
    }
    sessionStorage.setItem(CHUNK_RELOAD_KEY, String(Date.now()))
  } catch (e) {
    // 隐私模式下 sessionStorage 不可用；宁可刷新一次也不要卡死。
  }
  window.location.reload()
})

router.beforeEach(createAuthGuard({ store }))

export default router
