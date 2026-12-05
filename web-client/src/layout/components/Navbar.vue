<template>
  <header class="navbar">
    <div class="left">
      <el-icon :class="toggleIcon" class="toggle" :title="mobile ? '打开导航' : '折叠侧栏'" @click="toggle">
        <component :is="toggleIcon" />
      </el-icon>
      <el-breadcrumb separator="/" class="crumb">
        <el-breadcrumb-item v-for="(b, i) in breadcrumbs" :key="i">{{ b }}</el-breadcrumb-item>
      </el-breadcrumb>
    </div>

    <div class="right">
      <div class="pill" title="master 控制台 API 连通状态">
        <span class="dot pulse" />
        RPC 通道正常
      </div>

      <div class="clock mono">{{ clockText }}</div>

      <el-tooltip content="全屏" placement="bottom">
        <el-icon class="act" @click="toggleFullscreen"><FullScreen /></el-icon>
      </el-tooltip>

      <el-dropdown trigger="click" @command="onCommand">
        <span class="user">
          <el-icon><UserFilled /></el-icon>
          <span class="name">{{ userName }}</span>
          <el-tag v-if="userRole" size="small" :type="userRole === 'admin' ? 'success' : 'info'" class="role">
            {{ userRoleLabel }}
          </el-tag>
          <el-icon><ArrowDown /></el-icon>
        </span>
        <template #dropdown><el-dropdown-menu>
          <el-dropdown-item command="password" icon="el-icon-lock">修改口令</el-dropdown-item>
          <el-dropdown-item command="logout" icon="el-icon-switch-button" divided>退出登录</el-dropdown-item>
        </el-dropdown-menu></template>
      </el-dropdown>
    </div>

    <!-- 修改口令 -->
    <el-dialog title="修改口令" v-model="pwdVisible" width="440px" append-to-body>
      <el-form ref="pwdForm" :model="pwdForm" :rules="pwdRules" label-width="96px" size="small">
        <el-form-item label="原口令" prop="oldpwd">
          <el-input v-model="pwdForm.oldpwd" type="password" placeholder="当前使用的口令" show-password />
        </el-form-item>
        <el-form-item label="新口令" prop="newpwd">
          <el-input v-model="pwdForm.newpwd" type="password" placeholder="至少 8 位" show-password />
        </el-form-item>
        <el-form-item label="确认新口令" prop="confirm">
          <el-input v-model="pwdForm.confirm" type="password" placeholder="再输入一次新口令" show-password />
        </el-form-item>
      </el-form>
      <div class="pwd-hint">
        口令至少 8 位，不能是公开的默认口令，也不能与用户名相同。
        修改成功后当前会话立即失效，需要用新口令重新登录。
      </div>
      <template #footer><div>
        <el-button size="small" @click="pwdVisible = false">取消</el-button>
        <el-button size="small" type="primary" :loading="pwdSubmitting" @click="submitPwd">保存</el-button>
      </div></template>
    </el-dialog>
  </header>
</template>

<script>
import { modPwd } from '@/api/auth'

