import { describe, it, expect } from 'vitest'
import {
  PLUGIN_CATEGORIES,
  PLUGIN_CATEGORY_IDS,
  canonicalPluginCategory,
  normalizePluginCategory,
  resolvePluginCategories,
  pluginCategoryMeta,
  pluginCategoryLabel,
  countPluginsByCategory,
  filterPluginsByCategory,
  groupPluginsByCategory
} from '../pluginCategory'

describe('pluginCategory', () => {
  it('分类目录固定六项且顺序与 SDK 一致', () => {
    expect(PLUGIN_CATEGORY_IDS).toEqual([
      'privilege_escalation',
      'lateral_movement',
      'credential_access',
      'persistence',
      'proxy',
      'other'
    ])
    expect(PLUGIN_CATEGORIES).toHaveLength(6)
    expect(PLUGIN_CATEGORIES[0]).toMatchObject({ label: '权限提升', en: 'Privilege Escalation' })
    expect(PLUGIN_CATEGORIES[5]).toMatchObject({ label: '其他' })
  })

  it('别名归一化与 SDK 口径一致', () => {
    expect(canonicalPluginCategory('PrivEsc')).toBe('privilege_escalation')
    expect(canonicalPluginCategory('privilege-escalation')).toBe('privilege_escalation')
    expect(canonicalPluginCategory('权限提升')).toBe('privilege_escalation')
    expect(canonicalPluginCategory('凭据获取')).toBe('credential_access')
    expect(canonicalPluginCategory('LATERAL_MOVEMENT')).toBe('lateral_movement')
    expect(canonicalPluginCategory('pivot')).toBe('proxy')
    expect(canonicalPluginCategory('misc')).toBe('other')
  })

  it('未知分类兜底 other', () => {
    expect(canonicalPluginCategory('mystery')).toBe('')
    expect(normalizePluginCategory('mystery')).toBe('other')
    expect(normalizePluginCategory('')).toBe('other')
    expect(normalizePluginCategory(undefined)).toBe('other')
  })

  it('后端目录覆盖中文名与说明，保留前端颜色与图标', () => {
    const catalog = resolvePluginCategories([
      { id: 'credential_access', label: '凭据窃取', description: '自定义说明' }
    ])
    expect(catalog).toHaveLength(6)
    const cred = catalog.find((c) => c.id === 'credential_access')
    expect(cred.label).toBe('凭据窃取')
    expect(cred.description).toBe('自定义说明')
    expect(cred.color).toBeTruthy()
    expect(cred.icon).toBe('Key')
    // 顺序仍是 SDK 顺序，不受后端返回顺序影响。
    expect(catalog.map((c) => c.id)).toEqual(PLUGIN_CATEGORY_IDS)
  })

  it('空/损坏目录回落到内置目录', () => {
    expect(resolvePluginCategories(null).map((c) => c.label)).toEqual(
      PLUGIN_CATEGORIES.map((c) => c.label)
    )
    expect(resolvePluginCategories([{ id: 'bogus', label: 'x' }])).toHaveLength(6)
  })

  it('取分类元数据与中文名', () => {
    expect(pluginCategoryMeta('cred').label).toBe('凭据获取')
    expect(pluginCategoryLabel('mystery')).toBe('其他')
  })

  it('按分类计数、过滤与分组', () => {
    const plugins = [
      { id: 'a', category: 'credential_access' },
      { id: 'b', category: '凭据获取' },
      { id: 'c', category: 'proxy' },
      { id: 'd' }
    ]
    expect(countPluginsByCategory(plugins)).toMatchObject({
      credential_access: 2,
      proxy: 1,
      other: 1,
      persistence: 0
    })
    expect(filterPluginsByCategory(plugins, 'credential_access').map((p) => p.id)).toEqual(['a', 'b'])
    expect(filterPluginsByCategory(plugins, 'all')).toHaveLength(4)
    const groups = groupPluginsByCategory(plugins)
    expect(groups.map((g) => g.id)).toEqual(['credential_access', 'proxy', 'other'])
    expect(groups[0].plugins).toHaveLength(2)
  })
})
