import { ElMessage } from 'element-plus'
import { getToken } from '@/utils/auth'

/**
 * 控制台路由守卫。
 *
 * 抽成工厂函数便于单测：测试注入假 store / 假令牌即可覆盖
 * 「未登录跳转」「登录后拉身份」「权限点不足回仪表盘」三条分支。
 *
 * @param {{store: object, token?: () => string, warn?: (msg: string) => void}} options
 * @returns {(to: object, from: object, next: Function) => Promise<void>}
 */
export function createAuthGuard({ store, token = getToken, warn } = {}) {
  const warnFn = warn || ((msg) => ElMessage.warning(msg))

  return async function authGuard(to, from, next) {
    const current = token()
    if (to.path === '/login') {
      if (current) {
        next('/dashboard')
      } else {
        next()
      }
      return
    }
    if (!current) {
      next({ path: '/login', query: { redirect: to.fullPath } })
      return
    }
    if (!store.state.user.name) {
      try {
        await store.dispatch('getInfo')
      } catch (e) {
        store.dispatch('resetToken')
        next({ path: '/login' })
        return
      }
    }
    // 路由级权限：meta.perm 声明该页面所需的权限点。权限不足时提示并跳回
    // 仪表盘——权限变更即时生效，用户刷新后就会看到新的可达范围。
    const need = to.meta && to.meta.perm
    if (need && !store.getters.hasPerm(need)) {
      warnFn('没有访问该页面的权限')
      next('/dashboard')
      return
    }
    next()
  }
}
