<template>
  <el-dialog
    class="terminal-dialog"
    title="超级终端"
    v-model="innerVisible"
    fullscreen
    :close-on-click-modal="false"
    :before-close="onBeforeClose"
    @open="onDialogOpen"
  >
    <!-- 建立会话：选终端节点 + 可执行路径 -->
    <div v-if="!connected" class="setup">
      <el-form label-width="96px" size="small">
        <el-form-item label="终端节点">
          <el-select
            v-model="workerName"
            filterable
            placeholder="选择一个可用的终端节点"
            style="width: 320px"
          >
            <el-option
              v-for="w in ptyNodes"
              :key="w.key || w.id"
              :label="w.name + (w.online ? '' : '（离线）')"
              :value="w.name"
              :disabled="!w.online"
            />
          </el-select>
          <span class="text-3 setup-hint">
            浏览器将直连该终端节点，被控端经 0xB3 任务接入同一节点，字节流不经 master
          </span>
        </el-form-item>
        <el-form-item label="可执行路径">
          <el-input v-model="execPath" class="mono" placeholder="/bin/bash" style="width: 320px" />
          <span class="text-3 setup-hint">被控端上启动的本地终端程序</span>
        </el-form-item>
      </el-form>

      <div class="setup-actions">
        <el-button type="primary" icon="el-icon-link" :loading="connecting" @click="connect">
          建立会话
        </el-button>
        <el-button @click="innerVisible = false">取消</el-button>
      </div>

      <div v-if="statusText" class="setup-status">
        <el-alert :title="statusText" :type="statusType" :closable="false" show-icon />
      </div>
    </div>

    <!-- 已连接：xterm 承载终端 -->
    <div v-else class="live">
      <div class="live-bar">
        <span class="dot" :class="socketReady ? 'online' : 'offline'" />
        <span class="live-node mono">{{ workerName || '-' }}</span>
        <span class="text-3 mono live-meta">{{ execPath }}</span>
        <el-tag size="small" :type="socketReady ? 'success' : 'danger'" class="live-tag">
          {{ socketReady ? '已连接' : '已断开' }}
        </el-tag>
        <div class="live-actions">
          <el-button size="small" icon="el-icon-refresh" @click="reconnect">重连</el-button>
          <el-button size="small" icon="el-icon-close" @click="innerVisible = false">关闭</el-button>
        </div>
      </div>
      <div class="term-host" ref="termHost"></div>
    </div>
  </el-dialog>
</template>

<script>
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { createPtySession } from '@/api/hosts'

/**
 * 超级终端面板。
 *
 * 会话由 master 编排（POST /c2/pty）：master 向所选终端节点申请会话，
 * 经主机所属监听器节点给被控端下发 0xB3（终端地址|会话密钥|可执行路径），
 * 再把操作员凭证回给本组件。浏览器凭凭证直连终端节点的 WebSocket 端点，
 * 与被控端各持一条连接，由终端节点对接成双向管道——字节流不经 master。
 */
