<template>
  <div class="mcp-guide">
    <!-- 快速上手 -->
    <div class="guide-steps">
      <div v-for="(s, i) in steps" :key="i" class="gstep">
        <span class="gstep-no">{{ i + 1 }}</span>
        <div class="gstep-body">
          <div class="gstep-title">{{ s.title }}</div>
          <div class="gstep-desc">{{ s.desc }}</div>
        </div>
      </div>
    </div>

    <!-- 端点信息 -->
    <div class="ep-box">
      <div class="ep-row">
        <span class="ep-label">端点地址</span>
        <span class="ep-val mono">{{ endpoint }}</span>
        <el-button link size="small" icon="el-icon-document-copy" @click="copy(endpoint)">复制</el-button>
      </div>
      <div class="ep-row">
        <span class="ep-label">鉴权头</span>
        <span class="ep-val mono">{{ authHeader }}</span>
        <el-button link size="small" icon="el-icon-document-copy" @click="copy(authHeader)">复制</el-button>
      </div>
      <div class="ep-row">
        <span class="ep-label">传输</span>
        <span class="ep-val">Streamable HTTP（无状态 JSON-RPC 2.0）· 仅 POST；GET 返回 405</span>
      </div>
      <div class="ep-note">
        端点挂在 master 控制台根路径下，<b>不在</b> <span class="mono">/api/v1</span> 里，也不受控制台路径前缀影响。
        AI 工具所在的机器必须能直连该地址——若与当前控制台访问地址不是同一台机器，请把地址换成实际可达的内网 IP 或域名。
      </div>
    </div>

    <!-- 配置示例 -->
    <el-tabs v-model="tab" type="border-card" class="guide-tabs">
      <el-tab-pane label="Claude Code" name="claude">
        <div class="code-block">
          <div class="code-head">
            <span class="code-title">方式一 • 命令行添加（推荐）</span>
            <el-button link size="small" icon="el-icon-document-copy" @click="copy(claudeCli)">复制</el-button>
          </div>
          <pre class="code">{{ claudeCli }}</pre>
          <div class="code-desc">
            在 Claude Code 里执行；工具名（xuantong）与地址可自行替换。默认作用域是
            <span class="mono">local</span>（仅当前项目、仅当前用户），加 <span class="mono">--scope user</span>
            则对该用户的所有项目生效，加 <span class="mono">--scope project</span> 会写进项目根目录的
            <span class="mono">.mcp.json</span> 便于团队共享。
          </div>
        </div>

        <div class="code-block">
          <div class="code-head">
            <span class="code-title">方式二 • 直接写配置文件</span>
            <el-button link size="small" icon="el-icon-document-copy" @click="copy(claudeJson)">复制</el-button>
          </div>
          <pre class="code">{{ claudeJson }}</pre>
          <div class="code-desc">
            放进项目根目录的 <span class="mono">.mcp.json</span>（可提交到仓库，团队共享），或用户级
            <span class="mono">~/.claude.json</span> 的 <span class="mono">mcpServers</span> 字段。
            项目级配置首次使用时需在会话内确认一次，未确认前 <span class="mono">claude mcp list</span> 会显示
            <span class="mono">⏸ Pending approval</span>。
          </div>
        </div>

        <div class="code-block">
          <div class="code-head">
            <span class="code-title">验证连通性</span>
            <el-button link size="small" icon="el-icon-document-copy" @click="copy(verifyCmds)">复制</el-button>
          </div>
          <pre class="code">{{ verifyCmds }}</pre>
          <div class="code-desc">
            <span class="mono">claude mcp list</span> 会实际握手并报告连通状态；在 Claude Code 会话内输入
            <span class="mono">/mcp</span>（斜杠命令，不是 shell 命令）可打开面板，查看平台注册的工具清单并直接试调。
          </div>
        </div>
      </el-tab-pane>

      <el-tab-pane label="其他客户端" name="other">
        <div class="code-block">
          <div class="code-head">
            <span class="code-title">通用 HTTP 客户端配置</span>
            <el-button link size="small" icon="el-icon-document-copy" @click="copy(genericJson)">复制</el-button>
          </div>
          <pre class="code">{{ genericJson }}</pre>
          <div class="code-desc">
            Claude Desktop、Cursor、Cline 等客户端共用 <span class="mono">mcpServers</span> 结构，字段名以各家文档为准
            （部分客户端要求 <span class="mono">type</span> 写作 <span class="mono">http</span>，部分写作 <span class="mono">streamable-http</span>）。
          </div>
        </div>
        <div class="tip-box">
          <b>只支持 stdio 的客户端？</b>
          这类客户端需要先起一个本地桥接进程把 HTTP 端点转成 stdio（例如 mcp-proxy 一类的桥接工具），
          再把桥接命令写进客户端配置；桥接侧同样要带上 <span class="mono">Authorization</span> 头。
        </div>
      </el-tab-pane>

      <el-tab-pane label="自测与排错" name="curl">
        <div class="code-block">
          <div class="code-head">
            <span class="code-title">命令行自测 • 握手</span>
            <el-button link size="small" icon="el-icon-document-copy" @click="copy(curlInit)">复制</el-button>
          </div>
          <pre class="code">{{ curlInit }}</pre>
        </div>
        <div class="code-block">
          <div class="code-head">
            <span class="code-title">命令行自测 • 列出工具</span>
            <el-button link size="small" icon="el-icon-document-copy" @click="copy(curlTools)">复制</el-button>
          </div>
          <pre class="code">{{ curlTools }}</pre>
          <div class="code-desc">
            返回的工具清单按调用方 key 绑定账号的权限过滤——看不到某个工具，说明该账号缺少对应权限点，而不是平台没注册。
          </div>
        </div>

        <div class="err-list">
          <div class="err-title">常见返回码</div>
          <div v-for="e in errorCodes" :key="e.code" class="err-row">
            <span class="err-code mono">{{ e.code }}</span>
            <span class="err-text">{{ e.text }}</span>
          </div>
        </div>
      </el-tab-pane>
    </el-tabs>

    <!-- 危险操作审批 -->
    <div class="flow-box">
      <div class="flow-title">危险操作不会直接执行</div>
      <div class="flow-desc">
        删除主机文件、移除主机、删除文件库产物、终止进程、注入 Shellcode、清空日志等风险档为「危险」的工具，
        master 会先拦截并返回 <span class="mono">approval_id</span>，而不是直接动手。
      </div>
      <ol class="flow-steps">
        <li>AI 调用危险工具 → 平台拦截，返回 <span class="mono">approval_id</span>（有效期 {{ ttl }} 秒）</li>
        <li>操作员在「拦截与审批记录」里批准或拒绝（批准时需同时具备该操作的业务权限点）</li>
        <li>AI 用内置工具 <span class="mono">mcp.approval.status</span> 轮询该 <span class="mono">approval_id</span> 获取执行结果</li>
      </ol>
      <div class="flow-desc">
        key 绑定创建它的账号，权限按该账号<b>当前</b>角色实时解析：给账号改角色后，AI 下一次调用即按新权限判定，无需重建 key。
      </div>
    </div>
  </div>
