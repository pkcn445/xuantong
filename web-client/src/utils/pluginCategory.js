/**
 * 插件分类的展示口径。
 *
 * 规范 ID、顺序与中文名以插件 SDK（sdk/pluginsdk/category.go）为准；这里的常量是
 * 后端接口不可用时的兜底，以及颜色/图标这类纯前端展示属性。新增分类必须同时改
 * SDK 与本文件，且保持 ID 逐字一致。
 */

/** 分类兜底目录（顺序即控制台分类栏顺序）。 */
export const PLUGIN_CATEGORIES = [
  {
    id: 'privilege_escalation',
    label: '权限提升',
    en: 'Privilege Escalation',
    mitre: 'TA0004',
    description: '提升到更高权限（SYSTEM/root/域管），含 UAC 绕过、令牌窃取与本地提权。',
    color: '#f56c6c',
    icon: 'Top'
  },
  {
    id: 'lateral_movement',
    label: '横向移动',
    en: 'Lateral Movement',
    mitre: 'TA0008',
    description: '以当前主机为跳板进入其它主机，含 SMB/WinRM/SSH 投递、远程执行与横向链路。',
    color: '#a78bfa',
    icon: 'Connection'
  },
  {
    id: 'credential_access',
    label: '凭据获取',
    en: 'Credential Access',
    mitre: 'TA0006',
    description: '从内存、注册表、文件或登录会话中获取口令、哈希、票据与私钥。',
    color: '#f5a524',
    icon: 'Key'
  },
  {
    id: 'persistence',
    label: '权限维持',
    en: 'Persistence',
    mitre: 'TA0003',
    description: '在重启、重登录或更换会话后仍然保持访问，含服务、计划任务、启动项与后门驻留。',
    color: '#12d89a',
    icon: 'Lock'
  },
  {
    id: 'proxy',
    label: '代理',
    en: 'Proxy',
    mitre: 'TA0011',
    description: '建立内网隧道与流量代理，含 SOCKS、端口转发与协议封装。',
    color: '#38bdf8',
    icon: 'Share'
  },
  {
    id: 'other',
    label: '其他',
    en: 'Other',
    mitre: '',
    description: '侦察、信息收集、影响，以及无法归入上述分类的插件。',
    color: '#8b9bb4',
    icon: 'Grid'
  }
]

/** 分类 ID 列表（与 SDK 顺序一致）。 */
export const PLUGIN_CATEGORY_IDS = PLUGIN_CATEGORIES.map((c) => c.id)

/**
 * 别名表：与 SDK 的 NormalizeCategory 保持同一口径。
 * key 已归一为小写、空白分隔。
 */
const CATEGORY_ALIASES = {
  privesc: 'privilege_escalation',
  'privilege escalation': 'privilege_escalation',
  'privilege elevation': 'privilege_escalation',
  elevate: 'privilege_escalation',
  elevation: 'privilege_escalation',
  提权: 'privilege_escalation',
  权限提升: 'privilege_escalation',
  lateral: 'lateral_movement',
  'lateral movement': 'lateral_movement',
  move: 'lateral_movement',
  横向: 'lateral_movement',
  横向移动: 'lateral_movement',
  credential: 'credential_access',
  credentials: 'credential_access',
  cred: 'credential_access',
  'credential access': 'credential_access',
  凭据: 'credential_access',
  凭据获取: 'credential_access',
  凭据窃取: 'credential_access',
  persist: 'persistence',
  persistence: 'persistence',
  维持: 'persistence',
  权限维持: 'persistence',
  持久化: 'persistence',
  驻留: 'persistence',
  pivot: 'proxy',
  tunnel: 'proxy',
  tunneling: 'proxy',
  proxy: 'proxy',
  代理: 'proxy',
  隧道: 'proxy',
  内网代理: 'proxy',
  misc: 'other',
  miscellaneous: 'other',
  general: 'other',
  other: 'other',
  其他: 'other',
  其它: 'other'
}

/** 把声明值归一到规范 ID；无法识别时返回空串。 */
export function canonicalPluginCategory(raw) {
  const s = String(raw == null ? '' : raw).trim().toLowerCase()
  if (!s) return ''
  if (PLUGIN_CATEGORY_IDS.includes(s)) return s
  const key = s.replace(/[-_\s]+/g, ' ')
  return CATEGORY_ALIASES[key] || ''
}

/** 把任意声明值归一到规范 ID；无法识别时兜底 other（与平台一致）。 */
export function normalizePluginCategory(raw) {
  return canonicalPluginCategory(raw) || 'other'
}

/**
 * 合并后端返回的分类目录：以后端的中文名/说明为准，颜色与图标取前端兜底。
 * 后端不可用、返回空或损坏时原样返回内置目录。
 */
export function resolvePluginCategories(remote) {
  const byId = new Map()
  if (Array.isArray(remote)) {
    remote.forEach((item) => {
      const id = canonicalPluginCategory(item && item.id)
      if (id && !byId.has(id)) byId.set(id, item)
    })
  }
  return PLUGIN_CATEGORIES.map((base) => {
    const got = byId.get(base.id) || {}
    return {
      ...base,
      label: got.label || base.label,
      en: got.en || base.en,
      mitre: got.mitre || base.mitre,
      description: got.description || base.description
    }
  })
}

/** 取分类元数据；未知值按 other。 */
export function pluginCategoryMeta(id, categories) {
  const canonical = normalizePluginCategory(id)
  const list = Array.isArray(categories) && categories.length ? categories : PLUGIN_CATEGORIES
  return list.find((c) => c.id === canonical) || PLUGIN_CATEGORIES[PLUGIN_CATEGORIES.length - 1]
}

/** 分类中文名（用于表格、筛选与选中摘要）。 */
export function pluginCategoryLabel(id, categories) {
  return pluginCategoryMeta(id, categories).label
}

/** 按分类统计插件数量；返回以规范 ID 为键的对象。 */
export function countPluginsByCategory(plugins) {
  const counts = {}
  PLUGIN_CATEGORY_IDS.forEach((id) => {
    counts[id] = 0
  })
  const list = Array.isArray(plugins) ? plugins : []
  list.forEach((p) => {
    counts[normalizePluginCategory(p && p.category)] += 1
  })
  return counts
}

/** 只保留指定分类的插件；category 为 all/空时返回全部。 */
export function filterPluginsByCategory(plugins, category) {
  const list = Array.isArray(plugins) ? plugins : []
  if (!category || category === 'all') return list
  const canonical = normalizePluginCategory(category)
  return list.filter((p) => normalizePluginCategory(p && p.category) === canonical)
}

/**
 * 按分类分组（保持目录顺序，默认省略空组）。
 * 返回 [{ id, label, color, icon, plugins }]。
 */
export function groupPluginsByCategory(plugins, categories, includeEmpty = false) {
  const list = Array.isArray(plugins) ? plugins : []
  const catalog = Array.isArray(categories) && categories.length ? categories : PLUGIN_CATEGORIES
  const groups = catalog.map((c) => ({
    ...c,
    plugins: list.filter((p) => normalizePluginCategory(p && p.category) === c.id)
  }))
  return includeEmpty ? groups : groups.filter((g) => g.plugins.length > 0)
}
