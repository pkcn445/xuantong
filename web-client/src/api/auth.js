import request from './request'

export async function login(data) {
  const res = await request.post('/login', data)
  return res.data || {}
}

// getLoginCaptcha 领取一张登录图片验证码（公开接口，未登录可调）。
//
// 服务端只在同一用户名连续口令失败达到阈值后才强制校验验证码；登录页在
// 失败响应带 captcha_required 时调用本接口取图，平时不请求。
export async function getLoginCaptcha() {
  const res = await request.post('/login/captcha', undefined)
  return res.data || {}
}

export async function getInfo() {
  const res = await request.get('/user/info')
  return res.data || {}
}

// getVersion 读取平台发布版本（公开接口，登录页在未登录时也需要）。
export async function getVersion() {
  const res = await request.post('/version', undefined, { silent: true })
  return res.data || {}
}

export function logout() {
  return request.get('/user/logout')
}

// modPwd 修改当前账号口令：必须提供原口令，改密后旧会话立即失效。
export async function modPwd(data) {
  const res = await request.post('/user/modpwd', data)
  return res.data || {}
}
