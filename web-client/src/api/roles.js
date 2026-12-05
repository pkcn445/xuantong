import request from './request'

/**
 * 角色管理接口（/api/v1/role/*）。
 *
 * 角色是权限的载体：一条角色记录 = 一组权限点。用户只挂角色，不直接挂权限点。
 * 内置角色（admin / operator / observer）不可修改与删除。
 */

/** 列出全部角色及其权限集。 */
export async function listRoles() {
  const res = await request.post('/role/list')
  return res.data || []
}

/** 权限点目录（按模块分组），供角色页渲染权限矩阵。 */
export async function getPermCatalog() {
  const res = await request.post('/role/perms')
  return res.data || []
}

/** 新建自定义角色。permissions 为权限点标识数组。 */
export function addRole(data) {
  return request.post('/role/add', {
    rolename: data.rolename,
    description: data.description || '',
    permissions: data.permissions || []
  })
}

/** 修改自定义角色的权限集与描述。 */
export function modRolePerms(data) {
  return request.post('/role/modperms', {
    rolename: data.rolename,
    description: data.description || '',
    permissions: data.permissions || []
  })
}

/** 删除自定义角色（内置角色与仍在使用的角色会被后端拒绝）。 */
export function delRole(rolename) {
  return request.post('/role/del', { rolename })
}
