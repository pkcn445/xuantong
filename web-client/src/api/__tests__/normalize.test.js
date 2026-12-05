import { it, expect } from 'vitest'
import assert from 'node:assert/strict'
import {
  tsToStr,
  parseSizeText,
  parseDetail,
  splitAddr,
  workerView,
  ncHostView,
  proxyForwardView,
  hostOnline,
  hostView,
  sessionHostView,
  hostEntryLabel,
  hostParentLabel,
  hostAddrLabel,
  lateralTechniqueLabel,
  lateralStateLabel,
  topologyRole,
  topologyRoleLabel,
  topologyAddr,
  topologyEdgeLabel,
  buildTopologyLayout,
  buildTopologyScene,
  topologyEdgePath,
  topologyNodeTip,
  topologyEdgeTip,
  topologyIconSvg,
  TOPOLOGY_ICON_ROLES,
  TOPOLOGY_ICON_SIZE,
  TOPOLOGY_ICON_SIZE_TARGET,
  taskView,
  optLogView,
  syncView,
  pluginView,
  trojanView,
  fileView,
  overviewView,
  mcpKeyView,
  mcpApprovalView,
  mcpCallStatView,
  MCP_APPROVAL_STATUS
} from '../normalize.js'

it('tsToStr 处理空值与正常时间', () => {
  assert.equal(tsToStr(0), '-')
  assert.equal(tsToStr(''), '-')
  assert.match(tsToStr(1700000000), /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/)
})

it('parseSizeText 解析人类可读大小', () => {
  assert.equal(parseSizeText('1.50 MB'), 1572864)
  assert.equal(parseSizeText('2048'), 2048)
  assert.equal(parseSizeText('12 KB'), 12288)
  assert.equal(parseSizeText('未知'), 0)
  assert.equal(parseSizeText(''), 0)
})

it('parseDetail 兼容对象、数组与空值', () => {
  assert.deepEqual(parseDetail('{"system":{"os":"Ubuntu"}}'), { system: { os: 'Ubuntu' } })
  assert.deepEqual(parseDetail('[{"bucket":"sync","count":1}]'), {
    buckets: [{ bucket: 'sync', count: 1 }]
  })
  assert.deepEqual(parseDetail('not-json'), {})
  assert.deepEqual(parseDetail(''), {})
})

it('splitAddr 拆分 IPv4 与 IPv6 地址', () => {
  assert.deepEqual(splitAddr('10.0.0.5:7910'), { ip: '10.0.0.5', port: '7910' })
  assert.deepEqual(splitAddr('[::1]:7910'), { ip: '::1', port: '7910' })
  assert.deepEqual(splitAddr('host-only'), { ip: 'host-only', port: '' })
})

it('workerView 归一化台账行', () => {
  const view = workerView({
    name: 'node-a',
    kind: 'listener',
    addr: '10.0.0.5:7910',
    spec: 'http/v1',
    version: '2.0.0',
    last_seen: 1700000000,
    last_error: '',
    online: true,
    remark: '主力',
    public_addr: '1.2.3.4:27001',
    detail_json: '{"system":{"os":"Ubuntu","cpu_cores":8},"buckets":[]}'
  })
  assert.equal(view.id, 'node-a')
  assert.equal(view.key, 'listener:node-a')
  assert.equal(view.ip, '10.0.0.5')
  assert.equal(view.port, '7910')
  assert.equal(view.status, 'online')
  assert.equal(view.system.os, 'Ubuntu')
  assert.equal(view.system.cpu_cores, 8)
  assert.equal(view.publicAddr, '1.2.3.4:27001')
})

it('workerView 归一化 nc 节点的反弹端口', () => {
  const view = workerView({
    name: 'nc-a',
    kind: 'nc',
    addr: '10.0.0.6:7940',
    spec: 'nc/v1',
    online: true,
    shell_ports: [4444, 5555],
    route_path: '/nc/uuid'
  })
  assert.equal(view.kind, 'nc')
  assert.deepEqual(view.shellPorts, [4444, 5555])
  assert.equal(view.routePath, '/nc/uuid')
})

it('workerView 归一化代理节点的转发端点', () => {
  const view = workerView({
    name: 'proxy-a',
    kind: 'proxy',
    addr: '10.0.0.8:7950',
    spec: 'proxy/v1',
    online: true,
    public_addr: '1.2.3.4:27006',
    route_path: '/proxy/uuid',
    forward_bind: '0.0.0.0',
    forward_public_host: '1.2.3.4',
    port_min: 30000,
    port_max: 30099
  })
  assert.equal(view.kind, 'proxy')
  assert.equal(view.routePath, '/proxy/uuid')
  assert.equal(view.forwardBind, '0.0.0.0')
  assert.equal(view.forwardPublicHost, '1.2.3.4')
  assert.equal(view.portMin, 30000)
  assert.equal(view.portMax, 30099)
})

