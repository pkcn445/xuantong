<template>
  <el-dialog
    v-model="visible"
    :width="dialogWidth"
    top="5vh"
    append-to-body
    destroy-on-close
    class="worker-console-dialog"
    :close-on-click-modal="false"
  >
    <template #header>
      <div class="wc-head">
        <span class="wc-title">节点控制台</span>
        <span class="wc-node mono">{{ worker && worker.name }}</span>
        <el-tag v-if="worker && worker.spec" size="small" type="info" class="wc-spec">{{ worker.spec }}</el-tag>
      </div>
    </template>

    <div class="wc-body">
      <!-- 终端屏区：行式滚动输出 -->
      <div ref="screen" class="wc-screen mono">
        <div v-for="(line, i) in lines" :key="i" class="wc-line" :class="'k-' + line.kind">{{ line.text }}</div>
        <div v-if="!lines.length" class="wc-line k-sys">（等待输出…）</div>
      </div>

      <!-- 输入行：prompt + 单行输入 -->
      <div class="wc-input-row">
        <span class="wc-prompt mono">{{ prompt }}</span>
        <input
          ref="input"
          v-model="input"
          class="wc-input mono"
          type="text"
          maxlength="4096"
          autocomplete="off"
          spellcheck="false"
          :disabled="busy"
          :placeholder="busy ? '执行中…' : '输入命令后回车（help 查看命令，↑/↓ 切历史）'"
          @keydown.enter.prevent="submit"
          @keydown.up.prevent="historyPrev"
          @keydown.down.prevent="historyNext"
          @keydown.ctrl.l.prevent="clearScreen"
        />
        <el-button size="small" :disabled="busy" @click="submit">发送</el-button>
        <el-button size="small" :disabled="busy" @click="clearScreen">清屏</el-button>
      </div>
    </div>

    <template #footer>
      <div class="wc-foot">
        <span class="text-3">命令由节点开发者定义 · 输出不写执行日志</span>
        <el-button size="small" @click="visible = false">关闭</el-button>
      </div>
    </template>
  </el-dialog>
</template>

<script>
import responsive from '@/mixins/responsive'
import { execWorkerConsole } from '@/api/workers'

const BANNER_NOTE = '输入 help 查看可用命令；命令集由本节点开发者定义。'

/**
 * 监听器节点的行式控制台弹窗。
 *
 * 打开即自动执行一次 help；命令回显（in）/输出（out）/失败原因（err）/
 * 系统提示（sys）四类行分色渲染。执行期间输入置忙，防止同一会话并发提交
 * （节点侧允许多条命令并发，但终端语义是串行会话）。
 */
