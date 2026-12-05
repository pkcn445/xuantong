<template>
  <aside class="sidebar" :class="{ collapsed: isCollapsed, open: mobile && sidebarOpen }">
    <div class="brand">
      <div class="logo"><el-icon><Cpu /></el-icon></div>
      <div v-show="!isCollapsed" class="brand-text">
        <div class="brand-title">玄同<em>C2</em></div>
        <div class="brand-sub">红队控制平台</div>
      </div>
    </div>

    <el-menu
      class="nav"
      :default-active="activeMenu"
      :collapse="isCollapsed"
      :collapse-transition="false"
      router
      unique-opened
      @select="onSelect"
    >
      <el-menu-item v-for="m in menus" :key="m.path" :index="'/' + m.path">
        <el-icon><component :is="m.meta.icon" /></el-icon>
        <template #title><span>{{ m.meta.title }}</span></template>
      </el-menu-item>
    </el-menu>

    <div class="side-foot">
      <div class="master" :class="{ on: masterOnline }">
        <span class="dot pulse" />
        <span v-show="!isCollapsed" class="txt">master · {{ masterOnline ? 'API 已连接' : '异常' }}</span>
      </div>
      <div
        v-show="!isCollapsed"
        class="version"
        :title="'RPC ' + rpcProtocolVersion + ' · 契约 ' + contractVersion"
      >
        v{{ appVersion }}
      </div>
    </div>
  </aside>
</template>

<script>
export default {
  name: 'AppSidebar',
  computed: {
    mobile() {
      return this.$store.state.mobile
    },
    sidebarOpen() {
      return this.$store.state.sidebarOpen
    },
    // 手机端始终展示完整侧栏，折叠只作用于桌面宽度
    isCollapsed() {
      return !this.mobile && this.$store.state.collapsed
    },
    masterOnline() {
      return true
    },
    appVersion() {
      return this.$store.state.version || '1.0.0'
    },
    rpcProtocolVersion() {
      return this.$store.state.rpcProtocolVersion || '1.0.0'
    },
    contractVersion() {
      return this.$store.state.contractVersion || 'xt-worker-contract/v1'
    },
    menus() {
      const root = this.$router.options.routes.find((r) => r.children)
      const list = (root ? root.children : []).filter((r) => r.meta && !r.meta.hidden)
      // 按权限点过滤一级模块：没有对应查看/管理权限点的模块不展示。
      // meta.perm 与路由守卫用的是同一份声明。
      return list.filter((r) => {
        const need = r.meta.perm
        if (!need) return true
        return this.$store.getters.hasPerm(need)
      })
    },
    activeMenu() {
      const m = this.$route.meta || {}
      return m.activeMenu || this.$route.path
    }
  },
  methods: {
    onSelect() {
      if (this.mobile) this.$store.commit('SET_SIDEBAR_OPEN', false)
    }
  }
}
</script>

<style scoped>
.sidebar {
  width: var(--c2-side-w);
  flex: none;
  background: linear-gradient(180deg, #0c1118 0%, #090d13 100%);
  border-right: 1px solid var(--c2-border);
  display: flex;
  flex-direction: column;
  transition: width 0.22s ease;
  overflow: hidden;
}
.sidebar.collapsed {
  width: var(--c2-side-w-collapsed);
}

.brand {
  height: var(--c2-nav-h);
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 0 16px;
  border-bottom: 1px solid var(--c2-border);
  flex: none;
}
.logo {
  width: 30px;
  height: 30px;
  border-radius: 7px;
  background: linear-gradient(135deg, var(--c2-primary), #0aa5c9);
  color: #04150e;
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: 17px;
  flex: none;
  box-shadow: 0 0 14px rgba(18, 216, 154, 0.35);
}
.brand-title {
  font-size: 15px;
  font-weight: 700;
  letter-spacing: 1.4px;
  color: var(--c2-text);
  line-height: 1.1;
}
.brand-title em {
  font-style: normal;
  color: var(--c2-primary);
  margin-left: 3px;
}
.brand-sub {
  font-size: 10.5px;
  color: var(--c2-text-3);
  letter-spacing: 1.6px;
  margin-top: 3px;
}

.nav {
  flex: 1;
  border-right: none !important;
  background: transparent !important;
  padding: 10px 8px;
  overflow-y: auto;
  overflow-x: hidden;
}
.nav :deep(.el-menu-item) {
  height: 42px;
  line-height: 42px;
  color: var(--c2-text-2);
  border-radius: 6px;
  margin-bottom: 4px;
  font-size: 13.5px;
}
.nav :deep(.el-menu-item i) {
  color: var(--c2-text-3);
  font-size: 15px;
  margin-right: 8px;
}
.nav :deep(.el-menu-item:hover) {
  background: var(--c2-hover);
  color: var(--c2-text);
}
.nav :deep(.el-menu-item:hover i) {
  color: var(--c2-text);
}
.nav :deep(.el-menu-item.is-active) {
  background: var(--c2-primary-a);
  color: var(--c2-primary);
  font-weight: 600;
}
.nav :deep(.el-menu-item.is-active i) {
  color: var(--c2-primary);
}
.nav :deep(.el-menu-item.is-active::before) {
  content: '';
  position: absolute;
  left: 0;
  top: 11px;
  bottom: 11px;
  width: 2px;
  border-radius: 0 2px 2px 0;
  background: var(--c2-primary);
}
.nav :deep(.el-menu--collapse .el-menu-item) {
  padding: 0 20px !important;
}
.nav :deep(.el-menu--collapse .el-menu-item i) {
  margin-right: 0;
}

.side-foot {
  flex: none;
  padding: 12px 14px calc(12px + env(safe-area-inset-bottom, 0px));
  border-top: 1px solid var(--c2-border);
}
.master {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 11.5px;
  color: var(--c2-text-3);
  white-space: nowrap;
}
.master .dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--c2-text-4);
  flex: none;
}
.master.on .dot {
  background: var(--c2-primary);
  box-shadow: 0 0 0 3px var(--c2-primary-a);
}
.master.on .txt {
  color: var(--c2-text-2);
}
.version {
  margin-top: 6px;
  padding-left: 15px;
  font-size: 10.5px;
  font-family: var(--c2-font-mono, monospace);
  color: var(--c2-text-4);
  letter-spacing: 0.3px;
}

/* ============================================================
   手机 / 平板：侧栏改为抽屉，由导航栏按钮开合
   ============================================================ */
@media (max-width: 991px) {
  .sidebar {
    position: fixed;
    top: 0;
    bottom: 0;
    left: 0;
    z-index: 2000;
    width: var(--c2-side-w);
    transform: translateX(-100%);
    transition: transform 0.24s cubic-bezier(0.22, 0.61, 0.36, 1);
    border-right-color: var(--c2-border-light);
    box-shadow: 18px 0 48px rgba(0, 0, 0, 0.5);
  }
  .sidebar.open {
    transform: translateX(0);
  }
  .sidebar.collapsed {
    width: var(--c2-side-w);
  }
}
</style>