it('proxyForwardView 映射转发记录', () => {
  const view = proxyForwardView({
    id: 'f1',
    worker: 'proxy-a',
    listener_worker: 'node-a',
    host_id: 'h1',
    host_name: 'victim',
    host_ip: '10.0.0.2',
    host_os: 'windows',
    target: '127.0.0.1:3389',
    listen_port: 30080,
    public_addr: '1.2.3.4:30080',
    status: 'forwarding',
    control_connected: true,
    active_conns: 3,
    bytes_in: 1024,
    bytes_out: 2048,
    created_at: 1700000000,
    connected_at: 1700000010,
    disconnected_at: 0,
    created_by: 'admin',
    remark: 'rdp',
    last_error: ''
  })
  assert.equal(view.id, 'f1')
  assert.equal(view.worker, 'proxy-a')
  assert.equal(view.hostName, 'victim')
  assert.equal(view.target, '127.0.0.1:3389')
  assert.equal(view.listenPort, 30080)
  assert.equal(view.status, 'forwarding')
  assert.equal(view.controlConnected, true)
  assert.equal(view.activeConns, 3)
  assert.equal(view.bytesIn, 1024)
  assert.equal(view.remark, 'rdp')
})

it('ncHostView 映射在线与离线记录', () => {
  const online = ncHostView({
    id: 'n1',
    remote_ip: '203.0.113.9',
    remote_port: 51234,
    listen_port: 4444,
    connected_at: 1700000000,
    disconnected_at: 0,
    alive: true,
    remark: '测试反弹',
    occupied_by: 'alice',
    bytes_in: 123
  })
  assert.equal(online.remoteIp, '203.0.113.9')
  assert.equal(online.remotePort, 51234)
  assert.equal(online.listenPort, 4444)
  assert.equal(online.online, true)
  assert.equal(online.status, 'online')
  assert.equal(online.occupiedBy, 'alice')
  assert.equal(online.bytesIn, 123)
  assert.match(online.connectedAtText, /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/)

  const offline = ncHostView({
    id: 'n2', remote_ip: '203.0.113.9', remote_port: 51235,
    listen_port: 5555, connected_at: 1700000000, disconnected_at: 1700000100, alive: false
  })
  assert.equal(offline.online, false)
  assert.equal(offline.status, 'offline')
  assert.equal(offline.disconnectedAt, 1700000100)
  assert.match(offline.disconnectedAtText, /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/)
})

it('hostOnline 按最后心跳与睡眠间隔判定', () => {
  const now = 1700000000
  assert.equal(hostOnline({ alive_time: now - 10, sleep_time: '60' }, now), true)
  assert.equal(hostOnline({ alive_time: now - 90, sleep_time: '60' }, now), false)
  assert.equal(hostOnline({ alive_time: 0, sleep_time: '60' }, now), false)
  assert.equal(hostOnline({ alive_time: now - 10, sleep_time: '0' }, now), true)
  // worker 明确返回 false 时必须信任，不再按本地时间回退。
  assert.equal(hostOnline({ online: false, alive_time: now - 1, sleep_time: '60' }, now), false)
  assert.equal(hostOnline({ online: true, alive_time: now - 999, sleep_time: '60' }, now), true)
})

it('hostView 映射旧字段名', () => {
  const view = hostView(
    {
      id: 'h1',
      hostname: 'DESKTOP',
      username: 'SYSTEM',
      os_version: 'Windows 10',
      os_type: 'windows',
      code_type: 'C++',
      local_ip: '10.0.0.2',
      remote_ip: '203.0.113.1',
      sleep_time: '300',
      alive_time: 1700000000,
      current_process: '1234',
      remark: '测试机'
    },
    'node-a'
  )
  assert.equal(view.localIp, '10.0.0.2')
  assert.equal(view.exitIp, '203.0.113.1')
  assert.equal(view.pid, '1234')
  assert.equal(view.sleepSeconds, 300)
  assert.equal(view.workerName, 'node-a')
  assert.equal(view.remark, '测试机')
})

it('hostView 标出直连/内网入口与链路摘要', () => {
  const view = hostView(
    {
      id: 'child-1',
      hostname: 'LEAF',
      entry: 'lateral',
      entry_addr: '192.168.124.47',
      lateral_parent: { id: 'parent-1', hostname: 'edge', local_ip: '10.0.0.5' },
      lateral_link: { link_id: 'link-1', technique: 'psexec', transport: 'smb', direction: 'bind', state: 'active' },
      lateral: {
        link_id: 'link-1',
        parent_host_id: 'parent-1',
        root_host_id: 'parent-1',
        depth: 1,
        transport: 'smb',
        direction: 'bind',
        state: 'active'
      }
    },
    'node-a'
  )
  assert.equal(view.entry, 'lateral')
  assert.equal(view.depth, 1)
  assert.equal(view.entryAddr, '192.168.124.47')
  assert.equal(view.lateralParent.hostname, 'edge')
  assert.equal(hostEntryLabel(view), '内网 L1')
  assert.equal(hostParentLabel(view), 'edge（10.0.0.5）')
  assert.equal(hostAddrLabel(view), '192.168.124.47')
  assert.equal(lateralTechniqueLabel(view.lateralLink.technique), 'psexec')
  assert.equal(lateralStateLabel(view.lateralLink.state), '活跃')
})