</template>

<script>
import { copyText } from '@/utils/format'

export default {
  name: 'McpGuidePanel',
  props: {
    // 审批有效期（秒），用于说明 approval_id 的过期时间。
    ttl: { type: Number, default: 600 }
  },
  data() {
    return {
      tab: 'claude',
      steps: [
        { title: '开启服务', desc: '打开本页右上角的「服务开关」；关闭状态下除 ping 外所有调用都会被拒绝。' },
        { title: '创建 MCP key', desc: '点「创建 key」，明文只回显一次，关闭弹窗后无法再查。' },
        { title: '配置 AI 工具', desc: '把下方端点地址与 key 填进 Claude Code 等客户端。' },
        { title: '验证与调用', desc: '客户端列出工具清单即可调用；危险操作在本页人工审批。' }
      ],
      errorCodes: [
        { code: '-32001', text: '未授权：缺少 key、key 无效或已禁用，或 key 绑定账号已被删除。' },
        { code: '-32002', text: '服务未开启：在本页打开「服务开关」后重试。' },
        { code: '-32003', text: '权限不足：key 绑定账号缺少该工具对应的权限点，调整该账号角色即可。' },
        { code: '-32004', text: '工具不存在或当前不可用：台账中没有支持该操作的节点，或节点能力清单未声明它。' },
        { code: 'HTTP 405', text: '属正常现象：本端点只接受 POST。客户端可能额外对同一路径发 GET 想开服务端推送通道，本平台没有推送需求，直接返回 405，无需处理。' },
        { code: '连接超时', text: '多为网络不可达或客户端连到了旧版 SSE 端点（路径不同，会得到 404 伪装页）。确认 AI 工具所在机器能直连端点地址。' }
      ]
    }
  },
  computed: {
    // 端点取当前控制台的来源：生产环境由 master 同源提供，开发模式经 Vite 代理转发。
    endpoint() {
      const origin = (typeof window !== 'undefined' && window.location && window.location.origin) || ''
      return origin ? origin.replace(/\/+$/, '') + '/mcp' : '/mcp'
    },
    authHeader() {
      return 'Authorization: Bearer <MCP_KEY>'
    },
    claudeCli() {
      return [
        'claude mcp add --transport http xuantong ' + this.endpoint + ' \\',
        '  --header "Authorization: Bearer <MCP_KEY>"'
      ].join('\n')
    },
    claudeJson() {
      return [
        '{',
        '  "mcpServers": {',
        '    "xuantong": {',
        '      "type": "http",',
        '      "url": "' + this.endpoint + '",',
        '      "headers": {',
        '        "Authorization": "Bearer <MCP_KEY>"',
        '      }',
        '    }',
        '  }',
        '}'
      ].join('\n')
    },
    genericJson() {
      return [
        '{',
        '  "mcpServers": {',
        '    "xuantong": {',
        '      "url": "' + this.endpoint + '",',
        '      "headers": {',
        '        "Authorization": "Bearer <MCP_KEY>"',
        '      }',
        '    }',
        '  }',
        '}'
      ].join('\n')
    },
    verifyCmds() {
      return [
        'claude mcp list           # 查看已注册的服务与连通状态',
        'claude mcp get xuantong   # 查看单个服务的配置与连接详情'
      ].join('\n')
    },
    curlInit() {
      return [
        'curl -sS -X POST ' + this.endpoint + ' \\',
        "  -H 'Content-Type: application/json' \\",
        "  -H 'Accept: application/json' \\",
        "  -H 'Authorization: Bearer <MCP_KEY>' \\",
        "  -d '{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\",\"params\":{\"protocolVersion\":\"2025-06-18\",\"capabilities\":{},\"clientInfo\":{\"name\":\"probe\",\"version\":\"1.0\"}}}'"
      ].join('\n')
    },
    curlTools() {
      return [
        'curl -sS -X POST ' + this.endpoint + ' \\',
        "  -H 'Content-Type: application/json' \\",
        "  -H 'Accept: application/json' \\",
        "  -H 'Authorization: Bearer <MCP_KEY>' \\",
        "  -d '{\"jsonrpc\":\"2.0\",\"id\":2,\"method\":\"tools/list\"}'"
      ].join('\n')
    }
  },
  methods: {
    async copy(text) {
      if (!text) return
      const ok = await copyText(text)
      if (ok) this.$message({ message: '已复制到剪贴板', type: 'success' })
    }
  }
}
</script>

