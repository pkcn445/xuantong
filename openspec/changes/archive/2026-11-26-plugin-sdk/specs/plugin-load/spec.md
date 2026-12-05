# Spec Delta

## ADDED Requirements

### Requirement: 插件清单与参数打包必须使用 SDK 的共享实现

master 与文件节点在插件链路上对 `config.json` 的解析、BOF 清单的校验、CS `bof_pack` 参数打包与架构别名归一化 MUST 使用插件 SDK 提供的共享实现，主仓 MUST NOT 保留第二份实现。共享实现 MUST 与 SDK 对外暴露的同一份代码一致，插件作者 MUST 能用同一实现本地预览参数包字节。

#### Scenario: 平台侧只有一份实现

- **WHEN** 检查 master 的插件下发路径与文件节点的插件加工路径
- **THEN** 二者的清单解析、参数打包与架构归一化 MUST 调用 SDK 的共享实现
- **AND** 主仓 MUST NOT 存在等价的第二份实现

#### Scenario: 作者预览与平台下发一致

- **WHEN** 插件作者用 SDK 预览一组 BOF 参数的打包字节
- **THEN** 该字节 MUST 与 master 对同一组参数打包后写入 0xA8 第五段的内容一致
- **AND** 两端 MUST NOT 因各自维护实现而漂移
