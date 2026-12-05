/**
 * 控制台 e2e 夹具。
 *
 * 所有响应都按 master 的真实响应体形状构造（`{ code, message, data }`），
 * 时间字段统一用 Unix 秒。测试不依赖任何后端进程。
 */

export const NOW = 1763300000

export const PERMISSIONS = [
  'dashboard:view',
  'worker:view',
  'worker:op',
  'worker:danger',
  'host:view',
  'host:op',
  'host:danger',
  'implant:view',
  'implant:op',
  'implant:danger',
  'file:view',
  'file:op',
  'file:danger',
  'proxy:view',
  'proxy:op',
  'proxy:danger',
  'log:view',
  'log:danger',
  'mcp:view',
  'mcp:op',
  'mcp:danger',
  'user:manage',
  'role:manage'
]

export const adminUser = {
  name: 'admin',
  roles: ['admin'],
  permissions: PERMISSIONS
}

export const operatorUser = {
  name: 'operator',
  roles: ['operator'],
  permissions: PERMISSIONS.filter((p) => /:(view|op)$/.test(p))
}

export const observerUser = {
  name: 'observer',
  roles: ['observer'],
  permissions: PERMISSIONS.filter((p) => p.endsWith(':view'))
}

export const workers = [
  {
    name: 'http-01',
    kind: 'listener',
    addr: '10.10.0.11:7910',
    online: true,
    spec: 'http/v1',
    version: '1.6.0',
    last_seen: NOW - 30,
    last_error: '',
    remark: '主监听器',
    detail_json: JSON.stringify({
      system: { hostname: 'listener-01', platform: 'linux', arch: 'amd64', cpu: 8, mem_total: 16384 }
    }),
    public_addr: 'http://10.10.0.11:27001'
  },
  {
    name: 'file-01',
    kind: 'file',
    addr: '10.10.0.12:7920',
    online: true,
    spec: 'file/v1',
    version: '1.6.0',
    last_seen: NOW - 45,
    remark: '文件节点',
    detail_json: JSON.stringify({
      system: { hostname: 'file-01', platform: 'linux', disk_total: 200, disk_used: 40 },
      buckets: [
        { name: 'sync', bytes: 2048, count: 1 },
        { name: 'plugin', bytes: 4096, count: 1 },
        { name: 'trojan', bytes: 8192, count: 1 },
        { name: 'file', bytes: 1024, count: 1 }
      ]
    }),
    features: ['dp_key_v1'],
    public_addr_api: 'http://10.10.0.12:27002',
    public_addr_beacon: 'http://10.10.0.12:27003'
  },
  {
    name: 'pty-01',
    kind: 'pty',
    addr: '10.10.0.13:7930',
    online: true,
    spec: 'pty/v1',
    version: '1.6.0',
    last_seen: NOW - 90,
    remark: '终端节点',
    detail_json: '{}',
    features: []
  },
  {
    name: 'nc-01',
    kind: 'nc',
    addr: '10.10.0.14:7940',
    online: true,
    spec: 'nc/v1',
    version: '1.6.0',
    last_seen: NOW - 120,
    remark: 'NC 节点',
    detail_json: '{}',
    shell_ports: [4444, 4445],
    features: []
  },
  {
    name: 'proxy-01',
    kind: 'proxy',
    addr: '10.10.0.15:7950',
    online: false,
    spec: 'proxy/v1',
    version: '1.6.0',
    last_seen: NOW - 600,
    last_error: 'dial tcp 10.10.0.15:7950: connect: connection refused',
    remark: '代理节点',
    detail_json: '{}',
    forward_bind: '0.0.0.0',
    forward_public_host: '10.10.0.15',
    port_min: 20000,
    port_max: 20100,
    features: []
  }
]

