import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import { createStore } from 'vuex'
import Navbar from '@/layout/components/Navbar.vue'

function makeStore() {
  return createStore({
    state: {
      collapsed: false,
      mobile: false,
      sidebarOpen: false,
      user: { name: 'admin', role: 'admin', roles: ['admin'], permissions: [] }
    },
    mutations: {
      SET_COLLAPSED: (s, v) => (s.collapsed = v)
    }
  })
}

function mountNavbar() {
  return mount(Navbar, {
    global: {
      plugins: [makeStore()],
      mocks: {
        $route: {
          path: '/host/host-win-01',
          meta: {},
          matched: [{ meta: { title: '主机管理' } }, { meta: { title: '主机详情' } }]
        },
        $router: { push: () => {} }
      }
    }
  })
}

describe('Navbar', () => {
  it('按匹配路由渲染面包屑', () => {
    const wrapper = mountNavbar()
    const items = wrapper.findAll('.el-breadcrumb__inner').map((i) => i.text())
    expect(items).toEqual(['主机管理', '主机详情'])
  })

  it('展示登录用户名与内置角色中文标签', () => {
    const wrapper = mountNavbar()
    expect(wrapper.text()).toContain('admin')
    expect(wrapper.text()).toContain('管理员')
  })

  it('用户下拉菜单只保留改密与退出登录', async () => {
    const wrapper = mountNavbar()
    await wrapper.find('.el-dropdown .user').trigger('click')
    await new Promise((r) => setTimeout(r, 0))
    const menu = document.body.textContent || ''
    expect(menu).toContain('修改口令')
    expect(menu).toContain('退出登录')
    expect(menu).not.toContain('个人信息')
    expect(menu).not.toContain('平台设置')
  })

  it('侧栏折叠状态决定折叠图标', async () => {
    const store = makeStore()
    const wrapper = mount(Navbar, {
      global: {
        plugins: [store],
        mocks: { $route: { path: '/dashboard', meta: {}, matched: [] }, $router: { push: () => {} } }
      }
    })
    expect(wrapper.find('.toggle').classes()).toContain('el-icon-s-fold')
    await store.commit('SET_COLLAPSED', true)
    expect(wrapper.find('.toggle').classes()).toContain('el-icon-s-unfold')
  })
})
