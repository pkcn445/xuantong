<template>
  <el-dialog
    class="terminal-dialog"
    title="NC 终端"
    v-model="innerVisible"
    fullscreen
    :close-on-click-modal="false"
    :before-close="onBeforeClose"
    @open="onDialogOpen"
  >
    <!-- 建立会话：申请一次性凭证 -->
    <div v-if="!connected" class="setup">
      <el-form label-width="96px" size="small">
        <el-form-item label="NC 节点">
          <el-input :model-value="worker || '-'" disabled />
        </el-form-item>
        <el-form-item label="反弹主机">
          <el-input :model-value="hostLabel" disabled />
        </el-form-item>
        <el-form-item label="回车换行">
          <el-select v-model="enterMode" size="small" style="width: 150px" @change="saveEnterMode">
            <el-option label="LF（Linux）" value="lf" />
            <el-option label="CR（原始）" value="cr" />
            <el-option label="CRLF（Windows）" value="crlf" />
          </el-select>
          <span class="text-3 setup-hint">
            Windows cmd / nc.exe 一般选 CRLF；Linux 与多数 PowerShell 反弹选 LF。
          </span>
        </el-form-item>
        <el-form-item label="输出编码">
          <el-select v-model="outputEncoding" size="small" style="width: 150px" @change="saveEncodingPref">
            <el-option label="UTF-8" value="utf-8" />
            <el-option label="GBK（中文 cmd）" value="gbk" />
            <el-option label="UTF-16LE" value="utf-16le" />
          </el-select>
          <span class="text-3 setup-hint">
            中文 Windows cmd 常见 GBK；PowerShell 的 Unicode 输出选 UTF-16LE。
          </span>
        </el-form-item>
      </el-form>

      <div v-if="statusText" class="setup-status">
        <el-alert :title="statusText" :type="statusType" :closable="false" show-icon />
      </div>

      <div class="setup-actions">
        <el-button type="primary" icon="el-icon-link" :loading="connecting" @click="connect">
          建立会话
        </el-button>
        <el-button @click="innerVisible = false">取消</el-button>
      </div>
    </div>

    <!-- 已连接：xterm 承载终端 -->
    <div v-else class="live">
      <div class="live-bar">
        <span class="dot" :class="socketReady ? 'online' : 'offline'" />
        <span class="live-node mono">{{ worker || '-' }}</span>
        <span class="text-3 mono live-meta">{{ hostLabel }}</span>
        <el-tag size="small" :type="socketReady ? 'success' : 'danger'" class="live-tag">
          {{ socketReady ? '已连接' : '已断开' }}
        </el-tag>
        <div class="live-actions">
          <div class="terminal-opts">
            <span class="opt-label">回车</span>
            <el-select v-model="enterMode" size="small" class="opt-select" @change="saveEnterMode">
              <el-option label="LF" value="lf" />
              <el-option label="CR" value="cr" />
              <el-option label="CRLF" value="crlf" />
            </el-select>
            <span class="opt-label">编码</span>
            <el-select v-model="outputEncoding" size="small" class="opt-select" @change="saveEncodingPref">
              <el-option label="UTF-8" value="utf-8" />
              <el-option label="GBK" value="gbk" />
              <el-option label="UTF-16LE" value="utf-16le" />
            </el-select>
            <el-switch v-model="outputCRLF" active-text="输出补 CR" @change="saveOutputPref" />
          </div>
          <el-button size="small" icon="el-icon-refresh" @click="reconnect">重连</el-button>
          <el-button size="small" icon="el-icon-close" @click="innerVisible = false">关闭</el-button>
        </div>
      </div>
      <div v-if="statusText" class="live-status">
        <el-alert :title="statusText" :type="statusType" :closable="false" show-icon />
      </div>
      <div class="live-hint text-3">
        关闭面板只会断开操作员，不会终止反弹 shell；如需终止，请回列表点击“下线”。
      </div>
      <div class="term-host" ref="termHost"></div>
    </div>
  </el-dialog>