export const hosts = [
  {
    id: 'host-win-01',
    hostname: 'WIN-DEV-01',
    username: 'Administrator',
    os_version: 'Windows 11 23H2',
    os_type: 'windows',
    cpu: 'amd64',
    code_type: 'x64',
    local_ip: '192.168.1.20',
    remote_ip: '203.0.113.9',
    current_process: '4321',
    caps: 'proc_list_v2,proc_kill_v1,proc_inject_v1,proc_clone_v1',
    sleep_time: 60,
    alive_time: NOW - 20,
    remark: '测试主机',
    worker: 'http-01',
    online: true
  },
  {
    id: 'host-linux-01',
    hostname: 'linux-lab',
    username: 'root',
    os_version: 'Ubuntu 22.04',
    os_type: 'linux',
    cpu: 'amd64',
    code_type: 'elf',
    local_ip: '192.168.1.21',
    remote_ip: '203.0.113.10',
    current_process: '998',
    caps: 'linux_memfd_v1,proc_kill_v1',
    sleep_time: 120,
    alive_time: NOW - 900,
    remark: '',
    worker: 'http-01',
    online: false
  }
]

// 会话树夹具：直连入口 + 一个内网子级 + 另一台直连主机。
export const hostTree = [
  {
    ...hosts[0],
    entry: 'direct',
    children: [
      {
        id: 'host-leaf-01',
        hostname: 'WIN-LEAF-01',
        username: 'Administrator',
        os_version: 'Windows 10 22H2',
        os_type: 'windows',
        cpu: 'amd64',
        code_type: 'x64',
        local_ip: '未知',
        remote_ip: '203.0.113.9',
        current_process: '5566',
        caps: 'proc_list_v2,proc_kill_v1',
        sleep_time: 60,
        alive_time: NOW - 30,
        remark: '内网测试机',
        worker: 'http-01',
        online: true,
        entry: 'lateral',
        entry_addr: '192.168.1.30',
        lateral: {
          link_id: 'link-0001',
          parent_host_id: 'host-win-01',
          root_host_id: 'host-win-01',
          depth: 1,
          transport: 'smb',
          direction: 'bind',
          state: 'active'
        },
        lateral_parent: {
          id: 'host-win-01',
          hostname: 'WIN-DEV-01',
          local_ip: '192.168.1.20',
          username: 'Administrator',
          os_type: 'windows',
          online: true
        },
        lateral_link: {
          link_id: 'link-0001',
          technique: 'psexec',
          transport: 'smb',
          direction: 'bind',
          state: 'active',
          target_addr: '192.168.1.30'
        },
        matched: true,
        context: false
      }
    ]
  },
  {
    ...hosts[1],
    entry: 'direct',
    children: []
  }
]

export const overview = {
  stat: {
    worker: {
      total: 5,
      online: 4,
      offline: 1,
      byKind: { listener: 1, pty: 1, file: 1, nc: 1, proxy: 1 }
    },
    host: { total: 2, online: 1, offline: 1 },
    session: 2,
    command: { today: 3, total: 42 },
    build: 6
  },
  osDist: { windows: 1, linux: 1 },
  trend: {
    days: ['11-11', '11-12', '11-13', '11-14', '11-15', '11-16', '11-17'],
    hostsUp: [1, 1, 2, 2, 2, 2, 2],
    cmdCount: [3, 5, 2, 8, 6, 9, 3]
  },
  unavailable: [],
  updatedAt: NOW
}

export const sysinfo = {
  available: true,
  error: '',
  master: { ip: '127.0.0.1', uptime: '12 天 3 小时' },
  cpu: { model: 'Intel Xeon E5-2680 v4', cores: 8, threads: 16, used: 23.4 },
  mem: { used: 8192, total: 32768 },
  disks: [{ mount: '/', used: 42, total: 100 }],
  net: { rx: 1.2, tx: 0.3, iface: 'eth0' },
  processes: [
    { pid: 1, name: 'systemd', cmd: '/sbin/init', user: 'root', cpu: 0.1, mem: 0.2 },
    { pid: 812, name: 'master', cmd: './master', user: 'root', cpu: 4.2, mem: 1.8 }
  ]
}

export const ncHosts = [
  {
    id: 'nc-1',
    remote_ip: '198.51.100.7',
    remote_port: 50123,
    listen_port: 4444,
    connected_at: NOW - 300,
    alive: true,
    remark: '反弹会话',
    occupied_by: ''
  },
  {
    id: 'nc-2',
    remote_ip: '198.51.100.8',
    remote_port: 50124,
    listen_port: 4445,
    connected_at: NOW - 7200,
    disconnected_at: NOW - 3600,
    alive: false,
    remark: '历史记录',
    occupied_by: ''
  }
]

