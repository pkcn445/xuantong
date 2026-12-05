<template>
  <div class="page">
    <div class="page-head">
      <div>
        <div class="page-title"><span class="bar" />用户管理</div>
        <div class="page-desc">
          控制台账号与角色绑定；角色决定该账号能做什么，改完角色立即生效、无需重新登录
        </div>
      </div>
      <div class="toolbar">
        <el-button size="small" icon="el-icon-refresh" @click="load">刷新</el-button>
        <el-button size="small" type="primary" icon="el-icon-plus" @click="openCreate">新建用户</el-button>
      </div>
    </div>

    <div class="panel">
      <el-table v-if="!isTablet" :key="tableKey" v-loading="loading" :data="users" size="small" empty-text=" " style="width: 100%">
        <el-table-column label="用户名" min-width="160">
          <template #default="{ row }">
            <span class="mono text-primary">{{ row.username }}</span>
            <el-tag v-if="row.username === currentName" size="small" type="success" style="margin-left: 8px">当前登录</el-tag>
          </template>
        </el-table-column>

        <el-table-column label="角色" width="150">
          <template #default="{ row }">
            <el-tag size="small" :type="roleTagType(row.rolename)">{{ row.rolename }}</el-tag>
          </template>
        </el-table-column>

        <el-table-column v-if="!isMobile" label="创建时间" width="180">
          <template #default="{ row }"><span class="mono text-3">{{ formatTime(row.user_info_time) }}</span></template>
        </el-table-column>

        <el-table-column label="操作" :width="isMobile ? 150 : 210" :fixed="isMobile ? false : 'right'">
          <template #default="{ row }">
            <el-button link size="small" @click="openRole(row)">改角色</el-button>
            <el-button link size="small" @click="openRename(row)">改名</el-button>
            <el-button link size="small" @click="openReset(row)">重置口令</el-button>
            <el-button
              link
              size="small"
              class="text-danger"
              :disabled="row.username === currentName"
              @click="remove(row)"
            >删除</el-button>
          </template>
        </el-table-column>
      </el-table>

      <!-- 平板及以下用卡片代替宽表格 -->
      <div v-if="isTablet" v-loading="loading" class="user-cards">
        <div v-for="row in users" :key="row.id" class="user-card">
          <div class="uc-head">
            <span class="mono text-primary">{{ row.username }}</span>
            <el-tag size="small" :type="roleTagType(row.rolename)">{{ row.rolename }}</el-tag>
          </div>
          <div class="uc-time mono text-3">{{ formatTime(row.user_info_time) }}</div>
          <div class="uc-actions">
            <el-button link size="small" @click="openRole(row)">改角色</el-button>
            <el-button link size="small" @click="openRename(row)">改名</el-button>
            <el-button link size="small" @click="openReset(row)">重置口令</el-button>
            <el-button
              link
              size="small"
              class="text-danger"
              :disabled="row.username === currentName"
              @click="remove(row)"
            >删除</el-button>
          </div>
        </div>
      </div>

      <div v-if="!loading && !users.length" class="empty-tip">
        <el-icon><User /></el-icon>
        <span>暂无用户</span>
      </div>
    </div>

    <!-- 新建用户 -->
    <el-dialog title="新建用户" v-model="createVisible" width="520px">
      <el-form ref="createForm" :model="createForm" :rules="createRules" label-width="88px" size="small">
        <el-form-item label="用户名" prop="username">
          <el-input v-model="createForm.username" placeholder="登录名" maxlength="32" />
        </el-form-item>
        <el-form-item label="角色" prop="role">
          <el-select v-model="createForm.role" placeholder="选择角色" style="width: 100%">
            <el-option v-for="r in roles" :key="r.rolename" :label="r.rolename" :value="r.rolename">
              <span>{{ r.rolename }}</span>
              <span v-if="r.description" class="text-3" style="float: right; font-size: 11.5px">{{ r.description }}</span>
            </el-option>
          </el-select>
        </el-form-item>
        <el-form-item label="初始口令">
          <el-input v-model="createForm.password" placeholder="留空则由系统随机生成" maxlength="64" />
        </el-form-item>
      </el-form>
      <template #footer><div>
        <el-button size="small" @click="createVisible = false">取消</el-button>
        <el-button size="small" type="primary" :loading="saving" @click="submitCreate">创建</el-button>
      </div></template>
    </el-dialog>

    <!-- 改名 -->
    <el-dialog title="修改用户名" v-model="renameVisible" width="440px">
      <el-form ref="renameForm" :model="renameForm" :rules="renameRules" label-width="88px" size="small">
        <el-form-item label="新用户名" prop="newname">
          <el-input v-model="renameForm.newname" placeholder="新的登录名" maxlength="32" />
        </el-form-item>
      </el-form>
      <template #footer><div>
        <el-button size="small" @click="renameVisible = false">取消</el-button>
        <el-button size="small" type="primary" :loading="saving" @click="submitRename">保存</el-button>
      </div></template>
    </el-dialog>

    <!-- 改角色 -->
    <el-dialog title="修改角色" v-model="roleVisible" width="440px">
      <el-form label-width="88px" size="small">
        <el-form-item label="用户">
          <span class="mono">{{ roleTarget.username }}</span>
        </el-form-item>
        <el-form-item label="角色">
          <el-select v-model="roleTarget.rolename" style="width: 100%">
            <el-option v-for="r in roles" :key="r.rolename" :label="r.rolename" :value="r.rolename">
              <span>{{ r.rolename }}</span>
              <span v-if="r.description" class="text-3" style="float: right; font-size: 11.5px">{{ r.description }}</span>
            </el-option>
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer><div>
        <el-button size="small" @click="roleVisible = false">取消</el-button>
        <el-button size="small" type="primary" :loading="saving" @click="submitRole">保存</el-button>
      </div></template>
    </el-dialog>

    <!-- 重置口令 -->
    <el-dialog title="重置口令" v-model="resetVisible" width="440px">
      <el-form label-width="88px" size="small">
        <el-form-item label="用户">
          <span class="mono">{{ resetTarget.username }}</span>
        </el-form-item>
        <el-form-item label="新口令">
          <el-input v-model="resetForm.password" placeholder="留空则由系统随机生成" maxlength="64" />
        </el-form-item>
      </el-form>
      <template #footer><div>
        <el-button size="small" @click="resetVisible = false">取消</el-button>
        <el-button size="small" type="primary" :loading="saving" @click="submitReset">重置</el-button>
      </div></template>
    </el-dialog>

    <!-- 初始口令一次性回显 -->
    <el-dialog title="初始口令" v-model="pwdVisible" width="480px">
      <el-alert
        type="warning"
        :closable="false"
        title="该口令只显示这一次，请立即交给用户并妥善转交；关闭后无法再次查看。"
      />
      <div class="pwd-box mono">{{ issuedPassword }}</div>
      <template #footer><div>
        <el-button size="small" type="primary" @click="pwdVisible = false">我已记录</el-button>
      </div></template>
    </el-dialog>
  </div>
