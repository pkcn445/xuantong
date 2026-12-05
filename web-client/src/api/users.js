import request from './request'

/**
 * 用户管理接口（/api/v1/user/*）。
 *
 * 全部接口要求「用户管理」权限点（user:manage）。
 * 新建与重置口令时，初始口令在响应里一次性返回——只回显这一次，
 * 之后再查就拿不到了。
 */

/** 列出全部用户。 */
export async function listUsers() {
  const res = await request.post('/user/list')
  return res.data || []
}

/** 角色下拉清单（名称 + 描述 + 是否内置），供新建/改角色使用。 */
export async function listUserRoles() {
  const res = await request.post('/user/roles')
  return res.data || []
}

/** 新建用户。password 留空时由后端随机生成并在响应里回显。 */
export async function addUser(data) {
  const res = await request.post('/user/add', {
    username: data.username,
    role: data.role,
    password: data.password || ''
  })
  return res.data || {}
}

/** 修改用户名。 */
export function modUsername(username, newname) {
  return request.post('/user/modusername', { username, newname })
}

/** 重置他人口令：password 留空时随机生成并在响应里回显。 */
export async function resetUserPwd(id, password) {
  const res = await request.post('/user/reset', { id, password: password || '' })
  return res.data || {}
}

/** 修改用户角色（改完立即按新权限生效，被改用户无需重新登录）。 */
export function modUserRole(username, newrole) {
  return request.post('/user/modrole', { username, newrole })
}

/** 删除用户。 */
export function delUser(id) {
  return request.post('/user/deluser', { id })
}
