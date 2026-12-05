/**
 * 主机详情「指令执行」的快捷指令。
 *
 * 只给建议、不判断主机是否支持某条指令；真正可用性由监听器的 help 返回。
 * help 始终保留，便于操作员查看当前监听器注册的全部指令。
 */
export function quickHostCommands(isWindows, isLinux) {
  if (isWindows) {
    return [
      'shell whoami',
      'shell hostname',
      'shell ipconfig /all',
      'shell tasklist',
      'shell systeminfo | findstr /C:"OS Name"',
      'help'
    ]
  }
  if (isLinux) {
    return ['shell id', 'shell uname -a', 'shell ps aux', 'shell ip a', 'shell df -h', 'help']
  }
  return ['shell whoami', 'help']
}