export default {
  name: 'AppNavbar',
  data() {
    return {
      now: new Date(),
      timer: null,
      pwdVisible: false,
      pwdSubmitting: false,
      pwdForm: { oldpwd: '', newpwd: '', confirm: '' },
      pwdRules: {
        oldpwd: [{ required: true, message: '请输入原口令', trigger: 'blur' }],
        newpwd: [
          { required: true, message: '请输入新口令', trigger: 'blur' },
          { min: 8, message: '新口令至少 8 位', trigger: 'blur' }
        ],
        confirm: [
          { required: true, message: '请再次输入新口令', trigger: 'blur' },
          {
            validator: (rule, value, callback) => {
              if (value !== this.pwdForm.newpwd) callback(new Error('两次输入的新口令不一致'))
              else callback()
            },
            trigger: 'blur'
          }
        ]
      }
    }
  },
  computed: {
    mobile() {
      return this.$store.state.mobile
    },
    toggleIcon() {
      if (this.mobile) return 'el-icon-menu'
      return this.$store.state.collapsed ? 'el-icon-s-unfold' : 'el-icon-s-fold'
    },
    clockText() {
      const p = (n) => String(n).padStart(2, '0')
      const d = this.now
      return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(
        d.getMinutes()
      )}:${p(d.getSeconds())}`
    },
    breadcrumbs() {
      const matched = this.$route.matched.filter((r) => r.meta && r.meta.title)
      return matched.length ? matched.map((r) => r.meta.title) : ['仪表盘']
    },
    userName() {
      return this.$store.state.user.name || 'operator'
    },
    userRole() {
      return this.$store.state.user.role || ''
    },
    // 角色标签：内置角色用中文名，自定义角色直接显示角色名。
    userRoleLabel() {
      if (this.userRole === 'admin') return '管理员'
      if (this.userRole === 'operator') return '操作员'
      if (this.userRole === 'observer') return '观察者'
      return this.userRole
    }
  },
  mounted() {
    this.timer = setInterval(() => (this.now = new Date()), 1000)
  },
  beforeUnmount() {
    clearInterval(this.timer)
  },
  methods: {
    toggle() {
      if (this.mobile) {
        this.$store.commit('TOGGLE_SIDEBAR')
      } else {
        this.$store.commit('SET_COLLAPSED', !this.$store.state.collapsed)
      }
    },
    toggleFullscreen() {
      if (!document.fullscreenElement) {
        document.documentElement.requestFullscreen && document.documentElement.requestFullscreen()
      } else {
        document.exitFullscreen && document.exitFullscreen()
      }
    },
    async onCommand(cmd) {
      if (cmd === 'password') {
        this.openPwdDialog()
        return
      }
      if (cmd === 'logout') {
        try {
          await this.$confirm('确认退出当前登录？', '退出登录', {
            type: 'warning',
            confirmButtonText: '退出',
            cancelButtonText: '取消'
          })
        } catch (e) {
          return
        }
        await this.$store.dispatch('logout')
        this.$router.replace('/login')
      }
    },
    // openPwdDialog 打开修改口令对话框。
    openPwdDialog() {
      this.pwdForm = { oldpwd: '', newpwd: '', confirm: '' }
      this.pwdVisible = true
      this.$nextTick(() => {
        if (this.$refs.pwdForm) this.$refs.pwdForm.clearValidate()
      })
    },
    // submitPwd 提交改密。成功后旧会话已被服务端吊销，必须重新登录。
    async submitPwd() {
      const form = this.$refs.pwdForm
      if (!form) return
      const valid = await form.validate().catch(() => false)
      if (!valid) return
      this.pwdSubmitting = true
      try {
        await modPwd({ oldpwd: this.pwdForm.oldpwd, newpwd: this.pwdForm.newpwd })
        this.pwdVisible = false
        this.$message({ message: '口令已修改，请重新登录', type: 'success' })
        // 服务端已吊销本账号的会话，本地令牌立即作废。
        await this.$store.dispatch('logout')
        this.$router.replace('/login')
      } catch (e) {
        /* 错误提示已由请求层弹出 */
      } finally {
        this.pwdSubmitting = false
      }
    }
  }
}
</script>

<style scoped>
.navbar {
  height: var(--c2-nav-h);
  flex: none;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 0 18px;
  background: var(--c2-bg-1);
  border-bottom: 1px solid var(--c2-border);
}
.left {
  display: flex;
  align-items: center;
  gap: 14px;
  min-width: 0;
}
.toggle {
  font-size: 19px;
  color: var(--c2-text-2);
  cursor: pointer;
}
.toggle:hover {
  color: var(--c2-primary);
}
.crumb :deep(.el-breadcrumb__inner) {
  color: var(--c2-text-3);
  font-weight: 400;
}
.crumb :deep(.el-breadcrumb__item:last-child .el-breadcrumb__inner) {
  color: var(--c2-text);
  font-weight: 500;
}
.crumb :deep(.el-breadcrumb__separator) {
  color: var(--c2-text-4);
}

.right {
  display: flex;
  align-items: center;
  gap: 16px;
}
.pill {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 11.5px;
  color: var(--c2-text-2);
  background: var(--c2-panel);
  border: 1px solid var(--c2-border);
  border-radius: 20px;
  padding: 4px 11px;
}
.pill .dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--c2-primary);
  box-shadow: 0 0 0 3px var(--c2-primary-a);
}
.clock {
  color: var(--c2-text-3);
  font-size: 12px;
}
.act {
  font-size: 17px;
  color: var(--c2-text-2);
  cursor: pointer;
}
.act:hover {
  color: var(--c2-primary);
}
.user {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 13px;
  color: var(--c2-text-2);
  cursor: pointer;
  outline: none;
}
.user:hover {
  color: var(--c2-primary);
}
.user .name {
  font-weight: 500;
}
.user .role {
  transform: scale(0.92);
}
.pwd-hint {
  font-size: 12px;
  line-height: 1.7;
  color: var(--c2-text-3);
  padding: 2px 0 0 96px;
}

/* ============================================================
   响应式：按优先级逐步收起非关键信息
   ============================================================ */
@media (max-width: 1100px) {
  .clock {
    display: none;
  }
}
@media (max-width: 900px) {
  .pill {
    display: none;
  }
  .right {
    gap: 12px;
  }
}
@media (max-width: 720px) {
  .navbar {
    padding: 0 12px;
  }
  .left {
    gap: 10px;
  }
  /* 只保留当前页面标题，避免面包屑挤压 */
  .crumb :deep(.el-breadcrumb__item:not(:last-child)),
  .crumb :deep(.el-breadcrumb__separator) {
    display: none;
  }
}
@media (max-width: 520px) {
  .user .name,
  .user .role {
    display: none;
  }
  .right {
    gap: 10px;
  }
}
</style>