export const forwards = [
  {
    id: 'fwd-1',
    worker: 'proxy-01',
    listener_worker: 'http-01',
    host_id: 'host-win-01',
    host_name: 'WIN-DEV-01',
    host_ip: '192.168.1.20',
    host_os: 'windows',
    target: '127.0.0.1:3389',
    listen_port: 20001,
    public_addr: '10.10.0.15:20001',
    status: 'forwarding',
    control_connected: true,
    active_conns: 2,
    bytes_in: 10240,
    bytes_out: 20480,
    created_at: NOW - 1800,
    created_by: 'admin',
    remark: 'RDP',
    last_error: ''
  }
]

export const syncFiles = [
  {
    id: 'sync-1',
    filename: 'loot.zip',
    path: 'sync/2026/11/loot.zip',
    size: '2.4 MB',
    sync_file_time: NOW - 600
  }
]

export const plugins = [
  {
    id: 'plugin-1',
    pluginname: 'whoami',
    filename: 'whoami.o',
    filetype: 'bof',
    executor: 'windows',
    version: '1.0',
    author: 'red',
    descript: '打印当前用户',
    manifest: { arch: 'x64', entry: 'go', args: [] },
    plugin_time: NOW - 7200
  },
  {
    id: 'plugin-2',
    pluginname: 'recon',
    filename: 'recon.elf',
    filetype: 'elf',
    executor: 'linux',
    version: '1.0',
    author: 'red',
    descript: '',
    manifest: null,
    plugin_time: NOW - 3600
  }
]

export const trojans = [
  {
    id: 'trojan-1',
    filename: 'win-x64.exe',
    size: '3.1 MB',
    type: 'x64',
    user: 'admin',
    trojan_time: NOW - 1800
  }
]

export const storedFiles = [
  {
    id: 'file-1',
    filename: 'notes.txt',
    size: '120 B',
    user: 'admin',
    file_time: NOW - 300
  }
]

export const curlKeys = [
  { key_id: 'ck-1', username: 'admin', expires: NOW + 300, state: 'active' }
]

export const curlKeyCreated = {
  credential: 'ABCDEF0123456789ABCDEF0123456789',
  upload_url: 'http://10.10.0.12:27003/api/v1/curl/abc123?key=ABCDEF0123456789ABCDEF0123456789',
  expires: NOW + 600
}

// 凭据本条目（列表只带元数据，不带明文）。
export const credentials = [
  {
    id: 'c1',
    username: 'dom\\ops',
    kind: 'pw',
    remark: '域管',
    created_by: 'admin',
    created_at: NOW - 3600,
    last_used_at: NOW - 600,
    use_count: 3
  }
]

// 显式明文查询接口的单条应答。
export const credentialSecret = {
  id: 'c1',
  username: 'dom\\ops',
  kind: 'pw',
  secret: 'S3cret!'
}

export const taskLogs = [
  {
    id: 1,
    username: 'admin',
    type: '0xA1',
    action: '命令执行',
    summary: 'whoami',
    task_content: 'whoami',
    result: 'desktop\\administrator',
    task_time: NOW - 30
  },
  {
    id: 2,
    username: 'admin',
    type: '0xB4',
    action: '注入 Shellcode',
    summary: '注入 Shellcode · PID 4321',
    task_content: 'http://10.10.0.12:27003|/pull|secret-token|4321|abcdef',
    result: 'OK',
    task_time: NOW - 20
  },
  {
    id: 3,
    username: 'admin',
    type: '0xA8',
    action: '加载插件',
    summary: 'hostinfo（bof）',
    task_content: 'http://10.10.0.12:27003|/pull|***|bof|go|',
    result:
      'user   : DESKTOP\\administrator\r\n' +
      'host   : WIN-DEV-01\r\n' +
      'pid    : 4321\r\n' +
      'session: 1\r\n' +
      'pipe   : (direct beacon, no lateral pipe)\r\n' +
      '[VB-SCREENSHOT:png-base64 len=68]iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=[/VB-SCREENSHOT]\r\n' +
      'notepad.exe',
    task_time: NOW - 10
  }
]