</template>

<script>
import { Terminal } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { createNcSession } from '@/api/nc'

const NEWLINE_PREF_KEY = 'xuantong.nc.newlineLF' // 旧版开关，仅用于迁移
const ENTER_MODE_PREF_KEY = 'xuantong.nc.enterMode'
const OUTPUT_ENCODING_PREF_KEY = 'xuantong.nc.outputEncoding'
const OUTPUT_CRLF_PREF_KEY = 'xuantong.nc.outputCRLF'

/**
 * NC 终端面板。
 *
 * master 校验控制台会话后向所选 nc 节点申请一次性操作员凭证；浏览器凭凭证
 * 直连 nc 节点的 WebSocket 端点，与裸 TCP 反弹连接对接。字节流不经过 master。
 *
 * 与 pty 终端的关键差异：
 *   - 没有 PTY，不发送窗口尺寸控制帧；
 *   - worker 不解释魔术字符串 "exit"；关闭面板只 detach，不杀 shell；
 *   - 输入走文本帧、输出走二进制帧，避免任意字节被文本编码破坏。
 */
export default {
  name: 'NcTerminalDialog',
  props: {
    value: { type: Boolean, default: false },
    // 目标 nc 节点名
    worker: { type: String, default: '' },
    // 目标主机视图模型（需要 id / remoteIp / remotePort）
    host: { type: Object, default: () => ({}) }
  },
  data() {
    return {
      innerVisible: this.value,
      connecting: false,
      connected: false,
      socketReady: false,
      statusText: '',
      statusType: 'info',
      // 回车发送：lf（Linux）/ cr（原始）/ crlf（Windows cmd）
      enterMode: 'lf',
      // 输出编码：utf-8 / gbk / utf-16le
      outputEncoding: 'utf-8',
      // 裸 nc 不是 TTY，远端通常只发 LF；xterm 需要 CRLF 才能回到行首。
      outputCRLF: true,
      lastOutputByte: 0,
      decoder: null,
      decoderEncoding: '',
      term: null,
      fitAddon: null,
      ws: null,
      // 会话代次：关闭/重连时递增，丢弃尚未返回的旧申请结果。
      sessionSeq: 0
    }
  },
  computed: {
    hostLabel() {
      const h = this.host || {}
      if (!h.remoteIp) return '-'
      return h.remoteIp + (h.remotePort ? ':' + h.remotePort : '')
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
    onDialogOpen() {
      this.statusText = ''
      this.statusType = 'info'
      // 打开即申请会话；失败时停留在 setup 面板，可点按钮重试。
      this.connect()
    },
    async connect() {
      const host = this.host || {}
      if (!host.id) {
        this.statusText = '缺少主机信息'
        this.statusType = 'warning'
        return
      }
      if (!this.worker) {
        this.statusText = '缺少 NC 节点'
        this.statusType = 'warning'
        return
      }
      this.teardown()
      const seq = ++this.sessionSeq
      this.connecting = true
      this.statusText = ''
      try {
        const res = await createNcSession(this.worker, host.id)
        if (seq !== this.sessionSeq || !this.innerVisible) return
        if (!res.wsAddr || !res.operatorToken) {
          this.statusText = res.message || 'NC 节点未返回会话信息'
          this.statusType = 'error'
          return
        }
        this.openSocket(res.wsAddr, res.operatorToken, seq)
      } catch (e) {
        if (seq !== this.sessionSeq) return
        this.statusText = (e && e.message) || '会话建立失败'
        this.statusType = 'error'
      } finally {
        if (seq === this.sessionSeq) this.connecting = false
      }
    },
    reconnect() {
      this.connect()
    },
    /** 打开浏览器侧连接：终端端点 + 一次性操作员凭证。 */
    openSocket(wsAddr, operatorToken, seq) {
      if (seq !== this.sessionSeq || !this.innerVisible) return
      const url = wsAddr + '?type=c&key=' + encodeURIComponent(operatorToken)
      this.connected = true
      this.$nextTick(() => {
        this.mountTerminal()
        this.openWebSocket(url)
      })
    },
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
      ws.binaryType = 'arraybuffer'
      if (this.term) {
        this.term.onData((data) => {
          if (!this.ws || this.ws.readyState !== WebSocket.OPEN) return
          this.ws.send(this.normalizeInput(data))
        })
      }
      ws.onopen = () => {
        if (this.ws !== ws) return
        this.socketReady = true
        this.statusText = ''
        if (this.term) this.term.focus()
      }
      ws.onmessage = (ev) => {
        if (this.ws !== ws || !this.term) return
        const data = ev.data
        if (typeof data === 'string') {
          this.writeOutput(data)
        } else if (data instanceof ArrayBuffer) {
          this.writeOutput(new Uint8Array(data))
        } else if (typeof Blob !== 'undefined' && data instanceof Blob) {
          data.arrayBuffer().then((buf) => {
            if (this.ws === ws) this.writeOutput(new Uint8Array(buf))
          })
        }
      }
      ws.onerror = () => {
        if (this.ws !== ws) return
        this.statusText = '终端连接异常'
        this.statusType = 'error'
      }
      ws.onclose = () => {
        // teardown / reconnect 会主动关闭旧连接；只处理当前连接的非预期断开。
        if (this.ws !== ws) return
        this.socketReady = false
        this.statusText = '与 NC 节点的连接已断开，反弹 shell 仍在目标主机上运行'
        this.statusType = 'warning'
        if (this.term) {
          this.term.write('\r\n\x1b[31m[连接已断开，反弹 shell 仍在目标主机上运行]\x1b[0m\r\n')
        }
      }
    },
    /** 按目标平台归一化 xterm 的回车（xterm 默认发 CR）。 */
    normalizeInput(data) {
      if (this.enterMode === 'cr') return data
      const s = String(data)
      if (this.enterMode === 'crlf') return s.replace(/\r\n|\r|\n/g, '\r\n')
      return s.replace(/\r\n|\r/g, '\n')
    },
    saveEnterMode() {
      try {
        window.localStorage.setItem(ENTER_MODE_PREF_KEY, this.enterMode)
      } catch (e) {
        /* 隐私模式下忽略 */
      }
    },
    saveOutputPref() {
      try {
        window.localStorage.setItem(OUTPUT_CRLF_PREF_KEY, this.outputCRLF ? '1' : '0')
      } catch (e) {
        /* 隐私模式下忽略 */
      }
    },
    saveEncodingPref() {
      try {
        window.localStorage.setItem(OUTPUT_ENCODING_PREF_KEY, this.outputEncoding)
      } catch (e) {
        /* 隐私模式下忽略 */
      }
      this.resetDecoder()
      this.lastOutputByte = 0
    },
    resetDecoder() {
      this.decoder = null
      this.decoderEncoding = ''
    },
    /** 按当前输出编码创建流式解码器；浏览器不支持时返回 null（回退字节直写）。 */
    ensureDecoder() {
      if (this.decoder && this.decoderEncoding === this.outputEncoding) {
        return this.decoder
      }
      try {
        this.decoder = new TextDecoder(this.outputEncoding)
        this.decoderEncoding = this.outputEncoding
      } catch (e) {
        this.decoder = null
        this.decoderEncoding = ''
      }
      return this.decoder
    },
    /**
     * 把终端输出交给 xterm。
     *
     * 裸 nc 远端没有 TTY，通常只输出 LF；xterm 收到 LF 只下移不回行首，
     * 会出现逐行缩进的阶梯状输出。这里按字节把「前面不是 CR 的 LF」补成 CRLF，
     * 同时保持 CRLF 原样、不破坏其他二进制字节。输出开关默认开启。
     */
    writeOutput(data) {
      if (!this.term) return
      if (typeof data === 'string') {
        const text = this.outputCRLF ? data.replace(/\r?\n/g, '\r\n') : data
        this.term.write(text)
        if (data.length) this.lastOutputByte = data.charCodeAt(data.length - 1)
        return
      }
      let bytes = data
      // 非 UTF-8 输出（中文 cmd 的 GBK / PowerShell 的 UTF-16LE）先流式解码，
      // 再按字符串补 CRLF；不能直接对 UTF-16 字节做 CRLF 字节替换。
      if (this.outputEncoding !== 'utf-8') {
        const dec = this.ensureDecoder()
        if (dec) {
          const text = dec.decode(bytes, { stream: true })
          this.term.write(this.outputCRLF ? text.replace(/\r?\n/g, '\r\n') : text)
          this.lastOutputByte = 0
          return
        }
      }
      if (this.outputCRLF) {
        bytes = this.normalizeOutputBytes(bytes)
      } else if (bytes.length) {
        this.lastOutputByte = bytes[bytes.length - 1]
      }
      this.term.write(bytes)
    },
    normalizeOutputBytes(bytes) {
      let prev = this.lastOutputByte
      let extra = 0
      for (let i = 0; i < bytes.length; i++) {
        const b = bytes[i]
        if (b === 0x0a && prev !== 0x0d) extra++
        prev = b
      }
      const out = new Uint8Array(bytes.length + extra)
      let j = 0
      prev = this.lastOutputByte
      for (let i = 0; i < bytes.length; i++) {
        const b = bytes[i]
        if (b === 0x0a && prev !== 0x0d) out[j++] = 0x0d
        out[j++] = b
        prev = b
      }
      if (bytes.length) this.lastOutputByte = bytes[bytes.length - 1]
      return out
    },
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
      this.$nextTick(() => this.fit())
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
      // 关闭/重连时让尚未返回的旧会话申请失效，避免在已关闭的面板里建立连接。
      this.sessionSeq++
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
      this.lastOutputByte = 0
      this.resetDecoder()
      this.disposeTerminal()
    },
    onBeforeClose(done) {
      this.teardown()
      done()
    }
  },
  mounted() {
    try {
      const savedEnter = window.localStorage.getItem(ENTER_MODE_PREF_KEY)
      if (savedEnter === 'lf' || savedEnter === 'cr' || savedEnter === 'crlf') {
        this.enterMode = savedEnter
      } else if (window.localStorage.getItem(NEWLINE_PREF_KEY) === '0') {
        // 兼容旧版“回车转 LF”开关：旧值 0 表示原样发送 CR。
        this.enterMode = 'cr'
      }
      const savedEncoding = window.localStorage.getItem(OUTPUT_ENCODING_PREF_KEY)
      if (savedEncoding === 'utf-8' || savedEncoding === 'gbk' || savedEncoding === 'utf-16le') {
        this.outputEncoding = savedEncoding
      }
      const savedOutput = window.localStorage.getItem(OUTPUT_CRLF_PREF_KEY)
      if (savedOutput === '0') this.outputCRLF = false
      if (savedOutput === '1') this.outputCRLF = true
    } catch (e) {
      /* ignore */
    }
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
  flex-wrap: wrap;
  gap: 10px;
  padding: 8px 12px;
  background: var(--c2-panel-2);
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius-sm);
  margin-bottom: 8px;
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
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.terminal-opts {
  display: flex;
  align-items: center;
  gap: 8px;
}
.opt-label {
  font-size: 12px;
  color: var(--c2-text-3);
  white-space: nowrap;
}
.opt-select {
  width: 96px;
}
.live-hint {
  font-size: 12px;
  padding: 0 2px 8px;
}
.live-status {
  margin-bottom: 8px;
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
  .terminal-opts {
    margin-right: auto;
    flex-wrap: wrap;
    gap: 4px 8px;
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
