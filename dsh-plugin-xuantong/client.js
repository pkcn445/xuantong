/**
 * Xuantong session view — browser half.
 *
 * The view speaks the Xuantong master's stateless MCP endpoint directly from
 * the page (master enables CORS for its console). It never imports a Harness
 * Client package and renders only through the host slot system.
 */
window.__ModuleLoader__.load({
  id: '@local/dsh-xuantong',
  factory(require) {
    const React = require('react');
    const h = React.createElement;
    const { useEffect, useMemo, useRef, useState } = React;

    const NS = 'xuantong';
    const STORAGE_KEY = 'dsh.xuantong.connection.v1';
    const PROTOCOL_VERSION = '2025-06-18';
    const DEFAULT_ENDPOINT = 'http://127.0.0.1:8080/mcp';
    const REFRESH_MS = 20000;
    const TASKLOG_MS = 20000;
    // host.list 是服务端分页接口（page_size 上限 200）：按页取到 total 为止，
    // 最多翻 5 页并在超出时给出截断提示，避免主机多时静默只显示第一页。
    const HOST_PAGE_SIZE = 200;
    const HOST_MAX_PAGES = 5;
    const REQUEST_TIMEOUT_MS = 30000;
    const AGENT_SERVER_NAME = 'xuantong';
    const AGENT_ROUTE = '/xuantong-agent';

    const MESSAGES = {
      zh: {
        'meta.title': '玄同会话',
        'meta.description': '通过 master 的 MCP 端点查看玄同 C2 会话、节点、审批与工具能力。',
        title: '玄同会话',
        subtitle: 'C2 会话、节点与审批 · 数据来自 master MCP',
        connected: '已连接',
        refresh: '刷新',
        settings: '连接设置',
        'setup.title': '连接玄同 master',
        'setup.desc': '填写 master 的 MCP 端点与 16 位 MCP key。key 只保存在本浏览器，用于以绑定账号的权限调用工具。',
        'setup.endpoint': '端点地址',
        'setup.endpointHint': '只填 http://127.0.0.1:8080 时会自动补 /mcp。',
        'setup.key': 'MCP key',
        'setup.keyHint': '在玄同控制台「MCP 服务管理」中创建；明文只显示一次。',
        'setup.connect': '连接',
        'setup.connecting': '正在连接…',
        'setup.help': '前置条件：master 已启动、MCP 服务开关已打开、key 绑定账号具备对应权限点；浏览器需要能直连该地址（master 已启用 CORS）。',
        'err.endpoint': '端点地址无效，请填写 http(s) 地址。',
        'err.key': 'MCP key 不能为空。',
        'err.network': '无法连接端点：请检查地址、端口、网络，以及 master 是否可达。',
        'err.auth': 'MCP key 无效、已禁用，或绑定账号已被删除。',
        'err.disabled': '玄同的 MCP 服务未开启，请在控制台「MCP 服务管理」中启用。',
        'err.permission': 'key 绑定账号缺少该操作所需的权限点。',
        'err.toolMissing': '当前节点能力或账号权限不满足，工具不可用。',
        'err.timeout': '请求超时，请检查 master 与节点状态。',
        'err.unknown': '未知错误',
        'tabs.sessions': '会话',
        'tabs.nodes': '节点',
        'tabs.stats': '调用统计',
        'tabs.nc': 'NC',
        'tabs.proxy': '代理',
        'tabs.approvals': '审批',
        'tabs.tools': 'MCP 工具',
        'stats.workers': '节点',
        'stats.online': '在线',
        'stats.sessions': '会话',
        'stats.pending': '待审批',
        'stats.tools': '可用工具',
        'stats.updated': '更新于',
        'callstats.total': '总调用',
        'callstats.success': '成功',
        'callstats.failure': '失败',
        'callstats.intercept': '被拦截',
        'callstats.rate': '成功率',
        'callstats.rateHint': '成功 ÷（成功 + 失败）',
        'callstats.today': '今日',
        'callstats.trend': '按天趋势',
        'callstats.ops': '按工具明细',
        'callstats.empty': '暂无调用记录',
        'callstats.noTool': '当前账号或节点不支持 mcp.stats（需要 mcp:view）。',
        'callstats.loadFailed': '调用统计加载失败',
        'callstats.days': '统计窗口',
        'callstats.calls': '次',
        'callstats.op': '工具',
        'sessions.search': '搜索主机名 / IP / 用户 / 备注',
        'sessions.onlineOnly': '仅在线',
        'sessions.empty': '暂无会话',
        'sessions.emptyHint': 'MCP 只暴露监听器节点上的受控主机；请确认已有后门上线，且账号具备 host:view。',
        'sessions.scopeNote': '本页展示监听器节点上的受控主机（直连与经横向链路接入的内网主机）；NC 反弹主机与端口转发请用上方对应页签，PTY 超级终端与网络拓扑仍在玄同控制台操作。',
        'sessions.filterAll': '全部',
        'sessions.filterDirect': '直连',
        'sessions.filterLateral': '内网',
        'sessions.direct': '直连',
        'sessions.lateral': '内网',
        'sessions.entry': '入口',
        'sessions.parent': '父级',
        'sessions.entryAddr': '入口地址',
        'sessions.link': '链路',
        'sessions.truncated': '仅加载了 {loaded} 台（服务端命中 {total} 台）：请用关键字筛选，或在「MCP 工具」里用 host.list 分页取回。',
        'sessions.select': '选择左侧会话查看详情',
        'sessions.selectHint': '可查看任务日志并下发命令。',
        'sessions.online': '在线',
        'sessions.offline': '离线',
        'sessions.worker': '监听器节点',
        'sessions.id': '主机标识',
        'sessions.os': '系统',
        'sessions.user': '用户',
        'sessions.localIp': '本地 IP',
        'sessions.remoteIp': '远端 IP',
        'sessions.remark': '备注',
        'sessions.caps': '后门能力',
        'sessions.heartbeat': '最近心跳',
        'sessions.sleep': '心跳间隔',
        'sessions.codeType': '载荷类型',
        'sessions.unknown': '未知',
        'sessions.loadFailed': '会话加载失败',
        'nc.title': 'NC 反弹主机',
        'nc.empty': '暂无 NC 反弹主机',
        'nc.emptyHint': '需要已添加 NC 节点，且账号具备 host:view。',
        'nc.node': 'NC 节点',
        'nc.remote': '反弹地址',
        'nc.listen': '监听端口',
        'nc.status': '状态',
        'nc.connected': '上线时间',
        'nc.occupied': '终端占用',
        'nc.remark': '备注',
        'nc.bytes': '接收字节',
        'nc.loadFailed': 'NC 主机加载失败',
        'proxy.title': '端口转发',
        'proxy.empty': '暂无端口转发',
        'proxy.emptyHint': '需要已添加代理节点，且账号具备 proxy:view。',
        'proxy.node': '代理节点',
        'proxy.listen': '监听',
        'proxy.target': '目标',
        'proxy.host': '关联主机',
        'proxy.listener': '监听器节点',
        'proxy.status': '状态',
        'proxy.conns': '连接',
        'proxy.traffic': '流量',
        'proxy.remark': '备注',
        'proxy.loadFailed': '代理转发加载失败',
        'detail.command': '执行命令',
        'detail.commandMode': '下发方式',
        'detail.commandShell': 'shell 命令',
        'detail.commandHost': '后门指令',
        'detail.commandHint': 'shell 命令走 host.cmd（内部拼 shell <命令>）；后门指令走 host.command（整行交给监听器解析，shell / execute 载荷按次判定危险命令）。',
        'detail.commandPlaceholder': '输入命令，受控主机以当前账户执行…',
        'detail.commandPlaceholderHost': '整行后门指令：shell whoami / execute C:\\Windows\\System32\\cmd.exe / help',
        'detail.commandHelp': '查看指令',
        'detail.commandHelpEmpty': '监听器未返回指令列表。',
        'detail.commandHelpFailed': '指令列表加载失败',
        'detail.commandLocal': '本地输出已返回，不产生任务。',
        'detail.taskType': '任务类型',
        'detail.noHostCommandTool': '当前账号或节点不支持 host.command。',
        'detail.send': '下发',
        'detail.sending': '下发中…',
        'detail.commandSent': '命令已下发，结果稍后出现在任务日志。',
        'detail.taskId': '任务标识',
        'detail.tasklog': '任务日志',
        'detail.tasklogEmpty': '暂无任务记录',
        'detail.tasklogHint': '任务日志来自 master 的 host.tasklog，摘要已由服务端脱敏。',
        'detail.refreshLog': '刷新日志',
        'detail.waiting': '等待回包…',
        'detail.noTasklogTool': '当前账号或节点不支持 host.tasklog。',
        'detail.noCommandTool': '当前账号或节点不支持 host.cmd。',
        'detail.loadFailed': '任务日志加载失败',
        'nodes.empty': '暂无节点',
        'nodes.emptyHint': '在玄同控制台「节点管理」添加 worker 后可见。',
        'nodes.needPerm': '当前 key 绑定账号缺少 worker:view，或台账中尚无节点。',
        'nodes.name': '节点',
        'nodes.kind': '类型',
        'nodes.addr': '地址',
        'nodes.spec': '规范',
        'nodes.version': '版本',
        'nodes.status': '状态',
        'nodes.lastSeen': '最后在线',
        'nodes.remark': '备注',
        'nodes.loadFailed': '节点加载失败',
        'approvals.note': '仅显示当前 MCP key 发起的审批记录，且为只读视图；请在玄同控制台「MCP 服务管理」完成批准或拒绝。',
        'approvals.empty': '暂无审批记录',
        'approvals.emptyHint': '危险操作被 MCP 拦截后会在这里出现。',
        'approvals.pending': '待审批',
        'approvals.approved': '已批准',
        'approvals.rejected': '已拒绝',
        'approvals.expired': '已过期',
        'approvals.op': '操作',
        'approvals.requested': '请求时间',
        'approvals.expires': '剩余',
        'approvals.decidedBy': '处理人',
        'approvals.args': '参数摘要',
        'approvals.result': '执行结果',
        'approvals.refresh': '刷新审批',
        'approvals.loadFailed': '审批记录加载失败',
        'agent.title': '允许 Agent 调用',
        'agent.desc': '开启后，DSH Agent 会获得一个 xuantong 工具，可列出并调用当前连接的全部 MCP 工具；关闭后立即移除。',
        'agent.on': '已开启',
        'agent.off': '未开启',
        'agent.loading': '读取 Agent 接入状态…',
        'agent.unavailable': 'Agent 桥不可用：Host 半未加载或控制路由不可达。',
        'agent.enable': '开启 Agent 接入',
        'agent.disable': '关闭 Agent 接入',
        'agent.refresh': '刷新状态',
        'agent.sync': '同步当前连接',
        'agent.mismatch': 'Agent 当前使用另一组凭据：',
        'agent.keyNote': 'endpoint 与 key 写入 DSH 凭据存储，不写入 profile 配置；开关只影响当前 profile 的所有 Agent。',
        'agent.tool': '工具',
        'agent.noConnection': '请先建立玄同连接。',
        'tools.note': '工具清单由 master 按 key 绑定账号的权限点与节点能力实时过滤；看不到某个工具说明当前账号或节点不满足条件。',
        'tools.search': '搜索工具名 / 描述',
        'tools.empty': '没有可用工具',
        'tools.emptyHint': '确认 MCP 服务已开启、账号有对应权限点，并已添加支持该能力的节点。',
        'tools.risk': '风险',
        'tools.risk.safe': '只读',
        'tools.risk.normal': '常规',
        'tools.risk.danger': '危险',
        'tools.params': '参数',
        'tools.noParams': '无参数',
        'tools.required': '必填',
        'tools.agentTitle': '高级：注册原生 MCP 工具',
        'tools.agentDesc': '如果希望 Agent 直接看到全部 mcp__xuantong__* 原生工具，可复制下面的 mcp-client 配置并重启 DSH；它与上面的 xuantong 开关二选一即可。',
        'tools.copyConfig': '复制原生 MCP 配置',
        'tools.configWarn': '该配置含明文 key，只会复制到剪贴板；请勿提交到仓库。',
        'settings.title': '连接设置',
        'settings.desc': '修改 master 端点或 MCP key。保存后会重新握手并刷新数据；失败时保留当前连接。',
        'settings.current': '当前连接',
        'settings.keyStored': 'key 保存在本浏览器 localStorage，不会写入 DSH 配置文件。',
        'settings.save': '保存并重连',
        'settings.cancel': '取消',
        'settings.disconnect': '断开并清除',
        'common.copy': '复制',
        'common.copied': '已复制',
        'common.loading': '加载中…',
        'common.none': '—',
        'common.unknown': '未知',
        'common.minutes': '分钟',
        'common.seconds': '秒',
        'common.hours': '小时',
        'common.days': '天',
        'common.justNow': '刚刚',
        'common.never': '从未',
        'kind.listener': '监听器',
        'kind.http': '监听器',
        'kind.pty': '终端',
        'kind.file': '文件',
        'kind.nc': 'NC',
        'kind.proxy': '代理',
        'category.platform': '平台',
        'category.host': '主机',
        'category.file': '文件',
        'category.implant': '后门生成',
        'category.mcp': 'MCP',
        'category.worker': '节点管理',
        'category.plugin': '插件管理',
        'category.nc': 'NC',
        'category.proxy': '代理',
        'category.log': '执行日志',
        'category.user': '用户管理',
        'category.role': '角色管理',
        'category.terminal': '终端',
        'category.other': '其他',
        // 作战编排（playbooks / runs）：文案全部走本字典，Host 返回的 error 正文只作补充。
        'tabs.ops': '作战编排',
        'ops.title': '作战编排',
        'ops.agentOn': 'Agent 接入已开启：可直接运行剧本。',
        'ops.agentOff': 'Agent 接入未开启：无法运行剧本。',
        'ops.agentOffHint': '请先在「MCP 工具」页顶部开启 Agent 接入。',
        'ops.refresh': '刷新剧本',
        'ops.historyRefresh': '刷新历史',
        'ops.loading': '剧本加载中…',
        'ops.catalogEmpty': '暂无可用剧本',
        'ops.catalogEmptyHint': '插件包内 playbooks/*.json 定义并校验通过后才会出现在这里。',
        'ops.error.network': '无法连接 Agent 桥：确认插件 Host 半已加载，并刷新页面后重试。',
        'ops.error.notFound': '剧本或运行记录不存在（运行数据只存在插件内存，重载后清空）。',
        'ops.error.badRequest': '参数不合法，请检查表单后重试。',
        'ops.error.busy': '该剧本已有运行中的实例，请等待结束或中止后再运行。',
        'ops.error.upstream': 'master MCP 调用失败：检查 Agent 凭据与玄同服务状态。',
        'ops.error.badResponse': 'Agent 桥返回了无法解析的响应。',
        'ops.error.unknown': '未知错误',
        'ops.validation': '请先补全必填项：',
        'ops.risk.safe': '安全',
        'ops.risk.normal': '常规',
        'ops.risk.dangerous': '危险',
        'ops.category.recon': '侦察',
        'ops.category.access': '投递',
        'ops.category.credential': '凭据',
        'ops.category.privesc': '提权',
        'ops.category.lateral': '横向',
        'ops.category.persistence': '维持',
        'ops.category.collection': '收集',
        'ops.category.cleanup': '收尾',
        'ops.category.report': '复盘',
        'ops.category.chain': '综合',
        'ops.category.other': '其他',
        'ops.steps': '步骤',
        'ops.tools': '依赖工具',
        'ops.whenToUse': '适用场景',
        'ops.targets.host': '单主机',
        'ops.targets.hosts': '多主机',
        'ops.targets.none': '平台级',
        'ops.run': '运行',
        'ops.running': '运行中…',
        'ops.starting': '提交中…',
        'ops.alreadyRunning': '该剧本正在运行，请等待结束或中止。',
        'ops.params': '运行参数',
        'ops.noParams': '该剧本没有额外参数。',
        'ops.paramChoose': '请选择…',
        'ops.toggleOn': '开启',
        'ops.toggleOff': '关闭',
        'ops.hostSelect': '目标主机',
        'ops.hostsSelect': '目标主机（可多选）',
        'ops.online': '在线',
        'ops.offline': '离线',
        'ops.allOnline': '全部在线',
        'ops.allOnlineMode': '当前：全部在线主机',
        'ops.selectedCount': '已选 {n} 台',
        'ops.clearSelection': '清空选择',
        'ops.noHosts': '没有可用主机',
        'ops.noHostsHint': '先确认已有后门上线，并在「会话」页刷新主机列表。',
        'ops.current': '当前运行',
        'ops.currentEmpty': '尚未运行剧本',
        'ops.currentHint': '在左侧选择剧本、填好参数后点「运行」。',
        'ops.status.running': '运行中',
        'ops.status.completed': '已完成',
        'ops.status.failed': '失败',
        'ops.status.awaiting_approval': '等待审批',
        'ops.status.aborted': '已中止',
        'ops.status.timeout': '超时',
        'ops.status.unknown': '未知状态',
        'ops.stepStatus.pending': '待执行',
        'ops.stepStatus.running': '执行中',
        'ops.stepStatus.ok': '成功',
        'ops.stepStatus.failed': '失败',
        'ops.stepStatus.skipped': '已跳过',
        'ops.stepStatus.awaiting_approval': '等待审批',
        'ops.stepType.cmd': '命令',
        'ops.stepType.tool': '工具',
        'ops.stepType.poll': '轮询',
        'ops.stepType.note': '人工确认',
        'ops.progress': '进度',
        'ops.elapsed': '耗时',
        'ops.startedAt': '开始',
        'ops.finishedAt': '结束',
        'ops.runId': '运行标识',
        'ops.noTargets': '暂无目标主机（运行开始时解析）。',
        'ops.stepsTitle': '步骤时间线',
        'ops.noSteps': '尚无步骤记录。',
        'ops.output': '输出',
        'ops.hideOutput': '收起输出',
        'ops.outputEmpty': '（空）',
        'ops.truncated': '（输出已截断）',
        'ops.awaiting': '等待人工审批',
        'ops.awaitingHint': '危险操作已被玄同 master 拦截：请在玄同控制台 #/mcp 批准后点「继续」。',
        'ops.resume': '继续',
        'ops.resuming': '继续中…',
        'ops.abort': '中止',
        'ops.aborting': '中止中…',
        'ops.report': '运行报告',
        'ops.reportEmpty': '本次运行没有生成报告。',
        'ops.copyReport': '复制报告',
        'ops.refreshStatus': '刷新状态',
        'ops.history': '历史运行',
        'ops.historyEmpty': '暂无历史运行',
        'ops.historyEmptyHint': '运行过的剧本会出现在这里，最多展示最近 5 条。',
        'ops.note': '编排在插件 Host 半执行、经 master MCP 调用工具；运行数据只存在 Host 内存，插件重载或 DSH 重启后清空。危险步骤仍需在玄同控制台审批。',
        'ops.runNote': '运行后会持续轮询进度；可以切走页签，回来继续看。',
        'ops.dangerNote': '包含危险操作：运行到该步骤会被 master 拦截，需在玄同控制台批准后点「继续」。',
      },
      en: {
        'meta.title': 'Xuantong sessions',
        'meta.description': "Views Xuantong C2 sessions, nodes, approvals, and MCP tools through the master's MCP endpoint.",
        title: 'Xuantong sessions',
        subtitle: 'C2 sessions, nodes, and approvals from the master MCP endpoint',
        connected: 'Connected',
        refresh: 'Refresh',
        settings: 'Connection',
        'setup.title': 'Connect to Xuantong master',
        'setup.desc': 'Enter the master MCP endpoint and its 16-character MCP key. The key stays in this browser and calls tools with the bound account permissions.',
        'setup.endpoint': 'Endpoint',
        'setup.endpointHint': 'A bare host such as http://127.0.0.1:8080 gets /mcp appended.',
        'setup.key': 'MCP key',
        'setup.keyHint': 'Create one under MCP service in the Xuantong console; the plaintext is shown only once.',
        'setup.connect': 'Connect',
        'setup.connecting': 'Connecting…',
        'setup.help': 'Prerequisites: the master is running, the MCP service is enabled, the key account holds the needed permissions, and this browser can reach the endpoint (CORS is enabled).',
        'err.endpoint': 'Invalid endpoint. Enter an http(s) URL.',
        'err.key': 'The MCP key cannot be empty.',
        'err.network': 'Cannot reach the endpoint. Check the address, port, network, and that the master is reachable.',
        'err.auth': 'The MCP key is invalid or disabled, or its account was removed.',
        'err.disabled': 'The Xuantong MCP service is disabled. Enable it under MCP service in the console.',
        'err.permission': 'The key account lacks the permission required for this operation.',
        'err.toolMissing': 'The tool is unavailable for the current node capabilities or account permissions.',
        'err.timeout': 'The request timed out. Check the master and node status.',
        'err.unknown': 'Unknown error',
        'tabs.sessions': 'Sessions',
        'tabs.nodes': 'Nodes',
        'tabs.stats': 'Call stats',
        'tabs.nc': 'NC',
        'tabs.proxy': 'Proxy',
        'tabs.approvals': 'Approvals',
        'tabs.tools': 'MCP tools',
        'stats.workers': 'Nodes',
        'stats.online': 'online',
        'stats.sessions': 'Sessions',
        'stats.pending': 'Pending',
        'stats.tools': 'Tools',
        'stats.updated': 'updated',
        'callstats.total': 'Total calls',
        'callstats.success': 'Succeeded',
        'callstats.failure': 'Failed',
        'callstats.intercept': 'Intercepted',
        'callstats.rate': 'Success rate',
        'callstats.rateHint': 'success ÷ (success + failure)',
        'callstats.today': 'today',
        'callstats.trend': 'Daily trend',
        'callstats.ops': 'Per-tool breakdown',
        'callstats.empty': 'No calls recorded',
        'callstats.noTool': 'This account or node does not provide mcp.stats (requires mcp:view).',
        'callstats.loadFailed': 'Call stats failed to load',
        'callstats.days': 'Window',
        'callstats.calls': 'calls',
        'callstats.op': 'Tool',
        'sessions.search': 'Search hostname, IP, user, or remark',
        'sessions.onlineOnly': 'Online only',
        'sessions.empty': 'No sessions',
        'sessions.emptyHint': 'MCP exposes controlled hosts from listener nodes only. Confirm a beacon is online and the account has host:view.',
        'sessions.scopeNote': 'This page shows listener-node hosts, both direct beacons and internal hosts reached through a lateral link. NC hosts and proxy forwards have their own tabs; use the Xuantong console for PTY terminals and the network topology.',
        'sessions.filterAll': 'All',
        'sessions.filterDirect': 'Direct',
        'sessions.filterLateral': 'Internal',
        'sessions.direct': 'direct',
        'sessions.lateral': 'internal',
        'sessions.entry': 'Entry',
        'sessions.parent': 'Parent',
        'sessions.entryAddr': 'Entry address',
        'sessions.link': 'Link',
        'sessions.truncated': 'Loaded {loaded} of {total} hosts: narrow the search, or page through host.list under MCP tools.',
        'sessions.select': 'Select a session',
        'sessions.selectHint': 'Inspect its task log and send commands.',
        'sessions.online': 'online',
        'sessions.offline': 'offline',
        'sessions.worker': 'Listener node',
        'sessions.id': 'Host ID',
        'sessions.os': 'OS',
        'sessions.user': 'User',
        'sessions.localIp': 'Local IP',
        'sessions.remoteIp': 'Remote IP',
        'sessions.remark': 'Remark',
        'sessions.caps': 'Beacon capabilities',
        'sessions.heartbeat': 'Last heartbeat',
        'sessions.sleep': 'Sleep interval',
        'sessions.codeType': 'Payload type',
        'sessions.unknown': 'unknown',
        'sessions.loadFailed': 'Session load failed',
        'nc.title': 'NC rebound hosts',
        'nc.empty': 'No NC rebound hosts',
        'nc.emptyHint': 'Add an NC node and grant the account host:view.',
        'nc.node': 'NC node',
        'nc.remote': 'Remote address',
        'nc.listen': 'Listen port',
        'nc.status': 'Status',
        'nc.connected': 'Connected',
        'nc.occupied': 'Terminal occupied by',
        'nc.remark': 'Remark',
        'nc.bytes': 'Bytes in',
        'nc.loadFailed': 'NC host load failed',
        'proxy.title': 'Port forwards',
        'proxy.empty': 'No port forwards',
        'proxy.emptyHint': 'Add a proxy node and grant the account proxy:view.',
        'proxy.node': 'Proxy node',
        'proxy.listen': 'Listen',
        'proxy.target': 'Target',
        'proxy.host': 'Host',
        'proxy.listener': 'Listener node',
        'proxy.status': 'Status',
        'proxy.conns': 'Conns',
        'proxy.traffic': 'Traffic',
        'proxy.remark': 'Remark',
        'proxy.loadFailed': 'Proxy forward load failed',
        'detail.command': 'Run command',
        'detail.commandMode': 'Mode',
        'detail.commandShell': 'shell command',
        'detail.commandHost': 'host directive',
        'detail.commandHint': 'shell commands go through host.cmd (it prefixes shell); host directives go through host.command, where the listener parses the whole line and shell/execute payloads are risk-checked per call.',
        'detail.commandPlaceholder': 'Enter a command; the host runs it as its current account…',
        'detail.commandPlaceholderHost': 'Whole host directive: shell whoami / execute C:\\Windows\\System32\\cmd.exe / help',
        'detail.commandHelp': 'Show directives',
        'detail.commandHelpEmpty': 'The listener returned no directive list.',
        'detail.commandHelpFailed': 'Directive list failed to load',
        'detail.commandLocal': 'Local output returned; no task was queued.',
        'detail.taskType': 'Task type',
        'detail.noHostCommandTool': 'This account or node does not support host.command.',
        'detail.send': 'Send',
        'detail.sending': 'Sending…',
        'detail.commandSent': 'Command queued. Its result will appear in the task log.',
        'detail.taskId': 'Task ID',
        'detail.tasklog': 'Task log',
        'detail.tasklogEmpty': 'No task records',
        'detail.tasklogHint': 'Task records come from host.tasklog; the master redacts sensitive fields.',
        'detail.refreshLog': 'Refresh log',
        'detail.waiting': 'Waiting for a result…',
        'detail.noTasklogTool': 'This account or node does not support host.tasklog.',
        'detail.noCommandTool': 'This account or node does not support host.cmd.',
        'detail.loadFailed': 'Task log load failed',
        'nodes.empty': 'No nodes',
        'nodes.emptyHint': 'Add a worker under Nodes in the Xuantong console.',
        'nodes.needPerm': 'The key account lacks worker:view, or no node is registered.',
        'nodes.name': 'Node',
        'nodes.kind': 'Kind',
        'nodes.addr': 'Address',
        'nodes.spec': 'Spec',
        'nodes.version': 'Version',
        'nodes.status': 'Status',
        'nodes.lastSeen': 'Last seen',
        'nodes.remark': 'Remark',
        'nodes.loadFailed': 'Node load failed',
        'approvals.note': 'Shows approvals requested by this MCP key. This view is read-only; approve or reject in the Xuantong console under MCP service.',
        'approvals.empty': 'No approvals',
        'approvals.emptyHint': 'Dangerous operations intercepted by MCP appear here.',
        'approvals.pending': 'pending',
        'approvals.approved': 'approved',
        'approvals.rejected': 'rejected',
        'approvals.expired': 'expired',
        'approvals.op': 'Operation',
        'approvals.requested': 'Requested',
        'approvals.expires': 'Expires in',
        'approvals.decidedBy': 'Decided by',
        'approvals.args': 'Arguments',
        'approvals.result': 'Result',
        'approvals.refresh': 'Refresh approvals',
        'approvals.loadFailed': 'Approval load failed',
        'agent.title': 'Allow agent access',
        'agent.desc': 'When enabled, the DSH agent gets a xuantong tool that lists and calls every MCP tool of the current connection. Disabling removes it immediately.',
        'agent.on': 'enabled',
        'agent.off': 'disabled',
        'agent.loading': 'Reading agent access status…',
        'agent.unavailable': 'Agent bridge unavailable: the Host half or its control route is not loaded.',
        'agent.enable': 'Enable agent access',
        'agent.disable': 'Disable agent access',
        'agent.refresh': 'Refresh status',
        'agent.sync': 'Sync current connection',
        'agent.mismatch': 'The agent currently uses another credential:',
        'agent.keyNote': 'The endpoint and key go to the DSH credential store, not profile configuration. The switch affects every agent in this profile.',
        'agent.tool': 'tool',
        'agent.noConnection': 'Connect to Xuantong first.',
        'tools.note': 'The master filters tools by the key account permissions and current node capabilities. A missing tool means the account or node does not satisfy it.',
        'tools.search': 'Search tool name or description',
        'tools.empty': 'No tools available',
        'tools.emptyHint': 'Enable the MCP service, grant the account the required permissions, and add a node that supports the capability.',
        'tools.risk': 'Risk',
        'tools.risk.safe': 'safe',
        'tools.risk.normal': 'normal',
        'tools.risk.danger': 'dangerous',
        'tools.params': 'Parameters',
        'tools.noParams': 'No parameters',
        'tools.required': 'required',
        'tools.agentTitle': 'Advanced: native MCP tools',
        'tools.agentDesc': 'To expose all native mcp__xuantong__* tools directly, copy the mcp-client row below into the profile and restart DSH. Use either this or the xuantong switch above.',
        'tools.copyConfig': 'Copy native MCP config',
        'tools.configWarn': 'The snippet contains the plaintext key and is only copied to the clipboard. Do not commit it.',
        'settings.title': 'Connection',
        'settings.desc': 'Change the master endpoint or MCP key. Saving reconnects and refreshes; a failure keeps the current connection.',
        'settings.current': 'Current',
        'settings.keyStored': 'The key stays in this browser localStorage and is never written to DSH configuration.',
        'settings.save': 'Save and reconnect',
        'settings.cancel': 'Cancel',
        'settings.disconnect': 'Disconnect and clear',
        'common.copy': 'Copy',
        'common.copied': 'Copied',
        'common.loading': 'Loading…',
        'common.none': '—',
        'common.unknown': 'unknown',
        'common.minutes': 'min',
        'common.seconds': 's',
        'common.hours': 'h',
        'common.days': 'd',
        'common.justNow': 'just now',
        'common.never': 'never',
        'kind.listener': 'Listener',
        'kind.http': 'Listener',
        'kind.pty': 'Terminal',
        'kind.file': 'File',
        'kind.nc': 'NC',
        'kind.proxy': 'Proxy',
        'category.platform': 'Platform',
        'category.host': 'Host',
        'category.file': 'File',
        'category.implant': 'Implant',
        'category.mcp': 'MCP',
        'category.worker': 'Nodes',
        'category.plugin': 'Plugins',
        'category.nc': 'NC',
        'category.proxy': 'Proxy',
        'category.log': 'Logs',
        'category.user': 'Users',
        'category.role': 'Roles',
        'category.terminal': 'Terminal',
        'category.other': 'Other',
        'tabs.ops': 'Playbooks',
        'ops.title': 'Playbooks',
        'ops.agentOn': 'Agent access is enabled: playbooks can run.',
        'ops.agentOff': 'Agent access is disabled: playbooks cannot run.',
        'ops.agentOffHint': 'Enable agent access with the switch at the top of the MCP tools tab first.',
        'ops.refresh': 'Refresh playbooks',
        'ops.historyRefresh': 'Refresh runs',
        'ops.loading': 'Loading playbooks…',
        'ops.catalogEmpty': 'No playbooks available',
        'ops.catalogEmptyHint': 'Playbooks appear after the plugin package ships valid playbooks/*.json definitions.',
        'ops.error.network': 'Cannot reach the agent bridge. Confirm the Host half of the plugin is loaded and reload the page.',
        'ops.error.notFound': 'The playbook or run does not exist (runs live in plugin memory only and are cleared on reload).',
        'ops.error.badRequest': 'Invalid parameters. Check the form and retry.',
        'ops.error.busy': 'This playbook already has a running instance. Wait for it to finish or abort it.',
        'ops.error.upstream': 'The master MCP call failed. Check the agent credential and the Xuantong service.',
        'ops.error.badResponse': 'The agent bridge returned a response that cannot be parsed.',
        'ops.error.unknown': 'Unknown error',
        'ops.validation': 'Fill in the required fields first: ',
        'ops.risk.safe': 'safe',
        'ops.risk.normal': 'normal',
        'ops.risk.dangerous': 'dangerous',
        'ops.category.recon': 'Recon',
        'ops.category.access': 'Access',
        'ops.category.credential': 'Credentials',
        'ops.category.privesc': 'Privesc',
        'ops.category.lateral': 'Lateral',
        'ops.category.persistence': 'Persistence',
        'ops.category.collection': 'Collection',
        'ops.category.cleanup': 'Cleanup',
        'ops.category.report': 'Report',
        'ops.category.chain': 'Chain',
        'ops.category.other': 'Other',
        'ops.steps': 'Steps',
        'ops.tools': 'Tools',
        'ops.whenToUse': 'When to use',
        'ops.targets.host': 'Single host',
        'ops.targets.hosts': 'Multiple hosts',
        'ops.targets.none': 'Platform-wide',
        'ops.run': 'Run',
        'ops.running': 'Running…',
        'ops.starting': 'Submitting…',
        'ops.alreadyRunning': 'This playbook is running. Wait for it to finish or abort it.',
        'ops.params': 'Run parameters',
        'ops.noParams': 'This playbook has no extra parameters.',
        'ops.paramChoose': 'Choose…',
        'ops.toggleOn': 'on',
        'ops.toggleOff': 'off',
        'ops.hostSelect': 'Target host',
        'ops.hostsSelect': 'Target hosts (multi-select)',
        'ops.online': 'online',
        'ops.offline': 'offline',
        'ops.allOnline': 'All online',
        'ops.allOnlineMode': 'Current: every online host',
        'ops.selectedCount': '{n} selected',
        'ops.clearSelection': 'Clear selection',
        'ops.noHosts': 'No hosts available',
        'ops.noHostsHint': 'Confirm a beacon is online, then refresh the host list on the Sessions tab.',
        'ops.current': 'Current run',
        'ops.currentEmpty': 'No run yet',
        'ops.currentHint': 'Pick a playbook on the left, fill in the parameters, then press Run.',
        'ops.status.running': 'running',
        'ops.status.completed': 'completed',
        'ops.status.failed': 'failed',
        'ops.status.awaiting_approval': 'awaiting approval',
        'ops.status.aborted': 'aborted',
        'ops.status.timeout': 'timed out',
        'ops.status.unknown': 'unknown state',
        'ops.stepStatus.pending': 'pending',
        'ops.stepStatus.running': 'running',
        'ops.stepStatus.ok': 'ok',
        'ops.stepStatus.failed': 'failed',
        'ops.stepStatus.skipped': 'skipped',
        'ops.stepStatus.awaiting_approval': 'awaiting approval',
        'ops.stepType.cmd': 'command',
        'ops.stepType.tool': 'tool',
        'ops.stepType.poll': 'poll',
        'ops.stepType.note': 'manual note',
        'ops.progress': 'Progress',
        'ops.elapsed': 'Elapsed',
        'ops.startedAt': 'Started',
        'ops.finishedAt': 'Finished',
        'ops.runId': 'Run ID',
        'ops.noTargets': 'No target hosts yet (resolved when the run starts).',
        'ops.stepsTitle': 'Step timeline',
        'ops.noSteps': 'No step records yet.',
        'ops.output': 'Output',
        'ops.hideOutput': 'Hide output',
        'ops.outputEmpty': '(empty)',
        'ops.truncated': '(output truncated)',
        'ops.awaiting': 'Waiting for manual approval',
        'ops.awaitingHint': 'The master intercepted a dangerous operation: approve it in the Xuantong console under #/mcp, then press Resume.',
        'ops.resume': 'Resume',
        'ops.resuming': 'Resuming…',
        'ops.abort': 'Abort',
        'ops.aborting': 'Aborting…',
        'ops.report': 'Run report',
        'ops.reportEmpty': 'This run produced no report.',
        'ops.copyReport': 'Copy report',
        'ops.refreshStatus': 'Refresh status',
        'ops.history': 'Recent runs',
        'ops.historyEmpty': 'No runs yet',
        'ops.historyEmptyHint': 'Finished and running playbooks show up here, most recent five.',
        'ops.note': 'Playbooks execute in the plugin Host half through master MCP tools. Runs live only in Host memory and are cleared when the plugin or DSH restarts. Dangerous steps still require approval in the Xuantong console.',
        'ops.runNote': 'Progress is polled while the run is active. You can leave this tab and come back later.',
        'ops.dangerNote': 'Contains dangerous operations: the master intercepts them and waits for console approval before Resume.',
      },
    };

    // 工具风险档（master 注册表口径：internal/master/api/mcp_tools_*.go 的 Risk 字段，
    // 另有 internal/master/mcp/server.go 构造期注册的两个 mcp.approval.*）。
    // tools/list 的描述里危险工具自带「【危险操作…】」标记；这张显式表让面板在描述
    // 被改写、缺失或旧 master 不返回描述时仍能标对风险档。
    // 新增或调整工具时同步本表；test/sync.test.mjs 会拿它与 master 注册代码逐项比对。
    const TOOL_RISK = {
      'file.cred.del': 'dangerous',
      'file.cred.get': 'normal',
      'file.cred.list': 'safe',
      'file.cred.put': 'dangerous',
      'file.curlkey.create': 'normal',
      'file.curlkey.list': 'safe',
      'file.curlkey.revoke': 'normal',
      'file.meta.delete': 'dangerous',
      'file.object.grant': 'normal',
      'file.store.list': 'safe',
      'file.store.register': 'normal',
      'file.store.upload': 'normal',
      'file.sync.list': 'safe',
      'host.clone': 'dangerous',
      'host.cmd': 'normal',
      'host.command': 'normal',
      'host.command.help': 'safe',
      'host.detail': 'safe',
      'host.dir.create': 'normal',
      'host.dir.list': 'safe',
      'host.exec': 'normal',
      'host.exit': 'dangerous',
      'host.file.delete': 'dangerous',
      'host.file.dispatch': 'normal',
      'host.file.download': 'normal',
      'host.file.rename': 'normal',
      'host.file.upload': 'normal',
      'host.file.zip': 'normal',
      'host.inject': 'dangerous',
      'host.lateral.close': 'normal',
      'host.lateral.create': 'dangerous',
      'host.lateral.exec': 'dangerous',
      'host.lateral.list': 'safe',
      'host.lateral.remove': 'dangerous',
      'host.lateral.start': 'normal',
      'host.list': 'safe',
      'host.plugin.kill': 'dangerous',
      'host.plugin.list': 'safe',
      'host.proc.kill': 'dangerous',
      'host.proc.list': 'safe',
      'host.remark': 'normal',
      'host.remove': 'dangerous',
      'host.settime': 'normal',
      'host.task.get': 'safe',
      'host.tasklog': 'safe',
      'host.tasklog.clear': 'dangerous',
      'host.terminal.open': 'normal',
      'host.terminal.relay.close': 'normal',
      'host.terminal.relay.exec': 'normal',
      'host.terminal.relay.list': 'safe',
      'host.terminal.relay.open': 'normal',
      'host.terminal.relay.read': 'safe',
      'host.token.make': 'normal',
      'host.token.revert': 'normal',
      'host.token.status': 'normal',
      'host.token.steal': 'normal',
      'host.topology': 'safe',
      'implant.artifact.delete': 'dangerous',
      'implant.artifact.list': 'safe',
      'implant.generate': 'normal',
      'implant.menu': 'safe',
      'log.audit.clear': 'dangerous',
      'log.audit.list': 'safe',
      'log.system.list': 'safe',
      'mcp.approval.decide': 'normal',
      'mcp.approval.list': 'safe',
      'mcp.approval.status': 'safe',
      'mcp.danger.list': 'safe',
      'mcp.key.add': 'normal',
      'mcp.key.del': 'dangerous',
      'mcp.key.list': 'safe',
      'mcp.setting': 'dangerous',
      'mcp.stats': 'safe',
      'mcp.status': 'safe',
      'nc.host.close': 'normal',
      'nc.host.list': 'safe',
      'nc.host.remark': 'normal',
      'nc.host.remove': 'dangerous',
      'nc.host.session': 'normal',
      'nc.relay.close': 'normal',
      'nc.relay.exec': 'normal',
      'nc.relay.list': 'safe',
      'nc.relay.open': 'normal',
      'nc.relay.read': 'safe',
      'platform.dashboard': 'safe',
      'platform.sysinfo': 'safe',
      'platform.worker.list': 'safe',
      'plugin.info': 'normal',
      'plugin.list': 'safe',
      'plugin.load': 'normal',
      'proxy.forward.close': 'normal',
      'proxy.forward.create': 'normal',
      'proxy.forward.list': 'safe',
      'proxy.forward.probe': 'safe',
      'proxy.forward.redispatch': 'normal',
      'proxy.forward.remark': 'normal',
      'proxy.forward.remove': 'dangerous',
      'proxy.link.create': 'normal',
      'proxy.link.list': 'safe',
      'proxy.link.remove': 'normal',
      'proxy.port.check': 'safe',
      'proxy.port.recommend': 'safe',
      'proxy.top.abort': 'dangerous',
      'proxy.top.graph': 'safe',
      'proxy.top.restore': 'dangerous',
      'proxy.top.run': 'dangerous',
      'proxy.top.save': 'normal',
      'proxy.top.status': 'safe',
      'role.add': 'normal',
      'role.delete': 'dangerous',
      'role.list': 'safe',
      'role.perm.catalog': 'safe',
      'role.perms.set': 'normal',
      'user.add': 'normal',
      'user.delete': 'dangerous',
      'user.list': 'safe',
      'user.loginlog': 'safe',
      'user.password.reset': 'normal',
      'user.rename': 'normal',
      'user.role.options': 'safe',
      'user.role.set': 'normal',
      'worker.add': 'normal',
      'worker.console.exec': 'normal',
      'worker.probe': 'safe',
      'worker.remove': 'dangerous',
      'worker.server.get': 'safe',
      'worker.server.set': 'normal',
      'worker.yunfunc.get': 'safe',
      'worker.yunfunc.set': 'normal',
    };
    // 兜底：表里没有的工具（新 master 新增、插件未同步）按末段动词推断「常规」，
    // 其余按只读；危险档只认注册表，不猜。
    const RISK_TAIL_FALLBACK = new Set([
      'add',
      'create',
      'set',
      'settime',
      'remark',
      'generate',
      'upload',
      'register',
      'grant',
      'dispatch',
      'download',
      'exec',
      'cmd',
      'zip',
      'rename',
      'load',
      'session',
      'open',
      'close',
      'redispatch',
      'decide',
      'revoke',
      'reset',
      'start',
      'put',
      'make',
      'steal',
      'revert',
      'console',
    ]);

    class McpError extends Error {
      constructor(code, message, data) {
        super(message || String(code));
        this.name = 'McpError';
        this.code = code;
        this.data = data;
      }
    }

    function normalizeEndpoint(input) {
      const raw = String(input || '').trim();
      if (!raw) return '';
      const withScheme = /^[a-z][a-z0-9+.-]*:\/\//i.test(raw) ? raw : `http://${raw}`;
      let url;
      try {
        url = new URL(withScheme);
      } catch (err) {
        return '';
      }
      if (url.protocol !== 'http:' && url.protocol !== 'https:') return '';
      let path = url.pathname.replace(/\/+$/, '');
      if (!path || path === '/') path = '/mcp';
      else if (path === '/api/v1') path = '/mcp';
      url.pathname = path;
      url.search = '';
      url.hash = '';
      return url.toString().replace(/\/+$/, '');
    }

    function readStoredConnection() {
      try {
        const raw = window.localStorage.getItem(STORAGE_KEY);
        if (!raw) return null;
        const value = JSON.parse(raw);
        if (!value || typeof value.endpoint !== 'string' || typeof value.key !== 'string') return null;
        if (!value.endpoint || !value.key) return null;
        return { endpoint: value.endpoint, key: value.key };
      } catch (err) {
        return null;
      }
    }

    function writeStoredConnection(connection) {
      try {
        window.localStorage.setItem(STORAGE_KEY, JSON.stringify(connection));
      } catch (err) {
        /* localStorage can be unavailable; the in-memory connection still works. */
      }
    }

    function clearStoredConnection() {
      try {
        window.localStorage.removeItem(STORAGE_KEY);
      } catch (err) {
        /* ignore */
      }
    }

    function maskKey(key) {
      const text = String(key || '');
      if (!text) return '';
      if (text.length <= 8) return `${text.slice(0, 1)}••••`;
      return `${text.slice(0, 4)}••••${text.slice(-3)}`;
    }

    function toMillis(value) {
      const n = Number(value);
      if (!Number.isFinite(n) || n <= 0) return 0;
      return n > 1e12 ? n : n * 1000;
    }

    function fmtTime(value) {
      const ms = toMillis(value);
      if (!ms) return '—';
      const date = new Date(ms);
      const now = new Date();
      const sameDay =
        date.getFullYear() === now.getFullYear() &&
        date.getMonth() === now.getMonth() &&
        date.getDate() === now.getDate();
      return sameDay
        ? date.toLocaleTimeString()
        : date.toLocaleString(undefined, {
            month: '2-digit',
            day: '2-digit',
            hour: '2-digit',
            minute: '2-digit',
          });
    }

    function fmtAgo(value, t) {
      const ms = toMillis(value);
      if (!ms) return t('common.never');
      const diff = Math.max(0, Date.now() - ms);
      if (diff < 60 * 1000) return t('common.justNow');
      if (diff < 60 * 60 * 1000) return `${Math.floor(diff / 60000)}${t('common.minutes')}`;
      if (diff < 24 * 60 * 60 * 1000) return `${Math.floor(diff / 3600000)}${t('common.hours')}`;
      return `${Math.floor(diff / 86400000)}${t('common.days')}`;
    }

    function fmtRemaining(value, t) {
      const ms = toMillis(value);
      if (!ms) return '—';
      const diff = ms - Date.now();
      if (diff <= 0) return t('approvals.expired');
      const seconds = Math.ceil(diff / 1000);
      if (seconds < 60) return `${seconds}${t('common.seconds')}`;
      const minutes = Math.ceil(seconds / 60);
      if (minutes < 60) return `${minutes}${t('common.minutes')}`;
      return `${Math.ceil(minutes / 60)}${t('common.hours')}`;
    }

    function fmtBytes(value) {
      const n = Number(value) || 0;
      if (n < 1024) return `${n} B`;
      if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KiB`;
      if (n < 1024 * 1024 * 1024) return `${(n / (1024 * 1024)).toFixed(1)} MiB`;
      return `${(n / (1024 * 1024 * 1024)).toFixed(1)} GiB`;
    }

    function normalizeCallStats(data) {
      if (!data || typeof data !== 'object') return null;
      const num = (value) => {
        const n = Number(value);
        return Number.isFinite(n) ? n : 0;
      };
      const today = data.today && typeof data.today === 'object' ? data.today : {};
      const trend = data.trend && typeof data.trend === 'object' ? data.trend : {};
      const series = (value) => (Array.isArray(value) ? value.map(num) : []);
      const ops = Array.isArray(data.ops)
        ? data.ops.map((op) => ({
            op_id: String((op && op.op_id) || ''),
            total: num(op && op.total),
            success: num(op && op.success),
            failure: num(op && op.failure),
            intercept: num(op && op.intercept),
          }))
        : [];
      return {
        total: num(data.total),
        success: num(data.success),
        failure: num(data.failure),
        intercept: num(data.intercept),
        successRate: num(data.success_rate),
        today: {
          total: num(today.total),
          success: num(today.success),
          failure: num(today.failure),
          intercept: num(today.intercept),
        },
        days: Array.isArray(trend.days) ? trend.days.map((day) => String(day)) : [],
        successSeries: series(trend.success),
        failureSeries: series(trend.failure),
        interceptSeries: series(trend.intercept),
        ops,
        updatedAt: num(data.updated_at),
      };
    }

    function clipText(value, max) {
      const text = String(value == null ? '' : value);
      return text.length > max ? `${text.slice(0, max)}\n…` : text;
    }

    function pretty(value) {
      if (value === undefined || value === null || value === '') return '';
      if (typeof value === 'string') return value;
      try {
        return JSON.stringify(value, null, 2);
      } catch (err) {
        return String(value);
      }
    }

    function asArray(value) {
      return Array.isArray(value) ? value : [];
    }

    function dataOf(payload) {
      if (payload && typeof payload === 'object' && !Array.isArray(payload)) {
        if (Object.prototype.hasOwnProperty.call(payload, 'data')) return payload.data;
        if (Array.isArray(payload.approvals)) return payload.approvals;
      }
      return payload;
    }

    function toolText(result) {
      if (!result || !Array.isArray(result.content)) return '';
      return result.content
        .filter((part) => part && part.type === 'text' && typeof part.text === 'string')
        .map((part) => part.text)
        .join('\n');
    }

    function toolPayload(result) {
      const text = toolText(result);
      if (!text) return null;
      try {
        return JSON.parse(text);
      } catch (err) {
        return { text };
      }
    }

    function errorText(err, t) {
      if (!err) return '';
      if (err instanceof McpError) {
        if (err.code === 'endpoint') return t('err.endpoint');
        if (err.code === 'key') return t('err.key');
        if (err.code === 'timeout') return t('err.timeout');
        if (err.code === -32001) return t('err.auth');
        if (err.code === -32002) return t('err.disabled');
        if (err.code === -32003) return t('err.permission');
        if (err.code === -32004) return t('err.toolMissing');
        return err.message || t('err.unknown');
      }
      if (err && (err.name === 'TypeError' || /failed to fetch|network|load failed/i.test(String(err.message || '')))) {
        return t('err.network');
      }
      return (err && err.message) || String(err) || t('err.unknown');
    }

    // 台账里的监听器节点 kind 是 listener；master 启动时会把旧 http 台账迁移成 listener。
    // 两个值都认，避免旧快照或旧 master 下会话页变空。
    function isListenerKind(kind) {
      return kind === 'listener' || kind === 'http';
    }

    // 入口分类：direct（直连回连）或 lateral（经父级横向链路接入）。
    function hostEntry(host) {
      return host && host.entry === 'lateral' ? 'lateral' : 'direct';
    }

    function hostDepth(host) {
      const depth = host && host.lateral ? Number(host.lateral.depth) : 0;
      return Number.isFinite(depth) && depth > 0 ? depth : 0;
    }

    function kindLabel(kind, t) {
      const key = `kind.${kind}`;
      const value = t(key);
      return value === key ? kind || t('common.unknown') : value;
    }

    function categoryLabel(name, t) {
      const text = String(name || '');
      if (text.startsWith('host.terminal.') || text.startsWith('nc.relay.')) return t('category.terminal');
      if (text.startsWith('nc.host.')) return t('category.nc');
      if (text === 'host.file.upload' || text === 'host.file.download' || text === 'host.file.dispatch') {
        return t('category.file');
      }
      const prefix = text.split('.')[0];
      const map = {
        platform: 'category.platform',
        worker: 'category.worker',
        host: 'category.host',
        file: 'category.file',
        plugin: 'category.plugin',
        implant: 'category.implant',
        nc: 'category.nc',
        proxy: 'category.proxy',
        log: 'category.log',
        user: 'category.user',
        role: 'category.role',
        mcp: 'category.mcp',
      };
      return t(map[prefix] || 'category.other');
    }

    function riskOf(tool) {
      const name = (tool && tool.name) || '';
      const mapped = TOOL_RISK[name];
      if (mapped === 'dangerous') return 'danger';
      if (mapped === 'normal') return 'normal';
      if (mapped === 'safe') return 'safe';
      const description = (tool && tool.description) || '';
      if (description.includes('【危险操作')) return 'danger';
      const tail = String(name).split('.').pop();
      if (RISK_TAIL_FALLBACK.has(tail)) return 'normal';
      return 'safe';
    }

    function riskLabel(risk, t) {
      return t(`tools.risk.${risk}`);
    }

    function approvalTone(status) {
      if (status === 'pending') return 'warn';
      if (status === 'approved') return 'success';
      if (status === 'rejected') return 'danger';
      return 'idle';
    }

    function approvalLabel(status, t) {
      return t(`approvals.${status || 'expired'}`);
    }

    function osGlyph(host) {
      const text = `${(host && host.os_type) || ''} ${(host && host.os_version) || ''}`.toLowerCase();
      if (text.includes('windows') || text.startsWith('win')) return 'W';
      if (text.includes('linux') || text.includes('ubuntu') || text.includes('debian')) return 'L';
      return '?';
    }

    function osClass(host) {
      const text = `${(host && host.os_type) || ''} ${(host && host.os_version) || ''}`.toLowerCase();
      if (text.includes('windows') || text.startsWith('win')) return 'win';
      if (text.includes('linux') || text.includes('ubuntu') || text.includes('debian')) return 'linux';
      return 'other';
    }

    function shortId(id) {
      const text = String(id || '');
      if (!text) return '—';
      return text.length > 14 ? `${text.slice(0, 8)}…${text.slice(-4)}` : text;
    }

    function buildAgentConfig(endpoint, key) {
      return [
        '- insert:',
        '    - id: xuantong-mcp',
        "      name: '@deepseek-ai/dsh-mcp-client'",
        '      config:',
        `        serverName: ${AGENT_SERVER_NAME}`,
        '        transport: streamable-http',
        `        url: '${String(endpoint || '').replace(/'/g, "''")}'`,
        '        headers:',
        `          Authorization: 'Bearer ${String(key || '').replace(/'/g, "''")}'`,
        '        failOnStartupError: false',
      ].join('\n');
    }

    async function copyText(text) {
      try {
        if (navigator.clipboard && navigator.clipboard.writeText) {
          await navigator.clipboard.writeText(text);
          return true;
        }
      } catch (err) {
        /* fall through */
      }
      try {
        const area = document.createElement('textarea');
        area.value = text;
        area.setAttribute('readonly', 'readonly');
        area.style.position = 'fixed';
        area.style.opacity = '0';
        document.body.appendChild(area);
        area.select();
        const ok = document.execCommand('copy');
        document.body.removeChild(area);
        return ok;
      } catch (err) {
        return false;
      }
    }

    class McpClient {
      constructor(endpoint, key) {
        this.endpoint = endpoint;
        this.key = key;
        this.seq = 0;
      }

      async request(method, params, timeoutMs) {
        const id = ++this.seq;
        const controller = new AbortController();
        const timer = window.setTimeout(() => controller.abort(), timeoutMs || REQUEST_TIMEOUT_MS);
        let response;
        let text = '';
        try {
          response = await fetch(this.endpoint, {
            method: 'POST',
            mode: 'cors',
            credentials: 'omit',
            headers: {
              'Content-Type': 'application/json',
              Accept: 'application/json',
              Authorization: `Bearer ${this.key}`,
            },
            body: JSON.stringify({
              jsonrpc: '2.0',
              id,
              method,
              params: params || {},
            }),
            signal: controller.signal,
          });
          text = await response.text();
        } catch (err) {
          if (err && err.name === 'AbortError') {
            throw new McpError('timeout', 'request timed out');
          }
          throw err;
        } finally {
          window.clearTimeout(timer);
        }

        let body = null;
        if (text) {
          try {
            body = JSON.parse(text);
          } catch (err) {
            body = null;
          }
        }
        if (!response.ok) {
          if (body && body.error) {
            throw new McpError(body.error.code, body.error.message, body.error.data);
          }
          if (response.status === 401) {
            throw new McpError(-32001, `HTTP ${response.status}`);
          }
          throw new McpError('http', `HTTP ${response.status}`);
        }
        if (!body) throw new McpError('http', 'empty response');
        if (body.error) throw new McpError(body.error.code, body.error.message, body.error.data);
        return body.result;
      }

      async initialize() {
        return this.request('initialize', {
          protocolVersion: PROTOCOL_VERSION,
          capabilities: {},
          clientInfo: { name: 'dsh-xuantong', version: '1.1.0' },
        });
      }

      async listTools() {
        const result = await this.request('tools/list', {});
        return asArray(result && result.tools);
      }

      async callTool(name, args) {
        const result = await this.request('tools/call', { name, arguments: args || {} });
        if (result && result.isError) {
          throw new Error(toolText(result) || `${name} failed`);
        }
        return toolPayload(result);
      }
    }

    const CSS = `
.xt-root {
  height: 100%;
  min-height: 0;
  overflow: auto;
  padding: 22px 28px 40px;
  box-sizing: border-box;
  background: var(--dsw-alias-bg-base);
  color: var(--dsw-alias-label-primary);
  font-size: 13px;
  line-height: 1.45;
}
.xt-shell { max-width: 1320px; margin: 0 auto; display: flex; flex-direction: column; gap: 16px; }
.xt-header { display: flex; align-items: flex-start; justify-content: space-between; gap: 16px; flex-wrap: wrap; }
.xt-brand { display: flex; align-items: center; gap: 12px; min-width: 0; }
.xt-brand-mark { flex: none; display: flex; }
.xt-title { font-size: 20px; font-weight: 650; letter-spacing: .2px; }
.xt-subtitle { margin-top: 3px; font-size: 12px; color: var(--dsw-alias-label-secondary); }
.xt-header-right { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; justify-content: flex-end; }
.xt-conn { display: inline-flex; align-items: center; gap: 7px; padding: 3px 10px; border: 1px solid var(--dsw-alias-border-l1); border-radius: 999px; background: var(--dsw-alias-bg-layer-1); font-size: 11.5px; color: var(--dsw-alias-label-secondary); }
.xt-endpoint { max-width: 260px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: 11px; color: var(--dsw-alias-label-secondary); }
.xt-btn { appearance: none; border: 1px solid var(--dsw-alias-border-l1); background: var(--dsw-alias-bg-layer-1); color: var(--dsw-alias-label-primary); border-radius: 8px; padding: 6px 12px; font: inherit; font-size: 12px; line-height: 1.3; cursor: pointer; white-space: nowrap; }
.xt-btn:hover { background: var(--dsw-alias-bg-layer-2); border-color: var(--dsw-alias-border-l2); }
.xt-btn:focus-visible { outline: 2px solid var(--dsw-alias-brand-primary); outline-offset: 1px; }
.xt-btn:disabled { opacity: .5; cursor: not-allowed; }
.xt-btn.primary { background: var(--dsw-alias-label-primary); border-color: transparent; color: var(--dsw-alias-bg-base); font-weight: 600; }
.xt-btn.danger { color: var(--dsw-alias-state-error-primary); }
.xt-btn.small { padding: 3px 8px; font-size: 11px; }
.xt-card { border: 1px solid var(--dsw-alias-border-l1); background: var(--dsw-alias-bg-layer-1); border-radius: 12px; padding: 14px 16px; box-sizing: border-box; }
.xt-summary { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px; }
.xt-stat { padding: 12px 14px; }
.xt-stat-label { font-size: 11.5px; color: var(--dsw-alias-label-secondary); }
.xt-stat-value { margin-top: 4px; font-size: 22px; font-weight: 650; font-variant-numeric: tabular-nums; }
.xt-stat-value.warn { color: var(--dsw-alias-state-warn-primary); }
.xt-stat-value.success { color: var(--dsw-alias-state-success-primary); }
.xt-stat-sub { margin-top: 2px; font-size: 11px; color: var(--dsw-alias-label-secondary); }
.xt-stat-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(145px, 1fr)); gap: 12px; }
.xt-callstats { display: flex; flex-direction: column; gap: 12px; }
.xt-callstats-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; flex-wrap: wrap; }
.xt-trend { display: flex; flex-direction: column; gap: 6px; }
.xt-trend-row { display: grid; grid-template-columns: 70px minmax(0, 1fr) 42px; gap: 8px; align-items: center; font-size: 11px; }
.xt-trend-day { color: var(--dsw-alias-label-secondary); font-variant-numeric: tabular-nums; }
.xt-trend-track { display: flex; height: 10px; border-radius: 5px; overflow: hidden; background: var(--dsw-alias-bg-layer-2); border: 1px solid var(--dsw-alias-border-l1); }
.xt-trend-seg { display: block; height: 100%; }
.xt-trend-seg.success { background: var(--dsw-alias-state-success-primary); }
.xt-trend-seg.failure { background: var(--dsw-alias-state-error-primary); }
.xt-trend-seg.intercept { background: var(--dsw-alias-state-warn-primary); }
.xt-trend-total { text-align: right; color: var(--dsw-alias-label-secondary); font-variant-numeric: tabular-nums; }
.xt-ops { display: flex; flex-direction: column; }
.xt-ops-row { display: grid; grid-template-columns: minmax(140px, 1.6fr) 60px 60px 60px 60px; gap: 8px; padding: 6px 0; border-bottom: 1px dashed var(--dsw-alias-border-l1); font-size: 11.5px; align-items: center; }
.xt-ops-row:last-child { border-bottom: none; }
.xt-ops-row span:not(:first-child) { text-align: right; }
.xt-ops-head { color: var(--dsw-alias-label-secondary); font-size: 10.5px; text-transform: uppercase; letter-spacing: .04em; border-bottom: 1px solid var(--dsw-alias-border-l1); }
.xt-card-list { display: flex; flex-direction: column; gap: 10px; }
.xt-entity-card { border: 1px solid var(--dsw-alias-border-l1); border-radius: 10px; background: var(--dsw-alias-bg-layer-1); padding: 11px 12px; box-sizing: border-box; }
.xt-entity-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap; }
.xt-entity-title { font-size: 12.5px; font-weight: 600; word-break: break-all; }
.xt-entity-card .xt-meta { margin-top: 8px; }
.xt-warn { border: 1px solid var(--dsw-alias-state-warn-primary); color: var(--dsw-alias-state-warn-primary); background: var(--dsw-alias-bg-layer-1); border-radius: 9px; padding: 8px 11px; font-size: 11.5px; white-space: pre-wrap; }
.xt-error { border: 1px solid var(--dsw-alias-state-error-primary); color: var(--dsw-alias-state-error-primary); background: var(--dsw-alias-bg-layer-1); border-radius: 8px; padding: 8px 10px; font-size: 11.5px; white-space: pre-wrap; }
.xt-tabs { display: flex; align-items: center; gap: 2px; border-bottom: 1px solid var(--dsw-alias-border-l1); overflow-x: auto; }
.xt-tab { appearance: none; border: none; border-bottom: 2px solid transparent; background: transparent; color: var(--dsw-alias-label-secondary); padding: 8px 12px; font: inherit; font-size: 13px; cursor: pointer; display: inline-flex; align-items: center; gap: 6px; white-space: nowrap; }
.xt-tab:hover { color: var(--dsw-alias-label-primary); }
.xt-tab.active { color: var(--dsw-alias-label-primary); border-bottom-color: var(--dsw-alias-brand-primary); }
.xt-tab-count { display: inline-flex; min-width: 18px; height: 17px; padding: 0 5px; align-items: center; justify-content: center; border-radius: 999px; background: var(--dsw-alias-bg-layer-2); color: var(--dsw-alias-label-secondary); font-size: 10px; font-variant-numeric: tabular-nums; }
.xt-tab-count.warn { color: var(--dsw-alias-state-warn-primary); }
.xt-sessions { display: grid; grid-template-columns: 320px minmax(0, 1fr); gap: 14px; align-items: start; }
.xt-list { border: 1px solid var(--dsw-alias-border-l1); border-radius: 12px; background: var(--dsw-alias-bg-layer-1); overflow: hidden; display: flex; flex-direction: column; max-height: 660px; }
.xt-list-head { padding: 10px; border-bottom: 1px solid var(--dsw-alias-border-l1); display: flex; flex-direction: column; gap: 8px; }
.xt-list-body { overflow: auto; min-height: 80px; }
.xt-filter-row { display: flex; align-items: center; justify-content: space-between; gap: 10px; flex-wrap: wrap; }
.xt-mode { display: inline-flex; flex: none; border: 1px solid var(--dsw-alias-border-l1); border-radius: 8px; overflow: hidden; }
.xt-mode button { appearance: none; border: none; background: transparent; color: var(--dsw-alias-label-secondary); font: inherit; font-size: 11px; padding: 5px 9px; cursor: pointer; white-space: nowrap; }
.xt-mode button + button { border-left: 1px solid var(--dsw-alias-border-l1); }
.xt-mode button:hover:not(:disabled) { color: var(--dsw-alias-label-primary); }
.xt-mode button.active { background: var(--dsw-alias-bg-layer-2); color: var(--dsw-alias-label-primary); font-weight: 600; }
.xt-mode button:disabled { opacity: .45; cursor: not-allowed; }
.xt-help { margin-top: 8px; max-height: 220px; }
.xt-check { display: inline-flex; align-items: center; gap: 5px; font-size: 11.5px; color: var(--dsw-alias-label-secondary); cursor: pointer; user-select: none; }
.xt-check input { accent-color: var(--dsw-alias-brand-primary); }
.xt-host-row { width: 100%; border: none; border-bottom: 1px solid var(--dsw-alias-border-l1); background: transparent; color: inherit; padding: 9px 10px; display: flex; align-items: center; gap: 9px; text-align: left; cursor: pointer; font: inherit; }
.xt-host-row:last-child { border-bottom: none; }
.xt-host-row:hover { background: var(--dsw-alias-bg-layer-2); }
.xt-host-row.active { background: var(--dsw-alias-bg-layer-2); box-shadow: inset 2px 0 0 var(--dsw-alias-brand-primary); }
.xt-host-row.lateral .xt-host-name { color: var(--dsw-alias-state-warn-primary); }
.xt-host-main { flex: 1; min-width: 0; }
.xt-host-name { display: block; font-size: 12.5px; font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.xt-host-meta { display: block; margin-top: 2px; font-size: 11px; color: var(--dsw-alias-label-secondary); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.xt-host-side { flex: none; text-align: right; font-size: 10.5px; color: var(--dsw-alias-label-secondary); display: flex; flex-direction: column; gap: 2px; }
.xt-dot { width: 8px; height: 8px; border-radius: 50%; flex: none; background: var(--dsw-alias-state-idle-primary); }
.xt-dot.on { background: var(--dsw-alias-state-success-primary); }
.xt-detail { border: 1px solid var(--dsw-alias-border-l1); border-radius: 12px; background: var(--dsw-alias-bg-layer-1); padding: 16px; min-height: 320px; box-sizing: border-box; }
.xt-detail-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; flex-wrap: wrap; }
.xt-detail-id { display: flex; align-items: center; gap: 8px; min-width: 0; }
.xt-avatar { width: 36px; height: 36px; flex: none; border-radius: 10px; display: flex; align-items: center; justify-content: center; font-weight: 700; font-size: 15px; border: 1px solid var(--dsw-alias-border-l1); background: var(--dsw-alias-bg-layer-2); color: var(--dsw-alias-label-primary); }
.xt-avatar.win { color: var(--dsw-alias-brand-primary); }
.xt-avatar.linux { color: var(--dsw-alias-state-warn-primary); }
.xt-detail-name { font-size: 17px; font-weight: 650; line-height: 1.3; word-break: break-all; }
.xt-detail-sub { margin-top: 2px; font-size: 11.5px; color: var(--dsw-alias-label-secondary); word-break: break-all; }
.xt-meta { display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr)); gap: 9px 16px; margin-top: 14px; }
.xt-meta-item { min-width: 0; }
.xt-meta-label { font-size: 10.5px; text-transform: uppercase; letter-spacing: .04em; color: var(--dsw-alias-label-secondary); }
.xt-meta-value { margin-top: 2px; font-size: 12px; word-break: break-all; }
.xt-mono { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }
.xt-remark { margin-top: 12px; padding: 9px 11px; border-radius: 8px; background: var(--dsw-alias-bg-layer-2); border: 1px solid var(--dsw-alias-border-l1); font-size: 12px; white-space: pre-wrap; }
.xt-section { margin-top: 16px; }
.xt-section-head { display: flex; align-items: center; justify-content: space-between; gap: 10px; flex-wrap: wrap; }
.xt-section-title { display: flex; align-items: center; gap: 7px; font-size: 13px; font-weight: 600; }
.xt-section-note { margin-top: 4px; font-size: 11px; color: var(--dsw-alias-label-secondary); }
.xt-command { display: flex; gap: 8px; align-items: center; margin-top: 8px; }
.xt-command .xt-input { flex: 1; }
.xt-input { width: 100%; box-sizing: border-box; border: 1px solid var(--dsw-alias-border-l1); background: var(--dsw-alias-bg-base); color: var(--dsw-alias-label-primary); border-radius: 8px; padding: 7px 9px; font: inherit; font-size: 12.5px; }
.xt-input:focus { outline: none; border-color: var(--dsw-alias-brand-primary); }
.xt-input::placeholder { color: var(--dsw-alias-label-secondary); opacity: .85; }
.xt-notice { margin-top: 8px; padding: 7px 10px; border-radius: 7px; font-size: 11.5px; border: 1px solid var(--dsw-alias-border-l1); background: var(--dsw-alias-bg-layer-2); white-space: pre-wrap; }
.xt-task-id { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; margin-top: 5px; font-size: 10.5px; opacity: .9; word-break: break-all; }
.xt-notice.ok { border-color: var(--dsw-alias-state-success-primary); color: var(--dsw-alias-state-success-primary); }
.xt-notice.bad { border-color: var(--dsw-alias-state-error-primary); color: var(--dsw-alias-state-error-primary); }
.xt-log { display: flex; flex-direction: column; gap: 8px; margin-top: 8px; max-height: 430px; overflow: auto; }
.xt-log-item { border: 1px solid var(--dsw-alias-border-l1); border-radius: 9px; padding: 9px 10px; background: var(--dsw-alias-bg-layer-2); }
.xt-log-top { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.xt-log-time { font-size: 10.5px; color: var(--dsw-alias-label-secondary); font-variant-numeric: tabular-nums; }
.xt-log-action { font-size: 12px; font-weight: 600; }
.xt-log-summary { margin-top: 4px; font-size: 11px; color: var(--dsw-alias-label-secondary); word-break: break-all; }
.xt-log-result { margin: 6px 0 0; padding: 8px; border-radius: 6px; background: var(--dsw-alias-bg-base); border: 1px solid var(--dsw-alias-border-l1); font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: 11.5px; white-space: pre-wrap; word-break: break-word; max-height: 190px; overflow: auto; }
.xt-badge { display: inline-flex; align-items: center; gap: 4px; padding: 1px 7px; border-radius: 999px; border: 1px solid var(--dsw-alias-border-l1); background: var(--dsw-alias-bg-layer-2); color: var(--dsw-alias-label-secondary); font-size: 10px; line-height: 1.6; white-space: nowrap; }
.xt-badge.success { color: var(--dsw-alias-state-success-primary); border-color: currentColor; }
.xt-badge.warn { color: var(--dsw-alias-state-warn-primary); border-color: currentColor; }
.xt-badge.danger { color: var(--dsw-alias-state-error-primary); border-color: currentColor; }
.xt-badge.idle { color: var(--dsw-alias-state-idle-primary); border-color: currentColor; }
.xt-table { border: 1px solid var(--dsw-alias-border-l1); border-radius: 12px; background: var(--dsw-alias-bg-layer-1); overflow: hidden; }
.xt-tr { display: grid; grid-template-columns: minmax(130px, 1.1fr) 92px minmax(130px, 1fr) 92px 76px 96px minmax(110px, .9fr); gap: 10px; padding: 9px 12px; border-bottom: 1px solid var(--dsw-alias-border-l1); align-items: center; font-size: 11.5px; }
.xt-tr:last-child { border-bottom: none; }
.xt-tr.xt-th { color: var(--dsw-alias-label-secondary); font-size: 10.5px; text-transform: uppercase; letter-spacing: .04em; background: var(--dsw-alias-bg-layer-2); }
.xt-tr:not(.xt-th):hover { background: var(--dsw-alias-bg-layer-2); }
.xt-cell-main { font-weight: 600; font-size: 12px; word-break: break-all; }
.xt-cell-sub { font-size: 10.5px; color: var(--dsw-alias-label-secondary); font-weight: 400; }
.xt-empty { border: 1px dashed var(--dsw-alias-border-l1); border-radius: 10px; padding: 26px 18px; text-align: center; color: var(--dsw-alias-label-secondary); }
.xt-empty-title { font-size: 13px; font-weight: 600; color: var(--dsw-alias-label-primary); }
.xt-empty-hint { margin-top: 5px; font-size: 11.5px; line-height: 1.6; }
.xt-approval { border: 1px solid var(--dsw-alias-border-l1); border-radius: 10px; padding: 11px 12px; background: var(--dsw-alias-bg-layer-1); display: flex; flex-direction: column; gap: 7px; margin-bottom: 9px; }
.xt-approval-top { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.xt-approval-op { font-size: 12.5px; font-weight: 600; font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; word-break: break-all; }
.xt-approval-meta { display: flex; gap: 14px; flex-wrap: wrap; font-size: 11px; color: var(--dsw-alias-label-secondary); }
.xt-code { margin: 6px 0 0; padding: 9px 10px; border-radius: 7px; border: 1px solid var(--dsw-alias-border-l1); background: var(--dsw-alias-bg-base); font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: 11px; white-space: pre-wrap; word-break: break-word; max-height: 240px; overflow: auto; }
.xt-tool { width: 100%; box-sizing: border-box; border: 1px solid var(--dsw-alias-border-l1); border-radius: 10px; background: var(--dsw-alias-bg-layer-1); margin-bottom: 8px; overflow: hidden; }
.xt-tool-head { box-sizing: border-box; max-width: 100%; width: 100%; border: none; background: transparent; color: inherit; display: flex; align-items: flex-start; gap: 10px; padding: 10px 12px; text-align: left; font: inherit; cursor: pointer; }
.xt-tool-head > .xt-toolbar { flex: none; max-width: 100%; }
.xt-tool-head:hover { background: var(--dsw-alias-bg-layer-2); }
.xt-tool-head:focus-visible { outline: 2px solid var(--dsw-alias-brand-primary); outline-offset: -2px; }
.xt-tool-main { flex: 1; min-width: 0; }
.xt-tool-name { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: 12px; font-weight: 600; word-break: break-all; }
.xt-tool-desc { margin-top: 3px; font-size: 11px; line-height: 1.55; color: var(--dsw-alias-label-secondary); word-break: break-word; }
.xt-tool-body { border-top: 1px solid var(--dsw-alias-border-l1); padding: 10px 12px; }
.xt-param { display: grid; grid-template-columns: minmax(110px, .8fr) 70px minmax(0, 1.6fr); gap: 8px; padding: 5px 0; border-bottom: 1px dashed var(--dsw-alias-border-l1); font-size: 11.5px; }
.xt-param:last-child { border-bottom: none; }
.xt-param-name { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; word-break: break-all; }
.xt-param-type { color: var(--dsw-alias-label-secondary); }
.xt-param-desc { color: var(--dsw-alias-label-secondary); word-break: break-word; }
.xt-agent-card { margin-bottom: 12px; }
.xt-agent-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; flex-wrap: wrap; }
.xt-agent-status { display: flex; align-items: center; gap: 7px; flex-wrap: wrap; margin-top: 9px; font-size: 12px; color: var(--dsw-alias-label-secondary); }
.xt-agent-endpoint { margin-top: 4px; font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: 11px; color: var(--dsw-alias-label-secondary); word-break: break-all; }
.xt-agent-warn { display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap; margin-top: 8px; padding: 7px 9px; border: 1px solid var(--dsw-alias-state-warn-primary); border-radius: 7px; color: var(--dsw-alias-state-warn-primary); font-size: 11.5px; }
.xt-switch { position: relative; flex: none; width: 40px; height: 22px; padding: 0; border-radius: 999px; border: 1px solid var(--dsw-alias-border-l1); background: var(--dsw-alias-bg-layer-2); cursor: pointer; }
.xt-switch:focus-visible { outline: 2px solid var(--dsw-alias-brand-primary); outline-offset: 2px; }
.xt-switch:disabled { opacity: .45; cursor: not-allowed; }
.xt-switch-dot { position: absolute; top: 2px; left: 2px; width: 16px; height: 16px; border-radius: 50%; background: var(--dsw-alias-label-secondary); transition: transform .15s ease, background .15s ease; }
.xt-switch.on { background: var(--dsw-alias-state-success-primary); border-color: transparent; }
.xt-switch.on .xt-switch-dot { transform: translateX(18px); background: var(--dsw-alias-bg-base); }
.xt-setup { display: flex; justify-content: center; padding: 28px 0 10px; }
.xt-setup-card { width: min(620px, 100%); }
.xt-setup-title { font-size: 16px; font-weight: 650; }
.xt-setup-desc { margin-top: 4px; font-size: 12px; line-height: 1.6; color: var(--dsw-alias-label-secondary); }
.xt-field { display: flex; flex-direction: column; gap: 5px; margin-top: 13px; }
.xt-field-label { font-size: 11.5px; color: var(--dsw-alias-label-secondary); }
.xt-field-hint { font-size: 10.5px; color: var(--dsw-alias-label-secondary); }
.xt-actions { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; margin-top: 15px; }
.xt-note { font-size: 11px; line-height: 1.65; color: var(--dsw-alias-label-secondary); }
.xt-settings-card { margin-top: 2px; }
.xt-settings-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; flex-wrap: wrap; }
.xt-spinner { width: 13px; height: 13px; border-radius: 50%; border: 2px solid var(--dsw-alias-border-l2); border-top-color: var(--dsw-alias-brand-primary); display: inline-block; animation: xt-spin .8s linear infinite; vertical-align: -2px; }
@keyframes xt-spin { to { transform: rotate(360deg); } }
.xt-connecting { display: flex; align-items: center; justify-content: center; gap: 9px; padding: 60px 0; color: var(--dsw-alias-label-secondary); font-size: 12.5px; }
.xt-toolbar { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.xt-grow { flex: 1; }
.xt-ops-page { display: flex; flex-direction: column; gap: 12px; }
.xt-ops-status { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; flex-wrap: wrap; }
.xt-ops-status-main { display: flex; align-items: flex-start; gap: 9px; min-width: 0; }
.xt-ops-status-text { min-width: 0; }
.xt-ops-hint { border: 1px solid var(--dsw-alias-state-warn-primary); border-radius: 9px; background: var(--dsw-alias-bg-layer-1); padding: 9px 11px; font-size: 11.5px; line-height: 1.65; }
.xt-ops-hint-title { font-weight: 600; color: var(--dsw-alias-state-warn-primary); margin-bottom: 2px; }
.xt-ops-layout { display: grid; grid-template-columns: minmax(0, 1.3fr) minmax(320px, .85fr); gap: 14px; align-items: start; }
.xt-ops-col { display: flex; flex-direction: column; gap: 12px; min-width: 0; }
.xt-ops-group { display: flex; flex-direction: column; gap: 8px; }
.xt-ops-group-head { display: flex; align-items: baseline; gap: 8px; }
.xt-ops-group-title { font-size: 12.5px; font-weight: 600; }
.xt-ops-group-count { font-size: 10.5px; color: var(--dsw-alias-label-secondary); font-variant-numeric: tabular-nums; }
.xt-ops-playbook { border: 1px solid var(--dsw-alias-border-l1); border-radius: 10px; background: var(--dsw-alias-bg-layer-1); overflow: hidden; }
.xt-ops-playbook:hover { border-color: var(--dsw-alias-border-l2); }
.xt-ops-pb-head { width: 100%; box-sizing: border-box; border: none; background: transparent; color: inherit; display: flex; align-items: flex-start; gap: 10px; padding: 10px 12px 4px; text-align: left; font: inherit; cursor: pointer; }
.xt-ops-pb-head:focus-visible { outline: 2px solid var(--dsw-alias-brand-primary); outline-offset: -2px; }
.xt-ops-pb-main { flex: 1; min-width: 0; }
.xt-ops-pb-title { font-size: 13px; font-weight: 600; word-break: break-word; }
.xt-ops-pb-desc { margin-top: 3px; font-size: 11.5px; line-height: 1.55; color: var(--dsw-alias-label-secondary); word-break: break-word; }
.xt-ops-pb-hint { margin-top: 3px; font-size: 10.5px; line-height: 1.5; color: var(--dsw-alias-label-secondary); word-break: break-word; }
.xt-ops-pb-tags { display: flex; gap: 5px; flex-wrap: wrap; flex: none; justify-content: flex-end; max-width: 46%; }
.xt-ops-risk.safe { color: var(--dsw-alias-state-success-primary); border-color: currentColor; }
.xt-ops-risk.normal { color: var(--dsw-alias-brand-primary); border-color: currentColor; }
.xt-ops-risk.dangerous { color: var(--dsw-alias-state-error-primary); border-color: currentColor; }
.xt-ops-chevron { flex: none; color: var(--dsw-alias-label-secondary); font-size: 11px; line-height: 1.6; padding-top: 2px; }
.xt-ops-pb-meta { display: flex; gap: 12px; flex-wrap: wrap; padding: 0 12px 10px; font-size: 10.5px; color: var(--dsw-alias-label-secondary); }
.xt-ops-form { border-top: 1px solid var(--dsw-alias-border-l1); padding: 10px 12px 12px; }
.xt-ops-form-title { font-size: 10.5px; text-transform: uppercase; letter-spacing: .04em; color: var(--dsw-alias-label-secondary); margin-bottom: 8px; }
.xt-ops-fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(190px, 1fr)); gap: 10px 12px; }
.xt-ops-field { display: flex; flex-direction: column; gap: 4px; min-width: 0; }
.xt-ops-field-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap; }
.xt-ops-field-label { font-size: 11.5px; color: var(--dsw-alias-label-primary); }
.xt-ops-req { color: var(--dsw-alias-state-error-primary); }
.xt-ops-field-hint { font-size: 10.5px; line-height: 1.5; color: var(--dsw-alias-label-secondary); word-break: break-word; }
.xt-ops-inline { display: flex; align-items: center; gap: 8px; font-size: 11.5px; color: var(--dsw-alias-label-secondary); }
.xt-ops-hosts { max-height: 180px; overflow: auto; border: 1px solid var(--dsw-alias-border-l1); border-radius: 8px; background: var(--dsw-alias-bg-layer-1); }
.xt-ops-hosts-empty { padding: 10px 11px; font-size: 11px; color: var(--dsw-alias-label-secondary); }
.xt-ops-host-row { display: flex; align-items: center; gap: 9px; padding: 6px 10px; border-bottom: 1px solid var(--dsw-alias-border-l1); font-size: 11.5px; cursor: pointer; user-select: none; }
.xt-ops-host-row:last-child { border-bottom: none; }
.xt-ops-host-row:hover { background: var(--dsw-alias-bg-layer-2); }
.xt-ops-host-row input { accent-color: var(--dsw-alias-brand-primary); flex: none; }
.xt-ops-host-main { flex: 1; min-width: 0; display: flex; flex-direction: column; }
.xt-ops-host-name { font-size: 11.5px; font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.xt-ops-host-meta { font-size: 10px; color: var(--dsw-alias-label-secondary); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.xt-ops-form-actions { display: flex; align-items: center; justify-content: space-between; gap: 10px; flex-wrap: wrap; margin-top: 11px; }
.xt-ops-form-note { flex: 1; min-width: 170px; font-size: 10.5px; line-height: 1.55; color: var(--dsw-alias-label-secondary); }
.xt-ops-run { display: flex; flex-direction: column; gap: 10px; }
.xt-ops-run-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 9px; flex-wrap: wrap; }
.xt-ops-run-main { min-width: 0; }
.xt-ops-run-title { font-size: 14px; font-weight: 650; word-break: break-all; }
.xt-ops-run-sub { margin-top: 2px; font-size: 10.5px; color: var(--dsw-alias-label-secondary); word-break: break-all; font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }
.xt-ops-metrics { display: flex; gap: 14px; flex-wrap: wrap; font-size: 11px; color: var(--dsw-alias-label-secondary); }
.xt-ops-metric-value { color: var(--dsw-alias-label-primary); font-weight: 600; font-variant-numeric: tabular-nums; }
.xt-ops-progress { display: flex; align-items: center; gap: 9px; }
.xt-ops-progress-track { flex: 1; height: 8px; border-radius: 4px; overflow: hidden; background: var(--dsw-alias-bg-layer-2); border: 1px solid var(--dsw-alias-border-l1); }
.xt-ops-progress-bar { display: block; height: 100%; background: var(--dsw-alias-brand-primary); transition: width .2s ease; }
.xt-ops-progress-bar.warn { background: var(--dsw-alias-state-warn-primary); }
.xt-ops-progress-bar.success { background: var(--dsw-alias-state-success-primary); }
.xt-ops-progress-bar.danger { background: var(--dsw-alias-state-error-primary); }
.xt-ops-progress-bar.idle { background: var(--dsw-alias-state-idle-primary); }
.xt-ops-progress-text { flex: none; font-size: 10.5px; color: var(--dsw-alias-label-secondary); font-variant-numeric: tabular-nums; }
.xt-ops-chips { display: flex; gap: 6px; flex-wrap: wrap; }
.xt-ops-chip { display: inline-flex; align-items: center; gap: 5px; padding: 2px 8px; border-radius: 999px; border: 1px solid var(--dsw-alias-border-l1); background: var(--dsw-alias-bg-layer-2); font-size: 10.5px; }
.xt-ops-chip.offline { opacity: .65; }
.xt-ops-chip-name { font-weight: 600; }
.xt-ops-chip-meta { color: var(--dsw-alias-label-secondary); }
.xt-ops-steps { display: flex; flex-direction: column; }
.xt-ops-step { display: flex; gap: 9px; padding: 8px 0; border-bottom: 1px dashed var(--dsw-alias-border-l1); }
.xt-ops-step:last-child { border-bottom: none; }
.xt-ops-step-icon { flex: none; width: 20px; height: 20px; box-sizing: border-box; border-radius: 50%; border: 1px solid var(--dsw-alias-border-l1); background: var(--dsw-alias-bg-layer-2); color: var(--dsw-alias-label-secondary); display: flex; align-items: center; justify-content: center; font-size: 10px; line-height: 1; }
.xt-ops-step-icon.pending { color: var(--dsw-alias-state-idle-primary); }
.xt-ops-step-icon.running { color: var(--dsw-alias-brand-primary); border-color: currentColor; }
.xt-ops-step-icon.ok { color: var(--dsw-alias-state-success-primary); border-color: currentColor; }
.xt-ops-step-icon.failed { color: var(--dsw-alias-state-error-primary); border-color: currentColor; }
.xt-ops-step-icon.skipped { color: var(--dsw-alias-state-idle-primary); }
.xt-ops-step-icon.awaiting_approval { color: var(--dsw-alias-state-warn-primary); border-color: currentColor; }
.xt-ops-step-main { flex: 1; min-width: 0; }
.xt-ops-step-top { display: flex; align-items: center; gap: 7px; flex-wrap: wrap; }
.xt-ops-step-title { font-size: 12px; font-weight: 600; word-break: break-word; }
.xt-ops-step-summary { margin-top: 2px; font-size: 11px; line-height: 1.5; color: var(--dsw-alias-label-secondary); word-break: break-word; white-space: pre-wrap; }
.xt-ops-step-error { margin-top: 4px; font-size: 11px; line-height: 1.5; color: var(--dsw-alias-state-error-primary); word-break: break-word; white-space: pre-wrap; }
.xt-ops-outputs { margin-top: 6px; display: flex; flex-direction: column; gap: 7px; }
.xt-ops-output-host { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; font-size: 10.5px; color: var(--dsw-alias-label-secondary); }
.xt-ops-output { margin: 2px 0 0; padding: 8px 9px; border-radius: 7px; border: 1px solid var(--dsw-alias-border-l1); background: var(--dsw-alias-bg-base); font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: 11px; white-space: pre-wrap; word-break: break-word; max-height: 240px; overflow: auto; }
.xt-ops-awaiting { border: 1px solid var(--dsw-alias-state-warn-primary); border-radius: 9px; padding: 9px 11px; background: var(--dsw-alias-bg-layer-1); display: flex; flex-direction: column; gap: 6px; }
.xt-ops-awaiting-title { color: var(--dsw-alias-state-warn-primary); font-size: 12px; font-weight: 600; }
.xt-ops-awaiting-hint { font-size: 11px; line-height: 1.6; color: var(--dsw-alias-label-secondary); white-space: pre-wrap; }
.xt-ops-awaiting-meta { font-size: 10.5px; color: var(--dsw-alias-label-secondary); font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; word-break: break-all; }
.xt-ops-actions { display: flex; gap: 8px; flex-wrap: wrap; align-items: center; }
.xt-ops-report { margin: 4px 0 0; padding: 10px 11px; border-radius: 8px; border: 1px solid var(--dsw-alias-border-l1); background: var(--dsw-alias-bg-base); font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: 11px; white-space: pre-wrap; word-break: break-word; max-height: 320px; overflow: auto; }
.xt-ops-history-card { display: flex; flex-direction: column; }
.xt-ops-history-row { width: 100%; box-sizing: border-box; display: flex; align-items: center; gap: 9px; padding: 7px 0; border: none; border-bottom: 1px dashed var(--dsw-alias-border-l1); background: transparent; color: inherit; text-align: left; font: inherit; cursor: pointer; }
.xt-ops-history-row:last-child { border-bottom: none; }
.xt-ops-history-row:hover { background: var(--dsw-alias-bg-layer-2); }
.xt-ops-history-row:focus-visible { outline: 2px solid var(--dsw-alias-brand-primary); outline-offset: -2px; }
.xt-ops-history-row.active { background: var(--dsw-alias-bg-layer-2); box-shadow: inset 2px 0 0 var(--dsw-alias-brand-primary); }
.xt-ops-history-main { flex: 1; min-width: 0; }
.xt-ops-history-title { font-size: 11.5px; font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.xt-ops-history-sub { font-size: 10px; color: var(--dsw-alias-label-secondary); font-variant-numeric: tabular-nums; }
.xt-ops-spinner { width: 10px; height: 10px; border-width: 2px; }
.xt-ops-run-empty { padding-top: 8px; }
@media (max-width: 1080px) {
  .xt-ops-layout { grid-template-columns: 1fr; }
}
@media (max-width: 980px) {
  .xt-root { padding: 16px 16px 30px; }
  .xt-summary { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .xt-sessions { grid-template-columns: 1fr; }
  .xt-list { max-height: 320px; }
  .xt-tr { grid-template-columns: minmax(110px, 1.2fr) 76px minmax(90px, 1fr) 76px minmax(90px, 1fr); }
  .xt-tr > .xt-col-hide { display: none; }
}
@media (max-width: 620px) {
  .xt-summary { grid-template-columns: 1fr; }
  .xt-command { flex-direction: column; align-items: stretch; }
  .xt-param { grid-template-columns: 1fr; gap: 2px; }
  .xt-ops-pb-head { flex-wrap: wrap; }
  .xt-ops-pb-tags { max-width: 100%; justify-content: flex-start; }
  .xt-ops-fields { grid-template-columns: 1fr; }
}
`;

    function BrandIcon({ size }) {
      return h(
        'svg',
        {
          width: size || 24,
          height: size || 24,
          viewBox: '0 0 64 64',
          fill: 'none',
          'aria-hidden': true,
          focusable: 'false',
          style: { display: 'block' },
        },
        h('circle', {
          cx: 32,
          cy: 32,
          r: 18,
          stroke: 'currentColor',
          strokeWidth: 2,
          strokeDasharray: '2.5 4.5',
          opacity: 0.55,
        }),
        h('path', {
          d: 'M15.5 40.5c5.1-11.4 12.1-15.4 20.3-14.4 5.7.7 9.7 3.9 12.7 8.2',
          stroke: '#e4572e',
          strokeWidth: 4,
          strokeLinecap: 'round',
        }),
        h('path', {
          d: 'M48.5 34.3l-1.1 6.9-6.4-2.7',
          stroke: '#e4572e',
          strokeWidth: 4,
          strokeLinecap: 'round',
          strokeLinejoin: 'round',
        }),
        h('circle', { cx: 32, cy: 32, r: 4.4, fill: '#e4572e' }),
        h('circle', { cx: 32, cy: 32, r: 1.7, fill: '#0e1116' }),
        h('circle', { cx: 16.3, cy: 41.2, r: 2.4, fill: 'currentColor' })
      );
    }

    function SidebarEntry({ size, active }) {
      return h(
        'span',
        {
          style: {
            display: 'flex',
            color: active ? 'var(--dsw-alias-brand-primary)' : 'currentColor',
          },
        },
        h(BrandIcon, { size: size || 24 })
      );
    }

    function Badge({ tone, children, title }) {
      return h('span', { className: `xt-badge${tone ? ` ${tone}` : ''}`, title }, children);
    }

    function SummaryCard({ label, value, sub, tone }) {
      return h(
        'div',
        { className: 'xt-card xt-stat' },
        h('div', { className: 'xt-stat-label' }, label),
        h('div', { className: `xt-stat-value${tone ? ` ${tone}` : ''}` }, value),
        sub ? h('div', { className: 'xt-stat-sub' }, sub) : null
      );
    }

    function Empty({ title, hint }) {
      return h(
        'div',
        { className: 'xt-empty' },
        h('div', { className: 'xt-empty-title' }, title),
        hint ? h('div', { className: 'xt-empty-hint' }, hint) : null
      );
    }

    function CopyButton({ text, label, t, className }) {
      const [copied, setCopied] = useState(false);
      const timerRef = useRef(0);
      useEffect(
        () => () => {
          if (timerRef.current) window.clearTimeout(timerRef.current);
        },
        []
      );
      async function onClick() {
        const ok = await copyText(text);
        if (!ok) return;
        setCopied(true);
        timerRef.current = window.setTimeout(() => setCopied(false), 1600);
      }
      return h(
        'button',
        { type: 'button', className: `xt-btn small${className ? ` ${className}` : ''}`, onClick },
        copied ? t('common.copied') : label || t('common.copy')
      );
    }

    function SetupView({ t, initialEndpoint, initialKey, initialError, onConnect }) {
      const [endpoint, setEndpoint] = useState(initialEndpoint || DEFAULT_ENDPOINT);
      const [key, setKey] = useState(initialKey || '');
      const [busy, setBusy] = useState(false);
      const [error, setError] = useState(initialError || null);

      async function submit(event) {
        event.preventDefault();
        if (busy) return;
        setBusy(true);
        setError(null);
        const result = await onConnect(endpoint, key, true);
        if (!result.ok) setError(result.error);
        setBusy(false);
      }

      return h(
        'div',
        { className: 'xt-setup' },
        h(
          'form',
          { className: 'xt-card xt-setup-card', onSubmit: submit },
          h('div', { className: 'xt-setup-title' }, t('setup.title')),
          h('div', { className: 'xt-setup-desc' }, t('setup.desc')),
          h(
            'div',
            { className: 'xt-field' },
            h('label', { className: 'xt-field-label', htmlFor: 'xt-endpoint' }, t('setup.endpoint')),
            h('input', {
              id: 'xt-endpoint',
              className: 'xt-input xt-mono',
              value: endpoint,
              spellCheck: false,
              autoComplete: 'off',
              onChange: (event) => setEndpoint(event.target.value),
              placeholder: DEFAULT_ENDPOINT,
            }),
            h('div', { className: 'xt-field-hint' }, t('setup.endpointHint'))
          ),
          h(
            'div',
            { className: 'xt-field' },
            h('label', { className: 'xt-field-label', htmlFor: 'xt-key' }, t('setup.key')),
            h('input', {
              id: 'xt-key',
              className: 'xt-input xt-mono',
              type: 'password',
              value: key,
              spellCheck: false,
              autoComplete: 'off',
              onChange: (event) => setKey(event.target.value),
              placeholder: '••••••••••••••••',
            }),
            h('div', { className: 'xt-field-hint' }, t('setup.keyHint'))
          ),
          error ? h('div', { className: 'xt-error', style: { marginTop: '12px' } }, errorText(error, t)) : null,
          h(
            'div',
            { className: 'xt-actions' },
            h(
              'button',
              { type: 'submit', className: 'xt-btn primary', disabled: busy },
              busy ? h('span', { className: 'xt-spinner' }) : null,
              busy ? t('setup.connecting') : t('setup.connect')
            )
          ),
          h('div', { className: 'xt-note', style: { marginTop: '14px' } }, t('setup.help'))
        )
      );
    }

    function SettingsCard({ t, connection, onSave, onClose, onDisconnect }) {
      const [endpoint, setEndpoint] = useState((connection && connection.endpoint) || DEFAULT_ENDPOINT);
      const [key, setKey] = useState((connection && connection.key) || '');
      const [busy, setBusy] = useState(false);
      const [error, setError] = useState(null);

      async function submit(event) {
        event.preventDefault();
        if (busy) return;
        setBusy(true);
        setError(null);
        const result = await onSave(endpoint, key);
        if (result.ok) onClose();
        else setError(result.error);
        setBusy(false);
      }

      return h(
        'form',
        { className: 'xt-card xt-settings-card', onSubmit: submit },
        h(
          'div',
          { className: 'xt-settings-head' },
          h(
            'div',
            null,
            h('div', { className: 'xt-section-title' }, t('settings.title')),
            h('div', { className: 'xt-section-note' }, t('settings.desc'))
          ),
          connection
            ? h(
                'div',
                { className: 'xt-note xt-mono' },
                `${t('settings.current')}: ${connection.endpoint} · ${maskKey(connection.key)}`
              )
            : null
        ),
        h(
          'div',
          { className: 'xt-field' },
          h('label', { className: 'xt-field-label', htmlFor: 'xt-settings-endpoint' }, t('setup.endpoint')),
          h('input', {
            id: 'xt-settings-endpoint',
            className: 'xt-input xt-mono',
            value: endpoint,
            spellCheck: false,
            autoComplete: 'off',
            onChange: (event) => setEndpoint(event.target.value),
          })
        ),
        h(
          'div',
          { className: 'xt-field' },
          h('label', { className: 'xt-field-label', htmlFor: 'xt-settings-key' }, t('setup.key')),
          h('input', {
            id: 'xt-settings-key',
            className: 'xt-input xt-mono',
            type: 'password',
            value: key,
            spellCheck: false,
            autoComplete: 'off',
            onChange: (event) => setKey(event.target.value),
          }),
          h('div', { className: 'xt-field-hint' }, t('settings.keyStored'))
        ),
        error ? h('div', { className: 'xt-error', style: { marginTop: '12px' } }, errorText(error, t)) : null,
        h(
          'div',
          { className: 'xt-actions' },
          h(
            'button',
            { type: 'submit', className: 'xt-btn primary', disabled: busy },
            busy ? h('span', { className: 'xt-spinner' }) : null,
            t('settings.save')
          ),
          h('button', { type: 'button', className: 'xt-btn', onClick: onClose, disabled: busy }, t('settings.cancel')),
          h(
            'button',
            { type: 'button', className: 'xt-btn danger', onClick: onDisconnect, disabled: busy },
            t('settings.disconnect')
          )
        )
      );
    }

    function HostRow({ host, active, onSelect, t }) {
      const online = host.online === true;
      const label = host.hostname || shortId(host.id);
      const entry = hostEntry(host);
      const depth = hostDepth(host);
      const role = entry === 'lateral' ? `${t('sessions.lateral')}${depth ? ` L${depth}` : ''}` : t('sessions.direct');
      const meta = `${role} · ${host.os_type || t('common.unknown')} · ${host.local_ip || host.entry_addr || '—'}`;
      return h(
        'button',
        {
          type: 'button',
          className: `xt-host-row${active ? ' active' : ''}${entry === 'lateral' ? ' lateral' : ''}`,
          onClick: () => onSelect(host.id),
          title: host.id,
        },
        h('span', { className: `xt-dot${online ? ' on' : ''}` }),
        h(
          'span',
          { className: 'xt-host-main' },
          h('span', { className: 'xt-host-name' }, label),
          h('span', { className: 'xt-host-meta' }, meta)
        ),
        h(
          'span',
          { className: 'xt-host-side' },
          h('span', null, host.username || ''),
          h('span', null, fmtAgo(host.alive_time, t))
        )
      );
    }

    function MetaItem({ label, value, mono }) {
      return h(
        'div',
        { className: 'xt-meta-item' },
        h('div', { className: 'xt-meta-label' }, label),
        h('div', { className: `xt-meta-value${mono ? ' xt-mono' : ''}` }, value == null || value === '' ? '—' : value)
      );
    }

    function HostDetail({
      host,
      t,
      tasklog,
      tasklogLoading,
      tasklogError,
      onRefreshLog,
      command,
      onCommandChange,
      onSend,
      commandBusy,
      commandNotice,
      commandMode,
      onCommandMode,
      onCommandHelp,
      commandHelp,
      commandHelpLoading,
      commandHelpError,
      hasTasklog,
      hasCommand,
      hasHostCommand,
    }) {
      const online = host.online === true;
      const entry = hostEntry(host);
      const depth = hostDepth(host);
      const lateral = host.lateral || null;
      const parentBrief = host.lateral_parent || null;
      const link = host.lateral_link || null;
      const parentLabel = parentBrief
        ? `${parentBrief.hostname || shortId(parentBrief.id)}${parentBrief.local_ip ? ` (${parentBrief.local_ip})` : ''}`
        : '';
      const linkLabel = link
        ? [link.technique, link.transport, link.state].filter(Boolean).join(' · ')
        : lateral
        ? [lateral.transport, lateral.direction, lateral.state].filter(Boolean).join(' · ')
        : '';
      const commandAvailable = commandMode === 'host' ? hasHostCommand : hasCommand;
      const metaItems = [
        h(MetaItem, { label: t('sessions.worker'), value: host.worker }),
        h(MetaItem, { label: t('sessions.os'), value: [host.os_type, host.os_version].filter(Boolean).join(' ') }),
        h(MetaItem, { label: t('sessions.user'), value: host.username }),
        h(MetaItem, { label: t('sessions.localIp'), value: host.local_ip, mono: true }),
        h(MetaItem, { label: t('sessions.remoteIp'), value: host.remote_ip, mono: true }),
        h(MetaItem, { label: t('sessions.sleep'), value: host.sleep_time ? `${host.sleep_time}${t('common.seconds')}` : '' }),
        h(MetaItem, { label: t('sessions.heartbeat'), value: `${fmtTime(host.alive_time)} · ${fmtAgo(host.alive_time, t)}` }),
        h(MetaItem, { label: t('sessions.codeType'), value: host.code_type }),
        h(MetaItem, { label: t('sessions.caps'), value: host.caps, mono: true }),
        h(MetaItem, {
          label: t('sessions.entry'),
          value: entry === 'lateral' ? `${t('sessions.lateral')}${depth ? ` L${depth}` : ''}` : t('sessions.direct'),
        }),
      ];
      if (entry === 'lateral') {
        metaItems.push(h(MetaItem, { label: t('sessions.parent'), value: parentLabel }));
        metaItems.push(
          h(MetaItem, {
            label: t('sessions.entryAddr'),
            value: host.entry_addr || (lateral && lateral.parent_addr),
            mono: true,
          })
        );
        metaItems.push(h(MetaItem, { label: t('sessions.link'), value: linkLabel }));
      }
      return h(
        'div',
        { className: 'xt-detail' },
        h(
          'div',
          { className: 'xt-detail-head' },
          h(
            'div',
            { className: 'xt-detail-id' },
            h('div', { className: `xt-avatar ${osClass(host)}` }, osGlyph(host)),
            h(
              'div',
              null,
              h('div', { className: 'xt-detail-name' }, host.hostname || shortId(host.id)),
              h(
                'div',
                { className: 'xt-detail-sub' },
                h('span', { className: `xt-dot${online ? ' on' : ''}`, style: { display: 'inline-block', marginRight: '6px', verticalAlign: '1px' } }),
                online ? t('sessions.online') : t('sessions.offline'),
                ' · ',
                h('span', { className: 'xt-mono' }, host.id),
                ' ',
                h(CopyButton, { text: host.id, t })
              )
            )
          ),
          h(
            'div',
            { className: 'xt-toolbar' },
            h(Badge, { tone: online ? 'success' : 'idle' }, online ? t('sessions.online') : t('sessions.offline')),
            entry === 'lateral'
              ? h(Badge, { tone: 'warn' }, `${t('sessions.lateral')}${depth ? ` L${depth}` : ''}`)
              : h(Badge, null, t('sessions.direct')),
            host.worker ? h(Badge, null, host.worker) : null
          )
        ),
        h('div', { className: 'xt-meta' }, ...metaItems),
        host.remark ? h('div', { className: 'xt-remark' }, host.remark) : null,
        h(
          'div',
          { className: 'xt-section' },
          h(
            'div',
            { className: 'xt-section-head' },
            h('div', { className: 'xt-section-title' }, t('detail.command')),
            h(
              'div',
              { className: 'xt-mode', role: 'group', 'aria-label': t('detail.commandMode') },
              h(
                'button',
                {
                  type: 'button',
                  className: commandMode === 'host' ? '' : 'active',
                  'aria-pressed': commandMode !== 'host',
                  disabled: !hasCommand || commandBusy,
                  onClick: () => onCommandMode('shell'),
                },
                t('detail.commandShell')
              ),
              h(
                'button',
                {
                  type: 'button',
                  className: commandMode === 'host' ? 'active' : '',
                  'aria-pressed': commandMode === 'host',
                  disabled: !hasHostCommand || commandBusy,
                  onClick: () => onCommandMode('host'),
                },
                t('detail.commandHost')
              )
            )
          ),
          h('div', { className: 'xt-section-note' }, t('detail.commandHint')),
          commandMode === 'host' && !hasHostCommand
            ? h('div', { className: 'xt-section-note' }, t('detail.noHostCommandTool'))
            : null,
          commandMode === 'shell' && !hasCommand
            ? h('div', { className: 'xt-section-note' }, t('detail.noCommandTool'))
            : null,
          h(
            'div',
            { className: 'xt-command' },
            h('input', {
              className: 'xt-input',
              value: command,
              placeholder: commandMode === 'host' ? t('detail.commandPlaceholderHost') : t('detail.commandPlaceholder'),
              disabled: !commandAvailable || commandBusy,
              onChange: (event) => onCommandChange(event.target.value),
              onKeyDown: (event) => {
                if (event.key === 'Enter' && commandAvailable && !commandBusy && command.trim()) {
                  event.preventDefault();
                  onSend();
                }
              },
            }),
            h(
              'button',
              {
                type: 'button',
                className: 'xt-btn primary',
                disabled: !commandAvailable || commandBusy || !command.trim(),
                onClick: onSend,
              },
              commandBusy ? h('span', { className: 'xt-spinner' }) : null,
              commandBusy ? t('detail.sending') : t('detail.send')
            ),
            commandMode === 'host'
              ? h(
                  'button',
                  {
                    type: 'button',
                    className: 'xt-btn small',
                    onClick: onCommandHelp,
                    disabled: !hasHostCommand || commandHelpLoading || commandBusy,
                  },
                  commandHelpLoading ? h('span', { className: 'xt-spinner' }) : null,
                  t('detail.commandHelp')
                )
              : null
          ),
          commandMode === 'host' && commandHelpError
            ? h(
                'div',
                { className: 'xt-error', style: { marginTop: '8px' } },
                `${t('detail.commandHelpFailed')}: ${errorText(commandHelpError, t)}`
              )
            : null,
          commandMode === 'host' && commandHelp !== null && commandHelp !== undefined
            ? h('pre', { className: 'xt-code xt-help' }, commandHelp || t('detail.commandHelpEmpty'))
            : null,
          commandNotice
            ? h(
                'div',
                { className: `xt-notice ${commandNotice.ok ? 'ok' : 'bad'}` },
                h(
                  'div',
                  null,
                  commandNotice.ok ? commandNotice.text || t('detail.commandSent') : errorText(commandNotice.error, t)
                ),
                commandNotice.ok && commandNotice.taskId
                  ? h(
                      'div',
                      { className: 'xt-task-id' },
                      `${t('detail.taskId')} `,
                      h('span', { className: 'xt-mono' }, commandNotice.taskId),
                      ' ',
                      h(CopyButton, { text: commandNotice.taskId, t })
                    )
                  : null,
                commandNotice.ok && commandNotice.taskType
                  ? h('div', { className: 'xt-log-summary' }, `${t('detail.taskType')} ${commandNotice.taskType}`)
                  : null,
                commandNotice.ok && commandNotice.output
                  ? h('pre', { className: 'xt-code xt-help' }, clipText(commandNotice.output, 4000))
                  : null
              )
            : null
        ),
        h(
          'div',
          { className: 'xt-section' },
          h(
            'div',
            { className: 'xt-section-head' },
            h(
              'div',
              { className: 'xt-section-title' },
              t('detail.tasklog'),
              h('span', { className: 'xt-tab-count' }, tasklog.length)
            ),
            h(
              'button',
              { type: 'button', className: 'xt-btn small', onClick: onRefreshLog, disabled: tasklogLoading || !hasTasklog },
              tasklogLoading ? h('span', { className: 'xt-spinner' }) : null,
              t('detail.refreshLog')
            )
          ),
          h('div', { className: 'xt-section-note' }, t('detail.tasklogHint')),
          tasklogError ? h('div', { className: 'xt-error', style: { marginTop: '8px' } }, errorText(tasklogError, t)) : null,
          !hasTasklog
            ? h(Empty, { title: t('detail.noTasklogTool') })
            : tasklog.length === 0
            ? h(Empty, { title: t('detail.tasklogEmpty') })
            : h(
                'div',
                { className: 'xt-log' },
                tasklog.map((entry, index) =>
                  h(
                    'div',
                    { className: 'xt-log-item', key: entry.id || `${entry.task_time}-${index}` },
                    h(
                      'div',
                      { className: 'xt-log-top' },
                      h('span', { className: 'xt-log-time' }, fmtTime(entry.task_time)),
                      h(Badge, null, entry.type || '?'),
                      h('span', { className: 'xt-log-action' }, entry.action || entry.summary || '—')
                    ),
                    entry.action && entry.summary ? h('div', { className: 'xt-log-summary' }, entry.summary) : null,
                    entry.id
                      ? h('div', { className: 'xt-log-summary xt-mono', title: entry.id }, `task_id=${entry.id}`)
                      : null,
                    h(
                      'pre',
                      { className: 'xt-log-result' },
                      entry.result ? clipText(entry.result, 6000) : t('detail.waiting')
                    )
                  )
                )
              )
        )
      );
    }

    function SessionsTab({
      t,
      hosts,
      selectedId,
      onSelect,
      search,
      onSearch,
      onlineOnly,
      onOnlineOnly,
      entryFilter,
      onEntryFilter,
      selectedHost,
      tasklog,
      tasklogLoading,
      tasklogError,
      onRefreshLog,
      command,
      onCommandChange,
      onSend,
      commandBusy,
      commandNotice,
      commandMode,
      onCommandMode,
      onCommandHelp,
      commandHelp,
      commandHelpLoading,
      commandHelpError,
      hasTasklog,
      hasCommand,
      hasHostCommand,
    }) {
      const filtered = useMemo(() => {
        const query = search.trim().toLowerCase();
        return hosts.filter((host) => {
          if (onlineOnly && host.online !== true) return false;
          if (entryFilter === 'direct' && hostEntry(host) !== 'direct') return false;
          if (entryFilter === 'lateral' && hostEntry(host) !== 'lateral') return false;
          if (!query) return true;
          const parent = (host.lateral_parent && host.lateral_parent.hostname) || '';
          return [
            host.hostname,
            host.id,
            host.username,
            host.local_ip,
            host.remote_ip,
            host.entry_addr,
            parent,
            host.remark,
            host.os_type,
            host.worker,
          ]
            .map((value) => String(value || '').toLowerCase())
            .some((value) => value.includes(query));
        });
      }, [hosts, search, onlineOnly, entryFilter]);

      return h(
        'div',
        null,
        h('div', { className: 'xt-note', style: { marginBottom: '8px' } }, t('sessions.scopeNote')),
        h(
          'div',
          { className: 'xt-sessions' },
        h(
          'div',
          { className: 'xt-list' },
          h(
            'div',
            { className: 'xt-list-head' },
            h('input', {
              className: 'xt-input',
              value: search,
              placeholder: t('sessions.search'),
              onChange: (event) => onSearch(event.target.value),
              'aria-label': t('sessions.search'),
            }),
            h(
              'div',
              { className: 'xt-filter-row' },
              h('span', { className: 'xt-note' }, `${filtered.length} / ${hosts.length}`),
              h(
                'div',
                { className: 'xt-mode', role: 'group', 'aria-label': t('sessions.entry') },
                [
                  ['all', t('sessions.filterAll')],
                  ['direct', t('sessions.filterDirect')],
                  ['lateral', t('sessions.filterLateral')],
                ].map(([value, label]) =>
                  h(
                    'button',
                    {
                      key: value,
                      type: 'button',
                      className: entryFilter === value ? 'active' : '',
                      'aria-pressed': entryFilter === value,
                      onClick: () => onEntryFilter(value),
                    },
                    label
                  )
                )
              ),
              h(
                'label',
                { className: 'xt-check' },
                h('input', {
                  type: 'checkbox',
                  checked: onlineOnly,
                  onChange: (event) => onOnlineOnly(event.target.checked),
                }),
                t('sessions.onlineOnly')
              )
            )
          ),
          h(
            'div',
            { className: 'xt-list-body' },
            filtered.length === 0
              ? h(Empty, { title: t('sessions.empty'), hint: hosts.length === 0 ? t('sessions.emptyHint') : null })
              : filtered.map((host) =>
                  h(HostRow, {
                    key: host.id,
                    host,
                    active: host.id === selectedId,
                    onSelect,
                    t,
                  })
                )
          )
        ),
        selectedHost
          ? h(HostDetail, {
              host: selectedHost,
              t,
              tasklog,
              tasklogLoading,
              tasklogError,
              onRefreshLog,
              command,
              onCommandChange,
              onSend,
              commandBusy,
              commandNotice,
              commandMode,
              onCommandMode,
              onCommandHelp,
              commandHelp,
              commandHelpLoading,
              commandHelpError,
              hasTasklog,
              hasCommand,
              hasHostCommand,
            })
          : h(Empty, { title: t('sessions.select'), hint: t('sessions.selectHint') })
        )
      );
    }

    function NodesTab({ t, workers, hasWorkerTool }) {
      if (workers.length === 0)
        return h(Empty, {
          title: t('nodes.empty'),
          hint: hasWorkerTool ? t('nodes.emptyHint') : t('nodes.needPerm'),
        });
      return h(
        'div',
        { className: 'xt-table' },
        h(
          'div',
          { className: 'xt-tr xt-th' },
          h('span', null, t('nodes.name')),
          h('span', null, t('nodes.kind')),
          h('span', null, t('nodes.addr')),
          h('span', null, t('nodes.spec')),
          h('span', { className: 'xt-col-hide' }, t('nodes.status')),
          h('span', { className: 'xt-col-hide' }, t('nodes.lastSeen')),
          h('span', null, t('nodes.remark'))
        ),
        workers.map((worker) =>
          h(
            'div',
            { className: 'xt-tr', key: worker.name },
            h(
              'div',
              null,
              h('div', { className: 'xt-cell-main' }, worker.name || '—'),
              worker.last_error ? h('div', { className: 'xt-cell-sub' }, worker.last_error) : null
            ),
            h('span', null, h(Badge, null, kindLabel(worker.kind, t))),
            h('span', { className: 'xt-mono' }, worker.addr || '—'),
            h(
              'div',
              null,
              h('div', { className: 'xt-cell-main' }, worker.spec || '—'),
              worker.version ? h('div', { className: 'xt-cell-sub' }, worker.version) : null
            ),
            h(
              'span',
              { className: 'xt-col-hide' },
              h(Badge, { tone: worker.online ? 'success' : 'idle' }, worker.online ? t('sessions.online') : t('sessions.offline'))
            ),
            h('span', { className: 'xt-mono xt-col-hide' }, fmtTime(worker.last_seen)),
            h('span', { className: 'xt-cell-sub' }, worker.remark || '—')
          )
        )
      );
    }

    function ApprovalsTab({ t, approvals, onRefresh, refreshing }) {
      return h(
        'div',
        { className: 'xt-section', style: { marginTop: 0 } },
        h(
          'div',
          { className: 'xt-section-head', style: { marginBottom: '10px' } },
          h('div', { className: 'xt-note', style: { maxWidth: '820px' } }, t('approvals.note')),
          h(
            'button',
            { type: 'button', className: 'xt-btn small', onClick: onRefresh, disabled: refreshing },
            refreshing ? h('span', { className: 'xt-spinner' }) : null,
            t('approvals.refresh')
          )
        ),
        approvals.length === 0
          ? h(Empty, { title: t('approvals.empty'), hint: t('approvals.emptyHint') })
          : approvals.map((item) =>
              h(
                'div',
                { className: 'xt-approval', key: item.id },
                h(
                  'div',
                  { className: 'xt-approval-top' },
                  h(Badge, { tone: approvalTone(item.status) }, approvalLabel(item.status, t)),
                  h('span', { className: 'xt-approval-op' }, item.op_id || '—'),
                  h('span', { className: 'xt-approval-meta' }, `${t('approvals.requested')} ${fmtTime(item.requested_at)}`),
                  item.status === 'pending'
                    ? h('span', { className: 'xt-approval-meta' }, `${t('approvals.expires')} ${fmtRemaining(item.expires_at, t)}`)
                    : null,
                  item.decided_by
                    ? h('span', { className: 'xt-approval-meta' }, `${t('approvals.decidedBy')} ${item.decided_by}`)
                    : null
                ),
                item.args
                  ? h('div', null, h('div', { className: 'xt-meta-label' }, t('approvals.args')), h('pre', { className: 'xt-code' }, pretty(item.args)))
                  : null,
                item.result
                  ? h('div', null, h('div', { className: 'xt-meta-label' }, t('approvals.result')), h('pre', { className: 'xt-code' }, pretty(item.result)))
                  : null,
                item.message ? h('div', { className: 'xt-note' }, item.message) : null
              )
            )
      );
    }

    function CallStatsTab({ t, stats, loading, error, days, onDaysChange, hasTool, onRefresh }) {
      if (!hasTool) return h(Empty, { title: t('callstats.noTool') });

      const dayButtons = [7, 14, 30].map((value) =>
        h(
          'button',
          {
            key: value,
            type: 'button',
            className: `xt-btn small${days === value ? ' primary' : ''}`,
            onClick: () => onDaysChange(value),
          },
          `${value}${t('common.days')}`
        )
      );

      if (error) {
        return h(
          'div',
          { className: 'xt-callstats' },
          h('div', { className: 'xt-callstats-head' },
            h('div', { className: 'xt-section-title' }, t('tabs.stats')),
            h('div', { className: 'xt-toolbar' }, dayButtons)
          ),
          h('div', { className: 'xt-error' }, errorText(error, t))
        );
      }

      if (!stats) {
        return h(
          'div',
          { className: 'xt-callstats' },
          h('div', { className: 'xt-callstats-head' },
            h('div', { className: 'xt-section-title' }, t('tabs.stats')),
            h('div', { className: 'xt-toolbar' }, dayButtons)
          ),
          h(Empty, { title: loading ? t('common.loading') : t('callstats.empty') })
        );
      }

      const dayTotal = (index) =>
        (stats.successSeries[index] || 0) +
        (stats.failureSeries[index] || 0) +
        (stats.interceptSeries[index] || 0);
      const maxTotal = Math.max(1, ...stats.days.map((_, index) => dayTotal(index)));

      return h(
        'div',
        { className: 'xt-callstats' },
        h(
          'div',
          { className: 'xt-callstats-head' },
          h(
            'div',
            null,
            h('div', { className: 'xt-section-title' }, t('tabs.stats')),
            h(
              'div',
              { className: 'xt-section-note' },
              stats.updatedAt
                ? `${t('stats.updated')} ${fmtTime(stats.updatedAt)}`
                : t('callstats.trend')
            )
          ),
          h(
            'div',
            { className: 'xt-toolbar' },
            dayButtons,
            h(
              'button',
              { type: 'button', className: 'xt-btn small', onClick: onRefresh, disabled: loading },
              loading ? h('span', { className: 'xt-spinner' }) : null,
              t('refresh')
            )
          )
        ),
        h(
          'div',
          { className: 'xt-stat-grid' },
          h(SummaryCard, {
            label: t('callstats.total'),
            value: String(stats.total),
            sub: `${t('callstats.today')} ${stats.today.total}`,
          }),
          h(SummaryCard, {
            label: t('callstats.success'),
            value: String(stats.success),
            sub: `${t('callstats.today')} ${stats.today.success}`,
            tone: stats.success > 0 ? 'success' : null,
          }),
          h(SummaryCard, {
            label: t('callstats.failure'),
            value: String(stats.failure),
            sub: `${t('callstats.today')} ${stats.today.failure}`,
            tone: stats.failure > 0 ? 'warn' : null,
          }),
          h(SummaryCard, {
            label: t('callstats.intercept'),
            value: String(stats.intercept),
            sub: `${t('callstats.today')} ${stats.today.intercept}`,
            tone: stats.intercept > 0 ? 'warn' : null,
          }),
          h(SummaryCard, {
            label: t('callstats.rate'),
            value: `${stats.successRate.toFixed(1)}%`,
            sub: t('callstats.rateHint'),
          })
        ),
        h(
          'div',
          { className: 'xt-card' },
          h('div', { className: 'xt-section-title', style: { marginBottom: '9px' } }, t('callstats.trend')),
          stats.days.length === 0
            ? h(Empty, { title: t('callstats.empty') })
            : h(
                'div',
                { className: 'xt-trend' },
                stats.days.map((day, index) =>
                  h(
                    'div',
                    { className: 'xt-trend-row', key: `${day}-${index}` },
                    h('span', { className: 'xt-trend-day' }, day),
                    h(
                      'div',
                      { className: 'xt-trend-track' },
                      h('span', {
                        className: 'xt-trend-seg success',
                        style: { width: `${((stats.successSeries[index] || 0) / maxTotal) * 100}%` },
                        title: `${t('callstats.success')} ${stats.successSeries[index] || 0}`,
                      }),
                      h('span', {
                        className: 'xt-trend-seg failure',
                        style: { width: `${((stats.failureSeries[index] || 0) / maxTotal) * 100}%` },
                        title: `${t('callstats.failure')} ${stats.failureSeries[index] || 0}`,
                      }),
                      h('span', {
                        className: 'xt-trend-seg intercept',
                        style: { width: `${((stats.interceptSeries[index] || 0) / maxTotal) * 100}%` },
                        title: `${t('callstats.intercept')} ${stats.interceptSeries[index] || 0}`,
                      })
                    ),
                    h('span', { className: 'xt-trend-total' }, String(dayTotal(index)))
                  )
                )
              )
        ),
        h(
          'div',
          { className: 'xt-card' },
          h('div', { className: 'xt-section-title', style: { marginBottom: '9px' } }, t('callstats.ops')),
          stats.ops.length === 0
            ? h(Empty, { title: t('callstats.empty') })
            : h(
                'div',
                { className: 'xt-ops' },
                h(
                  'div',
                  { className: 'xt-ops-row xt-ops-head' },
                  h('span', null, t('callstats.op')),
                  h('span', null, t('callstats.total')),
                  h('span', null, t('callstats.success')),
                  h('span', null, t('callstats.failure')),
                  h('span', null, t('callstats.intercept'))
                ),
                stats.ops.map((op) =>
                  h(
                    'div',
                    { className: 'xt-ops-row', key: op.op_id },
                    h('span', { className: 'xt-mono' }, op.op_id),
                    h('span', { className: 'xt-mono' }, String(op.total)),
                    h('span', { className: 'xt-mono' }, String(op.success)),
                    h('span', { className: 'xt-mono' }, String(op.failure)),
                    h('span', { className: 'xt-mono' }, String(op.intercept))
                  )
                )
              )
        )
      );
    }

    function NcTab({ t, hosts, hasTool }) {
      if (!hasTool) return h(Empty, { title: t('nc.empty'), hint: t('nc.emptyHint') });
      if (hosts.length === 0) return h(Empty, { title: t('nc.empty'), hint: t('nc.emptyHint') });
      return h(
        'div',
        { className: 'xt-card-list' },
        hosts.map((host) =>
          h(
            'div',
            { className: 'xt-entity-card', key: `${host.__node || ''}-${host.id}` },
            h(
              'div',
              { className: 'xt-entity-head' },
              h('div', { className: 'xt-entity-title xt-mono' }, `${host.remote_ip || '—'}:${host.remote_port || '—'}`),
              h(
                'div',
                { className: 'xt-toolbar' },
                h(Badge, { tone: host.alive ? 'success' : 'idle' }, host.alive ? t('sessions.online') : t('sessions.offline')),
                host.__node ? h(Badge, null, host.__node) : null,
                host.occupied_by ? h(Badge, { tone: 'warn' }, host.occupied_by) : null
              )
            ),
            h(
              'div',
              { className: 'xt-meta' },
              h(MetaItem, { label: t('nc.listen'), value: host.listen_port ? String(host.listen_port) : '' }),
              h(MetaItem, { label: t('nc.connected'), value: fmtTime(host.connected_at) }),
              h(MetaItem, { label: t('nc.bytes'), value: fmtBytes(host.bytes_in) }),
              h(MetaItem, { label: t('nc.remark'), value: host.remark }),
              h(MetaItem, { label: t('sessions.id'), value: host.id, mono: true })
            )
          )
        )
      );
    }

    function ProxyTab({ t, forwards, hasTool }) {
      if (!hasTool) return h(Empty, { title: t('proxy.empty'), hint: t('proxy.emptyHint') });
      if (forwards.length === 0) return h(Empty, { title: t('proxy.empty'), hint: t('proxy.emptyHint') });

      const statusTone = (status) => {
        const text = String(status || '').toLowerCase();
        if (text.includes('fail') || text.includes('error') || text.includes('失败')) return 'danger';
        if (text.includes('active') || text.includes('转发中') || text.includes('connected')) return 'success';
        return 'idle';
      };

      return h(
        'div',
        { className: 'xt-card-list' },
        forwards.map((forward) =>
          h(
            'div',
            { className: 'xt-entity-card', key: `${forward.__node || ''}-${forward.id}` },
            h(
              'div',
              { className: 'xt-entity-head' },
              h(
                'div',
                { className: 'xt-entity-title xt-mono' },
                `${forward.public_addr || '—'}:${forward.listen_port || '—'} → ${forward.target || '—'}`
              ),
              h(
                'div',
                { className: 'xt-toolbar' },
                h(Badge, { tone: statusTone(forward.status) }, forward.status || t('common.unknown')),
                forward.__node ? h(Badge, null, forward.__node) : null,
                forward.control_connected ? h(Badge, { tone: 'success' }, 'control') : null
              )
            ),
            h(
              'div',
              { className: 'xt-meta' },
              h(MetaItem, { label: t('proxy.host'), value: forward.host_name || forward.host_ip || forward.host_id }),
              h(MetaItem, { label: t('proxy.listener'), value: forward.listener_worker }),
              h(MetaItem, { label: t('proxy.conns'), value: String(forward.active_conns || 0) }),
              h(MetaItem, {
                label: t('proxy.traffic'),
                value: `${fmtBytes(forward.bytes_in)} / ${fmtBytes(forward.bytes_out)}`,
              }),
              h(MetaItem, { label: t('proxy.remark'), value: forward.remark }),
              h(MetaItem, { label: t('sessions.id'), value: forward.id, mono: true })
            ),
            forward.last_error
              ? h('div', { className: 'xt-notice bad', style: { marginTop: '8px' } }, forward.last_error)
              : null
          )
        )
      );
    }

    function AgentSwitchCard({ t, connection, status, busy, error, onToggle, onRefresh }) {
      const loading = !status;
      const unavailable = Boolean(status && status.unavailable);
      const enabled = Boolean(status && status.enabled === true);
      const currentMask = connection ? maskKey(connection.key) : '';
      const mismatch =
        enabled && connection && status
          ? Boolean(
              (status.endpoint && status.endpoint !== connection.endpoint) ||
                (status.key_mask && currentMask && status.key_mask !== currentMask)
            )
          : false;
      const canToggle = Boolean(connection) && !loading && !unavailable && !busy;
      const statusText = loading
        ? t('agent.loading')
        : unavailable
        ? t('agent.unavailable')
        : enabled
        ? t('agent.on')
        : t('agent.off');

      return h(
        'div',
        { className: 'xt-card xt-agent-card' },
        h(
          'div',
          { className: 'xt-agent-head' },
          h(
            'div',
            { style: { maxWidth: '780px' } },
            h('div', { className: 'xt-section-title' }, t('agent.title')),
            h('div', { className: 'xt-section-note' }, t('agent.desc'))
          ),
          h(
            'div',
            { className: 'xt-toolbar' },
            h(
              'button',
              { type: 'button', className: 'xt-btn small', onClick: onRefresh, disabled: busy },
              t('agent.refresh')
            ),
            h(
              'button',
              {
                type: 'button',
                role: 'switch',
                'aria-checked': enabled,
                'aria-label': enabled ? t('agent.disable') : t('agent.enable'),
                title: enabled ? t('agent.disable') : t('agent.enable'),
                className: `xt-switch${enabled ? ' on' : ''}`,
                disabled: !canToggle,
                onClick: () => onToggle(!enabled),
              },
              h('span', { className: 'xt-switch-dot' })
            )
          )
        ),
        h(
          'div',
          { className: 'xt-agent-status' },
          h('span', { className: `xt-dot${enabled ? ' on' : ''}` }),
          h('span', null, statusText),
          enabled && status && status.tool
            ? h('span', { className: 'xt-note' }, `· ${t('agent.tool')} ${status.tool}`)
            : null
        ),
        enabled && status && status.endpoint
          ? h(
              'div',
              { className: 'xt-agent-endpoint' },
              `${status.endpoint}${status.key_mask ? ` · ${status.key_mask}` : ''}`
            )
          : null,
        mismatch
          ? h(
              'div',
              { className: 'xt-agent-warn' },
              h('span', null, `${t('agent.mismatch')} ${status.endpoint}`),
              h(
                'button',
                { type: 'button', className: 'xt-btn small', onClick: () => onToggle(true), disabled: busy },
                t('agent.sync')
              )
            )
          : null,
        error ? h('div', { className: 'xt-error', style: { marginTop: '8px' } }, error) : null,
        h('div', { className: 'xt-note', style: { marginTop: '8px' } }, t('agent.keyNote'))
      );
    }

    function ToolsTab({
      t,
      tools,
      connection,
      agentStatus,
      agentBusy,
      agentError,
      onToggleAgent,
      onRefreshAgent,
    }) {
      const [query, setQuery] = useState('');
      const [expanded, setExpanded] = useState(null);
      const filtered = useMemo(() => {
        const q = query.trim().toLowerCase();
        if (!q) return tools;
        return tools.filter((tool) =>
          [tool.name, tool.description].map((value) => String(value || '').toLowerCase()).some((value) => value.includes(q))
        );
      }, [tools, query]);

      const preview = buildAgentConfig(connection ? connection.endpoint : DEFAULT_ENDPOINT, '••••••••••••••••');
      const copyValue = buildAgentConfig(connection ? connection.endpoint : DEFAULT_ENDPOINT, connection ? connection.key : '');

      return h(
        'div',
        null,
        h(AgentSwitchCard, {
          t,
          connection,
          status: agentStatus,
          busy: agentBusy,
          error: agentError,
          onToggle: onToggleAgent,
          onRefresh: onRefreshAgent,
        }),
        h(
          'div',
          { className: 'xt-card', style: { marginBottom: '12px' } },
          h(
            'div',
            { className: 'xt-section-head' },
            h(
              'div',
              { style: { maxWidth: '780px' } },
              h('div', { className: 'xt-section-title' }, t('tools.agentTitle')),
              h('div', { className: 'xt-section-note' }, t('tools.agentDesc'))
            ),
            h(CopyButton, { text: copyValue, label: t('tools.copyConfig'), t })
          ),
          h('pre', { className: 'xt-code' }, preview),
          h('div', { className: 'xt-note', style: { marginTop: '6px' } }, t('tools.configWarn'))
        ),
        h(
          'div',
          { className: 'xt-toolbar', style: { marginBottom: '10px' } },
          h('input', {
            className: 'xt-input xt-grow',
            value: query,
            placeholder: t('tools.search'),
            onChange: (event) => setQuery(event.target.value),
            'aria-label': t('tools.search'),
          }),
          h('span', { className: 'xt-note' }, `${filtered.length} / ${tools.length}`)
        ),
        h('div', { className: 'xt-note', style: { marginBottom: '10px' } }, t('tools.note')),
        filtered.length === 0
          ? h(Empty, { title: t('tools.empty'), hint: tools.length === 0 ? t('tools.emptyHint') : null })
          : filtered.map((tool) => {
              const risk = riskOf(tool);
              const schema = tool.inputSchema || {};
              const properties = schema.properties && typeof schema.properties === 'object' ? schema.properties : {};
              const required = new Set(Array.isArray(schema.required) ? schema.required : []);
              const entries = Object.keys(properties).map((name) => ({
                name,
                property: properties[name] || {},
              }));
              const open = expanded === tool.name;
              return h(
                'div',
                { className: 'xt-tool', key: tool.name },
                h(
                  'div',
                  {
                    className: 'xt-tool-head',
                    role: 'button',
                    tabIndex: 0,
                    onClick: () => setExpanded(open ? null : tool.name),
                    onKeyDown: (event) => {
                      if (event.key === 'Enter' || event.key === ' ') {
                        event.preventDefault();
                        setExpanded(open ? null : tool.name);
                      }
                    },
                    'aria-expanded': open,
                  },
                  h(
                    'div',
                    { className: 'xt-tool-main' },
                    h('div', { className: 'xt-tool-name' }, tool.name),
                    h('div', { className: 'xt-tool-desc' }, tool.description || '')
                  ),
                  h('div', { className: 'xt-toolbar' }, h(Badge, null, categoryLabel(tool.name, t)), h(Badge, { tone: risk }, riskLabel(risk, t)))
                ),
                open
                  ? h(
                      'div',
                      { className: 'xt-tool-body' },
                      h('div', { className: 'xt-section-note', style: { marginBottom: '6px' } }, t('tools.params')),
                      entries.length === 0
                        ? h('div', { className: 'xt-note' }, t('tools.noParams'))
                        : entries.map(({ name, property }) =>
                            h(
                              'div',
                              { className: 'xt-param', key: name },
                              h('span', { className: 'xt-param-name' }, name, required.has(name) ? ' *' : ''),
                              h('span', { className: 'xt-param-type' }, property.type || 'any'),
                              h(
                                'span',
                                { className: 'xt-param-desc' },
                                property.description || '',
                                Array.isArray(property.enum) && property.enum.length
                                  ? ` (${property.enum.join(' / ')})`
                                  : ''
                              )
                            )
                          )
                    )
                  : null
              );
            })
      );
    }

    // ---------------------------------------------------------------------------
    // 作战编排（Playbooks）
    //
    // 浏览器半只走插件 Host 半的同源路由 /xuantong-agent/*（契约见
    // .xt-auto/plugin-contract.md）：不直接调用 master MCP，也不把连接 key 渲染进 DOM。
    // Host 返回的一切都按可选处理：缺字段、坏 JSON、404、非对象都只降级展示，不抛到页面。
    // ---------------------------------------------------------------------------

    const OPS_POLL_MS = 2000;
    const OPS_HISTORY_LIMIT = 5;
    const OPS_RUN_STATUS = new Set(['running', 'completed', 'failed', 'awaiting_approval', 'aborted', 'timeout']);
    const OPS_STEP_STATUS = new Set(['pending', 'running', 'ok', 'failed', 'skipped', 'awaiting_approval']);
    const OPS_RISK = new Set(['safe', 'normal', 'dangerous']);
    const OPS_CATEGORY_ORDER = [
      'recon',
      'access',
      'credential',
      'privesc',
      'lateral',
      'persistence',
      'collection',
      'cleanup',
      'report',
      'chain',
    ];

    function makeOpsError(code, message) {
      const error = new Error(message || String(code || 'ops error'));
      error.name = 'OpsRouteError';
      error.code = code || 'UNKNOWN';
      return error;
    }

    function toOpsErrorInfo(error) {
      if (!error || typeof error !== 'object') return { code: 'UNKNOWN', message: String(error || '') };
      if (typeof error.code === 'string' && error.code) {
        return { code: error.code, message: String(error.message || '') };
      }
      if (error.name === 'TypeError' || /failed to fetch|network|load failed/i.test(String(error.message || ''))) {
        return { code: 'NETWORK', message: String(error.message || '') };
      }
      return { code: 'UNKNOWN', message: String(error.message || error) };
    }

    // opsFetch 统一解包 Host 的 { ok, error?, code?, ... }，坏 JSON 一律 BAD_RESPONSE；同源 fetch 沿用宿主路由鉴权。
    async function opsFetch(path, init) {
      const headers = { Accept: 'application/json' };
      if (init && init.headers) Object.assign(headers, init.headers);
      const options = Object.assign({}, init || {}, { headers });
      let response;
      try {
        response = await fetch(`${AGENT_ROUTE}${path}`, options);
      } catch (error) {
        throw makeOpsError('NETWORK', error && error.message ? error.message : 'network error');
      }
      let body = null;
      try {
        body = await response.json();
      } catch (error) {
        body = null;
      }
      if (!body || typeof body !== 'object' || Array.isArray(body)) {
        throw makeOpsError('BAD_RESPONSE', `HTTP ${response.status}`);
      }
      if (body.ok !== true || !response.ok) {
        throw makeOpsError(
          String(body.code || (response.ok ? 'UPSTREAM' : `HTTP_${response.status}`)),
          String(body.error || `HTTP ${response.status}`)
        );
      }
      return body;
    }

    function opsTargetParam(targets) {
      if (targets === 'host') return 'host_id';
      if (targets === 'hosts') return 'targets';
      return '';
    }

    function opsHostLabel(host) {
      const name = String((host && (host.hostname || host.id)) || '');
      const os = String((host && host.os_type) || '');
      return os ? `${name} · ${os}` : name;
    }

    function opsDefaultHostId(hosts) {
      const list = asArray(hosts);
      const pick = list.find((host) => host && host.id && host.online === true) || list.find((host) => host && host.id);
      return pick ? String(pick.id) : '';
    }

    function opsDefaultTargetsValue(hosts) {
      return asArray(hosts).some((host) => host && host.online === true) ? 'online' : [];
    }

    function opsDefaultParamValue(param) {
      if (!param) return '';
      if (param.default !== undefined && param.default !== null) return param.default;
      return param.type === 'boolean' ? false : '';
    }

    function normalizeOpsParam(raw) {
      if (!raw || typeof raw !== 'object') return null;
      const name = String(raw.name || '').trim();
      if (!name) return null;
      const enumList = asArray(raw.enum).map((value) => String(value)).filter((value) => value !== '');
      let type = String(raw.type || 'string').toLowerCase();
      if (type !== 'boolean' && type !== 'integer' && type !== 'number' && type !== 'enum') type = 'string';
      // 契约示例里 enum 可以挂在 type="string" 上：有枚举值就按下拉渲染，不再要求 type=enum。
      if (enumList.length > 0 && type !== 'boolean') type = 'enum';
      return {
        name,
        type,
        required: raw.required === true,
        description: String(raw.description || ''),
        options: type === 'enum' ? enumList : [],
        default: raw.default,
      };
    }

    function normalizeOpsPlaybook(raw) {
      if (!raw || typeof raw !== 'object') return null;
      const id = String(raw.id || '').trim();
      if (!id) return null;
      const risk = String(raw.risk || '').toLowerCase();
      const targets = raw.targets === 'host' || raw.targets === 'hosts' ? raw.targets : 'none';
      return {
        id,
        name: String(raw.name || id),
        category: String(raw.category || ''),
        category_label: String(raw.category_label || ''),
        risk: OPS_RISK.has(risk) ? risk : 'normal',
        description: String(raw.description || ''),
        when_to_use: String(raw.when_to_use || ''),
        targets,
        requires: asArray(raw.requires).map((value) => String(value)).filter(Boolean),
        step_count: Number(raw.step_count) || 0,
        params: asArray(raw.params).map((param) => normalizeOpsParam(param)).filter(Boolean),
      };
    }

    function normalizeOpsStepHost(raw) {
      if (!raw || typeof raw !== 'object') return null;
      const hostId = String(raw.host_id || '');
      const status = String(raw.status || '');
      return {
        host_id: hostId,
        hostname: String(raw.hostname || hostId || '—'),
        status: OPS_STEP_STATUS.has(status) ? status : 'pending',
        output: String(raw.output || ''),
        truncated: raw.truncated === true,
      };
    }

    function normalizeOpsStep(raw) {
      if (!raw || typeof raw !== 'object') return null;
      const status = String(raw.status || '');
      const risk = String(raw.risk || '').toLowerCase();
      return {
        id: String(raw.id || ''),
        title: String(raw.title || raw.id || ''),
        type: String(raw.type || ''),
        risk: OPS_RISK.has(risk) ? risk : 'normal',
        status: OPS_STEP_STATUS.has(status) ? status : 'pending',
        started_at: Number(raw.started_at) || 0,
        finished_at: Number(raw.finished_at) || 0,
        summary: String(raw.summary || ''),
        hosts: asArray(raw.hosts).map((host) => normalizeOpsStepHost(host)).filter(Boolean),
        error: String(raw.error || ''),
      };
    }

    function normalizeOpsRun(raw) {
      if (!raw || typeof raw !== 'object') return null;
      const runId = String(raw.run_id || '').trim();
      if (!runId) return null;
      const status = String(raw.status || '');
      const awaitingRaw = raw.awaiting && typeof raw.awaiting === 'object' ? raw.awaiting : null;
      const progress = raw.progress && typeof raw.progress === 'object' ? raw.progress : {};
      return {
        run_id: runId,
        playbook: String(raw.playbook || ''),
        title: String(raw.title || raw.playbook || runId),
        status: OPS_RUN_STATUS.has(status) ? status : 'unknown',
        started_at: Number(raw.started_at) || 0,
        finished_at: Number(raw.finished_at) || 0,
        elapsed_ms: Number(raw.elapsed_ms) || 0,
        params: raw.params && typeof raw.params === 'object' ? raw.params : {},
        targets: asArray(raw.targets)
          .map((target) =>
            target && typeof target === 'object'
              ? {
                  host_id: String(target.host_id || ''),
                  hostname: String(target.hostname || target.host_id || '—'),
                  os_type: String(target.os_type || ''),
                  online: target.online === true,
                }
              : null
          )
          .filter(Boolean),
        progress: { done: Number(progress.done) || 0, total: Number(progress.total) || 0 },
        awaiting: awaitingRaw
          ? {
              step_id: String(awaitingRaw.step_id || ''),
              approval_id: String(awaitingRaw.approval_id || ''),
              op_id: String(awaitingRaw.op_id || ''),
              hint: String(awaitingRaw.hint || ''),
            }
          : null,
        steps: asArray(raw.steps).map((step) => normalizeOpsStep(step)).filter(Boolean),
        report: String(raw.report || ''),
        note: String(raw.note || ''),
      };
    }

    function normalizeOpsRunList(value) {
      return asArray(value)
        .map((run) => normalizeOpsRun(run))
        .filter(Boolean)
        .sort((a, b) => Number(b.started_at || 0) - Number(a.started_at || 0));
    }

    function opsRunIsLive(status) {
      return status === 'running' || status === 'awaiting_approval';
    }

    function opsRunTone(status) {
      if (status === 'completed') return 'success';
      if (status === 'failed' || status === 'timeout') return 'danger';
      if (status === 'awaiting_approval') return 'warn';
      if (status === 'aborted') return 'idle';
      return null;
    }

    function opsRunStatusLabel(status, t) {
      const key = `ops.status.${status}`;
      const value = t(key);
      return value === key ? String(status || t('ops.status.unknown')) : value;
    }

    function opsStepStatusLabel(status, t) {
      const key = `ops.stepStatus.${status}`;
      const value = t(key);
      return value === key ? String(status || t('common.unknown')) : value;
    }

    function opsStepTypeLabel(type, t) {
      if (!type) return '';
      const key = `ops.stepType.${type}`;
      const value = t(key);
      return value === key ? type : value;
    }

    function opsStepStatusGlyph(status) {
      if (status === 'ok') return '✓';
      if (status === 'failed') return '✕';
      if (status === 'skipped') return '–';
      if (status === 'awaiting_approval') return '⏸';
      if (status === 'running') return '';
      return '·';
    }

    function opsCategoryLabel(playbook, t) {
      const category = String((playbook && playbook.category) || '');
      const key = `ops.category.${category}`;
      const value = t(key);
      if (value !== key) return value;
      return (playbook && playbook.category_label) || category || t('ops.category.other');
    }

    function opsRiskLabel(risk, t) {
      const key = `ops.risk.${risk}`;
      const value = t(key);
      return value === key ? String(risk || '') : value;
    }

    function opsTargetsLabel(targets, t) {
      const key = `ops.targets.${targets}`;
      const value = t(key);
      return value === key ? String(targets || '') : value;
    }

    function fmtOpsDuration(value) {
      const ms = Math.max(0, Number(value) || 0);
      if (ms < 1000) return `${Math.round(ms)}ms`;
      const seconds = ms / 1000;
      if (seconds < 60) return `${seconds < 10 ? seconds.toFixed(1) : Math.round(seconds)}s`;
      const totalSeconds = Math.round(seconds);
      const minutes = Math.floor(totalSeconds / 60);
      if (minutes < 60) return `${minutes}m ${totalSeconds % 60}s`;
      const hours = Math.floor(minutes / 60);
      return `${hours}h ${minutes % 60}m`;
    }

    function opsErrorMessage(info, t) {
      if (!info) return '';
      if (info.code === 'AGENT_DISABLED') return t('ops.agentOffHint');
      if (info.code === 'NOT_FOUND') return info.message || t('ops.error.notFound');
      if (info.code === 'BAD_REQUEST') return info.message || t('ops.error.badRequest');
      if (info.code === 'BUSY') return info.message || t('ops.error.busy');
      if (info.code === 'UPSTREAM') return info.message || t('ops.error.upstream');
      if (info.code === 'BAD_RESPONSE') return t('ops.error.badResponse');
      if (info.code === 'NETWORK') return t('ops.error.network');
      return info.message || t('ops.error.unknown');
    }

    function opsFormValues(playbook, stored, hosts) {
      if (!playbook) return {};
      const values = {};
      for (const param of playbook.params) values[param.name] = opsDefaultParamValue(param);
      const targetParam = opsTargetParam(playbook.targets);
      if (targetParam === 'host_id') values.host_id = opsDefaultHostId(hosts);
      else if (targetParam === 'targets') values.targets = opsDefaultTargetsValue(hosts);
      if (stored && typeof stored === 'object') Object.assign(values, stored);
      if (targetParam === 'host_id' && !asArray(hosts).some((host) => host && host.id === values.host_id)) {
        values.host_id = opsDefaultHostId(hosts);
      }
      // 枚举值不在选项里（Host 改了枚举、localStorage 里是旧值）时回落到空，避免下拉显示空白还照样提交。
      for (const param of playbook.params) {
        if (param.type !== 'enum' || param.options.length === 0) continue;
        const current = values[param.name] == null ? '' : String(values[param.name]);
        if (current && param.options.indexOf(current) < 0) values[param.name] = '';
      }
      return values;
    }

    // buildOpsRunParams 把表单值收成契约里的 params：host_id / targets 特判，其余按类型归一。
    function buildOpsRunParams(playbook, values, t) {
      if (!playbook) return { ok: false, message: t('ops.error.badRequest') };
      const params = {};
      const missing = [];
      const targetParam = opsTargetParam(playbook.targets);
      if (playbook.targets === 'host') {
        const hostId = String((values && values.host_id) || '');
        if (hostId) params.host_id = hostId;
        else missing.push(t('ops.hostSelect'));
      } else if (playbook.targets === 'hosts') {
        const value = values ? values.targets : null;
        if (value === 'online') {
          params.targets = 'online';
        } else if (Array.isArray(value) && value.length > 0) {
          params.targets = value.map((id) => String(id)).filter(Boolean);
          if (params.targets.length === 0) missing.push(t('ops.hostsSelect'));
        } else {
          missing.push(t('ops.hostsSelect'));
        }
      }
      for (const param of playbook.params) {
        if (param.name === targetParam) continue;
        const raw = values ? values[param.name] : undefined;
        if (param.type === 'boolean') {
          params[param.name] = raw === true;
          continue;
        }
        if (param.type === 'integer' || param.type === 'number') {
          const text = raw == null ? '' : String(raw).trim();
          if (!text) {
            if (param.required) missing.push(param.name);
            continue;
          }
          const number = Number(text);
          if (!Number.isFinite(number)) {
            missing.push(param.name);
            continue;
          }
          params[param.name] = param.type === 'integer' ? Math.trunc(number) : number;
          continue;
        }
        const text = raw == null ? '' : String(raw).trim();
        if (!text) {
          if (param.required) missing.push(param.name);
          continue;
        }
        params[param.name] = text;
      }
      if (missing.length > 0) return { ok: false, message: `${t('ops.validation')}${missing.join(', ')}` };
      return { ok: true, params };
    }

    function OpsParamField({ t, param, value, disabled, onChange }) {
      let control;
      if (param.type === 'boolean') {
        const on = value === true;
        control = h(
          'div',
          { className: 'xt-ops-inline' },
          h(
            'button',
            {
              type: 'button',
              role: 'switch',
              'aria-checked': on,
              'aria-label': param.name,
              className: `xt-switch${on ? ' on' : ''}`,
              disabled,
              onClick: () => onChange(!on),
            },
            h('span', { className: 'xt-switch-dot' })
          ),
          h('span', null, on ? t('ops.toggleOn') : t('ops.toggleOff'))
        );
      } else if (param.type === 'enum') {
        control = h(
          'select',
          {
            className: 'xt-input',
            value: value == null ? '' : String(value),
            disabled,
            'aria-label': param.name,
            onChange: (event) => onChange(event.target.value),
          },
          h('option', { value: '' }, t('ops.paramChoose')),
          param.options.map((option) => h('option', { key: option, value: option }, option))
        );
      } else if (param.type === 'integer' || param.type === 'number') {
        control = h('input', {
          className: 'xt-input',
          type: 'number',
          step: param.type === 'integer' ? '1' : 'any',
          value: value == null ? '' : String(value),
          disabled,
          'aria-label': param.name,
          onChange: (event) => onChange(event.target.value),
        });
      } else {
        control = h('input', {
          className: 'xt-input',
          type: 'text',
          value: value == null ? '' : String(value),
          disabled,
          'aria-label': param.name,
          onChange: (event) => onChange(event.target.value),
        });
      }
      return h(
        'div',
        { className: 'xt-ops-field' },
        h(
          'span',
          { className: 'xt-ops-field-label' },
          param.name,
          param.required ? h('span', { className: 'xt-ops-req' }, ' *') : null
        ),
        control,
        param.description ? h('span', { className: 'xt-ops-field-hint' }, param.description) : null
      );
    }

    function OpsHostSelect({ t, hosts, value, disabled, onChange }) {
      const list = asArray(hosts);
      const known = list.some((host) => host && host.id === value);
      const effective = known ? value : opsDefaultHostId(list);
      return h(
        'div',
        { className: 'xt-ops-field' },
        h('span', { className: 'xt-ops-field-label' }, t('ops.hostSelect')),
        h(
          'select',
          {
            className: 'xt-input',
            value: effective,
            disabled: disabled || list.length === 0,
            'aria-label': t('ops.hostSelect'),
            onChange: (event) => onChange(event.target.value),
          },
          list.length === 0
            ? h('option', { value: '' }, t('ops.noHosts'))
            : list.map((host) =>
                h(
                  'option',
                  { key: host.id, value: host.id },
                  `${opsHostLabel(host)} · ${host.online === true ? t('ops.online') : t('ops.offline')}`
                )
              )
        ),
        list.length === 0 ? h('span', { className: 'xt-ops-field-hint' }, t('ops.noHostsHint')) : null
      );
    }

    function OpsHostsPicker({ t, hosts, value, disabled, onChange }) {
      const list = asArray(hosts);
      const onlineHosts = list.filter((host) => host && host.online === true);
      const modeAll = value === 'online';
      const selected = Array.isArray(value) ? value.map((id) => String(id)) : [];
      function toggle(hostId) {
        const base = modeAll ? onlineHosts.map((host) => String(host.id)) : selected.slice();
        const index = base.indexOf(hostId);
        if (index >= 0) base.splice(index, 1);
        else base.push(hostId);
        onChange(base);
      }
      const summary = modeAll
        ? t('ops.allOnlineMode')
        : t('ops.selectedCount').replace('{n}', String(selected.length));
      return h(
        'div',
        { className: 'xt-ops-field' },
        h(
          'div',
          { className: 'xt-ops-field-head' },
          h('span', { className: 'xt-ops-field-label' }, t('ops.hostsSelect')),
          h(
            'div',
            { className: 'xt-toolbar' },
            h('span', { className: 'xt-ops-field-hint' }, summary),
            h(
              'button',
              {
                type: 'button',
                className: 'xt-btn small',
                disabled: disabled || onlineHosts.length === 0,
                onClick: () => onChange('online'),
              },
              t('ops.allOnline')
            ),
            h(
              'button',
              {
                type: 'button',
                className: 'xt-btn small',
                disabled: disabled || (!modeAll && selected.length === 0),
                onClick: () => onChange([]),
              },
              t('ops.clearSelection')
            )
          )
        ),
        list.length === 0
          ? h('div', { className: 'xt-ops-hosts-empty' }, t('ops.noHosts'))
          : h(
              'div',
              { className: 'xt-ops-hosts' },
              list.map((host) => {
                const checked = modeAll ? host.online === true : selected.indexOf(String(host.id)) >= 0;
                return h(
                  'label',
                  { className: 'xt-ops-host-row', key: host.id, title: host.id },
                  h('input', {
                    type: 'checkbox',
                    checked,
                    disabled,
                    onChange: () => toggle(String(host.id)),
                  }),
                  h(
                    'span',
                    { className: 'xt-ops-host-main' },
                    h('span', { className: 'xt-ops-host-name' }, host.hostname || shortId(host.id)),
                    h(
                      'span',
                      { className: 'xt-ops-host-meta' },
                      [host.os_type, host.local_ip].filter(Boolean).join(' · ') || host.id
                    )
                  ),
                  h('span', { className: `xt-dot${host.online === true ? ' on' : ''}` })
                );
              })
            )
      );
    }

    function PlaybookCard({
      t,
      playbook,
      hosts,
      values,
      expanded,
      busy,
      canRun,
      agentBlocked,
      running,
      onToggle,
      onParamChange,
      onRun,
    }) {
      const targetParam = opsTargetParam(playbook.targets);
      const extraParams = playbook.params.filter((param) => param.name !== targetParam);
      const requiresHosts = playbook.targets === 'host' || playbook.targets === 'hosts';
      const noHosts = requiresHosts && asArray(hosts).length === 0;
      const runDisabled = busy || !canRun || running || noHosts;
      return h(
        'div',
        { className: 'xt-ops-playbook' },
        h(
          'div',
          {
            className: 'xt-ops-pb-head',
            role: 'button',
            tabIndex: 0,
            'aria-expanded': expanded,
            onClick: onToggle,
            onKeyDown: (event) => {
              if (event.key === 'Enter' || event.key === ' ') {
                event.preventDefault();
                onToggle();
              }
            },
          },
          h(
            'div',
            { className: 'xt-ops-pb-main' },
            h('div', { className: 'xt-ops-pb-title' }, playbook.name),
            playbook.description ? h('div', { className: 'xt-ops-pb-desc' }, playbook.description) : null,
            playbook.when_to_use
              ? h('div', { className: 'xt-ops-pb-hint' }, `${t('ops.whenToUse')}：${playbook.when_to_use}`)
              : null
          ),
          h(
            'div',
            { className: 'xt-ops-pb-tags' },
            h(Badge, null, opsCategoryLabel(playbook, t)),
            h('span', { className: `xt-badge xt-ops-risk ${playbook.risk}` }, opsRiskLabel(playbook.risk, t))
          ),
          h('span', { className: 'xt-ops-chevron', 'aria-hidden': true }, expanded ? '▾' : '▸')
        ),
        h(
          'div',
          { className: 'xt-ops-pb-meta' },
          h('span', null, `${t('ops.steps')} ${playbook.step_count}`),
          playbook.requires.length > 0 ? h('span', null, `${t('ops.tools')} ${playbook.requires.length}`) : null,
          h('span', null, opsTargetsLabel(playbook.targets, t))
        ),
        expanded
          ? h(
              'div',
              { className: 'xt-ops-form' },
              h('div', { className: 'xt-ops-form-title' }, t('ops.params')),
              playbook.targets === 'host'
                ? h(OpsHostSelect, {
                    t,
                    hosts,
                    value: values ? values.host_id : '',
                    disabled: busy,
                    onChange: (next) => onParamChange('host_id', next),
                  })
                : playbook.targets === 'hosts'
                ? h(OpsHostsPicker, {
                    t,
                    hosts,
                    value: values ? values.targets : '',
                    disabled: busy,
                    onChange: (next) => onParamChange('targets', next),
                  })
                : null,
              extraParams.length > 0
                ? h(
                    'div',
                    { className: 'xt-ops-fields', style: { marginTop: playbook.targets === 'none' ? 0 : '10px' } },
                    extraParams.map((param) =>
                      h(OpsParamField, {
                        key: param.name,
                        t,
                        param,
                        value: values ? values[param.name] : undefined,
                        disabled: busy,
                        onChange: (next) => onParamChange(param.name, next),
                      })
                    )
                  )
                : playbook.targets === 'none'
                ? h('div', { className: 'xt-note' }, t('ops.noParams'))
                : null,
              h(
                'div',
                { className: 'xt-ops-form-actions' },
                h(
                  'div',
                  { className: 'xt-ops-form-note' },
                  playbook.risk === 'dangerous' ? t('ops.dangerNote') : t('ops.runNote')
                ),
                agentBlocked
                  ? h('span', { className: 'xt-note' }, t('ops.agentOffHint'))
                  : h(
                      'button',
                      {
                        type: 'button',
                        className: 'xt-btn primary',
                        disabled: runDisabled,
                        onClick: () => onRun(playbook),
                      },
                      running ? t('ops.running') : busy ? t('ops.starting') : t('ops.run')
                    )
              )
            )
          : null
      );
    }

    function OpsRunDetail({ t, run, busy, onResume, onAbort, onRefresh }) {
      const [openSteps, setOpenSteps] = useState({});
      const live = opsRunIsLive(run.status);
      const tone = opsRunTone(run.status);
      const total = Math.max(0, Number(run.progress.total) || 0);
      const done = Math.max(0, Number(run.progress.done) || 0);
      const percent = total > 0 ? Math.min(100, Math.round((done / total) * 100)) : 0;
      const elapsed =
        run.elapsed_ms > 0
          ? run.elapsed_ms
          : run.started_at > 0
          ? Math.max(0, (run.finished_at > run.started_at ? run.finished_at : Date.now()) - run.started_at)
          : 0;
      const statusLabel = opsRunStatusLabel(run.status, t);
      function toggleStep(key) {
        setOpenSteps((prev) => Object.assign({}, prev, { [key]: !prev[key] }));
      }
      return h(
        'div',
        { className: 'xt-card xt-ops-run' },
        h(
          'div',
          { className: 'xt-ops-run-head' },
          h(
            'div',
            { className: 'xt-ops-run-main' },
            h('div', { className: 'xt-ops-run-title' }, run.title),
            h('div', { className: 'xt-ops-run-sub' }, `${t('ops.runId')} ${run.run_id}`)
          ),
          h(
            'div',
            { className: 'xt-toolbar' },
            h(
              Badge,
              { tone },
              run.status === 'running' ? h('span', { className: 'xt-spinner xt-ops-spinner' }) : null,
              statusLabel
            ),
            h(
              'button',
              { type: 'button', className: 'xt-btn small', onClick: onRefresh, disabled: busy },
              t('ops.refreshStatus')
            ),
            run.status === 'running'
              ? h(
                  'button',
                  { type: 'button', className: 'xt-btn small danger', onClick: onAbort, disabled: busy },
                  busy ? t('ops.aborting') : t('ops.abort')
                )
              : null
          )
        ),
        h(
          'div',
          { className: 'xt-ops-metrics' },
          h(
            'span',
            null,
            `${t('ops.progress')} `,
            h('span', { className: 'xt-ops-metric-value' }, total > 0 ? `${done}/${total}` : t('common.none'))
          ),
          h('span', null, `${t('ops.elapsed')} `, h('span', { className: 'xt-ops-metric-value' }, fmtOpsDuration(elapsed))),
          run.started_at
            ? h(
                'span',
                null,
                `${t('ops.startedAt')} `,
                h('span', { className: 'xt-ops-metric-value' }, fmtTime(run.started_at))
              )
            : null,
          run.finished_at
            ? h(
                'span',
                null,
                `${t('ops.finishedAt')} `,
                h('span', { className: 'xt-ops-metric-value' }, fmtTime(run.finished_at))
              )
            : null
        ),
        h(
          'div',
          { className: 'xt-ops-progress' },
          h(
            'div',
            { className: 'xt-ops-progress-track' },
            h('span', {
              className: `xt-ops-progress-bar${tone ? ` ${tone}` : ''}`,
              style: { width: `${percent}%` },
            })
          ),
          h('span', { className: 'xt-ops-progress-text' }, `${percent}%`)
        ),
        run.targets.length > 0
          ? h(
              'div',
              { className: 'xt-ops-chips' },
              run.targets.map((target) =>
                h(
                  'span',
                  {
                    className: `xt-ops-chip${target.online === true ? '' : ' offline'}`,
                    key: target.host_id || target.hostname,
                    title: target.host_id,
                  },
                  h('span', { className: `xt-dot${target.online === true ? ' on' : ''}` }),
                  h('span', { className: 'xt-ops-chip-name' }, target.hostname),
                  target.os_type ? h('span', { className: 'xt-ops-chip-meta' }, target.os_type) : null
                )
              )
            )
          : h('div', { className: 'xt-note' }, t('ops.noTargets')),
        run.status === 'awaiting_approval'
          ? h(
              'div',
              { className: 'xt-ops-awaiting' },
              h('div', { className: 'xt-ops-awaiting-title' }, t('ops.awaiting')),
              h(
                'div',
                { className: 'xt-ops-awaiting-hint' },
                (run.awaiting && run.awaiting.hint) || t('ops.awaitingHint')
              ),
              run.awaiting && (run.awaiting.op_id || run.awaiting.approval_id || run.awaiting.step_id)
                ? h(
                    'div',
                    { className: 'xt-ops-awaiting-meta' },
                    [
                      run.awaiting.op_id,
                      run.awaiting.approval_id ? `approval ${run.awaiting.approval_id}` : '',
                      run.awaiting.step_id ? `step ${run.awaiting.step_id}` : '',
                    ]
                      .filter(Boolean)
                      .join(' · ')
                  )
                : null,
              h(
                'div',
                { className: 'xt-ops-actions' },
                h(
                  'button',
                  { type: 'button', className: 'xt-btn primary', onClick: onResume, disabled: busy },
                  busy ? t('ops.resuming') : t('ops.resume')
                )
              )
            )
          : null,
        h(
          'div',
          { className: 'xt-section' },
          h('div', { className: 'xt-section-title', style: { marginBottom: '4px' } }, t('ops.stepsTitle')),
          run.steps.length === 0
            ? h('div', { className: 'xt-note' }, t('ops.noSteps'))
            : h(
                'div',
                { className: 'xt-ops-steps' },
                run.steps.map((step, index) => {
                  const key = step.id || `step-${index}`;
                  const open = Boolean(openSteps[key]);
                  const outputHosts = step.hosts.filter((host) => host.output);
                  const statusLabelOfStep = opsStepStatusLabel(step.status, t);
                  return h(
                    'div',
                    { className: 'xt-ops-step', key },
                    h(
                      'span',
                      {
                        className: `xt-ops-step-icon ${step.status}`,
                        title: statusLabelOfStep,
                        'aria-label': statusLabelOfStep,
                      },
                      step.status === 'running'
                        ? h('span', { className: 'xt-spinner xt-ops-spinner' })
                        : opsStepStatusGlyph(step.status)
                    ),
                    h(
                      'div',
                      { className: 'xt-ops-step-main' },
                      h(
                        'div',
                        { className: 'xt-ops-step-top' },
                        h('span', { className: 'xt-ops-step-title' }, step.title || key),
                        step.type ? h(Badge, null, opsStepTypeLabel(step.type, t)) : null,
                        outputHosts.length > 0
                          ? h(
                              'button',
                              {
                                type: 'button',
                                className: 'xt-btn small',
                                onClick: () => toggleStep(key),
                                'aria-expanded': open,
                              },
                              open ? t('ops.hideOutput') : t('ops.output')
                            )
                          : null
                      ),
                      step.summary ? h('div', { className: 'xt-ops-step-summary' }, step.summary) : null,
                      step.error ? h('div', { className: 'xt-ops-step-error' }, step.error) : null,
                      open && outputHosts.length > 0
                        ? h(
                            'div',
                            { className: 'xt-ops-outputs' },
                            outputHosts.map((host) =>
                              h(
                                'div',
                                { key: host.host_id || host.hostname },
                                h(
                                  'div',
                                  { className: 'xt-ops-output-host' },
                                  h('span', null, host.hostname),
                                  host.truncated ? h('span', null, t('ops.truncated')) : null
                                ),
                                h('pre', { className: 'xt-ops-output' }, host.output || t('ops.outputEmpty'))
                              )
                            )
                          )
                        : null
                    )
                  );
                })
              )
        ),
        !live
          ? h(
              'div',
              { className: 'xt-section' },
              h(
                'div',
                { className: 'xt-section-head' },
                h('div', { className: 'xt-section-title' }, t('ops.report')),
                run.report ? h(CopyButton, { text: run.report, label: t('ops.copyReport'), t }) : null
              ),
              run.report
                ? h('pre', { className: 'xt-ops-report' }, run.report)
                : h('div', { className: 'xt-note', style: { marginTop: '4px' } }, t('ops.reportEmpty'))
            )
          : null,
        run.note ? h('div', { className: 'xt-note' }, run.note) : null
      );
    }

    function OpsTab({
      t,
      catalog,
      loading,
      error,
      onRefresh,
      hosts,
      agentStatus,
      selected,
      onToggle,
      valuesFor,
      onParamChange,
      onRun,
      busy,
      run,
      runs,
      onSelectRun,
      onRefreshRuns,
      onRefreshRun,
      onResume,
      onAbort,
    }) {
      const groups = useMemo(() => {
        const bucket = new Map();
        for (const playbook of asArray(catalog)) {
          const key = OPS_CATEGORY_ORDER.indexOf(playbook.category) >= 0 ? playbook.category : 'other';
          if (!bucket.has(key)) bucket.set(key, []);
          bucket.get(key).push(playbook);
        }
        return OPS_CATEGORY_ORDER.concat(['other'])
          .filter((key) => bucket.has(key))
          .map((key) => ({ key, items: bucket.get(key) }));
      }, [catalog]);
      const agentEnabled = Boolean(agentStatus && agentStatus.enabled === true);
      const agentUnavailable = Boolean(agentStatus && agentStatus.unavailable === true);
      const agentBlocked = Boolean(
        (error && error.code === 'AGENT_DISABLED') || (agentStatus && !agentUnavailable && agentStatus.enabled === false)
      );
      const canRun = !agentBlocked;
      const statusText = agentEnabled
        ? t('ops.agentOn')
        : agentUnavailable
        ? t('agent.unavailable')
        : agentStatus
        ? t('ops.agentOff')
        : t('agent.loading');
      const currentRunId = run ? run.run_id : '';
      const history = asArray(runs).slice(0, OPS_HISTORY_LIMIT);
      return h(
        'div',
        { className: 'xt-ops-page' },
        h(
          'div',
          { className: 'xt-card xt-ops-status' },
          h(
            'div',
            { className: 'xt-ops-status-main' },
            h('span', { className: `xt-dot${agentEnabled ? ' on' : ''}` }),
            h(
              'div',
              { className: 'xt-ops-status-text' },
              h('div', { className: 'xt-section-title' }, t('ops.title')),
              h('div', { className: 'xt-section-note' }, statusText)
            )
          ),
          h(
            'div',
            { className: 'xt-toolbar' },
            loading ? h('span', { className: 'xt-spinner' }) : null,
            h(
              'button',
              { type: 'button', className: 'xt-btn small', onClick: onRefresh, disabled: loading },
              t('ops.refresh')
            )
          )
        ),
        error
          ? error.code === 'AGENT_DISABLED'
            ? h(
                'div',
                { className: 'xt-ops-hint' },
                h('div', { className: 'xt-ops-hint-title' }, t('ops.agentOff')),
                h('div', null, t('ops.agentOffHint')),
                error.message ? h('div', { className: 'xt-note' }, error.message) : null
              )
            : h('div', { className: 'xt-error' }, opsErrorMessage(error, t))
          : null,
        h(
          'div',
          { className: 'xt-ops-layout' },
          h(
            'div',
            { className: 'xt-ops-col' },
            loading && asArray(catalog).length === 0
              ? h(
                  'div',
                  { className: 'xt-connecting' },
                  h('span', { className: 'xt-spinner' }),
                  t('ops.loading')
                )
              : null,
            groups.map((group) =>
              h(
                'div',
                { className: 'xt-ops-group', key: group.key },
                h(
                  'div',
                  { className: 'xt-ops-group-head' },
                  h('span', { className: 'xt-ops-group-title' }, t(`ops.category.${group.key}`)),
                  h('span', { className: 'xt-ops-group-count' }, String(group.items.length))
                ),
                group.items.map((playbook) =>
                  h(PlaybookCard, {
                    key: playbook.id,
                    t,
                    playbook,
                    hosts,
                    values: valuesFor ? valuesFor(playbook.id) : {},
                    expanded: selected === playbook.id,
                    busy,
                    canRun,
                    agentBlocked,
                    running: Boolean(
                      run && run.playbook === playbook.id && opsRunIsLive(run.status)
                    ),
                    onToggle: () => onToggle(playbook.id),
                    onParamChange: (name, value) => onParamChange(playbook.id, name, value),
                    onRun,
                  })
                )
              )
            ),
            !loading && asArray(catalog).length === 0 && !error
              ? h(Empty, { title: t('ops.catalogEmpty'), hint: t('ops.catalogEmptyHint') })
              : null
          ),
          h(
            'div',
            { className: 'xt-ops-col' },
            run
              ? h(OpsRunDetail, {
                  key: run.run_id,
                  t,
                  run,
                  busy,
                  onResume,
                  onAbort,
                  onRefresh: onRefreshRun,
                })
              : h(
                  'div',
                  { className: 'xt-card xt-ops-run-empty' },
                  h('div', { className: 'xt-section-title' }, t('ops.current')),
                  h(Empty, { title: t('ops.currentEmpty'), hint: t('ops.currentHint') })
                ),
            h(
              'div',
              { className: 'xt-card xt-ops-history-card' },
              h(
                'div',
                { className: 'xt-section-head', style: { marginBottom: '6px' } },
                h('div', { className: 'xt-section-title' }, t('ops.history')),
                h(
                  'button',
                  { type: 'button', className: 'xt-btn small', onClick: onRefreshRuns, disabled: loading },
                  t('ops.historyRefresh')
                )
              ),
              history.length === 0
                ? h(
                    'div',
                    null,
                    h('div', { className: 'xt-note' }, t('ops.historyEmpty')),
                    h('div', { className: 'xt-note' }, t('ops.historyEmptyHint'))
                  )
                : history.map((item) =>
                    h(
                      'div',
                      {
                        key: item.run_id,
                        role: 'button',
                        tabIndex: 0,
                        'aria-current': item.run_id === currentRunId,
                        className: `xt-ops-history-row${item.run_id === currentRunId ? ' active' : ''}`,
                        title: item.run_id,
                        onClick: () => onSelectRun(item.run_id),
                        onKeyDown: (event) => {
                          if (event.key === 'Enter' || event.key === ' ') {
                            event.preventDefault();
                            onSelectRun(item.run_id);
                          }
                        },
                      },
                      h(
                        'div',
                        { className: 'xt-ops-history-main' },
                        h('div', { className: 'xt-ops-history-title' }, item.title),
                        h(
                          'div',
                          { className: 'xt-ops-history-sub' },
                          `${fmtTime(item.started_at)} · ${opsRunStatusLabel(item.status, t)}`
                        )
                      ),
                      h(Badge, { tone: opsRunTone(item.status) }, opsRunStatusLabel(item.status, t))
                    )
                  )
            )
          )
        ),
        h('div', { className: 'xt-note' }, t('ops.note'))
      );
    }

    function Panel({ ctx, ...props }) {
      const [localeRevision, setLocaleRevision] = useState(0);
      useEffect(() => ctx.locale.subscribe(() => setLocaleRevision((value) => value + 1)), [ctx]);
      const t = useMemo(() => ctx.locale.bind(NS), [ctx, localeRevision]);

      const [stored, setStored] = useState(() => readStoredConnection());
      const [phase, setPhase] = useState(stored ? 'connecting' : 'setup');
      const [connection, setConnection] = useState(stored || null);
      const [server, setServer] = useState(null);
      const [tools, setTools] = useState([]);
      const [workers, setWorkers] = useState([]);
      const [hosts, setHosts] = useState([]);
      const [ncHosts, setNcHosts] = useState([]);
      const [proxyForwards, setProxyForwards] = useState([]);
      const [approvals, setApprovals] = useState([]);
      const [callStats, setCallStats] = useState(null);
      const [callStatsDays, setCallStatsDays] = useState(7);
      const [callStatsLoading, setCallStatsLoading] = useState(false);
      const [callStatsError, setCallStatsError] = useState(null);
      const [tab, setTab] = useState('sessions');
      const [search, setSearch] = useState('');
      const [onlineOnly, setOnlineOnly] = useState(false);
      const [entryFilter, setEntryFilter] = useState('all');
      const [selectedId, setSelectedId] = useState(null);
      const [tasklog, setTasklog] = useState([]);
      const [tasklogLoading, setTasklogLoading] = useState(false);
      const [tasklogError, setTasklogError] = useState(null);
      const [command, setCommand] = useState('');
      const [commandBusy, setCommandBusy] = useState(false);
      const [commandNotice, setCommandNotice] = useState(null);
      const [commandMode, setCommandMode] = useState('shell');
      const [commandHelp, setCommandHelp] = useState(null);
      const [commandHelpLoading, setCommandHelpLoading] = useState(false);
      const [commandHelpError, setCommandHelpError] = useState(null);
      const [autoError, setAutoError] = useState(null);
      const [refreshing, setRefreshing] = useState(false);
      const [warnings, setWarnings] = useState([]);
      const [lastLoadedAt, setLastLoadedAt] = useState(0);
      const [settingsOpen, setSettingsOpen] = useState(false);
      const [agentStatus, setAgentStatus] = useState(null);
      const [agentBusy, setAgentBusy] = useState(false);
      const [agentError, setAgentError] = useState(null);
      const [opsCatalog, setOpsCatalog] = useState([]);
      const [opsError, setOpsError] = useState(null);
      const [opsSelected, setOpsSelected] = useState(null);
      const [opsParams, setOpsParams] = useState({});
      const [opsRun, setOpsRun] = useState(null);
      const [opsRuns, setOpsRuns] = useState([]);
      const [opsLoading, setOpsLoading] = useState(false);
      const [opsBusy, setOpsBusy] = useState(false);

      const clientRef = useRef(null);
      const toolsRef = useRef([]);
      const generationRef = useRef(0);
      const phaseRef = useRef(stored ? 'connecting' : 'setup');
      const busyRef = useRef(false);
      const tasklogSeqRef = useRef(0);
      const selectedIdRef = useRef(null);
      const callStatsDaysRef = useRef(7);
      const callStatsSeqRef = useRef(0);
      const initializedRef = useRef(false);
      const opsCatalogSeqRef = useRef(0);
      const opsRunsSeqRef = useRef(0);
      const opsRunSeqRef = useRef(0);
      const opsRunRef = useRef(null);

      useEffect(() => {
        callStatsDaysRef.current = callStatsDays;
      }, [callStatsDays]);

      useEffect(() => {
        selectedIdRef.current = selectedId;
      }, [selectedId]);

      useEffect(() => {
        phaseRef.current = phase;
      }, [phase]);

      const toolNames = useMemo(() => new Set(tools.map((tool) => tool.name)), [tools]);
      const hasTasklog = toolNames.has('host.tasklog');
      const hasCommand = toolNames.has('host.cmd');
      const hasHostCommand = toolNames.has('host.command');
      const hasWorkerTool = toolNames.has('platform.worker.list');
      const hasNcTool = toolNames.has('nc.host.list');
      const hasProxyTool = toolNames.has('proxy.forward.list');
      const hasStatsTool = toolNames.has('mcp.stats');

      const selectedHost = useMemo(() => hosts.find((host) => host.id === selectedId) || null, [hosts, selectedId]);
      const pendingCount = useMemo(() => approvals.filter((item) => item.status === 'pending').length, [approvals]);
      const onlineHosts = useMemo(() => hosts.filter((host) => host.online === true).length, [hosts]);
      const onlineWorkers = useMemo(() => workers.filter((worker) => worker.online === true).length, [workers]);

      async function refreshData(client, toolList, generation) {
        if (busyRef.current) return;
        busyRef.current = true;
        setRefreshing(true);
        const alive = () => generationRef.current === generation && clientRef.current === client;
        const notes = [];
        let workersData = [];
        let hostsData = [];
        let approvalData = [];

        try {
          let currentTools = asArray(toolList);
          try {
            const latestTools = await client.listTools();
            if (!alive()) return;
            if (Array.isArray(latestTools)) {
              currentTools = latestTools;
              toolsRef.current = latestTools;
              setTools(latestTools);
            }
          } catch (err) {
            /* keep the last known tool list when a refresh fails */
          }
          const names = new Set(currentTools.map((tool) => tool.name));

          if (names.has('platform.worker.list')) {
            try {
              const payload = await client.callTool('platform.worker.list', {});
              if (!alive()) return;
              workersData = asArray(dataOf(payload));
            } catch (err) {
              if (!alive()) return;
              notes.push(`${t('nodes.loadFailed')}: ${errorText(err, t)}`);
            }
          }
          if (!alive()) return;
          setWorkers(workersData);

          if (names.has('host.list')) {
            const targets = workersData.filter((worker) => isListenerKind(worker.kind));
            const calls = targets.length > 0 ? targets : [null];
            const results = await Promise.all(
              calls.map(async (node) => {
                const collected = [];
                let total = 0;
                try {
                  for (let page = 1; page <= HOST_MAX_PAGES; page += 1) {
                    const args = { page, page_size: HOST_PAGE_SIZE };
                    if (node) args.worker = node.name;
                    const payload = await client.callTool('host.list', args);
                    const rows = asArray(dataOf(payload));
                    total = Number(payload && payload.total) || total;
                    collected.push(
                      ...rows.map((host) => ({
                        ...host,
                        worker: host.worker || (node && node.name) || '',
                      }))
                    );
                    if (rows.length === 0 || !total || collected.length >= total) break;
                  }
                  if (total && collected.length < total) {
                    notes.push(
                      t('sessions.truncated')
                        .replace('{loaded}', String(collected.length))
                        .replace('{total}', String(total))
                    );
                  }
                  return collected;
                } catch (err) {
                  notes.push(`${node ? node.name : t('sessions.unknown')}: ${errorText(err, t)}`);
                  return collected;
                }
              })
            );
            if (!alive()) return;
            hostsData = results.flat();
            // 直连主机排在前面，内网主机按深度排在后面，同组内按最近心跳倒排。
            hostsData.sort((a, b) => {
              const entryDiff = (hostEntry(a) === 'direct' ? 0 : 1) - (hostEntry(b) === 'direct' ? 0 : 1);
              if (entryDiff !== 0) return entryDiff;
              const depthDiff = hostDepth(a) - hostDepth(b);
              if (depthDiff !== 0) return depthDiff;
              return Number(b.alive_time || 0) - Number(a.alive_time || 0);
            });
          }
          if (!alive()) return;
          setHosts(hostsData);

          let ncData = [];
          if (names.has('nc.host.list')) {
            const targets = workersData.filter((worker) => worker.kind === 'nc');
            const calls = targets.length > 0 ? targets : [null];
            const results = await Promise.all(
              calls.map(async (node) => {
                try {
                  const payload = await client.callTool(
                    'nc.host.list',
                    node ? { nc_node: node.name, limit: 100 } : { limit: 100 }
                  );
                  return asArray(dataOf(payload)).map((host) => ({
                    ...host,
                    __node: (node && node.name) || host.worker || '',
                  }));
                } catch (err) {
                  notes.push(`${t('nc.loadFailed')}: ${errorText(err, t)}`);
                  return [];
                }
              })
            );
            ncData = results.flat();
            ncData.sort((a, b) => {
              if (Boolean(a.alive) !== Boolean(b.alive)) return a.alive ? -1 : 1;
              return Number(b.connected_at || 0) - Number(a.connected_at || 0);
            });
          }
          if (!alive()) return;
          setNcHosts(ncData);

          let proxyData = [];
          if (names.has('proxy.forward.list')) {
            const targets = workersData.filter((worker) => worker.kind === 'proxy');
            const calls = targets.length > 0 ? targets : [null];
            const results = await Promise.all(
              calls.map(async (node) => {
                try {
                  const payload = await client.callTool(
                    'proxy.forward.list',
                    node ? { proxy_node: node.name, limit: 100 } : { limit: 100 }
                  );
                  return asArray(dataOf(payload)).map((forward) => ({
                    ...forward,
                    __node: (node && node.name) || forward.worker || '',
                  }));
                } catch (err) {
                  notes.push(`${t('proxy.loadFailed')}: ${errorText(err, t)}`);
                  return [];
                }
              })
            );
            proxyData = results.flat();
            proxyData.sort((a, b) => Number(b.created_at || 0) - Number(a.created_at || 0));
          }
          if (!alive()) return;
          setProxyForwards(proxyData);

          if (names.has('mcp.approval.list')) {
            try {
              const payload = await client.callTool('mcp.approval.list', {});
              if (!alive()) return;
              approvalData = asArray(dataOf(payload));
              approvalData.sort((a, b) => Number(b.requested_at || 0) - Number(a.requested_at || 0));
            } catch (err) {
              if (!alive()) return;
              notes.push(`${t('approvals.loadFailed')}: ${errorText(err, t)}`);
            }
          }
          if (!alive()) return;
          setApprovals(approvalData);
          setWarnings(notes);
          setLastLoadedAt(Date.now());
          if (names.has('mcp.stats')) void loadCallStats(callStatsDaysRef.current);
        } finally {
          if (alive()) {
            busyRef.current = false;
            setRefreshing(false);
          } else {
            busyRef.current = false;
          }
        }
      }

      async function connect(rawEndpoint, rawKey, persist) {
        const endpoint = normalizeEndpoint(rawEndpoint);
        const key = String(rawKey || '').trim();
        if (!endpoint) return { ok: false, error: new McpError('endpoint', 'invalid endpoint') };
        if (!key) return { ok: false, error: new McpError('key', 'empty key') };

        const previousPhase = phaseRef.current;
        const previousClient = clientRef.current;
        const previousConnection = connection;
        const generation = generationRef.current + 1;
        generationRef.current = generation;
        setAutoError(null);
        if (previousPhase !== 'ready') setPhase('connecting');

        const client = new McpClient(endpoint, key);
        try {
          const init = await client.initialize();
          const list = await client.listTools();
          if (generationRef.current !== generation) return { ok: false, error: new McpError('stale', 'superseded') };
          clientRef.current = client;
          toolsRef.current = list;
          setTools(list);
          setServer(init && init.serverInfo ? init.serverInfo : null);
          setConnection({ endpoint, key });
          setStored({ endpoint, key });
          if (persist) writeStoredConnection({ endpoint, key });
          setPhase('ready');
          setTab('sessions');
          setSettingsOpen(false);
          setCommandNotice(null);
          setCommandHelp(null);
          setCommandHelpError(null);
          opsCatalogSeqRef.current += 1;
          opsRunsSeqRef.current += 1;
          opsRunSeqRef.current += 1;
          setOpsCatalog([]);
          setOpsError(null);
          setOpsSelected(null);
          setOpsParams({});
          setOpsRun(null);
          setOpsRuns([]);
          setOpsLoading(false);
          setOpsBusy(false);
          busyRef.current = false;
          try {
            await refreshData(client, list, generation);
          } catch (err) {
            if (generationRef.current === generation) {
              setWarnings([`${t('sessions.loadFailed')}: ${errorText(err, t)}`]);
            }
          }
          return { ok: true };
        } catch (err) {
          if (generationRef.current !== generation) return { ok: false, error: err };
          clientRef.current = previousClient;
          setConnection(previousConnection);
          if (previousPhase === 'ready') {
            setPhase('ready');
          } else {
            setPhase('setup');
            setAutoError(err);
          }
          return { ok: false, error: err };
        }
      }

      async function loadTasklog(hostId) {
        const client = clientRef.current;
        if (!client || !hostId || !toolsRef.current.some((tool) => tool.name === 'host.tasklog')) {
          setTasklog([]);
          setTasklogLoading(false);
          return;
        }
        const sequence = ++tasklogSeqRef.current;
        setTasklogLoading(true);
        setTasklogError(null);
        try {
          const payload = await client.callTool('host.tasklog', { host_id: hostId, limit: 50 });
          if (sequence !== tasklogSeqRef.current) return;
          const entries = asArray(dataOf(payload));
          entries.sort((a, b) => Number(b.task_time || 0) - Number(a.task_time || 0));
          setTasklog(entries);
        } catch (err) {
          if (sequence !== tasklogSeqRef.current) return;
          setTasklogError(err);
        } finally {
          if (sequence === tasklogSeqRef.current) setTasklogLoading(false);
        }
      }

      async function loadCallStats(days) {
        const client = clientRef.current;
        const wanted = Number(days) || 7;
        if (!client || !toolsRef.current.some((tool) => tool.name === 'mcp.stats')) {
          setCallStats(null);
          setCallStatsLoading(false);
          setCallStatsError(null);
          return;
        }
        const sequence = ++callStatsSeqRef.current;
        setCallStatsLoading(true);
        setCallStatsError(null);
        try {
          const payload = await client.callTool('mcp.stats', { days: wanted });
          if (sequence !== callStatsSeqRef.current) return;
          setCallStats(normalizeCallStats(dataOf(payload)));
        } catch (err) {
          if (sequence !== callStatsSeqRef.current) return;
          setCallStatsError(err);
        } finally {
          if (sequence === callStatsSeqRef.current) setCallStatsLoading(false);
        }
      }

      // ---- 作战编排（ops）：只走 Host 半的同源路由，不直接调 master MCP ----
      function opsValuesFor(playbookId) {
        const playbook = opsCatalog.find((item) => item.id === playbookId);
        if (!playbook) return {};
        const stored = opsParams[playbookId] && typeof opsParams[playbookId] === 'object' ? opsParams[playbookId] : {};
        return opsFormValues(playbook, stored, hosts);
      }

      function updateOpsParam(playbookId, name, value) {
        setOpsParams((prev) => {
          const current = prev && typeof prev === 'object' ? prev : {};
          const entry = current[playbookId] && typeof current[playbookId] === 'object' ? current[playbookId] : {};
          const next = Object.assign({}, current);
          next[playbookId] = Object.assign({}, entry, { [name]: value });
          return next;
        });
        setOpsError((prev) => (prev && prev.code === 'VALIDATION' ? null : prev));
      }

      async function loadOpsCatalog() {
        const sequence = ++opsCatalogSeqRef.current;
        setOpsLoading(true);
        try {
          const body = await opsFetch('/playbooks');
          if (sequence !== opsCatalogSeqRef.current) return;
          setOpsCatalog(asArray(body.playbooks).map((item) => normalizeOpsPlaybook(item)).filter(Boolean));
          setOpsError(null);
        } catch (err) {
          if (sequence !== opsCatalogSeqRef.current) return;
          setOpsError(toOpsErrorInfo(err));
        } finally {
          if (sequence === opsCatalogSeqRef.current) setOpsLoading(false);
        }
      }

      async function loadOpsRuns() {
        const sequence = ++opsRunsSeqRef.current;
        try {
          const body = await opsFetch('/runs');
          if (sequence !== opsRunsSeqRef.current) return;
          setOpsRuns(normalizeOpsRunList(body.runs));
        } catch (err) {
          /* 历史列表失败不覆盖主错误：刷新按钮可重试。 */
        }
      }

      async function loadOpsRun(runId, silent) {
        const id = String(runId || '');
        if (!id) return null;
        const sequence = ++opsRunSeqRef.current;
        if (!silent) setOpsBusy(true);
        try {
          const body = await opsFetch(`/runs/${encodeURIComponent(id)}`);
          if (sequence !== opsRunSeqRef.current) return null;
          const next = normalizeOpsRun(body.run);
          if (!next) {
            if (!silent) setOpsError({ code: 'BAD_RESPONSE', message: t('ops.error.badResponse') });
            return null;
          }
          setOpsRun(next);
          if (!opsRunIsLive(next.status)) void loadOpsRuns();
          return next;
        } catch (err) {
          if (sequence !== opsRunSeqRef.current) return null;
          const info = toOpsErrorInfo(err);
          if (info.code === 'NOT_FOUND' || !silent) {
            setOpsError(info);
            if (info.code === 'NOT_FOUND') setOpsRun(null);
          }
          return null;
        } finally {
          if (!silent) setOpsBusy(false);
        }
      }

      async function startOpsRun(playbook) {
        if (!playbook || opsBusy) return;
        const values = opsValuesFor(playbook.id);
        const built = buildOpsRunParams(playbook, values, t);
        if (!built.ok) {
          setOpsError({ code: 'VALIDATION', message: built.message });
          return;
        }
        setOpsBusy(true);
        setOpsError(null);
        try {
          const body = await opsFetch('/runs', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ playbook: playbook.id, params: built.params }),
          });
          const next = normalizeOpsRun(body.run);
          if (!next) {
            setOpsError({ code: 'BAD_RESPONSE', message: t('ops.error.badResponse') });
            return;
          }
          opsRunSeqRef.current += 1;
          setOpsRun(next);
          void loadOpsRuns();
        } catch (err) {
          setOpsError(toOpsErrorInfo(err));
        } finally {
          setOpsBusy(false);
        }
      }

      async function postOpsRunAction(action) {
        const current = opsRunRef.current;
        if (!current || !current.run_id || opsBusy) return;
        setOpsBusy(true);
        try {
          const body = await opsFetch(`/runs/${encodeURIComponent(current.run_id)}/${action}`, { method: 'POST' });
          const next = normalizeOpsRun(body.run);
          if (!next) {
            setOpsError({ code: 'BAD_RESPONSE', message: t('ops.error.badResponse') });
            return;
          }
          opsRunSeqRef.current += 1;
          setOpsRun(next);
          setOpsError(null);
          void loadOpsRuns();
        } catch (err) {
          setOpsError(toOpsErrorInfo(err));
        } finally {
          setOpsBusy(false);
        }
      }

      async function selectOpsRun(runId) {
        if (!runId) return;
        await loadOpsRun(runId, false);
      }

      function refreshOpsRun() {
        const current = opsRunRef.current;
        if (current && current.run_id) void loadOpsRun(current.run_id, true);
      }

      function refreshOps() {
        void loadAgentStatus();
        void loadOpsCatalog();
        void loadOpsRuns();
        const current = opsRunRef.current;
        if (current && current.run_id) void loadOpsRun(current.run_id, true);
      }

      async function sendCommand() {
        const client = clientRef.current;
        const text = command.trim();
        if (!client || !selectedId || !text || commandBusy) return;
        setCommandBusy(true);
        setCommandNotice(null);
        try {
          if (commandMode === 'host') {
            // host.command：整行后门指令（shell / execute / help / 监听器扩展指令）。
            const payload = await client.callTool('host.command', { host_id: selectedId, command: text });
            const body = payload && typeof payload === 'object' ? payload : {};
            const taskId = typeof body.task_id === 'string' ? body.task_id.trim() : '';
            const output = typeof body.output === 'string' ? body.output : '';
            setCommand('');
            setCommandNotice({
              ok: true,
              text: taskId ? body.message || t('detail.commandSent') : output ? t('detail.commandLocal') : body.message || t('detail.commandSent'),
              taskId,
              taskType: typeof body.task_type === 'string' ? body.task_type : '',
              output: taskId ? '' : output,
            });
          } else {
            const payload = await client.callTool('host.cmd', { host_id: selectedId, command: text });
            const taskId = payload && typeof payload.task_id === 'string' ? payload.task_id.trim() : '';
            setCommand('');
            setCommandNotice({
              ok: true,
              text: (payload && payload.message) || t('detail.commandSent'),
              taskId,
            });
          }
          const hostId = selectedId;
          window.setTimeout(() => {
            if (clientRef.current === client && selectedIdRef.current === hostId) void loadTasklog(hostId);
          }, 1500);
          window.setTimeout(() => {
            if (clientRef.current === client && selectedIdRef.current === hostId) void loadTasklog(hostId);
          }, 6000);
        } catch (err) {
          setCommandNotice({ ok: false, error: err });
        } finally {
          setCommandBusy(false);
        }
      }

      // loadCommandHelp 从监听器节点取回 host.command.help 的指令列表（只读、不产生任务）。
      async function loadCommandHelp() {
        const client = clientRef.current;
        if (!client || !selectedId || commandHelpLoading) return;
        setCommandHelpLoading(true);
        setCommandHelpError(null);
        try {
          const payload = await client.callTool('host.command.help', { host_id: selectedId });
          const body = payload && typeof payload === 'object' ? payload : {};
          const output = typeof body.output === 'string' ? body.output : '';
          setCommandHelp(output || pretty(dataOf(payload) || ''));
        } catch (err) {
          setCommandHelp(null);
          setCommandHelpError(err);
        } finally {
          setCommandHelpLoading(false);
        }
      }

      async function loadAgentStatus() {
        try {
          const response = await fetch(`${AGENT_ROUTE}/status`, { headers: { Accept: 'application/json' } });
          const body = await response.json().catch(() => null);
          if (!response.ok || !body) throw new Error(`HTTP ${response.status}`);
          if (!body.ok) throw new Error(body.error || 'agent status failed');
          setAgentStatus(body);
          setAgentError(null);
        } catch (err) {
          setAgentStatus({ unavailable: true });
          setAgentError(null);
        }
      }

      async function toggleAgent(next) {
        if (!connection) {
          setAgentError(t('agent.noConnection'));
          return;
        }
        if (agentBusy) return;
        setAgentBusy(true);
        setAgentError(null);
        try {
          const url = next ? `${AGENT_ROUTE}/enable` : `${AGENT_ROUTE}/disable`;
          const init = next
            ? {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ endpoint: connection.endpoint, key: connection.key }),
              }
            : { method: 'POST' };
          const response = await fetch(url, init);
          const body = await response.json().catch(() => null);
          if (!response.ok || !body) throw new Error(`HTTP ${response.status}`);
          if (!body.ok) throw new Error(body.error || 'agent switch failed');
          if (next) {
            setAgentStatus({
              ok: true,
              enabled: true,
              endpoint: body.endpoint || connection.endpoint,
              key_mask: body.key_mask || maskKey(connection.key),
              updated_at: body.updated_at || Date.now(),
              tool: body.tool || AGENT_SERVER_NAME,
            });
          } else {
            setAgentStatus({ ok: true, enabled: false, endpoint: '', key_mask: '', updated_at: 0, tool: AGENT_SERVER_NAME });
          }
        } catch (err) {
          setAgentError(err && err.message ? err.message : String(err));
        } finally {
          setAgentBusy(false);
        }
      }

      async function disableAgentSilently() {
        try {
          await fetch(`${AGENT_ROUTE}/disable`, { method: 'POST' });
        } catch (err) {
          /* the Host bridge may not be mounted; the panel connection still clears */
        }
        setAgentStatus(null);
        setAgentError(null);
      }

      function disconnect() {
        void disableAgentSilently();
        generationRef.current += 1;
        clientRef.current = null;
        toolsRef.current = [];
        clearStoredConnection();
        setConnection(null);
        setStored(null);
        setPhase('setup');
        setServer(null);
        setTools([]);
        setWorkers([]);
        setHosts([]);
        setNcHosts([]);
        setProxyForwards([]);
        setApprovals([]);
        setCallStats(null);
        setCallStatsError(null);
        setSelectedId(null);
        setTasklog([]);
        setTasklogError(null);
        setCommandNotice(null);
        setCommandHelp(null);
        setCommandHelpError(null);
        setCommandMode('shell');
        setEntryFilter('all');
        setWarnings([]);
        setSettingsOpen(false);
        setAutoError(null);
        opsCatalogSeqRef.current += 1;
        opsRunsSeqRef.current += 1;
        opsRunSeqRef.current += 1;
        setOpsCatalog([]);
        setOpsError(null);
        setOpsSelected(null);
        setOpsParams({});
        setOpsRun(null);
        setOpsRuns([]);
        setOpsLoading(false);
        setOpsBusy(false);
      }

      useEffect(() => {
        if (initializedRef.current) return;
        initializedRef.current = true;
        const value = readStoredConnection();
        if (!value) {
          setPhase('setup');
          return;
        }
        setConnection(value);
        void connect(value.endpoint, value.key, false);
        // The initial connection is intentionally attempted once per mount.
        // eslint-disable-next-line react-hooks/exhaustive-deps
      }, []);

      useEffect(() => {
        if (phase !== 'ready') return undefined;
        void loadAgentStatus();
        return undefined;
        // eslint-disable-next-line react-hooks/exhaustive-deps
      }, [phase]);

      useEffect(() => {
        if (phase !== 'ready') return undefined;
        void loadCallStats(callStatsDays);
        return undefined;
        // eslint-disable-next-line react-hooks/exhaustive-deps
      }, [phase, callStatsDays]);

      useEffect(() => {
        if (phase !== 'ready') return undefined;
        const timer = window.setInterval(() => {
          if (document.visibilityState === 'hidden') return;
          const client = clientRef.current;
          if (client) void refreshData(client, toolsRef.current, generationRef.current);
        }, REFRESH_MS);
        return () => window.clearInterval(timer);
        // eslint-disable-next-line react-hooks/exhaustive-deps
      }, [phase]);

      useEffect(() => {
        if (phase !== 'ready') return undefined;
        if (!selectedId) {
          setTasklog([]);
          return undefined;
        }
        void loadTasklog(selectedId);
        const timer = window.setInterval(() => {
          if (document.visibilityState === 'hidden') return;
          const client = clientRef.current;
          if (client && selectedId) void loadTasklog(selectedId);
        }, TASKLOG_MS);
        return () => window.clearInterval(timer);
        // eslint-disable-next-line react-hooks/exhaustive-deps
      }, [phase, selectedId]);

      useEffect(() => {
        if (phase !== 'ready') return;
        if (hosts.length === 0) {
          if (selectedId) setSelectedId(null);
          return;
        }
        if (!selectedId || !hosts.some((host) => host.id === selectedId)) {
          setSelectedId(hosts[0].id);
        }
      }, [hosts, phase, selectedId]);

      useEffect(() => {
        opsRunRef.current = opsRun;
      }, [opsRun]);

      // 切到「作战编排」页签时拉剧本目录与历史；切走时下面的轮询 effect 会清掉 interval。
      useEffect(() => {
        if (phase !== 'ready' || tab !== 'ops') return undefined;
        void loadOpsCatalog();
        void loadOpsRuns();
        const current = opsRunRef.current;
        if (current && current.run_id) void loadOpsRun(current.run_id, true);
        return undefined;
        // eslint-disable-next-line react-hooks/exhaustive-deps
      }, [phase, tab]);

      // 当前 run 处于 running / awaiting_approval 时每 2 秒拉一次；进入终态或切走页签即停。
      useEffect(() => {
        if (phase !== 'ready' || tab !== 'ops') return undefined;
        const current = opsRun;
        if (!current || !current.run_id || !opsRunIsLive(current.status)) return undefined;
        const runId = current.run_id;
        const timer = window.setInterval(() => {
          if (document.visibilityState === 'hidden') return;
          void loadOpsRun(runId, true);
        }, OPS_POLL_MS);
        return () => window.clearInterval(timer);
        // eslint-disable-next-line react-hooks/exhaustive-deps
      }, [phase, tab, opsRun && opsRun.run_id, opsRun && opsRun.status]);

      async function manualRefresh() {
        const client = clientRef.current;
        if (!client) return;
        await refreshData(client, toolsRef.current, generationRef.current);
        if (selectedId) await loadTasklog(selectedId);
      }

      const tabs = [
        { id: 'sessions', label: t('tabs.sessions'), count: hosts.length },
        { id: 'ops', label: t('tabs.ops'), count: opsCatalog.length },
        { id: 'nodes', label: t('tabs.nodes'), count: workers.length },
        { id: 'nc', label: t('tabs.nc'), count: ncHosts.length },
        { id: 'proxy', label: t('tabs.proxy'), count: proxyForwards.length },
        { id: 'stats', label: t('tabs.stats'), count: callStats ? callStats.today.total : 0 },
        { id: 'approvals', label: t('tabs.approvals'), count: pendingCount, tone: pendingCount ? 'warn' : null },
        { id: 'tools', label: t('tabs.tools'), count: tools.length },
      ];

      const header = h(
        'header',
        { className: 'xt-header' },
        h(
          'div',
          { className: 'xt-brand' },
          h('span', { className: 'xt-brand-mark' }, h(BrandIcon, { size: 38 })),
          h(
            'div',
            null,
            h('div', { className: 'xt-title' }, t('title')),
            h(
              'div',
              { className: 'xt-subtitle' },
              t('subtitle'),
              lastLoadedAt ? ` · ${t('stats.updated')} ${fmtTime(lastLoadedAt / 1000)}` : ''
            )
          )
        ),
        h(
          'div',
          { className: 'xt-header-right' },
          phase === 'ready'
            ? h(
                'span',
                { className: 'xt-conn', title: connection ? connection.endpoint : '' },
                h('span', { className: 'xt-dot on' }),
                t('connected'),
                server && server.version ? ` · v${server.version}` : ''
              )
            : null,
          phase === 'ready' && connection
            ? h('span', { className: 'xt-endpoint', title: connection.endpoint }, connection.endpoint)
            : null,
          phase === 'ready'
            ? h(
                'button',
                { type: 'button', className: 'xt-btn', onClick: manualRefresh, disabled: refreshing },
                refreshing ? h('span', { className: 'xt-spinner' }) : null,
                t('refresh')
              )
            : null,
          phase === 'ready'
            ? h(
                'button',
                {
                  type: 'button',
                  className: 'xt-btn',
                  onClick: () => setSettingsOpen((value) => !value),
                  'aria-expanded': settingsOpen,
                },
                t('settings')
              )
            : null
        )
      );

      let content;
      if (phase === 'connecting') {
        content = h(
          'div',
          { className: 'xt-connecting' },
          h('span', { className: 'xt-spinner' }),
          t('setup.connecting')
        );
      } else if (phase === 'setup') {
        content = h(SetupView, {
          t,
          initialEndpoint: (connection && connection.endpoint) || (stored && stored.endpoint) || DEFAULT_ENDPOINT,
          initialKey: (connection && connection.key) || (stored && stored.key) || '',
          initialError: autoError,
          onConnect: connect,
        });
      } else {
        content = h(
          'div',
          { style: { display: 'flex', flexDirection: 'column', gap: '14px' } },
          settingsOpen
            ? h(SettingsCard, {
                t,
                connection,
                onSave: async (endpoint, key) => connect(endpoint, key, true),
                onClose: () => setSettingsOpen(false),
                onDisconnect: disconnect,
              })
            : null,
          h(
            'div',
            { className: 'xt-summary' },
            h(SummaryCard, {
              label: t('stats.workers'),
              value: `${onlineWorkers}/${workers.length}`,
              sub: t('stats.online'),
              tone: onlineWorkers === workers.length && workers.length > 0 ? 'success' : null,
            }),
            h(SummaryCard, {
              label: t('stats.sessions'),
              value: `${onlineHosts}/${hosts.length}`,
              sub: t('stats.online'),
              tone: onlineHosts > 0 ? 'success' : null,
            }),
            h(SummaryCard, {
              label: t('stats.pending'),
              value: String(pendingCount),
              sub: t('approvals.pending'),
              tone: pendingCount > 0 ? 'warn' : null,
            }),
            h(SummaryCard, { label: t('stats.tools'), value: String(tools.length), sub: t('tabs.tools') })
          ),
          warnings.length > 0 ? h('div', { className: 'xt-warn' }, warnings.join('\n')) : null,
          h(
            'div',
            { className: 'xt-tabs', role: 'tablist' },
            tabs.map((item) =>
              h(
                'button',
                {
                  key: item.id,
                  type: 'button',
                  role: 'tab',
                  'aria-selected': tab === item.id,
                  className: `xt-tab${tab === item.id ? ' active' : ''}`,
                  onClick: () => setTab(item.id),
                },
                item.label,
                h('span', { className: `xt-tab-count${item.tone === 'warn' ? ' warn' : ''}` }, String(item.count))
              )
            )
          ),
          tab === 'sessions'
            ? h(SessionsTab, {
                t,
                hosts,
                selectedId,
                onSelect: (id) => {
                  setSelectedId(id);
                  setCommandNotice(null);
                  setCommandHelp(null);
                  setCommandHelpError(null);
                },
                search,
                onSearch: setSearch,
                onlineOnly,
                onOnlineOnly: setOnlineOnly,
                entryFilter,
                onEntryFilter: setEntryFilter,
                selectedHost,
                tasklog,
                tasklogLoading,
                tasklogError,
                onRefreshLog: () => selectedId && loadTasklog(selectedId),
                command,
                onCommandChange: setCommand,
                onSend: sendCommand,
                commandBusy,
                commandNotice,
                commandMode,
                onCommandMode: (mode) => {
                  setCommandMode(mode);
                  setCommandNotice(null);
                  setCommandHelpError(null);
                },
                onCommandHelp: loadCommandHelp,
                commandHelp,
                commandHelpLoading,
                commandHelpError,
                hasTasklog,
                hasCommand,
                hasHostCommand,
              })
            : tab === 'ops'
            ? h(OpsTab, {
                t,
                catalog: opsCatalog,
                loading: opsLoading,
                error: opsError,
                onRefresh: refreshOps,
                hosts,
                agentStatus,
                selected: opsSelected,
                onToggle: (id) => setOpsSelected((prev) => (prev === id ? null : id)),
                valuesFor: opsValuesFor,
                onParamChange: updateOpsParam,
                onRun: startOpsRun,
                busy: opsBusy,
                run: opsRun,
                runs: opsRuns,
                onSelectRun: selectOpsRun,
                onRefreshRuns: loadOpsRuns,
                onRefreshRun: refreshOpsRun,
                onResume: () => {
                  void postOpsRunAction('resume');
                },
                onAbort: () => {
                  void postOpsRunAction('abort');
                },
              })
            : tab === 'nodes'
            ? h(NodesTab, { t, workers, hasWorkerTool })
            : tab === 'nc'
            ? h(NcTab, { t, hosts: ncHosts, hasTool: hasNcTool })
            : tab === 'proxy'
            ? h(ProxyTab, { t, forwards: proxyForwards, hasTool: hasProxyTool })
            : tab === 'stats'
            ? h(CallStatsTab, {
                t,
                stats: callStats,
                loading: callStatsLoading,
                error: callStatsError,
                days: callStatsDays,
                onDaysChange: setCallStatsDays,
                hasTool: hasStatsTool,
                onRefresh: () => loadCallStats(callStatsDays),
              })
            : tab === 'approvals'
            ? h(ApprovalsTab, { t, approvals, onRefresh: manualRefresh, refreshing })
            : h(ToolsTab, {
                t,
                tools,
                connection,
                agentStatus,
                agentBusy,
                agentError,
                onToggleAgent: toggleAgent,
                onRefreshAgent: loadAgentStatus,
              })
        );
      }

      return h(
        'div',
        { className: 'xt-root' },
        h('style', null, CSS),
        h('div', { className: 'xt-shell' }, header, content)
      );
    }

    return {
      inject: ['slots', 'locale'],
      apply(ctx) {
        ctx.effect(() => ctx.locale.register(NS, 'en', MESSAGES.en), 'xuantong: English dictionary');
        ctx.effect(() => ctx.locale.register(NS, 'zh', MESSAGES.zh), 'xuantong: Chinese dictionary');
        const t = ctx.locale.bind(NS);

        const PanelHost = (props) => h(Panel, Object.assign({}, props, { ctx }));

        ctx.slots.inject('main', () =>
          ctx.slots.register(
            {
              name: 'main',
              key: 'xuantong',
            },
            PanelHost
          )
        );

        ctx.slots.inject('sidebar.panellist', () =>
          ctx.slots.register(
            {
              name: 'sidebar.panellist',
              id: 'xuantong',
              order: 20,
              label: () => t('title'),
            },
            SidebarEntry
          )
        );
      },
    };
  },
});