<style scoped>
.mcp-guide {
  font-size: 13px;
}

/* ---------- 快速上手 ---------- */
.guide-steps {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
  margin-bottom: 14px;
}
.gstep {
  display: flex;
  gap: 9px;
  padding: 10px 12px;
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius);
  background: var(--c2-panel-2);
}
.gstep-no {
  flex: none;
  width: 19px;
  height: 19px;
  margin-top: 1px;
  border-radius: 50%;
  background: var(--c2-primary-a);
  color: var(--c2-primary);
  font-size: 11.5px;
  font-weight: 600;
  line-height: 19px;
  text-align: center;
}
.gstep-body {
  min-width: 0;
}
.gstep-title {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--c2-text);
  margin-bottom: 3px;
}
.gstep-desc {
  font-size: 11.5px;
  line-height: 1.55;
  color: var(--c2-text-3);
}

/* ---------- 端点信息 ---------- */
.ep-box {
  padding: 12px 14px;
  margin-bottom: 14px;
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius);
  background: var(--c2-panel-2);
}
.ep-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 5px 0;
}
.ep-label {
  flex: none;
  width: 62px;
  font-size: 12px;
  color: var(--c2-text-3);
}
.ep-val {
  flex: 1;
  min-width: 0;
  font-size: 12.5px;
  color: var(--c2-text);
  word-break: break-all;
}
.ep-note {
  margin-top: 8px;
  padding-top: 9px;
  border-top: 1px dashed var(--c2-border);
  font-size: 11.5px;
  line-height: 1.65;
  color: var(--c2-text-3);
}