it('sessionHostView 递归归一化内网子级', () => {
  const view = sessionHostView(
    {
      id: 'parent-1',
      hostname: 'EDGE',
      entry: 'direct',
      online: true,
      children: [
        {
          id: 'child-1',
          hostname: 'LEAF',
          entry: 'lateral',
          online: true,
          lateral: { link_id: 'link-1', depth: 1, parent_host_id: 'parent-1', state: 'active' },
          children: []
        }
      ]
    },
    'node-a'
  )
  assert.equal(view.entry, 'direct')
  assert.equal(view.children.length, 1)
  assert.equal(view.children[0].entry, 'lateral')
  assert.equal(view.children[0].lateralParent, null)
  assert.equal(hostEntryLabel(view), '直连')
})

it('taskView 区分执行中与完成', () => {
  const pending = taskView({ id: 't1', type: '0xA1', task_content: 'whoami', result: '', task_time: 1700000000 })
  assert.equal(pending.status, 'pending')
  const done = taskView({ id: 't2', type: '0xA1', task_content: 'whoami', result: 'system', task_time: 1700000000 })
  assert.equal(done.status, 'done')
  assert.equal(done.result, 'system')
})

it('taskView 保留操作人与脱敏摘要', () => {
  const view = taskView({
    id: 't3',
    username: 'admin',
    type: '0xA5',
    action: '投递文件',
    summary: 'tool.exe → C:\\Temp\\',
    task_content: '1.2.3.4:27003|TOKEN|tool.exe|C:\\Temp\\',
    result: 'ok',
    task_time: 1700000000
  })
  assert.equal(view.username, 'admin')
  assert.equal(view.action, '投递文件')
  assert.equal(view.summary, 'tool.exe → C:\\Temp\\')
  assert.ok(view.summary.indexOf('TOKEN') === -1)
  // 旧后端没有 summary 时回退到原始内容。
  const legacy = taskView({ id: 't4', type: '0xA1', task_content: 'id' })
  assert.equal(legacy.summary, 'id')
})

it('optLogView 归一化执行日志', () => {
  const view = optLogView({
    id: 'l1',
    username: 'alice',
    ip: '10.0.0.5',
    action: 'cmd',
    action_label: '执行命令',
    target_type: 'host',
    target_id: 'host-1',
    target_name: 'WIN-01',
    content: 'whoami',
    result: 'true',
    message: '下达任务成功',
    user_opt_log_time: 1700000000
  })
  assert.equal(view.username, 'alice')
  assert.equal(view.actionLabel, '执行命令')
  assert.equal(view.targetId, 'host-1')
  assert.equal(view.targetName, 'WIN-01')
  assert.equal(view.result, true)
  assert.match(view.timeText, /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/)

  const failed = optLogView({ id: 'l2', result: 'false', user_opt_log_time: 0 })
  assert.equal(failed.result, false)
  assert.equal(failed.timeText, '-')
})

it('文件元数据视图', () => {
  const sync = syncView({ id: 's1', filename: 'a.txt', path: 'key-1', size: '2.00 KB', sync_file_time: 1700000000 })
  assert.equal(sync.kind, 'sync')
  assert.equal(sync.key, 'key-1')
  assert.equal(sync.downloadKey, 'key-1')
  assert.equal(sync.size, 2048)

  const plugin = pluginView({ id: 'p1', pluginname: 'demo', filename: 'demo.dll', filetype: 'dll', executor: 'rundll32' })
  assert.equal(plugin.name, 'demo')
  assert.equal(plugin.executor, 'rundll32')
  assert.equal(plugin.downloadKey, 'p1')
  assert.equal(plugin.isBof, false)
  assert.equal(plugin.manifest, null)
  // 旧后端没有 category 字段时归一为 other，不出现 empty 分类。
  assert.equal(plugin.category, 'other')
  assert.equal(plugin.categoryLabel, '')

  const categorized = pluginView({
    id: 'p1b', pluginname: 'dump', filetype: 'bof', category: 'credential_access',
    category_label: '凭据获取', arch: 'x64'
  })
  assert.equal(categorized.category, 'credential_access')
  assert.equal(categorized.categoryLabel, '凭据获取')
  assert.equal(categorized.arch, 'x64')

  const bof = pluginView({
    id: 'p2', pluginname: 'whoami', filename: 'main.o', filetype: 'bof', executor: 'bof',
    manifest: { arch: 'x64', entry: 'go', args: [{ name: 'a', type: 'i' }, { name: 'b', type: 'Z' }] }
  })
  assert.equal(bof.isBof, true)
  assert.equal(bof.arch, 'x64')
  assert.equal(bof.entry, 'go')
  assert.equal(bof.argCount, 2)
  assert.equal(bof.manifest.args[1].type, 'Z')

  const bofString = pluginView({
    id: 'p3', filetype: 'bof',
    manifest: '{"arch":"x64","entry":"go","args":[]}'
  })
  assert.equal(bofString.isBof, true)
  assert.equal(bofString.argCount, 0)

  const badJSON = pluginView({ id: 'p4', filetype: 'bof', manifest: '{bad' })
  assert.equal(badJSON.manifest, null)

  const elf = pluginView({ id: 'p5', pluginname: 'recon', filetype: 'ELF', executor: '' })
  assert.equal(elf.isElf, true)
  assert.equal(elf.isBof, false)
  assert.equal(plugin.isElf, false)

  const trojan = trojanView({ id: 't1', filename: 'agent.exe', size: '1.50 MB', user: 'admin', type: 'amd64', trojan_time: 1700000000 })
  assert.equal(trojan.arch, 'amd64')
  assert.equal(trojan.size, 1572864)
  assert.equal(trojan.downloadKey, 't1')
})

