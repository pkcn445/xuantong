export const menu = {
  targetOs: {
    help: '目标操作系统',
    options: [
      { value: 'windows', label: 'Windows', enabled: true, help: 'Windows x64' },
      { value: 'linux', label: 'Linux', enabled: true, help: 'Linux x64' }
    ]
  },
  targetArch: {
    help: '目标架构',
    options: [{ value: 'amd64', label: 'x64', enabled: true, help: '64 位' }]
  },
  compileOptions: {
    help: '编译选项',
    options: [
      { value: 'garble', label: 'Garble 混淆', enabled: true, help: '混淆符号' },
      { value: 'upx', label: 'UPX 压缩', enabled: false, help: '压缩体积', disabledReason: '工具链缺少 upx' },
      {
        value: 'file_transport_http',
        label: '文件传输·HTTP',
        enabled: true,
        help: '文件收发走 HTTP 数据面',
        exclusiveGroup: 'file_transport'
      },
      {
        value: 'file_transport_ws',
        label: '文件传输·WebSocket',
        enabled: true,
        help: '文件收发走 WebSocket 数据面',
        exclusiveGroup: 'file_transport',
        defaultSelected: true
      }
    ]
  },
  payloadGeneration: {
    help: '载荷生成',
    options: [
      { value: 'exe', label: 'Windows EXE', enabled: true, help: '生成可执行文件' },
      { value: 'shellcode', label: 'Shellcode', enabled: true, help: '生成 shellcode', adminOnly: true }
    ]
  },
  specialParams: { enabled: true, help: '特殊参数', placeholder: 'key=value', maxLength: 256 }
}

export const form = { os: 'windows', arch: 'amd64', compileOptions: [], specialParams: '' }