/* ---------- 代码块 ---------- */
.guide-tabs :deep(.el-tabs__content) {
  padding: 14px 16px 16px;
}
.code-block {
  margin-bottom: 14px;
}
.code-block:last-child {
  margin-bottom: 0;
}
.code-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 5px;
}
.code-title {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--c2-text-2);
}
.code {
  margin: 0;
  padding: 11px 13px;
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius);
  background: rgba(0, 0, 0, 0.25);
  color: var(--c2-text);
  font-family: var(--c2-mono);
  font-size: 12px;
  line-height: 1.65;
  white-space: pre-wrap;
  word-break: break-all;
}
.code-desc {
  margin-top: 6px;
  font-size: 11.5px;
  line-height: 1.65;
  color: var(--c2-text-3);
}
.tip-box {
  padding: 10px 12px;
  border: 1px solid rgba(56, 189, 248, 0.3);
  border-radius: var(--c2-radius);
  background: var(--c2-info-a);
  font-size: 11.5px;
  line-height: 1.65;
  color: var(--c2-text-2);
}

/* ---------- 错误码 ---------- */
.err-list {
  padding-top: 4px;
}
.err-title {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--c2-text-2);
  margin-bottom: 7px;
}
.err-row {
  display: flex;
  gap: 10px;
  padding: 5px 0;
  border-bottom: 1px dashed var(--c2-border);
  font-size: 11.5px;
  line-height: 1.6;
}
.err-row:last-child {
  border-bottom: none;
}
.err-code {
  flex: none;
  width: 74px;
  color: var(--c2-warn);
}
.err-text {
  flex: 1;
  min-width: 0;
  color: var(--c2-text-3);
}

/* ---------- 审批流程 ---------- */
.flow-box {
  margin-top: 14px;
  padding: 12px 14px;
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius);
  background: var(--c2-panel-2);
}
.flow-title {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--c2-text);
  margin-bottom: 6px;
}
.flow-desc {
  font-size: 11.5px;
  line-height: 1.7;
  color: var(--c2-text-3);
}
.flow-steps {
  margin: 8px 0 10px;
  padding-left: 20px;
}
.flow-steps li {
  padding: 2px 0;
  font-size: 11.5px;
  line-height: 1.65;
  color: var(--c2-text-3);
}

@media (max-width: 1100px) {
  .guide-steps {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 620px) {
  .guide-steps {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