</template>

<script>
import responsive from '@/mixins/responsive'
import { listUsers, listUserRoles, addUser, modUsername, resetUserPwd, modUserRole, delUser } from '@/api/users'

export default {
  name: 'UserManage',
  mixins: [responsive],
  data() {
    return {
      loading: false,
      saving: false,
      users: [],
      roles: [],
      createVisible: false,
      createForm: { username: '', role: '', password: '' },
      createRules: {
        username: [{ required: true, message: '请输入用户名', trigger: 'blur' }],
        role: [{ required: true, message: '请选择角色', trigger: 'change' }]
      },
      renameVisible: false,
      renameForm: { username: '', newname: '' },
      renameRules: {
        newname: [{ required: true, message: '请输入新用户名', trigger: 'blur' }]
      },
      roleVisible: false,
      roleTarget: { username: '', rolename: '' },
      resetVisible: false,
      resetTarget: { id: '', username: '' },
      resetForm: { password: '' },
      pwdVisible: false,
      issuedPassword: ''
    }
  },
  computed: {
    currentName() {
      return this.$store.state.user.name
    }
  },
  created() {
    this.load()
  },
  methods: {
    async load() {
      this.loading = true
      try {
        const [users, roles] = await Promise.all([listUsers(), listUserRoles()])
        this.users = users || []
        this.roles = roles || []
      } catch (e) {
        /* 错误提示由请求拦截器展示 */
      } finally {
        this.loading = false
      }
    },
    roleTagType(rolename) {
      if (rolename === 'admin') return 'danger'
      if (rolename === 'operator') return 'warning'
      return ''
    },
    formatTime(ts) {
      if (!ts) return '-'
      // 后端用 Unix 秒
      const d = new Date(Number(ts) * 1000)
      const p = (n) => String(n).padStart(2, '0')
      return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
    },
    openCreate() {
      this.createForm = { username: '', role: '', password: '' }
      this.createVisible = true
      this.$nextTick(() => this.$refs.createForm && this.$refs.createForm.clearValidate())
    },
    async submitCreate() {
      const ok = await new Promise((resolve) => {
        this.$refs.createForm.validate((valid) => resolve(valid))
      })
      if (!ok) return
      this.saving = true
      try {
        const data = await addUser(this.createForm)
        this.createVisible = false
        this.issuedPassword = data.initial_password || ''
        this.pwdVisible = true
        await this.load()
      } catch (e) {
        /* 错误提示由请求拦截器展示 */
      } finally {
        this.saving = false
      }
    },
    openRename(row) {
      this.renameForm = { username: row.username, newname: row.username }
      this.renameVisible = true
      this.$nextTick(() => this.$refs.renameForm && this.$refs.renameForm.clearValidate())
    },
    async submitRename() {
      const ok = await new Promise((resolve) => {
        this.$refs.renameForm.validate((valid) => resolve(valid))
      })
      if (!ok) return
      this.saving = true
      try {
        await modUsername(this.renameForm.username, this.renameForm.newname)
        this.$message({ message: '用户名已修改', type: 'success' })
        this.renameVisible = false
        await this.load()
      } catch (e) {
        /* 错误提示由请求拦截器展示 */
      } finally {
        this.saving = false
      }
    },
    openRole(row) {
      this.roleTarget = { username: row.username, rolename: row.rolename }
      this.roleVisible = true
    },
    async submitRole() {
      this.saving = true
      try {
        await modUserRole(this.roleTarget.username, this.roleTarget.rolename)
        this.$message({ message: '角色已修改，该用户立即按新权限生效', type: 'success' })
        this.roleVisible = false
        await this.load()
      } catch (e) {
        /* 错误提示由请求拦截器展示 */
      } finally {
        this.saving = false
      }
    },
    openReset(row) {
      this.resetTarget = { id: row.id, username: row.username }
      this.resetForm = { password: '' }
      this.resetVisible = true
    },
    async submitReset() {
      this.saving = true
      try {
        const data = await resetUserPwd(this.resetTarget.id, this.resetForm.password)
        this.resetVisible = false
        this.issuedPassword = data.initial_password || ''
        this.pwdVisible = true
        await this.load()
      } catch (e) {
        /* 错误提示由请求拦截器展示 */
      } finally {
        this.saving = false
      }
    },
    async remove(row) {
      try {
        await this.$confirm(`确认删除用户「${row.username}」？该账号的会话会立即失效。`, '删除确认', {
          type: 'warning',
          confirmButtonText: '删除',
          cancelButtonText: '取消'
        })
      } catch (e) {
        return
      }
      try {
        await delUser(row.id)
        this.$message({ message: '用户已删除', type: 'success' })
        await this.load()
      } catch (e) {
        /* 错误提示由请求拦截器展示 */
      }
    }
  }
}
</script>

<style scoped>
.empty-tip {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 40px 0;
  color: var(--c2-text-3);
  font-size: 12.5px;
}
.pwd-box {
  margin-top: 14px;
  padding: 12px 14px;
  border: 1px dashed var(--c2-border-light);
  border-radius: 6px;
  background: rgba(255, 255, 255, 0.02);
  font-size: 15px;
  letter-spacing: 1px;
  word-break: break-all;
  user-select: all;
}
.user-cards {
  display: flex;
  flex-direction: column;
}
.user-card {
  padding: 12px 14px;
  border-bottom: 1px solid var(--c2-border);
}
.user-card:last-child {
  border-bottom: none;
}
.uc-head {
  display: flex;
  align-items: center;
  gap: 8px;
}
.uc-time {
  margin-top: 5px;
  font-size: 11.5px;
}
.uc-actions {
  margin-top: 8px;
}
</style>