it('存储文件视图：主键即对象 key', () => {
  const f = fileView({ id: 'obj-1', filename: 'report.pdf', path: 'obj-1', size: '12.00 KB', user: 'admin', upload_time: 1700000000 })
  assert.equal(f.kind, 'file')
  assert.equal(f.name, 'report.pdf')
  assert.equal(f.downloadKey, 'obj-1')
  assert.equal(f.key, 'obj-1')
  assert.equal(f.size, 12288)
  assert.equal(f.user, 'admin')
  assert.equal(f.timeText, tsToStr(1700000000))
})

it('overviewView 补齐缺失字段', () => {
  const view = overviewView({
    stat: { worker: { total: 2, online: 1, byKind: { listener: 1, file: 1 } } }
  })
  assert.equal(view.stat.worker.byKind.listener, 1)
  assert.equal(view.stat.worker.byKind.pty, 0)
  assert.equal(view.stat.worker.byKind.nc, 0)
  assert.equal(view.stat.worker.byKind.proxy, 0)
  assert.deepEqual(view.stat.host, { total: 0, online: 0, offline: 0 })
  assert.deepEqual(view.trend.days, [])
  assert.deepEqual(view.unavailable, [])
})

it('taskView 对 0xB4 与凭证段做兜底脱敏', () => {
  const raw = '9.9.9.9:27003|/c2/hpull|TOKEN_0XB4|4321|abc123'
  const b4 = taskView({ id: 't5', type: '0xB4', summary: 'PID 4321', task_content: raw, result: '', task_time: 1700000000 })
  assert.equal(b4.summary, 'PID 4321')
  assert.equal(b4.content, 'PID 4321')
  assert.equal(b4.content.indexOf('TOKEN_0XB4'), -1)
  assert.equal(b4.content.indexOf('/c2/hpull'), -1)

  // 旧后端没有 summary 时，summary 与 content 都走兜底脱敏。
  const legacy = taskView({ id: 't6', type: '0xB4', task_content: raw, result: '', task_time: 1700000000 })
  assert.equal(legacy.summary, 'PID 4321')
  assert.equal(legacy.content, 'PID 4321')

  const a5 = taskView({ id: 't7', type: '0xA5', task_content: '1.2.3.4:27003|TOKEN_A5|tool.exe|C:\\Temp\\', result: 'ok', task_time: 1 })
  assert.equal(a5.content.indexOf('TOKEN_A5'), -1)
  assert.notEqual(a5.content.indexOf('***'), -1)

  const b5 = taskView({ id: 't8', type: '0xB5', task_content: 'ws://1.2.3.4:27006/proxy/uuid|0123456789abcdef|127.0.0.1:3389|f1', result: '', task_time: 1 })
  assert.equal(b5.content.indexOf('ws://'), -1)
  assert.equal(b5.content.indexOf('0123456789abcdef'), -1)
  assert.notEqual(b5.content.indexOf('127.0.0.1:3389'), -1)
})

it('mcpKeyView 归一化与脱敏字段', () => {
  const v = mcpKeyView({ id: 'k1', remark: '侦查', bound_username: 'alice', created_by: 'alice', created_at: 1700000000, last_used_at: 0, enabled: true })
  assert.equal(v.id, 'k1')
  assert.equal(v.boundUsername, 'alice')
  assert.equal(v.enabled, true)
  assert.equal(v.lastUsedText, '从未使用')
  assert.match(v.createdAtText, /^\d{4}-/)
  assert.equal(v.key, undefined)
})

it('mcpApprovalView 归一化状态与参数', () => {
  const v = mcpApprovalView({ id: 'a1', op_id: 'host.file.delete', bound_username: 'alice', status: 'pending', args: { host_id: 'h1', path: '/tmp/x' }, requested_at: 1700000000, expires_at: 1700000600 })
  assert.equal(v.opId, 'host.file.delete')
  assert.equal(v.statusMeta.label, '待审批')
  assert.equal(v.statusMeta.color, 'warning')
  assert.match(v.argsText, /host_id/)
  assert.equal(v.decidedText, '-')
  assert.equal(MCP_APPROVAL_STATUS.approved.label, '已批准')
})