export default {
  name: 'WorkerConsoleDialog',
  mixins: [responsive],
  props: {
    /** v-model 控制显隐 */
    modelValue: { type: Boolean, default: false },
    /** 目标节点（至少含 name；spec/version 用于横幅） */
    worker: { type: Object, default: null }
  },
  emits: ['update:modelValue'],
  data() {
    return {
      lines: [],
      input: '',
      busy: false,
      history: [],
      histIdx: -1,
      draft: ''
    }
  },
  computed: {
    visible: {
      get() {
        return this.modelValue
      },
      set(v) {
        this.$emit('update:modelValue', v)
      }
    },
    prompt() {
      return (this.worker && this.worker.name ? this.worker.name : 'listener') + ' >'
    },
    dialogWidth() {
      return this.isMobile ? '94%' : '720px'
    }
  },
  watch: {
    // immediate：组件首次挂载就处于打开态时（如父级条件渲染）同样要走引导
    modelValue: {
      immediate: true,
      handler(v) {
        if (v) this.bootstrap()
      }
    }
  },
  methods: {
    /** 打开时重置并自动跑一次 help：立即可见节点能力，未升级节点立刻见降级提示。 */
    bootstrap() {
      this.lines = []
      this.input = ''
      this.history = []
      this.histIdx = -1
      const w = this.worker || {}
      this.push('sys', `已连接节点 ${w.name || '-'}（${w.spec || '未知协议'} · v${w.version || '?'}）`)
      this.push('sys', BANNER_NOTE)
      this.run('help', false)
      this.focus()
    },
    focus() {
      this.$nextTick(() => {
        if (this.$refs.input) this.$refs.input.focus()
      })
    },
    submit() {
      const cmd = (this.input || '').trim()
      if (!cmd || this.busy) return
      this.input = ''
      this.run(cmd)
    },
    /**
     * 执行一条命令并渲染结果。record=false 时不进历史（打开弹窗自动跑的
     * help 不是操作员敲的，不该被 ↑ 翻到）。
     */
    async run(cmd, record = true) {
      const name = this.worker && this.worker.name
      if (!name) return
      this.push('in', `${this.prompt} ${cmd}`)
      this.busy = true
      try {
        const res = await execWorkerConsole(name, cmd)
        if (res.output) {
          String(res.output).split('\n').forEach((l) => this.push('out', l))
        } else if (res.ok) {
          this.push('sys', '（命令无输出）')
        }
        if (!res.ok && res.message) this.push('err', res.message)
      } catch (e) {
        // 传输失败/未升级降级提示：终端内渲染，不弹全局错误
        this.push('err', (e && e.message) || '执行失败')
      } finally {
        this.busy = false
        if (record) this.history.push(cmd)
        this.histIdx = -1
        this.draft = ''
        this.scroll()
        this.focus()
      }
    },
    push(kind, text) {
      this.lines.push({ kind, text: String(text == null ? '' : text) })
      this.scroll()
    },
    scroll() {
      this.$nextTick(() => {
        const el = this.$refs.screen
        if (el) el.scrollTop = el.scrollHeight
      })
    },
    clearScreen() {
      this.lines = []
    },
    historyPrev() {
      if (!this.history.length) return
      if (this.histIdx === -1) {
        this.draft = this.input
        this.histIdx = this.history.length - 1
      } else if (this.histIdx > 0) {
        this.histIdx--
      }
      this.input = this.history[this.histIdx]
    },
    historyNext() {
      if (this.histIdx === -1) return
      this.histIdx++
      if (this.histIdx >= this.history.length) {
        this.histIdx = -1
        this.input = this.draft
      } else {
        this.input = this.history[this.histIdx]
      }
    }
  }
}
</script>

<style scoped>
.wc-head {
  display: flex;
  align-items: center;
  gap: 9px;
  min-width: 0;
}
.wc-title {
  font-size: 14px;
  font-weight: 600;
  color: var(--c2-text);
}
.wc-node {
  font-size: 12px;
  color: var(--c2-text-3);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.wc-spec {
  flex: none;
}
.wc-screen {
  background: #05080c;
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius-sm);
  height: 46vh;
  min-height: 260px;
  overflow: auto;
  padding: 10px 12px;
  font-size: 12.5px;
  line-height: 1.65;
  white-space: pre-wrap;
  word-break: break-all;
}
.wc-line.k-in {
  color: #12d89a;
}
.wc-line.k-out {
  color: #e6ecf5;
}
.wc-line.k-err {
  color: #e5484d;
}
.wc-line.k-sys {
  color: #7d8aa0;
}
.wc-input-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 10px;
}
.wc-prompt {
  flex: none;
  color: #12d89a;
  font-size: 12.5px;
  max-width: 30%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.wc-input {
  flex: 1;
  min-width: 0;
  background: #05080c;
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius-sm);
  color: #e6ecf5;
  font-size: 12.5px;
  padding: 7px 10px;
  outline: none;
}
.wc-input:focus {
  border-color: var(--c2-primary);
}
.wc-input:disabled {
  opacity: 0.55;
}
.wc-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  font-size: 12px;
}

@media (max-width: 640px) {
  .wc-screen {
    height: 52vh;
    font-size: 12px;
  }
  .wc-prompt {
    display: none;
  }
}
</style>