export default {
  name: 'TerminalDialog',
  props: {
    value: { type: Boolean, default: false },
    // 目标主机视图模型（需要 id / osType）
    host: { type: Object, default: () => ({}) }
  },
  data() {
    return {
      innerVisible: this.value,
      workerName: '',
      execPath: '',
      connecting: false,
      connected: false,
      socketReady: false,
      statusText: '',
      statusType: 'info',
      term: null,
      fitAddon: null,
      ws: null
    }
  },
  computed: {
    ptyNodes() {
      return this.$store.getters.terminalNodes || []
    }
  },
  watch: {
    value(val) {
      this.innerVisible = val
    },
    innerVisible(val) {
      this.$emit('input', val)
      if (!val) this.teardown()
    }
  },
  methods: {
    async onDialogOpen() {
      // 终端节点台账可能尚未加载或在线状态已过期，打开时先刷新
      await this.$store.dispatch('ensureWorkers').catch(() => {})
      const nodes = this.ptyNodes
      if (!this.workerName || !nodes.some((w) => w.name === this.workerName && w.online)) {
        const online = nodes.find((w) => w.online)
        this.workerName = online ? online.name : ''
      }
      if (!nodes.some((w) => w.online)) {
        this.statusText =
          nodes.length ? '台账中的终端节点都不在线，请先在节点管理探活' : '台账中还没有终端节点'
        this.statusType = 'warning'
      } else {
        this.statusText = ''
      }
      if (!this.execPath) {
        this.execPath = this.isWindows() ? 'cmd.exe' : '/bin/bash'
      }
    },
    isWindows() {
      return String((this.host && this.host.osType) || '').toLowerCase().indexOf('win') >= 0
    },
    async connect() {
      if (!this.host || !this.host.id) {
        this.$message({ message: '缺少主机信息', type: 'warning' })
        return
      }
      if (!this.workerName) {
        this.$message({ message: '请选择一个可用的终端节点', type: 'warning' })
        return
      }
      const node = this.ptyNodes.find((w) => w.name === this.workerName)
      if (!node || !node.online) {
        this.$message({ message: '所选终端节点不在线，请先探活', type: 'warning' })
        return
      }
      this.connecting = true
      this.statusText = ''
      try {
        const res = await createPtySession(this.host.id, this.workerName, this.execPath)
        if (!res.wsAddr || !res.operatorToken) {
          this.statusText = res.message || '终端节点未返回会话信息'
          this.statusType = 'error'
          return
        }
        this.openSocket(res.wsAddr, res.operatorToken)
      } catch (e) {
        this.statusText = (e && e.message) || '会话建立失败'
        this.statusType = 'error'
      } finally {
        this.connecting = false
      }
    },
    reconnect() {
      this.teardown()
      this.connect()
    },
    /** 打开浏览器侧连接：终端端点 + 操作员凭证（type=c）。 */
    openSocket(wsAddr, operatorToken) {
      const url = wsAddr + '?type=c&key=' + encodeURIComponent(operatorToken)
      // 先切到终端面板，容器渲染后再挂 xterm（ref 在 v-if 分支里才有）
      this.connected = true
      this.$nextTick(() => {
        this.mountTerminal()
        this.openWebSocket(url)
      })
    },
    /** 建立 WebSocket 并接上 xterm 的输入输出。 */
    openWebSocket(url) {
      let ws
      try {
        ws = new WebSocket(url)
      } catch (e) {
        this.statusText = '无法建立浏览器连接：' + (e && e.message ? e.message : e)
        this.statusType = 'error'
        return
      }
      this.ws = ws
      // 输入走文本帧：原件原样发给终端节点，由它加密后转给后门；
      // 输出走二进制帧（见 onmessage），保证任意字节都能原样到达 xterm。
      ws.binaryType = 'arraybuffer'
      if (this.term) {
        this.term.onData((data) => {
          if (this.ws && this.ws.readyState === WebSocket.OPEN) {
            this.ws.send(data)
          }
        })
      }
      ws.onopen = () => {
        this.socketReady = true
        this.statusText = ''
        if (this.term) {
          this.term.focus()
          // 首次连接把当前面板行列同步给被控端 PTY（SSH 的 SIGWINCH 语义）
          this.sendResize(this.term.cols, this.term.rows)
        }
      }
      ws.onmessage = (ev) => {
        if (!this.term) return
        // 终端输出是原始字节（BinaryMessage）。xterm.write 原生接受
        // Uint8Array，由它做 UTF-8 解码并对非法字节做替换，不会因为
        // 二进制输出把 WebSocket 连接踢掉。
        const data = ev.data
        if (typeof data === 'string') {
          this.term.write(data)
        } else if (data instanceof ArrayBuffer) {
          this.term.write(new Uint8Array(data))
        } else if (typeof Blob !== 'undefined' && data instanceof Blob) {
          data.arrayBuffer().then((buf) => {
            if (this.term) this.term.write(new Uint8Array(buf))
          })
        }
      }
      ws.onerror = () => {
        this.statusText = '终端连接异常'
        this.statusType = 'error'
      }
      ws.onclose = () => {
        this.socketReady = false
        if (this.term) this.term.write('\r\n\x1b[31m[连接已断开]\x1b[0m\r\n')
      }
    },
    /** 挂载 xterm 实例（每次连接前重建，避免残留上一次会话的画面）。 */
    mountTerminal() {
      this.disposeTerminal()
      const host = this.$refs.termHost
      if (!host) return
      const term = new Terminal({
        cursorBlink: true,
        fontSize: 13,
        fontFamily: 'JetBrains Mono, SFMono-Regular, Consolas, monospace',
        theme: {
          background: '#05080c',
          foreground: '#e6ecf5',
          cursor: '#12d89a',
          selectionBackground: 'rgba(18,216,154,0.28)'
        }
      })
      const fit = new FitAddon()
      term.loadAddon(fit)
      term.open(host)
      this.term = term
      this.fitAddon = fit
      // 面板尺寸变化（窗口缩放 / fit）时同步给被控端 PTY。
      // 控制帧用二进制帧，不占用终端输入通道。
      this._resizeDisposable = term.onResize(({ cols, rows }) => this.sendResize(cols, rows))
      this.$nextTick(() => this.fit())
    },
    /** 发送窗口尺寸控制帧：pty_worker 转成 Ping 载荷下发给后门。 */
    sendResize(cols, rows) {
      if (!this.ws || this.ws.readyState !== WebSocket.OPEN) return
      if (!cols || !rows) return
      try {
        this.ws.send(new TextEncoder().encode(JSON.stringify({ t: 'resize', c: cols, r: rows })))
      } catch (e) {
        /* 控制帧发送失败不影响终端数据通道 */
      }
    },
    fit() {
      if (!this.fitAddon || !this.term) return
      try {
        this.fitAddon.fit()
      } catch (e) {
        /* 容器尚未布局完成时忽略 */
      }
    },
    disposeTerminal() {
      if (this._resizeDisposable) {
        try {
          this._resizeDisposable.dispose()
        } catch (e) {
          /* ignore */
        }
        this._resizeDisposable = null
      }
      if (this.term) {
        try {
          this.term.dispose()
        } catch (e) {
          /* ignore */
        }
      }
      this.term = null
      this.fitAddon = null
    },
    teardown() {
      if (this.ws) {
        try {
          this.ws.close()
        } catch (e) {
          /* ignore */
        }
      }
      this.ws = null
      this.socketReady = false
      this.connected = false
      this.disposeTerminal()
    },
    onBeforeClose(done) {
      this.teardown()
      done()
    }
  },
  mounted() {
    this._resize = () => this.fit()
    window.addEventListener('resize', this._resize)
  },
  beforeUnmount() {
    window.removeEventListener('resize', this._resize)
    this.teardown()
  }
}
</script>