it('mcpCallStatView 归一化调用统计', () => {
  const v = mcpCallStatView({
    total: 10,
    success: 7,
    failure: 3,
    intercept: 2,
    success_rate: 70,
    today: { total: 4, success: 3, failure: 1, intercept: 0 },
    trend: { days: ['11/10', '11/11'], success: [4, 3], failure: [0, 1], intercept: [2, 0] },
    ops: [{ op_id: 'host.cmd', total: 5, success: 4, failure: 1, intercept: 0 }],
    days: 7,
    updated_at: 1700000000
  })
  assert.equal(v.total, 10)
  assert.equal(v.success, 7)
  assert.equal(v.failure, 3)
  assert.equal(v.intercept, 2)
  // 成功率 = 成功 ÷（成功 + 失败），被拦截不参与
  assert.equal(v.successRate, 70)
  assert.equal(v.today.total, 4)
  assert.deepEqual(v.trend.days, ['11/10', '11/11'])
  assert.deepEqual(v.trend.success, [4, 3])
  assert.deepEqual(v.trend.failure, [0, 1])
  assert.equal(v.ops.length, 1)
  assert.equal(v.ops[0].opId, 'host.cmd')
  assert.equal(v.ops[0].successRate, 80)
})

it('mcpCallStatView 补齐缺失字段与空态', () => {
  const empty = mcpCallStatView(null)
  assert.equal(empty.total, 0)
  assert.equal(empty.successRate, 0)
  assert.deepEqual(empty.trend.days, [])
  assert.deepEqual(empty.ops, [])
  assert.equal(empty.today.total, 0)

  // 趋势序列短于日期时按 0 补齐，避免图表错位。
  const short = mcpCallStatView({
    trend: { days: ['11/10', '11/11'], success: [2] }
  })
  assert.deepEqual(short.trend.success, [2, 0])
  assert.deepEqual(short.trend.failure, [0, 0])
  assert.deepEqual(short.trend.intercept, [0, 0])
})

it('拓扑角色：直连 / 内网 / 孤儿 / 目标', () => {
  assert.equal(topologyRole({ id: 'a' }), 'direct')
  assert.equal(topologyRole({ id: 'b', lateral: { link_id: 'l1', state: 'active' } }), 'lateral')
  assert.equal(topologyRole({ id: 'c', lateral: { link_id: 'l1', state: 'orphaned' } }), 'orphan')
  assert.equal(topologyRole({ id: 't', kind: 'target' }), 'target')
  assert.equal(topologyRoleLabel({ id: 'b', lateral: { link_id: 'l1', depth: 2, state: 'active' } }), '内网 L2')
  assert.equal(topologyRoleLabel({ id: 't', kind: 'target' }), '待接入')
})

it('拓扑地址优先入口地址，缺失时回落标识前缀', () => {
  assert.equal(topologyAddr({ id: 'a', entry_addr: '192.168.124.47', local_ip: '未知' }), '192.168.124.47')
  assert.equal(topologyAddr({ id: 'b', local_ip: '10.0.0.5' }), '10.0.0.5')
  assert.equal(topologyAddr({ id: 'abcdef0123456789', local_ip: '未知' }), 'abcdef01')
  assert.equal(topologyEdgeLabel({ transport: 'smb', technique: 'psexec' }), 'SMB · psexec')
  assert.equal(topologyEdgeLabel({ transport: 'tcp', technique: 'ssh' }), 'TCP · ssh')
})

it('拓扑分层布局：入口根在左、子级右移、父级居中', () => {
  const nodes = [
    { id: 'root', hostname: 'EDGE', online: true },
    { id: 'leaf-1', hostname: 'L1', online: true, lateral: { link_id: 'l1', depth: 1 } },
    { id: 'leaf-2', hostname: 'L2', online: true, lateral: { link_id: 'l2', depth: 1 } }
  ]
  const edges = [
    { source: 'root', target: 'leaf-1', state: 'active' },
    { source: 'root', target: 'leaf-2', state: 'active' }
  ]
  const layout = buildTopologyLayout(nodes, edges)
  const root = layout.positions.get('root')
  const leaf1 = layout.positions.get('leaf-1')
  const leaf2 = layout.positions.get('leaf-2')
  assert.ok(leaf1.x > root.x && leaf2.x > root.x)
  assert.equal(leaf1.x, leaf2.x)
  assert.ok(root.y > Math.min(leaf1.y, leaf2.y) && root.y < Math.max(leaf1.y, leaf2.y))
  assert.equal(layout.roots.length, 1)
  assert.equal(layout.children.get('root').length, 2)
})

it('拓扑分层布局：父指针成环时不丢节点', () => {
  const nodes = [{ id: 'a' }, { id: 'b' }]
  const edges = [
    { source: 'a', target: 'b' },
    { source: 'b', target: 'a' }
  ]
  const layout = buildTopologyLayout(nodes, edges)
  assert.equal(layout.positions.size, 2)
  assert.ok(layout.roots.length >= 1)
})