export const processSnapshot = {
  format: 'v2',
  process_json: JSON.stringify({
    version: 2,
    total: 3,
    truncated: false,
    error: '',
    entries: [
      { pid: 4321, ppid: 4, name: 'beacon.exe', user: 'SYSTEM', arch: 'x64', session: 0, path: 'C:\\Users\\Public\\beacon.exe' },
      { pid: 4, ppid: 0, name: 'System', user: 'SYSTEM', arch: 'x64', session: 0, path: '' },
      { pid: 880, ppid: 4321, name: 'cmd.exe', user: 'Administrator', arch: 'x64', session: 1, path: 'C:\\Windows\\System32\\cmd.exe' }
    ]
  }),
  process_at: NOW * 1000,
  data: ''
}

export const optLogs = {
  total: 2,
  actions: [
    { value: 'host_cmd', label: '主机命令' },
    { value: 'login', label: '登录' }
  ],
  items: [
    {
      id: 1,
      username: 'admin',
      ip: '127.0.0.1',
      action: 'host_cmd',
      action_label: '主机命令',
      target_type: 'host',
      target_id: 'host-win-01',
      target_name: 'WIN-DEV-01',
      content: 'whoami',
      result: 'true',
      message: '',
      user_opt_log_time: NOW - 60
    },
    {
      id: 2,
      username: 'operator',
      ip: '10.0.0.9',
      action: 'login',
      action_label: '登录',
      target_type: 'user',
      target_id: 'operator',
      target_name: 'operator',
      content: '',
      result: 'false',
      message: '口令错误',
      user_opt_log_time: NOW - 120
    }
  ]
}

export const mcpStatus = {
  enabled: true,
  approval_ttl_seconds: 600,
  pending_count: 1,
  intercept_total: 4,
  key_count: 1,
  danger_pattern_count: 37,
  builtin_pattern_count: 36
}

// 危险命令模式清单：追加清单（逐条 + 校验结论）与内置清单（只读）。
export const mcpDangerPatterns = {
  patterns: [
    { pattern: 'mysqldump\\s+--all-databases', valid: true, error: '' },
    { pattern: 'shutdown', valid: true, error: '' }
  ],
  builtin: [
    { reason: '递归删除（rm -r/-f）', pattern: '^rm\\s+.*-[a-z]*[rf]' },
    { reason: '关机或重启（shutdown/reboot/halt/poweroff）', pattern: '^(shutdown|reboot|halt|poweroff)\\b' }
  ],
  builtin_count: 36,
  extra_count: 2,
  total_count: 38,
  max_count: 32,
  max_runes: 256,
  updated_by: 'admin',
  updated_at: NOW,
  broken: false,
  broken_reason: ''
}

export const mcpBuiltinPatterns = {
  builtin: mcpDangerPatterns.builtin,
  builtin_count: 36
}

export const mcpStats = {
  days: 7,
  total: 120,
  success: 100,
  failure: 12,
  intercept: 8,
  today: { total: 9, success: 7, failure: 1, intercept: 1 },
  trend: {
    days: ['11-11', '11-12', '11-13', '11-14', '11-15', '11-16', '11-17'],
    success: [10, 12, 8, 15, 14, 20, 21],
    failure: [1, 2, 1, 2, 2, 2, 2],
    intercept: [0, 1, 0, 2, 1, 2, 2]
  },
  ops: [
    { op_id: 'host.cmd', total: 60, success: 52, failure: 5, intercept: 3 },
    { op_id: 'host.file.list', total: 40, success: 38, failure: 2, intercept: 0 }
  ],
  updated_at: NOW
}

export const mcpKeys = [
  {
    id: 'key-1',
    remark: 'Claude Code',
    bound_username: 'admin',
    created_by: 'admin',
    created_at: NOW - 3600,
    last_used_at: NOW - 60,
    enabled: true
  }
]

export const mcpApprovals = {
  total: 1,
  items: [
    {
      id: 'ap-1',
      op_id: 'host.cmd',
      bound_username: 'admin',
      status: 'pending',
      args: { id: 'host-win-01', cmd: 'shutdown -s -t 0' },
      requested_at: NOW - 120,
      expires_at: NOW + 480,
      decided_by: '',
      message: ''
    }
  ]
}

