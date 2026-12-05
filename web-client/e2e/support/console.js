import { mockConsoleApi, seedToken } from '../fixtures/mockApi.js'

/**
 * 以已登录状态打开控制台。
 *
 * @param {import('@playwright/test').Page} page
 * @param {{user?: object, overrides?: object, unauthorized?: string[], forbidden?: string[]}} options
 * @returns {Promise<{requests: Array, user: object}>}
 */
export async function openConsole(page, options = {}) {
  await seedToken(page)
  return mockConsoleApi(page, options)
}

/** 未登录进入登录页，填写账号口令并提交。 */
export async function submitLogin(page, username = 'admin', password = 'secret123') {
  await page.getByPlaceholder('用户名').fill(username)
  await page.getByPlaceholder('口令').fill(password)
  await page.getByRole('button', { name: /登\s*录/ }).click()
}