it('拓扑画布场景：世界坐标平移到正象限，父子坐标稳定右移', () => {
  const graph = {
    nodes: [
      { id: 'root', hostname: 'EDGE', online: true, local_ip: '10.0.0.1' },
      { id: 'leaf', hostname: 'LEAF', online: true, entry_addr: '10.0.0.9', lateral: { link_id: 'l1', depth: 1, parent_host_id: 'root', state: 'active' } }
    ],
    edges: [{ link_id: 'l1', source: 'root', target: 'leaf', state: 'active', transport: 'smb', technique: 'psexec' }]
  }
  const scene = buildTopologyScene(graph)
  expect(scene.nodes).toHaveLength(2)
  expect(scene.edges).toHaveLength(1)
  // 节点坐标完全落在正象限，且子级严格在父级右侧（分层树语义）。
  scene.nodes.forEach((n) => {
    expect(n.x).toBeGreaterThan(0)
    expect(n.y).toBeGreaterThan(0)
  })
  const root = scene.nodes.find((n) => n.id === 'root')
  const leaf = scene.nodes.find((n) => n.id === 'leaf')
  expect(leaf.x).toBeGreaterThan(root.x)
  expect(leaf.placement).toBe('right')
  expect(root.placement).toBe('bottom')
  // 悬停摘要上下文：父级 / 根主机名。
  expect(leaf.parentName).toBe('EDGE')
  expect(leaf.rootName).toBe('EDGE')
  // 世界包围盒覆盖节点，size 为正。
  expect(scene.bounds.width).toBeGreaterThan(0)
  expect(scene.bounds.height).toBeGreaterThan(0)
  expect(scene.bounds.maxX).toBeGreaterThan(leaf.x)
  expect(scene.bounds.maxY).toBeGreaterThan(leaf.y)
  // 同一份应答两次构图坐标一致（刷新不抖动）。
  const again = buildTopologyScene(graph)
  expect(again.nodes.map((n) => [n.id, n.x, n.y])).toEqual(scene.nodes.map((n) => [n.id, n.x, n.y]))
})

it('拓扑画布场景：边路径是外移端点的三次贝塞尔，方向为父级 -> 子级', () => {
  const curve = topologyEdgePath({ x: 100, y: 100 }, { x: 390, y: 160 })
  expect(curve.d).toMatch(/^M [\d.]+ [\d.]+ C /)
  expect(curve.start.x).toBeGreaterThan(100)
  expect(curve.end.x).toBeLessThan(390)
  expect(curve.length).toBeGreaterThan(0)

  const scene = buildTopologyScene({
    nodes: [
      { id: 'a', hostname: 'A', online: true },
      { id: 'b', hostname: 'B', online: true, lateral: { link_id: 'l1', depth: 1, parent_host_id: 'a', state: 'active' } }
    ],
    edges: [{ link_id: 'l1', source: 'a', target: 'b', state: 'active', transport: 'smb', technique: 'psexec' }]
  })
  expect(scene.edges[0].path.startsWith('M ')).toBe(true)
  expect(scene.edges[0].path).toContain(' C ')
  expect(scene.edges[0].label).toBe('SMB · psexec')
  expect(scene.edges[0].showLabel).toBe(true)
  // pending 边的标签附带投递终态。
  const pending = buildTopologyScene({
    nodes: [
      { id: 'a', hostname: 'A', online: true },
      { id: 't', kind: 'target', hostname: '10.0.0.9', entry: 'target' }
    ],
    edges: [{ link_id: 'l2', source: 'a', target: 't', state: 'pending', transport: 'smb', technique: 'psexec', delivery: { state: 'succeeded' } }]
  })
  expect(pending.edges[0].label).toBe('SMB · psexec · 投递成功')
})

it('拓扑画布场景：聚焦 / 关键字只淡化不改坐标', () => {
  const graph = {
    nodes: [
      { id: 'a', hostname: 'EDGE', online: true, local_ip: '10.0.0.1' },
      { id: 'b', hostname: 'LEAF', online: true, lateral: { link_id: 'l1', depth: 1, parent_host_id: 'a', state: 'active' } },
      { id: 'o', hostname: 'ORPHAN', online: false, lateral: { link_id: 'l2', depth: 1, parent_host_id: 'a', state: 'orphaned' } }
    ],
    edges: [
      { link_id: 'l1', source: 'a', target: 'b', state: 'active' },
      { link_id: 'l2', source: 'a', target: 'o', state: 'orphaned' }
    ]
  }
  const all = buildTopologyScene(graph)
  // 「仅内网」下直连淡化，内网与孤儿（也是内网主机）保留。
  const lateral = buildTopologyScene(graph, { focus: 'lateral' })
  expect(lateral.nodes.find((n) => n.id === 'a').dim).toBe(true)
  expect(lateral.nodes.find((n) => n.id === 'b').dim).toBe(false)
  expect(lateral.nodes.find((n) => n.id === 'o').dim).toBe(false)
  expect(lateral.nodes.map((n) => [n.x, n.y])).toEqual(all.nodes.map((n) => [n.x, n.y]))

  // 关键字命中内网主机：未命中节点淡化，命中节点 matched=true。
  const search = buildTopologyScene(graph, { keyword: 'leaf' })
  expect(search.nodes.find((n) => n.id === 'a').dim).toBe(true)
  expect(search.nodes.find((n) => n.id === 'b').matched).toBe(true)
  expect(search.nodes.find((n) => n.id === 'b').dim).toBe(false)
  expect(search.edges.find((e) => e.id === 'l1').dim).toBe(false)
  expect(search.edges.find((e) => e.id === 'l2').dim).toBe(true)
})