// 监听器节点 GetBuilderMenu 的原始响应（proto JSON 形状，snake_case）。
// 页面经 normalizeBuilderMenu 归一化后再渲染，因此这里不能直接写归一化后的结构。
export const builderMenu = {
  worker: 'http-01',
  legacy_worker: false,
  message: '',
  menu: {
    menu_version: 'builder-menu/v1',
    os: 'windows',
    arch: 'amd64',
    available: true,
    target_os: {
      help: '选择载荷运行的目标操作系统；不可用项表示当前监听器不支持。',
      enabled: true,
      options: [
        {
          value: 'windows',
          label: 'Windows',
          help: '生成 Windows 目标载荷（exe 或 Windows shellcode）。',
          enabled: true,
          default_selected: true
        },
        {
          value: 'linux',
          label: 'Linux',
          help: '生成 Linux 目标载荷（elf 或 Perl 加载器）。',
          enabled: true
        }
      ]
    },
    target_arch: {
      help: '选择目标 CPU 架构；切换后菜单会按新组合重新计算可用载荷。',
      enabled: true,
      options: [
        {
          value: 'amd64',
          label: '64 位 (x86_64 / amd64)',
          help: '64 位 x86 架构。',
          enabled: true,
          default_selected: true
        },
        {
          value: '386',
          label: '32 位 (x86 / 386)',
          help: '32 位 x86 架构。',
          enabled: false,
          disabled_reason: '当前节点未安装 32 位工具链'
        }
      ]
    },
    compile_options: {
      help: '勾选编译选项；置灰项表示当前目标不支持或工具链缺失。',
      enabled: true,
      options: [
        { value: 'upx', label: 'UPX 压缩', help: '压缩体积', enabled: false, disabled_reason: '工具链缺少 upx' },
        { value: 'garble', label: 'garble 混淆', help: '混淆符号', enabled: true },
        { value: 'nocgo', label: 'nocgo', help: '禁用 cgo', enabled: true, default_selected: true },
        {
          value: 'win7',
          label: '兼容 Win7/2008R2/2012',
          help: '兼容旧版 Windows',
          enabled: true,
          default_selected: true
        },
        {
          value: 'file_transport_http',
          label: '文件传输·HTTP',
          help: '文件收发走 HTTP 数据面',
          enabled: true,
          exclusive_group: 'file_transport'
        },
        {
          value: 'file_transport_ws',
          label: '文件传输·WebSocket',
          help: '文件收发走 WebSocket 数据面',
          enabled: true,
          exclusive_group: 'file_transport',
          default_selected: true
        }
      ]
    },
    payload_generation: {
      help: '选择载荷类型后点击底部「生成载荷」，产物保存到文件管理节点的后门产物分区。',
      enabled: true,
      options: [
        {
          value: 'trojan',
          label: '生成后门',
          help: '生成可执行后门（Windows 为 .exe，Linux 为 .elf）。',
          enabled: true,
          default_selected: true
        },
        {
          value: 'shellcode',
          label: 'Windows Shellcode',
          help: '生成 Windows x64 shellcode，供 stager 与 0xB4 注入使用。',
          enabled: true,
          admin_only: true
        },
        {
          value: 'stager',
          label: 'stager 常驻载荷',
          help: '生成 C stager 加载器，运行后拉取 Windows 常驻载荷。',
          enabled: true
        },
        {
          value: 'perl',
          label: 'Linux Perl 加载器',
          help: '生成 Linux Perl 加载器，产物保存到后门产物分区。',
          enabled: false,
          disabled_reason: '仅支持 Linux 目标'
        }
      ]
    },
    special_params: {
      help: '内置 http 节点暂不使用特殊参数。',
      enabled: false,
      disabled_reason: '内置 http 节点暂不使用特殊参数',
      placeholder: '每行 key=value',
      max_length: 4096
    }
  }
}

export const roles = [
  { rolename: 'admin', description: '内置管理员', builtin: true, permissions: PERMISSIONS, user_count: 1 },
  { rolename: 'operator', description: '内置操作员', builtin: true, permissions: operatorUser.permissions, user_count: 2 },
  { rolename: 'auditor', description: '只读审计', builtin: false, permissions: ['dashboard:view'], user_count: 0 }
]

export const users = [
  { username: 'admin', rolename: 'admin', user_info_time: NOW - 86400, user_login_time: NOW - 60 },
  { username: 'observer', rolename: 'observer', user_info_time: NOW - 7200, user_login_time: NOW - 600 }
]

