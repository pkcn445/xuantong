<template>
  <div class="app-wrapper" :class="{ 'is-mobile': mobile, 'side-open': mobile && sidebarOpen }">
    <div v-if="mobile && sidebarOpen" class="sidebar-mask" @click="closeSidebar" />
    <app-sidebar />
    <div class="main-container">
      <app-navbar />
      <section class="app-main">
        <transition name="fade" mode="out-in">
          <router-view :key="$route.fullPath" />
        </transition>
      </section>
    </div>
  </div>
</template>

<script>
import AppSidebar from './components/Sidebar.vue'
import AppNavbar from './components/Navbar.vue'

export default {
  name: 'Layout',
  components: { AppSidebar, AppNavbar },
  computed: {
    mobile() {
      return this.$store.state.mobile
    },
    sidebarOpen() {
      return this.$store.state.sidebarOpen
    }
  },
  watch: {
    // 手机端点击导航后自动收起抽屉
    '$route.fullPath'() {
      if (this.mobile) this.$store.commit('SET_SIDEBAR_OPEN', false)
    }
  },
  created() {
    // 必须在子页面首次渲染前写入断点（父组件 created 先于子组件执行），
    // 否则表格的条件列会在断点切换后错位。
    this.syncViewport()
    // 预热节点缓存，供各下拉框使用
    this.$store.dispatch('ensureWorkers').catch(() => {})
    // 版本号来自 master 的公开 /version 接口；失败时沿用本地兜底值。
    this.$store.dispatch('loadVersion').catch(() => {})
  },
  mounted() {
    window.addEventListener('resize', this.syncViewport)
    window.addEventListener('keydown', this.onKeydown)
  },
  beforeUnmount() {
    window.removeEventListener('resize', this.syncViewport)
    window.removeEventListener('keydown', this.onKeydown)
  },
  methods: {
    syncViewport() {
      const w = window.innerWidth
      this.$store.commit('SET_VIEWPORT', { mobile: w < 992, tablet: w < 1280 })
    },
    closeSidebar() {
      this.$store.commit('SET_SIDEBAR_OPEN', false)
    },
    onKeydown(e) {
      if (e.key === 'Escape' && this.mobile && this.sidebarOpen) this.closeSidebar()
    }
  }
}
</script>

<style scoped>
.app-wrapper {
  display: flex;
  height: 100%;
  overflow: hidden;
  background:
    radial-gradient(1200px 500px at 12% -8%, rgba(18, 216, 154, 0.07), transparent 60%),
    radial-gradient(900px 420px at 92% 0%, rgba(56, 189, 248, 0.06), transparent 60%),
    var(--c2-bg);
}
.main-container {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
}
.app-main {
  flex: 1;
  overflow: auto;
  overscroll-behavior: contain;
  -webkit-overflow-scrolling: touch;
}

/* 手机端侧栏抽屉遮罩 */
.sidebar-mask {
  position: fixed;
  inset: 0;
  z-index: 1999;
  background: rgba(3, 6, 10, 0.62);
  backdrop-filter: blur(2px);
  animation: mask-in 0.2s ease;
}
@keyframes mask-in {
  from {
    opacity: 0;
  }
  to {
    opacity: 1;
  }
}

@media (max-width: 991px) {
  .main-container {
    width: 100%;
  }
}
</style>
