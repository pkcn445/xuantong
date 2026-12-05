import axios from 'axios'
import { ElMessage } from 'element-plus'
import { getToken, removeToken } from '@/utils/auth'

/* ============================================================
 * master 控制台 API 请求层
 * - 成功业务码为 200（不是原型的 0）
 * - 令牌放在 Authorization 头，原样携带、不加前缀
 * - 业务码 401 清本地会话并回登录页
 * - 业务码 403 是权限不足：只提示，不清会话、不跳登录页
 * - 返回完整 { code, message, data }，由各 API 模块决定取 data 还是 message
 * - 请求配置传 { silent: true } 时不弹错误提示（后台轮询用），
 *   但 401 仍会清理会话并跳登录页
 * - 业务失败时抛出的 Error 挂上完整响应（payload）与业务码（businessCode）：
 *   登录页要靠 payload.data.captcha_required 判断是否需要展示图片验证码
 * ============================================================ */
const service = axios.create({
  baseURL: import.meta.env.VITE_API_BASE || '/api/v1',
  timeout: 30000
})

let redirecting = false

function notify(config, message) {
  if (config && config.silent) return
  ElMessage.error(message || '请求失败')
}

/**
 * businessError 把业务失败响应包成 Error。
 *
 * 既有调用方只依赖 message 与 reject 本身；登录页额外读取 payload 里的
 * captcha_required，避免把「失败响应的数据部分」在请求层丢掉。
 */
function businessError(payload) {
  const err = new Error((payload && payload.message) || '请求失败')
  err.payload = payload
  err.businessCode = (payload && payload.code) || 0
  return err
}

function toLogin() {
  if (redirecting) return
  redirecting = true
  removeToken()
  ElMessage.error('会话已失效，请重新登录')
  if (window.location.hash.indexOf('/login') === -1) {
    window.location.hash = '#/login'
  }
  setTimeout(() => {
    redirecting = false
  }, 1200)
}

service.interceptors.request.use(
  (config) => {
    const token = getToken()
    if (token) config.headers.Authorization = token
    return config
  },
  (error) => Promise.reject(error)
)

service.interceptors.response.use(
  (response) => {
    const payload = response.data
    if (payload && typeof payload.code === 'number' && payload.code !== 200) {
      if (payload.code === 401) {
        toLogin()
        return Promise.reject(businessError(payload))
      }
      if (payload.code === 403) {
        // 权限不足：保留登录态，只提示——账号的权限可能在别处被改过，
        // 登录态本身没坏，不该把人踢回登录页。
        notify(response.config, payload.message || '权限不足')
        return Promise.reject(businessError(payload))
      }
      notify(response.config, payload.message || '请求失败')
      return Promise.reject(businessError(payload))
    }
    return payload
  },
  (error) => {
    const msg =
      (error.response && error.response.data && error.response.data.message) ||
      error.message ||
      '网络异常'
    notify(error.config, msg)
    return Promise.reject(error)
  }
)

export default service
