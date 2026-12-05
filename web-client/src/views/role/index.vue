<template>
  <div class="page">
    <div class="page-head">
      <div>
        <div class="page-title"><span class="bar" />角色管理</div>
        <div class="page-desc">
          角色是权限的载体：一条角色 = 一组权限点，用户只挂角色。内置角色不可修改与删除
        </div>
      </div>
      <div class="toolbar">
        <el-button size="small" icon="el-icon-refresh" @click="load">刷新</el-button>
        <el-button size="small" type="primary" icon="el-icon-plus" @click="openCreate">新建角色</el-button>
      </div>
    </div>

    <div class="panel">
      <el-table v-if="!isTablet" :key="tableKey" v-loading="loading" :data="roles" size="small" empty-text=" " style="width: 100%">
        <el-table-column label="角色名" min-width="140">
          <template #default="{ row }">
            <span class="mono text-primary">{{ row.rolename }}</span>
            <el-tag v-if="row.builtin" size="small" type="info" style="margin-left: 8px">内置</el-tag>
          </template>
        </el-table-column>

        <el-table-column label="描述" min-width="220">
          <template #default="{ row }"><span class="text-2">{{ row.description || '-' }}</span></template>
        </el-table-column>

        <el-table-column label="权限点" width="120">
          <template #default="{ row }">
            <span class="mono">{{ row.permissions ? row.permissions.length : 0 }}</span>
            <span class="text-3" style="font-size: 11.5px"> 个</span>
          </template>
        </el-table-column>

        <el-table-column label="用户数" width="90">
          <template #default="{ row }"><span class="mono">{{ row.user_count || 0 }}</span></template>
        </el-table-column>

        <el-table-column label="操作" :width="isMobile ? 110 : 140" :fixed="isMobile ? false : 'right'">
          <template #default="{ row }">
            <el-button link size="small" :disabled="row.builtin" @click="openEdit(row)">权限</el-button>
            <el-button link size="small" class="text-danger" :disabled="row.builtin" @click="remove(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>

      <!-- 平板及以下用卡片代替宽表格 -->
      <div v-if="isTablet" v-loading="loading" class="role-cards">
        <div v-for="row in roles" :key="row.rolename" class="role-card">
          <div class="rc-head">
            <span class="mono text-primary">{{ row.rolename }}</span>
            <el-tag v-if="row.builtin" size="small" type="info">内置</el-tag>
            <span class="rc-count mono">{{ (row.permissions || []).length }} 个权限点 · {{ row.user_count || 0 }} 个用户</span>
          </div>
          <div class="rc-desc text-2">{{ row.description || '-' }}</div>
          <div class="rc-actions">
            <el-button link size="small" :disabled="row.builtin" @click="openEdit(row)">权限</el-button>
            <el-button link size="small" class="text-danger" :disabled="row.builtin" @click="remove(row)">删除</el-button>
          </div>
        </div>
      </div>

      <div v-if="!loading && !roles.length" class="empty-tip">
        <el-icon><Finished /></el-icon>
        <span>暂无角色</span>
      </div>
    </div>

    <!-- 新建 / 编辑权限 -->
    <el-dialog
      :title="dialogTitle"
      v-model="dialogVisible"
      width="720px"
      top="6vh"
    >
      <el-form ref="form" :model="form" :rules="rules" label-width="80px" size="small">
        <el-form-item label="角色名" prop="rolename">
          <el-input v-model="form.rolename" :disabled="editing" placeholder="如 auditor" maxlength="32" />
        </el-form-item>
        <el-form-item label="描述" prop="description">
          <el-input v-model="form.description" placeholder="用途说明，如：只读审计" maxlength="64" />
        </el-form-item>
        <el-form-item label="权限点">
          <div class="perm-matrix">
            <div v-for="m in catalog" :key="m.key" class="perm-group">
              <div class="pg-head">
                <el-checkbox
                  :model-value="moduleChecked(m)"
                  :indeterminate="modulePartial(m)"
                  @change="toggleModule(m, $event)"
                >{{ m.name }}</el-checkbox>
                <span class="pg-count mono text-3">{{ moduleCount(m) }}/{{ m.points.length }}</span>
              </div>
              <el-checkbox
                v-for="p in m.points"
                :key="p.key"
                :model-value="has(p.key)"
                class="pg-item"
                @change="togglePoint(p.key, $event)"
              >
                {{ p.name }}
                <span class="mono pg-key">{{ p.key }}</span>
              </el-checkbox>
            </div>
          </div>
        </el-form-item>
      </el-form>
      <template #footer><div>
        <el-button size="small" @click="dialogVisible = false">取消</el-button>
        <el-button size="small" type="primary" :loading="saving" @click="submit">保存</el-button>
      </div></template>
    </el-dialog>
  </div>
