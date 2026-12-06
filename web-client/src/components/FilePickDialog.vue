<template>
  <el-dialog
    :title="title"
    v-model="visible"
    width="720px"
    append-to-body
    @open="onOpen"
  >
    <div class="bar-row">
      <el-input
        v-model="keyword"
        size="small"
        placeholder="按名称过滤"
        prefix-icon="el-icon-search"
        style="width: 220px"
        clearable
      />
      <el-button size="small" icon="el-icon-refresh" @click="load">刷新</el-button>
      <span class="text-3" style="font-size: 12px">共 {{ filtered.length }} 项</span>
    </div>

    <el-table
      v-loading="loading"
      :data="paged"
      size="small"
      empty-text=" "
      style="width: 100%; margin-top: 10px"
      height="360"
      highlight-current-row
      @current-change="onPick"
    >
      <el-table-column label="文件名" min-width="260">
        <template #default="{ row }">
          <span class="mono ellipsis">{{ row.name }}</span>
        </template>
      </el-table-column>
      <el-table-column label="大小" width="110">
        <template #default="{ row }">
          <span class="mono text-3">{{ row.sizeText }}</span>
        </template>
      </el-table-column>
      <el-table-column label="上传者" width="110">
        <template #default="{ row }">
          <span class="mono">{{ row.user || '-' }}</span>
        </template>
      </el-table-column>
      <el-table-column label="上传时间" width="170">
        <template #default="{ row }">
          <span class="mono text-3">{{ row.timeText }}</span>
        </template>
      </el-table-column>
    </el-table>

    <div v-if="!loading && !filtered.length" class="empty-tip">
      <el-icon><FolderOpened /></el-icon>
      <span>{{ keyword ? '没有匹配的文件' : '该节点的文件存储分区暂无文件' }}</span>
    </div>

    <div v-if="filtered.length > pageSize" class="pick-pager">
      <el-pagination
        background
        size="small"
        layout="total, prev, pager, next"
        :total="filtered.length"
        v-model:current-page="page"
        v-model:page-size="pageSize"
      />
    </div>

    <template #footer><div>
      <el-button size="small" @click="visible = false">取消</el-button>
      <el-button size="small" type="primary" :disabled="!current" @click="confirm">确定</el-button>
    </div></template>
  </el-dialog>
</template>

<script>
import { listFiles } from '@/api/files'

export default {
  name: 'FilePickDialog',
  props: {
    // 目标文件管理节点（台账里的节点名）
    fileWorkerId: { type: String, default: '' },
    title: { type: String, default: '选择文件' }
  },
  data() {
    return {
      visible: false,
      loading: false,
      keyword: '',
      list: [],
      current: null,
      // 文件存储分区可能有上千个对象：只渲染当前页
      page: 1,
      pageSize: 50
    }
  },
  computed: {
    filtered() {
      const k = (this.keyword || '').trim().toLowerCase()
      if (!k) return this.list
      return this.list.filter((f) => String(f.name || f.filename || '').toLowerCase().includes(k))
    },
    paged() {
      const start = (this.page - 1) * this.pageSize
      return this.filtered.slice(start, start + this.pageSize)
    }
  },
  watch: {
    keyword() {
      this.page = 1
      // 过滤后看不见的行不能还留在「已选」里
      this.current = null
    },
    page() {
      this.current = null
    },
    pageSize() {
      this.page = 1
      this.current = null
    }
  },
  methods: {
    open() {
      this.visible = true
    },
    onOpen() {
      this.keyword = ''
      this.current = null
      this.page = 1
      this.load()
    },
    async load() {
      if (!this.fileWorkerId) {
        this.list = []
        return
      }
      this.loading = true
      try {
        this.list = await listFiles(this.fileWorkerId)
      } catch (e) {
        this.list = []
      } finally {
        this.loading = false
      }
    },
    onPick(row) {
      this.current = row || null
    },
    confirm() {
      if (!this.current) return
      this.visible = false
      this.$emit('confirm', {
        key: this.current.downloadKey || this.current.id,
        filename: this.current.name
      })
    }
  }
}
</script>

<style scoped>
.bar-row {
  display: flex;
  align-items: center;
  gap: 9px;
}
.empty-tip {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 9px;
  padding: 22px 0;
  color: var(--c2-text-3);
  font-size: 12.5px;
}
.pick-pager {
  display: flex;
  justify-content: flex-end;
  padding-top: 8px;
}
.empty-tip i {
  font-size: 20px;
  opacity: 0.6;
}
.ellipsis {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  display: inline-block;
  max-width: 100%;
}

@media (max-width: 640px) {
  .bar-row {
    flex-wrap: wrap;
  }
  .bar-row > .el-input {
    width: 100% !important;
  }
}
</style>
