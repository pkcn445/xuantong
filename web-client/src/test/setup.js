import { afterEach } from 'vitest'
import { config, enableAutoUnmount } from '@vue/test-utils'
import ElementPlus from 'element-plus'
import { installIcons } from '@/icons'

/**
 * jsdom 缺口的补齐。
 *
 * - Element Plus 的 tooltip / select 会用 ResizeObserver 与 matchMedia；
 * - 表格与弹窗会调用 scrollIntoView。
 */
class ResizeObserverMock {
  observe() {}
  unobserve() {}
  disconnect() {}
}

if (!globalThis.ResizeObserver) globalThis.ResizeObserver = ResizeObserverMock

if (!window.matchMedia) {
  window.matchMedia = () => ({
    matches: false,
    media: '',
    onchange: null,
    addListener() {},
    removeListener() {},
    addEventListener() {},
    removeEventListener() {},
    dispatchEvent() {
      return false
    }
  })
}

if (!Element.prototype.scrollIntoView) {
  Element.prototype.scrollIntoView = function scrollIntoView() {}
}

const IconsPlugin = { install: installIcons }

config.global.plugins = [ElementPlus, IconsPlugin]

enableAutoUnmount(afterEach)