// 拓扑视图夹具：两台主机（父级 + 叶子）+ 一条已接入链路 + 一条待接入投递。
export const topology = {
  nodes: [
    {
      id: 'host-win-01',
      kind: 'host',
      worker: 'http-01',
      hostname: 'WIN-DEV-01',
      local_ip: '192.168.1.20',
      remote_ip: '203.0.113.9',
      os_type: 'windows',
      username: 'Administrator',
      online: true,
      remark: '',
      depth: 0
    },
    {
      id: 'host-leaf-01',
      kind: 'host',
      worker: 'http-01',
      hostname: 'WIN-LEAF-01',
      local_ip: '192.168.1.21',
      remote_ip: '203.0.113.9',
      os_type: 'windows',
      username: 'Administrator',
      online: true,
      remark: '',
      depth: 1,
      lateral: {
        link_id: 'link-0001',
        parent_host_id: 'host-win-01',
        root_host_id: 'host-win-01',
        depth: 1,
        transport: 'smb',
        direction: 'bind',
        parent_addr: '\\\\192.168.1.20\\pipe\\xtl1',
        state: 'active'
      }
    },
    {
      id: 'host-orphan-01',
      kind: 'host',
      worker: 'http-01',
      hostname: 'WIN-ORPHAN-01',
      local_ip: '192.168.1.22',
      remote_ip: '203.0.113.9',
      os_type: 'windows',
      username: 'Administrator',
      online: true,
      remark: '',
      depth: 1,
      lateral: {
        link_id: 'link-0003',
        parent_host_id: 'host-win-01',
        root_host_id: 'host-win-01',
        depth: 1,
        transport: 'smb',
        direction: 'bind',
        parent_addr: '\\\\192.168.1.20\\pipe\\xtl3',
        state: 'orphaned'
      }
    },
    {
      id: 'host-offline-01',
      kind: 'host',
      worker: 'http-01',
      hostname: 'WIN-OFFLINE-01',
      local_ip: '192.168.1.23',
      remote_ip: '203.0.113.9',
      os_type: 'windows',
      username: 'Administrator',
      online: false,
      remark: '',
      depth: 0
    },
    {
      id: 'target:http-01:link-0002',
      kind: 'target',
      worker: 'http-01',
      // 与 master 的聚合口径一致：伪节点标签是链路目标地址（SMB 取 UNC 主机部分），
      // 不是本机管道路径。
      hostname: '192.168.1.30',
      entry_addr: '192.168.1.30',
      os_type: 'smb',
      username: '',
      online: false,
      remark: 'psexec',
      depth: 0
    }
  ],
  edges: [
    {
      link_id: 'link-0001',
      worker: 'http-01',
      source: 'host-win-01',
      target: 'host-leaf-01',
      transport: 'smb',
      direction: 'bind',
      technique: 'psexec',
      state: 'active',
      depth: 1,
      last_error: '',
      created_at: NOW - 600,
      updated_at: NOW - 60,
      target_addr: '\\\\192.168.1.21\\pipe\\xtl1'
    },
    {
      link_id: 'link-0003',
      worker: 'http-01',
      source: 'host-win-01',
      target: 'host-orphan-01',
      transport: 'smb',
      direction: 'bind',
      technique: 'psexec',
      state: 'orphaned',
      depth: 1,
      last_error: 'parent link expired',
      created_at: NOW - 900,
      updated_at: NOW - 120,
      target_addr: '\\\\192.168.1.22\\pipe\\xtl3'
    },
    {
      link_id: 'link-0002',
      worker: 'http-01',
      source: 'host-win-01',
      target: 'target:http-01:link-0002',
      transport: 'smb',
      direction: 'bind',
      technique: 'psexec',
      state: 'pending',
      depth: 1,
      last_error: '',
      created_at: NOW - 30,
      updated_at: NOW - 30,
      target_addr: '\\\\192.168.1.30\\pipe\\xtl2',
      delivery: {
        state: 'accepted',
        detail: '',
        target: '192.168.1.30',
        technique: 'psexec',
        operator: 'admin',
        auto_start: true,
        accepted_at: NOW - 30,
        finished_at: 0
      }
    }
  ],
  stats: {
    hosts: 4,
    online: 3,
    offline: 1,
    leaves: 2,
    orphaned: 1,
    links: 3,
    active_links: 1,
    pending: 1,
    targets: 1,
    deliveries: 1
  },
  truncated: false,
  skipped: [],
  workers: ['http-01'],
  total_nodes: 5
}