it('拓扑悬停摘要：转义被控端文本并带链路参数', () => {
  const node = {
    id: 'n1',
    hostname: '<img src=x onerror=alert(1)>',
    online: true,
    os_type: 'windows',
    username: 'Administrator',
    local_ip: '10.0.0.5',
    remark: '跳板',
    lateral: { parent_host_id: 'p1', root_host_id: 'r1', depth: 2, transport: 'smb', direction: 'bind', state: 'active' }
  }
  const html = topologyNodeTip(node, {
    role: 'lateral',
    link: { technique: 'psexec', last_error: '<script>x</script>' },
    parentName: 'PARENT',
    rootName: 'ROOT'
  })
  expect(html).toContain('&lt;img')
  expect(html).not.toContain('<img')
  expect(html).toContain('父级：PARENT')
  expect(html).toContain('链路：SMB · bind · 深度 2')
  expect(html).toContain('&lt;script&gt;')
  expect(html).toContain('点击打开主机详情')

  const target = topologyNodeTip({ id: 't1', kind: 'target', hostname: '10.0.0.9', entry_addr: '10.0.0.9' }, { role: 'target' })
  expect(target).toContain('投递目标（尚未接入）')
  expect(target).toContain('点击不跳转')

  const edge = topologyEdgeTip({
    link_id: 'link-1',
    transport: 'smb',
    direction: 'bind',
    technique: 'psexec',
    state: 'pending',
    depth: 1,
    source: 'a',
    target_addr: '\\\\10.0.0.9\\pipe\\x',
    delivery: { state: 'failed', detail: '目标拒绝连接' },
    last_error: '<b>boom</b>',
    created_at: 1700000000
  })
  expect(edge).toContain('链路 link-1')
  expect(edge).toContain('待接入')
  expect(edge).toContain('投递：投递失败')
  expect(edge).toContain('结论：目标拒绝连接')
  expect(edge).toContain('&lt;b&gt;boom')
  expect(edge).toContain('创建：')
})

/* --- 拓扑节点图标（等距 3D 立体实体） --- */

/** 取 <g class="..."> ... </g> 的内部（图标内无嵌套 g，可安全切片）。 */
function groupOf(svg, cls) {
  const i = svg.indexOf('<g class="' + cls + '"')
  if (i < 0) return ''
  const j = svg.indexOf('</g>', i)
  return svg.slice(i, j)
}

