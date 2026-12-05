import * as fx from './index.js'

const ok = (data, extra = {}) => ({ code: 200, message: 'ok', data, ...extra })

// 1×1 透明 PNG：验证码图片只需是个可展示的 data URI，e2e 不校验真实像素。
const TINY_PNG =
  'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=='

const permCatalog = [
  { key: 'dashboard', name: '仪表盘', points: [{ key: 'dashboard:view', name: '查看仪表盘' }] },
  {
    key: 'host',
    name: '主机管理',
    points: [
      { key: 'host:view', name: '查看主机' },
      { key: 'host:op', name: '主机操作' },
      { key: 'host:danger', name: '主机危险操作' }
    ]
  },
  { key: 'user', name: '用户管理', points: [{ key: 'user:manage', name: '用户管理' }] }
]

const routes = {
  '/login': () => ok({ token: 'e2e-token' }),
  '/login/captcha': () => ok({ captcha_id: 'e2e-captcha', image: TINY_PNG, expires_in: 180 }),
  '/user/info': ({ user }) => ok(user),
  '/user/logout': () => ok({}),
  '/user/modpwd': () => ok({}),

  '/c2/worker/list': () => ok(fx.workers),
  '/c2/worker/add': ({ body }) => ok({ name: body.ip, kind: 'listener' }, { message: '节点添加成功' }),
  '/c2/worker/probe': () =>
    ok({ online: true, version: '1.6.0', spec: 'http/v1', detail: { system: { hostname: 'listener-01' } } }),
  '/c2/worker/remove': () => ok({}),

  '/c2/dashboard/overview': () => ok(fx.overview),
  '/c2/sysinfo': () => ok(fx.sysinfo),

  '/c2/gethostinfo': () =>
    ok(fx.hosts, { total: 2, all: 2, online: 1, offline: 1, page: 1, page_size: 10 }),
  '/c2/host/tree': () =>
    ok(fx.hostTree, {
      total: 2,
      all: 3,
      online: 2,
      offline: 1,
      direct: 2,
      lateral: 1,
      max_depth: 1,
      page: 1,
      page_size: 10,
      page_hosts: 3,
      truncated: false,
      degraded: false
    }),
  '/c2/gethostinfobyid': ({ body }) => {
    const all = [...fx.hostTree, ...(fx.hostTree[0].children || [])]
    const found = all.find((h) => h.id === (body && body.id))
    return ok([found || fx.hosts[0]])
  },
  '/c2/gettasklog': () => ok(fx.taskLogs),
  // getproc 的 format/process_json/process_at 是响应顶层字段（与 master 一致），
  // data 只保留旧格式串。
  '/c2/getproc': () => ({
    code: 200,
    message: 'ok',
    data: '',
    format: fx.processSnapshot.format,
    process_json: fx.processSnapshot.process_json,
    process_at: fx.processSnapshot.process_at
  }),
  '/c2/settime': () => ok({}),
  '/c2/setremark': () => ok({}),
  '/c2/hostexit': () => ok({}),
  '/c2/hostremove': () => ok({}),
  '/c2/cmd': () => ok({}),
  '/c2/cleartasklog': () => ok({}),
  '/c2/getfilelist': () => ok({ content: [[], ['readme.txt*120 B*rw-r--r--']], path: '/' }),
  '/c2/killproc': () => ok({}),
  '/c2/inject': () => ok({}),
  '/c2/clone': () => ok({}),
  '/c2/pty': () => ok({}),
  '/c2/topology/graph': () => ok(fx.topology),

  '/c2/nc/hosts': () => ok(fx.ncHosts),
  '/c2/nc/setremark': () => ok({}),
  '/c2/nc/close': () => ok({}),
  '/c2/nc/remove': () => ok({}),
  '/c2/nc/session': () => ok({}),

  '/c2/proxy/list': () => ok(fx.forwards),
  '/c2/proxy/create': () => ok({}),
  '/c2/proxy/close': () => ok({}),
  '/c2/proxy/remove': () => ok({}),
  '/c2/proxy/setremark': () => ok({}),
  '/c2/proxy/redispatch': () => ok({}),

  '/c2/syncfilelist': () => ok(fx.syncFiles),
  '/c2/getallplugin': () => ok(fx.plugins),
  '/c2/getalltrojan': () => ok(fx.trojans),
  '/c2/filelist': () => ok(fx.storedFiles),
  '/c2/curlkey/list': () => ok(fx.curlKeys),
  '/c2/curlkey/create': () => ok(fx.curlKeyCreated),
  '/c2/curlkey/revoke': () => ok({}),
  '/c2/filegrant': () => ok({ credential: 'grant-credential', api_addr: 'http://10.10.0.12:27002', object_key: 'key-1' }),
  '/c2/cred/list': () => ok(fx.credentials),
  '/c2/cred/get': () => ok(fx.credentialSecret),
  '/c2/syncfiledel': () => ok({}),
  '/c2/filedel': () => ok({}),
  '/c2/delplugin': () => ok({}),
  '/c2/deltrojan': () => ok({}),

  '/c2/builder/menu': () => ok(fx.builderMenu),
  '/c2/builder/generate': () => ok({ filename: 'win-x64.exe' }),

  '/user/optlog': () => ok(fx.optLogs),
  '/user/optlog/clear': () => ok({}),

  '/mcp/status': () => ok(fx.mcpStatus),
  '/mcp/stats': () => ok(fx.mcpStats),
  '/mcp/key/list': () => ok(fx.mcpKeys),
  '/mcp/key/add': () => ok({ id: 'key-2', key: '0123456789ABCDEF', remark: 'test', bound_username: 'admin' }),
  '/mcp/key/del': () => ok({}),
  '/mcp/approval/list': () => ok(fx.mcpApprovals),
  '/mcp/approval/decide': () => ok({}),
  '/mcp/setting': () => ok({}),
  '/mcp/danger/list': () => ok(fx.mcpDangerPatterns),
  '/mcp/danger/builtin': () => ok(fx.mcpBuiltinPatterns),
  '/mcp/danger/add': () => ok(fx.mcpDangerPatterns),
  '/mcp/danger/del': () => ok(fx.mcpDangerPatterns),
  '/mcp/danger/save': () => ok(fx.mcpDangerPatterns),

  '/user/list': () => ok(fx.users),
  '/user/roles': () => ok(fx.roles),
  '/role/list': () => ok(fx.roles),
  '/role/perms': () => ok(permCatalog),
  '/role/add': () => ok({}),
  '/role/modperms': () => ok({}),
  '/role/del': () => ok({})
}

