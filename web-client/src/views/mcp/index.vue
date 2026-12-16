<template>
  <div class="page">
    <div class="page-head">
      <div>
        <div class="page-title"><span class="bar" />MCP 服务管理</div>
        <div class="page-desc">
          把平台能力以 MCP 工具暴露给 AI 工具（Claude Code / DeepSeek harness 等）；危险操作会被拦截，需在此人工审批
        </div>
      </div>
      <div class="toolbar">
        <span class="switch-label">服务开关</span>
        <el-switch
          v-model="setting.enabled"
          :disabled="!canManage || settingSaving"
          active-text="已开启"
          inactive-text="已关闭"
          @change="toggleService"
        />
        <el-switch v-model="autoRefresh" active-text="自动刷新" @change="toggleAuto" />
        <el-button size="small" icon="el-icon-refresh" @click="refreshAll">刷新</el-button>
      </div>
    </div>

    <div class="grid grid-4">
      <stat-card
        label="服务状态"
        :value="setting.enabled ? '运行中' : '已关闭'"
        icon="el-icon-connection"
        :tone="setting.enabled ? 'success' : 'info'"
        :sub="setting.enabled ? 'AI 可凭 key 调用工具' : '所有 MCP 调用被拒绝'"
      />
      <stat-card label="待审批" :value="stat.pending_count || 0" unit="条" icon="el-icon-warning-outline" tone="warning" sub="危险操作等待人工处理" />
      <stat-card label="累计拦截" :value="stat.intercept_total || 0" unit="条" icon="el-icon-lock" tone="danger" sub="全部危险操作调用记录" />
      <stat-card label="启用中的 key" :value="stat.key_count || 0" unit="个" icon="el-icon-key" tone="primary" :sub="`审批有效期 ${setting.approval_ttl_seconds || 600} 秒`" />
    </div>

    <el-tabs v-model="activeTab" class="mcp-tabs">
      <!-- 服务概览 -->
      <el-tab-pane label="服务概览" name="overview">
        <div class="panel">
          <div class="panel-head">
            <div class="panel-title"><span class="dot" />服务概况</div>
            <div class="toolbar">
              <span class="panel-sub">最后修改：{{ stat.updated_by || '-' }} · {{ updatedAtText }}</span>
            </div>
          </div>
          <div class="panel-body">
            <div class="overview-grid">
              <div class="overview-item">
                <div class="cap">服务状态</div>
                <div class="value">{{ setting.enabled ? '运行中' : '已关闭' }}</div>
                <div class="hint">{{ setting.enabled ? 'AI 可凭 key 调用平台工具（危险操作仍需人工审批）' : '所有 MCP 调用都被拒绝' }}</div>
              </div>
              <div class="overview-item">
                <div class="cap">审批有效期（TTL）</div>
                <div class="ttl-row">
                  <el-input-number
                    v-model="ttlSeconds"
                    :min="30"
                    :max="86400"
                    :step="60"
                    size="small"
                    controls-position="right"
                    :disabled="!canManage"
                    style="width: 160px"
                    @change="ttlDirty = true"
                  />
                  <span class="unit">秒</span>
                  <el-button v-if="canManage" size="small" type="primary" :loading="ttlSaving" @click="saveTtl">保存</el-button>
                </div>
                <div class="hint">危险操作被拦截后，待审批记录保留多久（缺省 600 秒）。</div>
              </div>
              <div class="overview-item">
                <div class="cap">危险命令模式</div>
                <div class="value">生效 {{ dangerTotalCount }} 条</div>
                <div class="hint">内置 {{ builtinCount }} 条（常开、不可关闭）+ 追加 {{ extraCount }} 条</div>
              </div>
            </div>
          </div>
        </div>

        <!-- 调用统计 -->
        <div class="panel">
          <div class="panel-head">
            <div class="panel-title"><span class="dot" />调用统计</div>
            <div class="toolbar">
              <el-radio-group v-model="statDays" size="small" @change="loadStats">
                <el-radio-button :value="7">7 天</el-radio-button>
                <el-radio-button :value="14">14 天</el-radio-button>
                <el-radio-button :value="30">30 天</el-radio-button>
              </el-radio-group>
              <span class="panel-sub">被拦截的危险操作单独计数，不计入成功或失败</span>
            </div>
          </div>

          <div class="panel-body">
            <div class="call-stat-grid">
              <stat-card
                label="总调用"
                :value="callStats.total"
                unit="次"
                icon="el-icon-s-operation"
                tone="primary"
                :sub="`今日 ${callStats.today.total} 次`"
              />
              <stat-card
                label="调用成功"
                :value="callStats.success"
                unit="次"
                icon="el-icon-circle-check"
                tone="primary"
                :sub="`今日 ${callStats.today.success} 次`"
              />
              <stat-card
                label="调用失败"
                :value="callStats.failure"
                unit="次"
                icon="el-icon-circle-close"
                tone="danger"
                :sub="`今日 ${callStats.today.failure} 次`"
              />
              <stat-card
                label="被拦截"
                :value="callStats.intercept"
                unit="次"
                icon="el-icon-lock"
                tone="warning"
                :sub="`今日 ${callStats.today.intercept} 次 · 待人工审批`"
              />
              <stat-card
                label="成功率"
                :value="callStats.successRate"
                unit="%"
                icon="el-icon-data-analysis"
                tone="purple"
                sub="成功 ÷（成功 + 失败）"
              />
            </div>

            <div class="grid grid-12 call-stat-body">
              <div class="span-8">
                <div class="cap">按天调用趋势（缺失日期补 0）</div>
                <base-chart :option="callTrendOption" :height="detailPaneHeight" />
              </div>
              <div class="span-4">
                <div class="cap">按工具调用明细</div>
                <el-table
                  v-if="!isMobile"
                  v-loading="statsLoading"
                  :data="callStats.ops"
                  size="small"
                  style="width: 100%"
                  :max-height="detailPaneHeight"
                  empty-text="暂无调用记录"
                >
                  <el-table-column label="操作" min-width="120">
                    <template #default="{ row }">
                      <span class="mono ellipsis" :title="row.opId">{{ row.opId }}</span>
                    </template>
                  </el-table-column>
                  <el-table-column label="总计" width="62" align="right">
                    <template #default="{ row }"><span class="mono">{{ row.total }}</span></template>
                  </el-table-column>
                  <el-table-column label="成功" width="62" align="right">
                    <template #default="{ row }"><span class="mono text-primary">{{ row.success }}</span></template>
                  </el-table-column>
                  <el-table-column label="失败" width="62" align="right">
                    <template #default="{ row }"><span class="mono" :class="row.failure ? 'text-danger' : 'text-3'">{{ row.failure }}</span></template>
                  </el-table-column>
                </el-table>

                <div v-else class="card-list ops-scroll" :style="{ maxHeight: detailPaneHeight }">
                  <div v-for="row in callStats.ops" :key="row.opId" class="mcp-card">
                    <div class="card-head">
                      <span class="mono ellipsis">{{ row.opId }}</span>
                      <span class="mono text-3">{{ row.total }} 次</span>
                    </div>
                    <div class="card-row"><span>成功</span><span class="mono">{{ row.success }}</span></div>
                    <div class="card-row"><span>失败</span><span class="mono">{{ row.failure }}</span></div>
                    <div class="card-row"><span>被拦截</span><span class="mono">{{ row.intercept }}</span></div>
                  </div>
                  <div v-if="!callStats.ops.length" class="empty">暂无调用记录</div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </el-tab-pane>

      <!-- 调用 key -->
      <el-tab-pane label="调用 Key" name="keys" lazy>
        <div class="panel">
          <div class="panel-head">
            <div class="panel-title"><span class="dot" />MCP 调用 key</div>
            <div class="toolbar">
              <el-button v-if="canManage" size="small" type="primary" icon="el-icon-plus" @click="openKeyDialog">
                创建 key
              </el-button>
            </div>
          </div>

          <el-table v-if="!isMobile" v-loading="keyLoading" :data="keys" size="small" style="width: 100%">
            <el-table-column label="备注" min-width="160">
              <template #default="{ row }">{{ row.remark || '-' }}</template>
            </el-table-column>
            <el-table-column label="绑定账号" width="140">
              <template #default="{ row }"><span class="mono">{{ row.boundUsername }}</span></template>
            </el-table-column>
            <el-table-column label="创建时间" width="170">
              <template #default="{ row }"><span class="mono">{{ row.createdAtText }}</span></template>
            </el-table-column>
            <el-table-column label="最近使用" width="170">
              <template #default="{ row }"><span class="mono">{{ row.lastUsedText }}</span></template>
            </el-table-column>
            <el-table-column label="状态" width="100">
              <template #default="{ row }">
                <el-tag size="small" :type="row.enabled ? 'success' : 'info'">{{ row.enabled ? '启用' : '已禁用' }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column v-if="canManage" label="操作" width="90" :fixed="isMobile ? false : 'right'">
              <template #default="{ row }">
                <el-button link class="danger-text" size="small" @click="removeKey(row)">移除</el-button>
              </template>
            </el-table-column>
          </el-table>

          <div v-else class="card-list">
            <div v-for="row in keys" :key="row.id" class="mcp-card">
              <div class="card-head">
                <span class="mono">{{ row.remark || '未命名 key' }}</span>
                <el-tag size="small" :type="row.enabled ? 'success' : 'info'">{{ row.enabled ? '启用' : '已禁用' }}</el-tag>
              </div>
              <div class="card-row"><span>绑定账号</span><span class="mono">{{ row.boundUsername }}</span></div>
              <div class="card-row"><span>创建时间</span><span class="mono">{{ row.createdAtText }}</span></div>
              <div class="card-row"><span>最近使用</span><span class="mono">{{ row.lastUsedText }}</span></div>
              <div v-if="canManage" class="card-actions">
                <el-button link class="danger-text" size="small" @click="removeKey(row)">移除</el-button>
              </div>
            </div>
            <div v-if="!keys.length" class="empty">暂无 key</div>
          </div>
        </div>
      </el-tab-pane>

      <!-- 审批与拦截 -->
      <el-tab-pane label="审批与拦截" name="approvals" lazy>
        <div class="panel">
          <div class="panel-head">
            <div class="panel-title"><span class="dot" />拦截与审批记录</div>
            <div class="toolbar">
              <el-select v-model="query.status" size="small" placeholder="状态" clearable style="width: 130px" @change="applyFilter">
                <el-option v-for="(s, key) in statusOptions" :key="key" :label="s.label" :value="key" />
              </el-select>
              <el-input
                v-model="query.opId"
                size="small"
                placeholder="操作 id"
                clearable
                style="width: 180px"
                @keyup.enter="applyFilter"
              />
              <el-button size="small" @click="applyFilter">查询</el-button>
            </div>
          </div>

          <el-table v-if="!isMobile" v-loading="loading" :data="items" size="small" style="width: 100%">
            <el-table-column label="时间" width="170">
              <template #default="{ row }"><span class="mono">{{ row.requestedText }}</span></template>
            </el-table-column>
            <el-table-column label="操作" min-width="170">
              <template #default="{ row }"><span class="mono">{{ row.opId }}</span></template>
            </el-table-column>
            <el-table-column label="发起账号" width="130">
              <template #default="{ row }"><span class="mono">{{ row.boundUsername }}</span></template>
            </el-table-column>
            <el-table-column v-if="!isTablet" label="参数摘要" min-width="220">
              <template #default="{ row }">
                <span class="ellipsis mono" :title="row.argsText">{{ row.argsText }}</span>
              </template>
            </el-table-column>
            <el-table-column label="状态" width="100">
              <template #default="{ row }">
                <el-tag size="small" :type="row.statusMeta.color">{{ row.statusMeta.label }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column v-if="!isTablet" label="审批人" width="120">
              <template #default="{ row }">{{ row.decidedBy || '-' }}</template>
            </el-table-column>
            <el-table-column label="操作" width="170" :fixed="isMobile ? false : 'right'">
              <template #default="{ row }">
                <el-button link size="small" @click="openDetail(row)">详情</el-button>
                <template v-if="row.status === 'pending' && canDecide">
                  <el-button link size="small" @click="decide(row, 'approve')">批准</el-button>
                  <el-button link size="small" class="danger-text" @click="decide(row, 'reject')">拒绝</el-button>
                </template>
              </template>
            </el-table-column>
          </el-table>

          <div v-else class="card-list">
            <div v-for="row in items" :key="row.id" class="mcp-card">
              <div class="card-head">
                <span class="mono">{{ row.opId }}</span>
                <el-tag size="small" :type="row.statusMeta.color">{{ row.statusMeta.label }}</el-tag>
              </div>
              <div class="card-row"><span>时间</span><span class="mono">{{ row.requestedText }}</span></div>
              <div class="card-row"><span>发起账号</span><span class="mono">{{ row.boundUsername }}</span></div>
              <div class="card-row"><span>审批人</span><span>{{ row.decidedBy || '-' }}</span></div>
              <div class="card-actions">
                <el-button link size="small" @click="openDetail(row)">详情</el-button>
                <template v-if="row.status === 'pending' && canDecide">
                  <el-button link size="small" @click="decide(row, 'approve')">批准</el-button>
                  <el-button link size="small" class="danger-text" @click="decide(row, 'reject')">拒绝</el-button>
                </template>
              </div>
            </div>
            <div v-if="!items.length" class="empty">暂无记录</div>
          </div>

          <div class="pager">
            <el-pagination
              background
              layout="total, sizes, prev, pager, next"
              :total="total"
              v-model:current-page="query.page"
              v-model:page-size="query.pageSize"
              :page-sizes="[20, 50, 100]"
              @current-change="loadApprovals"
              @size-change="onSizeChange"
            />
          </div>
        </div>
      </el-tab-pane>

      <!-- 危险命令模式 -->
      <el-tab-pane label="危险命令模式" name="danger" lazy>
        <div class="panel">
          <div class="panel-head">
            <div class="panel-title"><span class="dot" />危险命令模式</div>
            <div class="toolbar">
              <span class="panel-sub">生效 {{ dangerTotalCount }} 条 = 内置 {{ builtinCount }} 条 + 追加 {{ extraCount }} 条</span>
              <el-button v-if="canManage" size="small" @click="openBulkDialog">批量编辑</el-button>
            </div>
          </div>
          <div class="panel-body">
            <el-alert
              v-if="!canManage"
              type="info"
              :closable="false"
              show-icon
              title="追加模式清单需要 mcp:danger 权限"
              description="只具备查看权限的操作员看不到操作员自定义的危险命令追加规则；内置清单仍可查阅。"
            />
            <el-alert
              v-else-if="dangerBroken"
              type="error"
              :closable="false"
              show-icon
              title="追加模式清单已损坏"
              :description="dangerBrokenReason + '。用「批量编辑」提交一份合法清单即可修复。'"
            />

            <template v-if="canManage">
              <div class="danger-add">
                <el-input
                  v-model="dangerInput"
                  size="small"
                  placeholder="例如：mysqldump\s+--all-databases"
                  @keyup.enter="addDangerPattern"
                />
                <el-button size="small" type="primary" :loading="dangerSaving" @click="addDangerPattern">添加</el-button>
              </div>
              <div v-if="dangerError" class="error-hint">{{ dangerError }}</div>
            </template>

            <el-table v-if="!isMobile" v-loading="dangerLoading" :data="dangerPatterns" size="small" style="width: 100%">
              <el-table-column label="#" width="52" align="right">
                <template #default="{ $index }"><span class="mono text-3">{{ $index + 1 }}</span></template>
              </el-table-column>
              <el-table-column label="正则" min-width="320">
                <template #default="{ row }">
                  <span class="mono" :class="row.valid ? '' : 'danger-text'" :title="row.error || row.pattern">{{ row.pattern }}</span>
                </template>
              </el-table-column>
              <el-table-column label="校验" width="90">
                <template #default="{ row }">
                  <el-tag size="small" :type="row.valid ? 'success' : 'danger'">{{ row.valid ? '有效' : '非法' }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column v-if="canManage" label="操作" width="80" :fixed="isMobile ? false : 'right'">
                <template #default="{ row }">
                  <el-button link class="danger-text" size="small" @click="removeDangerPattern(row)">删除</el-button>
                </template>
              </el-table-column>
            </el-table>

            <div v-else class="card-list">
              <div v-for="(row, i) in dangerPatterns" :key="i" class="mcp-card">
                <div class="card-head">
                  <span class="mono ellipsis">{{ row.pattern }}</span>
                  <el-tag size="small" :type="row.valid ? 'success' : 'danger'">{{ row.valid ? '有效' : '非法' }}</el-tag>
                </div>
                <div v-if="!row.valid" class="card-row"><span>原因</span><span>{{ row.error }}</span></div>
                <div v-if="canManage" class="card-actions">
                  <el-button link class="danger-text" size="small" @click="removeDangerPattern(row)">删除</el-button>
                </div>
              </div>
              <div v-if="!dangerPatterns.length" class="empty">尚未配置追加模式，AI 的危险命令只会命中内置清单</div>
            </div>
          </div>
        </div>

        <div class="panel">
          <div class="panel-head">
            <div class="panel-title"><span class="dot" />内置危险模式</div>
            <div class="toolbar">
              <span class="panel-sub">{{ builtinCount }} 条 · 常开，不可关闭</span>
            </div>
          </div>
          <div class="panel-body">
            <el-table v-if="!isMobile" :data="builtinPatterns" size="small" style="width: 100%" empty-text="暂无内置模式">
              <el-table-column label="命中原因" min-width="200">
                <template #default="{ row }">{{ row.reason }}</template>
              </el-table-column>
              <el-table-column label="正则" min-width="320">
                <template #default="{ row }"><span class="mono" :title="row.pattern">{{ row.pattern }}</span></template>
              </el-table-column>
            </el-table>

            <div v-else class="card-list">
              <div v-for="(row, i) in builtinPatterns" :key="i" class="mcp-card">
                <div class="card-head"><span>{{ row.reason }}</span></div>
                <div class="card-row"><span class="mono ellipsis">{{ row.pattern }}</span></div>
              </div>
              <div v-if="!builtinPatterns.length" class="empty">暂无内置模式</div>
            </div>
          </div>
        </div>
      </el-tab-pane>

      <!-- 接入指南 -->
      <el-tab-pane label="接入指南" name="guide" lazy>
        <div class="panel">
          <div class="panel-head">
            <div class="panel-title"><span class="dot" />接入指南</div>
            <div class="toolbar">
              <span class="panel-sub">如何让 Claude Code 等 AI 工具接入并调用本平台的 MCP 服务</span>
            </div>
          </div>
          <div class="panel-body">
            <mcp-guide-panel :ttl="setting.approval_ttl_seconds || 600" />
          </div>
        </div>
      </el-tab-pane>
    </el-tabs>

    <!-- 批量编辑危险模式 -->
    <el-dialog title="批量编辑危险命令模式" v-model="dangerBulkVisible" width="620px" :append-to-body="true">
      <el-input
        v-model="dangerBulkText"
        type="textarea"
        :rows="10"
        placeholder="每行一条正则"
      />
      <div class="hint">保存会整表覆盖当前清单（重复行只保留第一条）。也可以用这条通道修复已损坏的清单。</div>
      <div v-if="dangerBulkError" class="error-hint">{{ dangerBulkError }}</div>
      <template #footer><div>
        <el-button size="small" @click="dangerBulkVisible = false">取消</el-button>
        <el-button size="small" type="primary" :loading="dangerSaving" @click="saveDangerPatterns">保存</el-button>
      </div></template>
    </el-dialog>

    <!-- 创建 key -->
    <el-dialog title="创建 MCP key" v-model="keyDialog" width="440px" :append-to-body="true">
      <el-form label-width="72px">
        <el-form-item label="备注">
          <el-input v-model="keyForm.remark" size="small" maxlength="64" placeholder="例如：Claude Code 侦查" />
        </el-form-item>
        <div class="hint">key 将绑定当前账号，权限跟随该账号当前角色实时生效。</div>
      </el-form>
      <template #footer><div>
        <el-button size="small" @click="keyDialog = false">取消</el-button>
        <el-button size="small" type="primary" :loading="keySaving" @click="submitKey">创建</el-button>
      </div></template>
    </el-dialog>

    <!-- 一次性回显 -->
    <el-dialog title="MCP key 创建成功" v-model="keyResultDialog" width="520px" :append-to-body="true" :close-on-click-modal="false">
      <div class="warn-box">请立即复制并妥善保存。关闭后无法再次查看，只能重新创建。</div>
      <div class="key-show mono">{{ createdKey.key }}</div>
      <div class="hint">绑定账号：{{ createdKey.bound_username }} · 备注：{{ createdKey.remark || '-' }}</div>
      <template #footer><div>
        <el-button size="small" type="primary" icon="el-icon-document-copy" @click="copyKey">复制 key</el-button>
        <el-button size="small" @click="keyResultDialog = false">我已保存</el-button>
      </div></template>
    </el-dialog>

    <!-- 详情 -->
    <el-drawer :title="detail.title" v-model="drawer" size="520px" :append-to-body="true">
      <div v-if="detail.row" class="detail">
        <div class="detail-row"><span>approval_id</span><span class="mono">{{ detail.row.id }}</span></div>
        <div class="detail-row"><span>操作</span><span class="mono">{{ detail.row.opId }}</span></div>
        <div class="detail-row"><span>发起账号</span><span class="mono">{{ detail.row.boundUsername }}</span></div>
        <div class="detail-row"><span>状态</span><el-tag size="small" :type="detail.row.statusMeta.color">{{ detail.row.statusMeta.label }}</el-tag></div>
        <div class="detail-row"><span>请求时间</span><span class="mono">{{ detail.row.requestedText }}</span></div>
        <div class="detail-row"><span>过期时间</span><span class="mono">{{ detail.row.expiresText }}</span></div>
        <div class="detail-row"><span>审批人</span><span>{{ detail.row.decidedBy || '-' }}</span></div>
        <div class="detail-row"><span>审批时间</span><span>{{ detail.row.decidedText }}</span></div>
        <div class="detail-block">
          <div class="detail-label">参数摘要（已脱敏）</div>
          <pre class="code">{{ detail.row.argsText || '{}' }}</pre>
        </div>
        <div v-if="detail.row.argsExecText" class="detail-block">
          <div class="detail-label">完整参数（批准后按此执行）</div>
          <pre class="code">{{ detail.row.argsExecText }}</pre>
        </div>
        <div v-if="detail.row.resultText" class="detail-block">
          <div class="detail-label">执行结果</div>
          <pre class="code">{{ detail.row.resultText }}</pre>
        </div>
        <div v-if="detail.row.message" class="detail-block">
          <div class="detail-label">消息</div>
          <pre class="code">{{ detail.row.message }}</pre>
        </div>
      </div>
    </el-drawer>
  </div>
</template>

<script>
import responsive from '@/mixins/responsive'
import StatCard from '@/components/StatCard.vue'
import BaseChart from '@/components/BaseChart.vue'
import McpGuidePanel from '@/components/McpGuidePanel.vue'
import { copyText } from '@/utils/format'
import {
  getMcpStatus, updateMcpSetting, listMcpKeys, addMcpKey, deleteMcpKey,
  listMcpApprovals, decideMcpApproval, getMcpCallStats,
  listMcpDangerPatterns, listMcpBuiltinPatterns,
  addMcpDangerPattern, deleteMcpDangerPattern, saveMcpDangerPatterns
} from '@/api/mcp'
import { MCP_APPROVAL_STATUS } from '@/api/normalize'

// 深色控制台配色（与仪表盘一致）。
const C = {
  primary: '#12d89a',
  info: '#38bdf8',
  warn: '#f5a524',
  danger: '#f2555a',
  purple: '#a78bfa'
}

const axis = {
  axisLine: { lineStyle: { color: '#27364a' } },
  axisLabel: { color: '#5f6f85', fontSize: 10 },
  axisTick: { show: false }
}

// 标签页 id：与 el-tab-pane 的 name 对应。
const TABS = ['overview', 'keys', 'approvals', 'danger', 'guide']

export default {
  name: 'McpManage',
  components: { StatCard, BaseChart, McpGuidePanel },
  mixins: [responsive],
  data() {
    return {
      activeTab: 'overview',
      loading: false,
      loadSeq: 0,
      setting: { enabled: false, approval_ttl_seconds: 600 },
      stat: {},
      settingSaving: false,
      ttlSeconds: 600,
      ttlSaving: false,
      // ttlDirty 为真时自动刷新不覆盖正在编辑的 TTL。
      ttlDirty: false,
      keys: [],
      keyLoading: false,
      keyDialog: false,
      keySaving: false,
      keyForm: { remark: '' },
      keyResultDialog: false,
      createdKey: {},
      items: [],
      total: 0,
      query: { status: '', opId: '', page: 1, pageSize: 20 },
      statusOptions: MCP_APPROVAL_STATUS,
      autoRefresh: true,
      timer: null,
      drawer: false,
      detail: { title: '审批详情', row: null },
      // 危险命令模式：dangerPatterns 是操作员自定义的追加清单，
      // builtinPatterns 是内置清单（只读、常开）。
      dangerPatterns: [],
      builtinPatterns: [],
      dangerLoading: false,
      dangerSaving: false,
      dangerError: '',
      dangerInput: '',
      dangerBroken: false,
      dangerBrokenReason: '',
      dangerBulkVisible: false,
      dangerBulkText: '',
      dangerBulkError: '',
      // 调用统计
      statDays: 7,
      statsLoading: false,
      callStats: {
        total: 0,
        success: 0,
        failure: 0,
        intercept: 0,
        successRate: 0,
        today: { total: 0, success: 0, failure: 0, intercept: 0 },
        trend: { days: [], success: [], failure: [], intercept: [] },
        ops: []
      }
    }
  },
  computed: {
    canManage() {
      return this.$store.getters.hasPerm('mcp:danger')
    },
    canDecide() {
      return this.$store.getters.hasPerm('mcp:op')
    },
    // builtinCount 内置模式条数：优先取状态接口的计数（概览页签不必先加载
    // 危险模式清单就能显示正确数字）。
    builtinCount() {
      const n = Number(this.stat.builtin_pattern_count)
      if (n) return n
      return this.builtinPatterns.length
    },
    // extraCount 操作员追加的模式条数：状态接口给的是「生效总数」，减去内置
    // 条数即追加条数；状态还没回来时才退回已加载的清单长度。
    extraCount() {
      const total = Number(this.stat.danger_pattern_count)
      if (total) return Math.max(total - this.builtinCount, 0)
      return this.dangerPatterns.length
    },
    dangerTotalCount() {
      return this.builtinCount + this.extraCount
    },
    updatedAtText() {
      const ts = Number(this.stat.updated_at)
      if (!ts) return '-'
      const d = new Date(ts * 1000)
      const p = (n) => String(n).padStart(2, '0')
      return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
    },
    // detailPaneHeight 按工具调用明细表的最大高度：与左侧趋势图同高，
    // 工具条数再多也只在表体内部滚动，不把整个面板和页面拉长。
    detailPaneHeight() {
      return this.isMobile ? '200px' : '250px'
    },
    callTrendOption() {
      const trend = this.callStats.trend || { days: [], success: [], failure: [], intercept: [] }
      return {
        backgroundColor: 'transparent',
        grid: { left: 36, right: 16, top: 28, bottom: 24 },
        tooltip: {
          trigger: 'axis',
          backgroundColor: '#131b26',
          borderColor: '#27364a',
          textStyle: { color: '#e6ecf5', fontSize: 11 }
        },
        legend: { data: ['成功', '失败', '被拦截'], textStyle: { color: '#8fa3bd', fontSize: 11 }, top: 0 },
        xAxis: {
          type: 'category',
          data: trend.days,
          ...axis
        },
        yAxis: {
          type: 'value',
          ...axis,
          splitLine: { lineStyle: { color: 'rgba(39,54,74,0.6)' } }
        },
        series: [
          {
            name: '成功',
            type: 'line',
            smooth: true,
            symbolSize: 5,
            itemStyle: { color: C.primary },
            areaStyle: { color: 'rgba(18,216,154,0.12)' },
            data: trend.success
          },
          {
            name: '失败',
            type: 'line',
            smooth: true,
            symbolSize: 5,
            itemStyle: { color: C.danger },
            data: trend.failure
          },
          {
            name: '被拦截',
            type: 'bar',
            stack: 'call',
            barWidth: 14,
            itemStyle: { color: C.warn, borderRadius: [3, 3, 0, 0] },
            data: trend.intercept
          }
        ]
      }
    }
  },
  watch: {
    activeTab() {
      // 切页签才加载该页签的数据：隐藏页签的数据没人看，刷它只是浪费请求。
      this.$nextTick(() => this.refreshCurrent())
    }
  },
  created() {
    const tab = this.$route && this.$route.query ? this.$route.query.tab : ''
    if (TABS.indexOf(tab) >= 0) this.activeTab = tab
    this.ttlSeconds = Number(this.setting.approval_ttl_seconds) || 600
    this.refreshAll()
    if (this.autoRefresh) this.startAuto()
  },
  beforeUnmount() {
    this.stopAuto()
  },
  methods: {
    // refreshAll 刷新顶部统计卡与当前标签页的数据。
    async refreshAll() {
      await Promise.all([this.loadStatus(), this.refreshCurrent()])
    },
    // refreshCurrent 只刷新当前标签页的数据。
    async refreshCurrent() {
      switch (this.activeTab) {
        case 'overview':
          await this.loadStats()
          break
        case 'keys':
          await this.loadKeys()
          break
        case 'approvals':
          await this.loadApprovals()
          break
        case 'danger':
          await this.loadDanger()
          break
        default:
          break
      }
    },
    async loadStats() {
      this.statsLoading = true
      try {
        this.callStats = await getMcpCallStats({ days: this.statDays })
      } catch (e) {
        /* 拦截器已提示 */
      } finally {
        this.statsLoading = false
      }
    },
    async loadStatus() {
      try {
        const data = await getMcpStatus()
        this.setting = {
          enabled: !!data.enabled,
          approval_ttl_seconds: Number(data.approval_ttl_seconds) || 600
        }
        this.stat = data
        // 编辑缓冲未被改动时才同步 TTL（自动刷新不该抹掉正在编辑的内容）。
        if (!this.ttlDirty) {
          this.ttlSeconds = this.setting.approval_ttl_seconds
        }
      } catch (e) {
        /* 拦截器已提示 */
      }
    },
    // saveTtl 保存审批有效期。
    async saveTtl() {
      this.ttlSaving = true
      try {
        // 不带 danger_patterns：后端语义即「保留既有清单」。
        await updateMcpSetting({
          enabled: this.setting.enabled,
          approval_ttl_seconds: Number(this.ttlSeconds) || 600
        })
        this.ttlDirty = false
        this.$message({ message: '审批有效期已保存', type: 'success' })
        await this.loadStatus()
      } catch (e) {
        /* 拦截器已提示 */
      } finally {
        this.ttlSaving = false
      }
    },
    // loadDanger 加载危险命令模式：追加清单要 mcp:danger，内置清单 mcp:view 即可。
    async loadDanger() {
      this.dangerLoading = true
      try {
        if (this.canManage) {
          const data = await listMcpDangerPatterns()
          this.dangerPatterns = Array.isArray(data.patterns) ? data.patterns : []
          this.builtinPatterns = Array.isArray(data.builtin) ? data.builtin : []
          this.dangerBroken = !!data.broken
          this.dangerBrokenReason = data.broken_reason || '清单无法解析'
        } else {
          const data = await listMcpBuiltinPatterns()
          this.dangerPatterns = []
          this.builtinPatterns = Array.isArray(data.builtin) ? data.builtin : []
          this.dangerBroken = false
          this.dangerBrokenReason = ''
        }
      } catch (e) {
        /* 拦截器已提示 */
      } finally {
        this.dangerLoading = false
      }
    },
    // addDangerPattern 按条追加一条模式（服务端事务内读-改-写）。
    async addDangerPattern() {
      const pattern = (this.dangerInput || '').trim()
      this.dangerError = ''
      if (!pattern) {
        this.dangerError = '请输入一条正则'
        return
      }
      this.dangerSaving = true
      try {
        await addMcpDangerPattern(pattern)
        this.dangerInput = ''
        this.$message({ message: '危险命令模式已追加', type: 'success' })
        await Promise.all([this.loadDanger(), this.loadStatus()])
      } catch (e) {
        this.dangerError = (e && e.message) || '追加失败'
      } finally {
        this.dangerSaving = false
      }
    },
    // removeDangerPattern 删除一条模式（按正则原文，二次确认）。
    async removeDangerPattern(row) {
      try {
        await this.$confirm(
          `确认删除危险命令模式「${row.pattern}」？命中该模式的命令将不再按追加规则拦截。`,
          '删除危险命令模式',
          { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' }
        )
      } catch (e) {
        return
      }
      this.dangerSaving = true
      try {
        await deleteMcpDangerPattern(row.pattern)
        this.$message({ message: '危险命令模式已删除', type: 'success' })
        await Promise.all([this.loadDanger(), this.loadStatus()])
      } catch (e) {
        this.dangerError = (e && e.message) || '删除失败'
      } finally {
        this.dangerSaving = false
      }
    },
    // openBulkDialog 打开批量编辑弹窗，预填当前清单。
    openBulkDialog() {
      this.dangerBulkText = this.dangerPatterns.map((p) => p.pattern).join('\n')
      this.dangerBulkError = ''
      this.dangerBulkVisible = true
    },
    // saveDangerPatterns 整表覆盖保存（批量编辑 / 修复损坏清单）。
    async saveDangerPatterns() {
      const list = (this.dangerBulkText || '')
        .split('\n')
        .map((line) => line.trim())
        .filter((line) => line !== '')
      this.dangerBulkError = ''
      this.dangerSaving = true
      try {
        // 清空是破坏性动作：带确认标志，后端才肯执行。
        await saveMcpDangerPatterns(list, list.length === 0)
        this.dangerBulkVisible = false
        this.$message({ message: '危险命令模式已保存', type: 'success' })
        await Promise.all([this.loadDanger(), this.loadStatus()])
      } catch (e) {
        this.dangerBulkError = (e && e.message) || '保存失败'
      } finally {
        this.dangerSaving = false
      }
    },
    async loadKeys() {
      this.keyLoading = true
      try {
        this.keys = await listMcpKeys()
      } catch (e) {
        /* 拦截器已提示 */
      } finally {
        this.keyLoading = false
      }
    },
    async loadApprovals() {
      const seq = ++this.loadSeq
      this.loading = true
      try {
        const res = await listMcpApprovals({
          status: this.query.status,
          opId: this.query.opId,
          page: this.query.page,
          pageSize: this.query.pageSize
        })
        if (seq !== this.loadSeq) return
        this.items = res.items
        this.total = res.total
      } catch (e) {
        /* 拦截器已提示 */
      } finally {
        if (seq === this.loadSeq) this.loading = false
      }
    },
    applyFilter() {
      this.query.page = 1
      this.loadApprovals()
    },
    onSizeChange(size) {
      this.query.pageSize = size
      this.query.page = 1
      this.loadApprovals()
    },
    async toggleService(enabled) {
      try {
        await this.$confirm(
          enabled ? '开启后 AI 可凭 MCP key 调用平台工具（危险操作仍需人工审批）。确认开启？' : '关闭后所有 MCP 调用都会被拒绝。确认关闭？',
          enabled ? '开启 MCP 服务' : '关闭 MCP 服务',
          { type: 'warning', confirmButtonText: enabled ? '开启' : '关闭', cancelButtonText: '取消' }
        )
      } catch (e) {
        // 取消后把开关拨回原状态
        this.setting.enabled = !enabled
        return
      }
      this.settingSaving = true
      try {
        // 不带 danger_patterns：服务端语义即「保留既有清单」，
        // 前端不再持有一份服务端真值副本。
        await updateMcpSetting({
          enabled,
          approval_ttl_seconds: this.setting.approval_ttl_seconds
        })
        this.$message({ message: enabled ? 'MCP 服务已开启' : 'MCP 服务已关闭', type: 'success' })
        await this.loadStatus()
      } catch (e) {
        this.setting.enabled = !enabled
      } finally {
        this.settingSaving = false
      }
    },
    openKeyDialog() {
      this.keyForm.remark = ''
      this.keyDialog = true
    },
    async submitKey() {
      this.keySaving = true
      try {
        const res = await addMcpKey(this.keyForm.remark)
        this.keyDialog = false
        this.createdKey = res
        this.keyResultDialog = true
        await Promise.all([this.loadKeys(), this.loadStatus()])
      } catch (e) {
        /* 拦截器已提示 */
      } finally {
        this.keySaving = false
      }
    },
    async copyKey() {
      const ok = await copyText(this.createdKey.key || '')
      if (ok) this.$message({ message: '已复制到剪贴板', type: 'success' })
    },
    async removeKey(row) {
      try {
        await this.$confirm(`确认移除 key「${row.remark || '未命名'}」？使用该 key 的 AI 调用将立即失效。`, '移除 MCP key', {
          type: 'warning',
          confirmButtonText: '移除',
          cancelButtonText: '取消'
        })
      } catch (e) {
        return
      }
      try {
        await deleteMcpKey(row.id)
        this.$message({ message: 'key 已移除', type: 'success' })
        await Promise.all([this.loadKeys(), this.loadStatus()])
      } catch (e) {
        /* 拦截器已提示 */
      }
    },
    async decide(row, decision) {
      const isApprove = decision === 'approve'
      try {
        await this.$confirm(
          isApprove
            ? `批准后将立即以「${row.boundUsername}」的权限执行 ${row.opId}，操作不可撤销。确认批准？`
            : `确认拒绝 ${row.opId}？该操作不会执行。`,
          isApprove ? '批准危险操作' : '拒绝危险操作',
          { type: 'warning', confirmButtonText: isApprove ? '批准并执行' : '拒绝', cancelButtonText: '取消' }
        )
      } catch (e) {
        return
      }
      try {
        const res = await decideMcpApproval({ id: row.id, decision })
        this.$message({ message: (res && res.message) || '处理成功', type: 'success' })
      } catch (e) {
        /* 拦截器已提示（含执行失败原因） */
      }
      await Promise.all([this.loadApprovals(), this.loadStatus()])
    },
    openDetail(row) {
      this.detail = { title: '审批详情 · ' + row.opId, row }
      this.drawer = true
    },
    toggleAuto(on) {
      if (on) this.startAuto()
      else this.stopAuto()
    },
    startAuto() {
      this.stopAuto()
      this.timer = setInterval(() => {
        if (this.loading) return
        // 顶部统计卡始终刷新；其余只刷当前标签页。
        this.loadStatus()
        if (this.activeTab === 'approvals' && this.query.page !== 1) return
        this.refreshCurrent()
      }, 5000)
    },
    stopAuto() {
      if (this.timer) {
        clearInterval(this.timer)
        this.timer = null
      }
    }
  }
}
</script>

<style scoped>
.switch-label {
  font-size: 12px;
  color: var(--c2-text-3);
  margin-right: 4px;
}
.panel-sub {
  font-size: 12px;
  color: var(--c2-text-3);
}
.mcp-tabs :deep(.el-tabs__header) {
  margin-bottom: 14px;
}
.overview-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 14px;
}
.overview-item {
  padding: 12px 14px;
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius);
  background: var(--c2-panel);
}
.overview-item .cap {
  font-size: 11.5px;
  color: var(--c2-text-3);
  margin-bottom: 8px;
}
.overview-item .value {
  font-size: 18px;
  margin-bottom: 6px;
}
.ttl-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 6px;
}
.ttl-row .unit {
  font-size: 12px;
  color: var(--c2-text-3);
}
.danger-add {
  display: flex;
  gap: 8px;
  margin-bottom: 10px;
}
.danger-add .el-input {
  flex: 1;
}
/* 五张统计卡一行排开；窄屏按 3 / 2 列折行 */
.call-stat-grid {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 14px;
  margin-bottom: 16px;
}
.call-stat-body {
  align-items: stretch;
}
.call-stat-body > .span-8,
.call-stat-body > .span-4 {
  display: flex;
  flex-direction: column;
  min-width: 0;
}
.call-stat-body .cap {
  font-size: 11.5px;
  color: var(--c2-text-3);
  margin-bottom: 8px;
}
/* 工具明细表在表体内部滚动（高度由 detailPaneHeight 与左侧趋势图对齐），窄屏卡片列表同理 */
.ops-scroll {
  overflow-y: auto;
}
@media (max-width: 1400px) {
  .call-stat-grid {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
  .overview-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
@media (max-width: 992px) {
  .call-stat-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .overview-grid {
    grid-template-columns: minmax(0, 1fr);
  }
  .mcp-tabs :deep(.el-tabs__header) {
    margin-bottom: 10px;
  }
}
.hint {
  font-size: 12px;
  color: var(--c2-text-3);
  line-height: 1.6;
}
.error-hint {
  margin-top: 8px;
  font-size: 12px;
  line-height: 1.6;
  color: #f56c6c;
}
.warn-box {
  padding: 10px 12px;
  margin-bottom: 12px;
  border: 1px solid rgba(230, 162, 60, 0.4);
  background: rgba(230, 162, 60, 0.1);
  border-radius: var(--c2-radius);
  color: #e6a23c;
  font-size: 13px;
}
.key-show {
  padding: 14px;
  border: 1px dashed var(--c2-border-strong);
  border-radius: var(--c2-radius);
  font-size: 18px;
  letter-spacing: 1px;
  text-align: center;
  user-select: all;
  background: var(--c2-panel-2, rgba(255, 255, 255, 0.03));
}
.card-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.mcp-card {
  padding: 12px 14px;
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius);
  background: var(--c2-panel);
}
.card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 8px;
}
.card-row {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  font-size: 12px;
  color: var(--c2-text-3);
  padding: 3px 0;
}
.card-actions {
  display: flex;
  justify-content: flex-end;
  gap: 4px;
  margin-top: 6px;
}
.empty {
  padding: 20px;
  text-align: center;
  color: var(--c2-text-3);
  font-size: 12px;
}
.danger-text {
  color: #f56c6c;
}
.detail {
  padding: 0 20px 20px;
}
.detail-row {
  display: flex;
  justify-content: space-between;
  gap: 16px;
  padding: 8px 0;
  border-bottom: 1px solid var(--c2-border);
  font-size: 13px;
}
.detail-row > span:first-child {
  color: var(--c2-text-3);
}
.detail-block {
  margin-top: 16px;
}
.detail-label {
  font-size: 12px;
  color: var(--c2-text-3);
  margin-bottom: 6px;
}
.code {
  margin: 0;
  padding: 12px;
  max-height: 320px;
  overflow: auto;
  border: 1px solid var(--c2-border);
  border-radius: var(--c2-radius);
  background: rgba(0, 0, 0, 0.25);
  font-size: 12px;
  line-height: 1.6;
  white-space: pre-wrap;
  word-break: break-all;
}
.pager {
  display: flex;
  justify-content: flex-end;
  margin-top: 12px;
}
</style>