</template>

<script>
import responsive from '@/mixins/responsive'
import { listRoles, getPermCatalog, addRole, modRolePerms, delRole } from '@/api/roles'

export default {
  name: 'RoleManage',
  mixins: [responsive],
  data() {
    return {
      loading: false,
      saving: false,
      roles: [],
      catalog: [],
      dialogVisible: false,
      editing: false,
      form: { rolename: '', description: '', permissions: [] },
      rules: {
        rolename: [{ required: true, message: '请输入角色名', trigger: 'blur' }]
      }
    }
  },
  computed: {
    dialogTitle() {
      return this.editing ? '编辑角色权限 · ' + this.form.rolename : '新建角色'
    }
  },
  created() {
    this.load()
  },
  methods: {
    async load() {
      this.loading = true
      try {
        const [roles, catalog] = await Promise.all([listRoles(), getPermCatalog()])
        this.roles = roles || []
        this.catalog = catalog || []
      } catch (e) {
        /* 错误提示由请求拦截器展示 */
      } finally {
        this.loading = false
      }
    },
    openCreate() {
      this.editing = false
      this.form = { rolename: '', description: '', permissions: [] }
      this.dialogVisible = true
      this.$nextTick(() => this.$refs.form && this.$refs.form.clearValidate())
    },
    openEdit(row) {
      this.editing = true
      this.form = {
        rolename: row.rolename,
        description: row.description || '',
        permissions: (row.permissions || []).slice()
      }
      this.dialogVisible = true
      this.$nextTick(() => this.$refs.form && this.$refs.form.clearValidate())
    },
    has(key) {
      return this.form.permissions.indexOf(key) >= 0
    },
    togglePoint(key, checked) {
      const idx = this.form.permissions.indexOf(key)
      if (checked && idx < 0) this.form.permissions.push(key)
      if (!checked && idx >= 0) this.form.permissions.splice(idx, 1)
    },
    moduleCount(m) {
      return (m.points || []).filter((p) => this.has(p.key)).length
    },
    moduleChecked(m) {
      return this.moduleCount(m) === (m.points || []).length && this.moduleCount(m) > 0
    },
    modulePartial(m) {
      const n = this.moduleCount(m)
      return n > 0 && n < (m.points || []).length
    },
    toggleModule(m, checked) {
      ;(m.points || []).forEach((p) => this.togglePoint(p.key, !!checked))
    },
    async submit() {
      const ok = await new Promise((resolve) => {
        this.$refs.form.validate((valid) => resolve(valid))
      })
      if (!ok) return
      this.saving = true
      try {
        if (this.editing) {
          await modRolePerms(this.form)
        } else {
          await addRole(this.form)
        }
        this.$message({ message: this.editing ? '权限已更新' : '角色已创建', type: 'success' })
        this.dialogVisible = false
        await this.load()
      } catch (e) {
        /* 错误提示由请求拦截器展示 */
      } finally {
        this.saving = false
      }
    },
    async remove(row) {
      try {
        await this.$confirm(
          `确认删除角色「${row.rolename}」？删除后挂在这个角色上的账号会失去全部权限。`,
          '删除确认',
          { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' }
        )
      } catch (e) {
        return
      }
      try {
        await delRole(row.rolename)
        this.$message({ message: '角色已删除', type: 'success' })
        await this.load()
      } catch (e) {
        /* 错误提示由请求拦截器展示 */
      }
    }
  }
}
</script>

<style scoped>
.perm-matrix {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: 10px;
  max-height: 46vh;
  overflow-y: auto;
  width: 100%;
}
.perm-group {
  border: 1px solid var(--c2-border);
  border-radius: 6px;
  padding: 10px 12px;
  background: rgba(255, 255, 255, 0.015);
}
.pg-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding-bottom: 6px;
  margin-bottom: 4px;
  border-bottom: 1px solid var(--c2-border);
  font-weight: 600;
}
.pg-count {
  font-size: 11.5px;
  font-weight: 400;
}
.pg-item {
  display: block;
  margin-top: 6px;
}
.pg-key {
  color: var(--c2-text-4);
  font-size: 11px;
  margin-left: 4px;
}
.empty-tip {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 40px 0;
  color: var(--c2-text-3);
  font-size: 12.5px;
}
.role-cards {
  display: flex;
  flex-direction: column;
}
.role-card {
  padding: 12px 14px;
  border-bottom: 1px solid var(--c2-border);
}
.role-card:last-child {
  border-bottom: none;
}
.rc-head {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.rc-count {
  margin-left: auto;
  font-size: 11.5px;
  color: var(--c2-text-3);
}
.rc-desc {
  margin-top: 6px;
  font-size: 12.5px;
}
.rc-actions {
  margin-top: 8px;
}
</style>