/** 几何签名：只取坐标类属性，忽略一切颜色，用于断言「离线只换配色」。 */
function geometrySignature(svg) {
  const out = []
  const re = /\sd="([^"]*)"|\scx="([^"]*)"|\scy="([^"]*)"|\sr="([^"]*)"|\srx="([^"]*)"|\sry="([^"]*)"/g
  let m
  while ((m = re.exec(svg))) out.push(m[0].trim())
  return out.join('|')
}

it('拓扑节点图标：四类角色是几何互异的等距 3D 实体', () => {
  const sigs = TOPOLOGY_ICON_ROLES.map((r) => geometrySignature(groupOf(topologyIconSvg(r), 'vt3d-body')))
  assert.equal(new Set(sigs).size, 4, '四类角色的实体几何必须互不相同')
  // 角色基色仍在（绿 / 紫 / 橙 / 青）。
  assert.match(topologyIconSvg('direct'), /#12d89a/)
  assert.match(topologyIconSvg('lateral'), /#a78bfa/)
  assert.match(topologyIconSvg('orphan'), /#f5a524/)
  assert.match(topologyIconSvg('target'), /#38bdf8/)
  // 直连 / 内网 / 孤儿是等距盒体，各带顶面 / 左前大面 / 右前窄面三块面。
  ;['direct', 'lateral', 'orphan'].forEach((r) => {
    const svg = topologyIconSvg(r)
    assert.match(svg, /class="vt3d-face-top"/)
    assert.match(svg, /class="vt3d-face-front"/)
    assert.match(svg, /class="vt3d-face-side"/)
  })
  // 投递目标是等距扁圆柱（盘面 + 侧壁），轮廓与盒体明显不同。
  const target = topologyIconSvg('target')
  assert.match(target, /class="vt3d-disc"/)
  assert.match(target, /class="vt3d-disc-wall"/)
})

it('拓扑节点图标：角色实体各带可辨的 3D 部件', () => {
  const direct = topologyIconSvg('direct')
  const lateral = topologyIconSvg('lateral')
  const orphan = topologyIconSvg('orphan')
  const target = topologyIconSvg('target')
  // 直连 = 显示器：发光屏幕面 + 反光条。
  assert.match(direct, /class="vt3d-screen"/)
  assert.match(direct, /class="vt3d-screen-gloss"/)
  // 内网 = 机柜：三层模块槽 + 模块指示灯。
  assert.equal((lateral.match(/class="vt3d-bay"/g) || []).length, 3)
  assert.match(lateral, /class="vt3d-led-dot"/)
  // 孤儿 = 悬浮模块 + 柜顶空槽 + 断链虚线。
  assert.equal((orphan.match(/class="vt3d-bay"/g) || []).length, 2)
  assert.match(orphan, /class="vt3d-detached/)
  assert.match(orphan, /class="vt3d-broken-link"/)
  assert.match(orphan, /class="vt3d-socket"/)
  // 投递目标 = 靶盘：最外圈必须虚线（规格要求独立形状 + 虚线边框）。
  assert.match(target, /class="vt3d-dashed-ring"[^>]*stroke-dasharray/)
  assert.match(target, /class="vt3d-needle"/)
})

it('拓扑节点图标：离线只换配色，实体几何与角标几何一字不改', () => {
  TOPOLOGY_ICON_ROLES.forEach((role) => {
    const on = topologyIconSvg(role, { state: 'on' })
    const off = topologyIconSvg(role, { state: 'off' })
    assert.equal(
      geometrySignature(groupOf(off, 'vt3d-body')),
      geometrySignature(groupOf(on, 'vt3d-body')),
      role + ' 的实体几何在离线下必须完全一致'
    )
    assert.equal(
      geometrySignature(groupOf(off, 'vt3d-badge')),
      geometrySignature(groupOf(on, 'vt3d-badge')),
      role + ' 的角标几何在离线下必须完全一致'
    )
    assert.match(off, /#5f6f85/)
  })
  assert.ok(!topologyIconSvg('direct', { state: 'off' }).includes('#12d89a'))
  assert.ok(!topologyIconSvg('lateral', { state: 'off' }).includes('#a78bfa'))
  assert.ok(!topologyIconSvg('orphan', { state: 'off' }).includes('#f5a524'))
  assert.ok(!topologyIconSvg('target', { state: 'off' }).includes('#38bdf8'))
  // 离线角标是空心虚线玻璃圈。
  assert.match(topologyIconSvg('direct', { state: 'off' }), /class="vt3d-led"[^>]*stroke-dasharray/)
})

it('拓扑节点图标：角标三态共用同一套几何，只换 paint', () => {
  const sigs = ['on', 'off', 'pending'].map((s) =>
    geometrySignature(groupOf(topologyIconSvg('direct', { state: s }), 'vt3d-badge'))
  )
  assert.equal(new Set(sigs).size, 1, '在线 / 离线 / 待接入的角标几何必须一致')
  // 待接入：实心球 + 外圈虚线环；在线：实心球 + 柔光晕。
  assert.match(topologyIconSvg('target', { state: 'pending' }), /class="vt3d-led-ring"[^>]*stroke-dasharray/)
  assert.match(topologyIconSvg('direct', { state: 'on' }), /class="vt3d-led-ring"[^>]*fill="url\(/)
  // 投递目标默认即「待接入」。
  assert.match(topologyIconSvg('target'), /vt3d-target-pending/)
})

it('拓扑节点图标：渐变 id 按角色与状态命名，同一文档内不重复', () => {
  const idsOf = (svg) => (svg.match(/id="([^"]+)"/g) || []).map((s) => s.slice(4, -1))
  const all = []
  TOPOLOGY_ICON_ROLES.forEach((role) => {
    ;['on', 'off', 'pending'].forEach((state) => {
      const ids = idsOf(topologyIconSvg(role, { state }))
      assert.ok(ids.length > 0, role + '/' + state + ' 应带渐变')
      assert.equal(new Set(ids).size, ids.length, role + '/' + state + ' 的 id 不得重复')
      ids.forEach((id) => assert.match(id, new RegExp('^vt3d-' + role + '-' + state + '-')))
      all.push(...ids)
    })
  })
  // 不同角色 / 状态之间也不许撞名（图例与提示条共用同一个 DOM）。
  assert.equal(new Set(all).size, all.length)
})

it('拓扑节点图标：输出纯 ASCII 的内联 SVG，可直接注入 DOM', () => {
  TOPOLOGY_ICON_ROLES.forEach((role) => {
    const svg = topologyIconSvg(role)
    assert.ok(/^[\x20-\x7E]*$/.test(svg), role + ' 的 SVG 必须是纯 ASCII')
  })
  const direct = topologyIconSvg('direct')
  assert.match(direct, /<svg[^>]*viewBox="0 0 48 48"/)
  assert.match(direct, /xmlns="http:\/\/www\.w3\.org\/2000\/svg"/)
})

it('拓扑节点尺寸：投递目标用菱形，单独放大一档', () => {
  assert.ok(TOPOLOGY_ICON_SIZE_TARGET > TOPOLOGY_ICON_SIZE)
})