<style scoped>
.setup {
  padding: 8px 4px;
}
.setup-hint {
  margin-left: 10px;
  font-size: 12px;
}
.setup-actions {
  margin-top: 6px;
  padding-left: 96px;
}
.setup-status {
  margin-top: 14px;
  max-width: 640px;
}
.live {
  display: flex;
  flex-direction: column;
  height: calc(100vh - 150px);
  height: calc(100dvh - 150px);
}
.live-bar {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 12px;
  background: var(--c2-panel-2);
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius-sm);
  margin-bottom: 10px;
}
.live-bar .dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  flex: none;
  background: var(--c2-text-4);
}
.live-bar .dot.online {
  background: var(--c2-primary);
  box-shadow: 0 0 0 2px var(--c2-primary-a);
}
.live-node {
  font-size: 13px;
  color: var(--c2-text);
}
.live-meta {
  font-size: 12px;
}
.live-tag {
  margin-left: 2px;
}
.live-actions {
  margin-left: auto;
  display: flex;
  gap: 8px;
}
.term-host {
  flex: 1;
  min-height: 0;
  background: #05080c;
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius-sm);
  padding: 6px 8px;
  overflow: hidden;
}

@media (max-width: 720px) {
  .live-bar {
    flex-wrap: wrap;
    gap: 6px 8px;
    padding: 8px 10px;
  }
  .live-meta {
    display: none;
  }
  .live-actions {
    width: 100%;
    margin-left: 0;
    justify-content: flex-end;
  }
  .live {
    height: calc(100vh - 120px);
    height: calc(100dvh - 120px);
  }
  .term-host {
    padding: 4px;
  }
}

@media (max-width: 640px) {
  .setup {
    padding: 0;
  }
  .setup :deep(.el-input),
  .setup :deep(.el-select) {
    width: 100% !important;
  }
  .setup-hint {
    display: block;
    margin: 5px 0 0;
    line-height: 1.5;
  }
  .setup-actions {
    padding-left: 0;
    display: flex;
    gap: 8px;
  }
  .setup-actions .el-button + .el-button {
    margin-left: 0;
  }
  .setup-status {
    max-width: none;
  }
}
</style>
