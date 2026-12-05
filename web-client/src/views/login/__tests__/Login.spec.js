import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createStore } from 'vuex'

// mock 接口层：登录与验证码签发都由用例控制返回。
const loginApi = vi.fn()
const getLoginCaptchaApi = vi.fn()

vi.mock('@/api/auth', () => ({
  login: (...a) => loginApi(...a),
  getLoginCaptcha: (...a) => getLoginCaptchaApi(...a),
  getInfo: vi.fn(),
  logout: vi.fn(),
  getVersion: vi.fn(),
  modPwd: vi.fn()
}))

import Login from '../index.vue'

const routerReplace = vi.fn()

// businessRejection 构造请求层抛出的业务失败错误（与 api/request.js 的行为一致）。
function businessRejection(code, data, message = '请求失败') {
  return Object.assign(new Error(message), {
    payload: { code, message, data },
    businessCode: code
  })
}

// captchaPayload 构造签发接口的 data 字段。
function captchaPayload(id, image) {
  return { captcha_id: id, image, expires_in: 180 }
}

function mountLogin() {
  // 轻量 store：只提供登录页用到的 state 与 action，登录 action 记录入参。
  const loginAction = vi.fn(async (ctx, payload) => {
    const data = await loginApi(payload)
    if (!data.token) throw new Error('登录响应缺少令牌')
    return data
  })
  const store = createStore({
    state: {
      version: '1.0.0',
      rpcProtocolVersion: '1.0.0',
      contractVersion: 'xt-worker-contract/v1',
      token: '',
      user: {}
    },
    mutations: { SET_TOKEN: () => {} },
    actions: {
      login: loginAction,
      getInfo: async () => ({}),
      loadVersion: async () => ({})
    }
  })
  const wrapper = mount(Login, {
    global: {
      plugins: [store],
      mocks: {
        $route: { query: {} },
        $router: { replace: routerReplace }
      }
    }
  })
  return { wrapper, loginAction, store }
}

// fillAndSubmit 填好账号口令并提交一次登录。
async function fillAndSubmit(wrapper, username = 'admin', password = 'secret') {
  wrapper.vm.form.username = username
  wrapper.vm.form.password = password
  wrapper.vm.submit()
  await flushPromises()
  await wrapper.vm.$nextTick()
}

// triggerCaptcha 让登录失败并返回「需要验证码」，完成首次取图。
async function triggerCaptcha(wrapper, image = 'data:image/png;base64,AAA') {
  loginApi.mockRejectedValueOnce(
    businessRejection(403, { captcha_required: true }, '用户名或密码错误！')
  )
  getLoginCaptchaApi.mockResolvedValueOnce(captchaPayload('cid-1', image))
  await fillAndSubmit(wrapper)
}

describe('登录页图片验证码', () => {
  beforeEach(() => {
    loginApi.mockReset()
    getLoginCaptchaApi.mockReset()
    routerReplace.mockReset()
  })

  it('初始不请求也不展示验证码', async () => {
    const { wrapper } = mountLogin()
    await flushPromises()
    expect(wrapper.find('.captcha-row').exists()).toBe(false)
    expect(getLoginCaptchaApi).not.toHaveBeenCalled()
  })

  it('服务端要求验证码时展示验证码行并自动取图', async () => {
    const { wrapper } = mountLogin()
    await triggerCaptcha(wrapper)

    expect(wrapper.vm.captchaRequired).toBe(true)
    expect(wrapper.find('.captcha-row').exists()).toBe(true)
    expect(getLoginCaptchaApi).toHaveBeenCalledTimes(1)
    const src = wrapper.find('.captcha-image').attributes('src')
    expect(src).toContain('base64,AAA')
  })

  it('点击验证码图片换取新一张并清空已输入的答案', async () => {
    const { wrapper } = mountLogin()
    await triggerCaptcha(wrapper)

    wrapper.vm.form.captchaCode = 'ABC234'
    getLoginCaptchaApi.mockResolvedValueOnce(
      captchaPayload('cid-2', 'data:image/png;base64,BBB')
    )
    await wrapper.find('.captcha-thumb').trigger('click')
    await flushPromises()

    expect(getLoginCaptchaApi).toHaveBeenCalledTimes(2)
    expect(wrapper.find('.captcha-image').attributes('src')).toContain('base64,BBB')
    expect(wrapper.vm.form.captchaCode).toBe('')
  })

  it('验证码错误（428）后自动换图并保留用户名口令，重试时携带验证码字段', async () => {
    const { wrapper, loginAction } = mountLogin()
    await triggerCaptcha(wrapper)
    expect(getLoginCaptchaApi).toHaveBeenCalledTimes(1)

    // 填了错误验证码提交：服务端 428，页面应换图并保留账号口令。
    loginApi.mockRejectedValueOnce(
      businessRejection(428, { captcha_required: true }, '验证码错误或已过期，请重新获取！')
    )
    getLoginCaptchaApi.mockResolvedValueOnce(
      captchaPayload('cid-2', 'data:image/png;base64,BBB')
    )
    wrapper.vm.form.captchaCode = 'ABC234'
    wrapper.vm.submit()
    await flushPromises()
    await wrapper.vm.$nextTick()

    expect(wrapper.vm.form.username).toBe('admin')
    expect(wrapper.vm.form.password).toBe('secret')
    expect(getLoginCaptchaApi).toHaveBeenCalledTimes(2)
    expect(wrapper.find('.captcha-image').attributes('src')).toContain('base64,BBB')

    // 换图后提交正确验证码：登录请求应带上 captcha_id / captcha_code。
    loginApi.mockResolvedValueOnce({ token: 'e2e-token' })
    wrapper.vm.form.captchaCode = 'XYZ789'
    wrapper.vm.submit()
    await flushPromises()

    // Vuex action 的第二个实参才是登录请求体（第一个是 action 上下文）。
    const lastPayload = loginAction.mock.calls[loginAction.mock.calls.length - 1][1]
    expect(lastPayload).toEqual(
      expect.objectContaining({ captcha_id: 'cid-2', captcha_code: 'XYZ789' })
    )
    expect(routerReplace).toHaveBeenCalledWith('/dashboard')
  })

  it('未要求验证码时提交不带验证码字段', async () => {
    loginApi.mockResolvedValueOnce({ token: 'e2e-token' })
    const { wrapper, loginAction } = mountLogin()
    await fillAndSubmit(wrapper)

    expect(loginAction).toHaveBeenCalledTimes(1)
    const payload = loginAction.mock.calls[0][1]
    expect(payload).not.toHaveProperty('captcha_id')
    expect(payload).not.toHaveProperty('captcha_code')
    expect(routerReplace).toHaveBeenCalledWith('/dashboard')
  })
})
