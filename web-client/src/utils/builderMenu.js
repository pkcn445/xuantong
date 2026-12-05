// 监听器节点自描述的生成参数菜单：归一化、默认值与请求体组装。
// master 的 proto JSON 会省略 false/空字段，这里统一补默认值，页面无需到处判空。

export const BUILDER_SECTION_TITLES = {
  targetOs: '目标系统',
  targetArch: '系统架构',
  compileOptions: '编译选项',
  payloadGeneration: '载荷生成',
  specialParams: '特殊参数'
}

function normalizeOption(raw) {
  const opt = raw || {}
  return {
    value: opt.value || '',
    label: opt.label || opt.value || '',
    help: opt.help || '',
    enabled: opt.enabled === true,
    disabledReason: opt.disabled_reason || '',
    defaultSelected: opt.default_selected === true,
    adminOnly: opt.admin_only === true,
    // exclusiveGroup 是互斥单选组标识：同组选项至多选一项，为空表示普通复选项。
    exclusiveGroup: opt.exclusive_group || ''
  }
}

function normalizeSection(raw) {
  const section = raw || {}
  return {
    help: section.help || '',
    enabled: section.enabled === true,
    disabledReason: section.disabled_reason || '',
    placeholder: section.placeholder || '',
    maxLength: Number(section.max_length) || 0,
    options: Array.isArray(section.options) ? section.options.map(normalizeOption) : []
  }
}

export function normalizeBuilderMenu(data) {
  const payload = data || {}
  const menu = payload.menu || {}
  return {
    worker: payload.worker || '',
    legacyWorker: payload.legacy_worker === true,
    message: payload.message || '',
    menuVersion: menu.menu_version || '',
    os: menu.os || '',
    arch: menu.arch || '',
    available: menu.available === true,
    targetOs: normalizeSection(menu.target_os),
    targetArch: normalizeSection(menu.target_arch),
    compileOptions: normalizeSection(menu.compile_options),
    payloadGeneration: normalizeSection(menu.payload_generation),
    specialParams: normalizeSection(menu.special_params)
  }
}

export function defaultOS(menu) {
  const options = (menu && menu.targetOs && menu.targetOs.options) || []
  const picked = options.find((o) => o.enabled && o.defaultSelected) || options.find((o) => o.enabled)
  return picked ? picked.value : (menu && menu.os) || ''
}

export function defaultArch(menu) {
  const options = (menu && menu.targetArch && menu.targetArch.options) || []
  const picked = options.find((o) => o.enabled && o.defaultSelected) || options.find((o) => o.enabled)
  return picked ? picked.value : (menu && menu.arch) || ''
}

/**
 * 菜单刷新后保留仍可用的勾选；否则回落到菜单默认勾选。
 *
 * 互斥单选组内至多保留一项：上一轮同组选了两项时（手改请求体等）只留第一个。
 */
export function pickCompileOptions(menu, previous) {
  const options = (menu && menu.compileOptions && menu.compileOptions.options) || []
  const enabled = new Set(options.filter((o) => o.enabled).map((o) => o.value))
  const kept = []
  const pickedGroups = new Set()
  Array.from(new Set(previous || [])).forEach((value) => {
    if (!enabled.has(value)) return
    const opt = options.find((o) => o.value === value)
    const group = opt && opt.exclusiveGroup
    if (group) {
      if (pickedGroups.has(group)) return
      pickedGroups.add(group)
    }
    kept.push(value)
  })
  if (kept.length) return kept
  const defaults = []
  const defaultGroups = new Set()
  options.filter((o) => o.enabled && o.defaultSelected).forEach((o) => {
    const group = o.exclusiveGroup
    if (group) {
      if (defaultGroups.has(group)) return
      defaultGroups.add(group)
    }
    defaults.push(o.value)
  })
  return defaults
}

export function buildGenerateBody(form) {
  return {
    payload: form.payload,
    os: form.os,
    arch: form.arch,
    compile_options: Array.isArray(form.compileOptions) ? form.compileOptions : [],
    special_params: form.specialParams || ''
  }
}

/**
 * 载荷类型是否可选：菜单声明可用，且敏感载荷需要危险操作档。
 *
 * 口径与后端一致：admin_only 由菜单按权限下发，前端只做同样的灰化与拦截。
 */
export function payloadUsable(opt, canDanger) {
  return !!opt && opt.enabled && (!opt.adminOnly || !!canDanger)
}

/**
 * 菜单刷新后的载荷选择：保留仍可用的选择，否则回落到默认项 / 首个可用项。
 *
 * 切换目标系统或编译选项会重新拉取菜单（可用载荷随之变化），
 * 这里保证界面上始终有一个合法选择，或明确为空。
 */
export function pickPayloadOption(menu, previous, canDanger) {
  const options = (menu && menu.payloadGeneration && menu.payloadGeneration.options) || []
  const current = options.find((opt) => opt.value === previous)
  if (payloadUsable(current, canDanger)) return current
  return (
    options.find((opt) => opt.defaultSelected && payloadUsable(opt, canDanger)) ||
    options.find((opt) => payloadUsable(opt, canDanger)) ||
    null
  )
}

/** 返回固定顺序的五段帮助视图，供帮助面板渲染。 */
export function helpSections(menu) {
  if (!menu) return []
  return [
    { key: 'targetOs', title: BUILDER_SECTION_TITLES.targetOs, ...menu.targetOs },
    { key: 'targetArch', title: BUILDER_SECTION_TITLES.targetArch, ...menu.targetArch },
    { key: 'compileOptions', title: BUILDER_SECTION_TITLES.compileOptions, ...menu.compileOptions },
    { key: 'payloadGeneration', title: BUILDER_SECTION_TITLES.payloadGeneration, ...menu.payloadGeneration },
    { key: 'specialParams', title: BUILDER_SECTION_TITLES.specialParams, ...menu.specialParams }
  ]
}

/** 段内不可用选项的原因摘要。 */
export function sectionDisabledReasons(section) {
  if (!section || !Array.isArray(section.options)) return []
  return section.options
    .filter((opt) => !opt.enabled && opt.disabledReason)
    .map((opt) => opt.label + '：' + opt.disabledReason)
}