/**
 * 安装控制台 API mock。
 *
 * @param {import('@playwright/test').Page} page
 * @param {{user?: object, overrides?: Record<string, Function>, unauthorized?: string[], forbidden?: string[]}} options
 * @returns {Promise<{requests: Array, user: object}>}
 */
export async function mockConsoleApi(page, options = {}) {
  const { user = fx.adminUser, overrides = {}, unauthorized = [], forbidden = [] } = options
  const requests = []

  await page.route('**/api/v1/**', async (route) => {
    const req = route.request()
    const url = new URL(req.url())
    const path = url.pathname.replace(/^\/api\/v1/, '')
    let body = null
    try {
      body = req.postDataJSON()
    } catch (e) {
      body = null
    }
    requests.push({ path, method: req.method(), body, url })

    if (unauthorized.includes(path)) {
      return route.fulfill({ json: { code: 401, message: '会话已失效' } })
    }
    if (forbidden.includes(path)) {
      return route.fulfill({ json: { code: 403, message: '权限不足' } })
    }
    const custom = overrides[path]
    if (custom) {
      const payload = await custom({ req, url, body, requests })
      return route.fulfill({ json: payload })
    }
    const handler = routes[path]
    if (!handler) return route.fulfill({ json: ok(null) })
    return route.fulfill({ json: handler({ req, url, body, user }) })
  })

  return { requests, user }
}

/** 预置登录态：localStorage 里有令牌，路由守卫只需拉取用户信息。 */
export async function seedToken(page, token = 'e2e-token') {
  await page.addInitScript((value) => {
    window.localStorage.setItem('xuantong_token', value)
  }, token)
}

export { fx }
