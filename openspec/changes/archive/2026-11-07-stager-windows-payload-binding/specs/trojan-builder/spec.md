# Spec Delta

## MODIFIED Requirements

### Requirement: stager 与 windows 载荷使用固定常驻对象 key

stager 与 windows 两类载荷 MUST 使用固定的对象 key 常驻在文件节点的 shellcode 分区，其余类型 MUST 每次生成使用新的对象 key。`windows` 常驻 key MUST 保存 Windows 全量载荷，供 stager 经 `/api/v1/getcode` 拉取与 Windows 进程伪造按 key 取用；`stager` 常驻 key MUST 保存 stager 加载器产物本身，MUST NOT 被 `/api/v1/getcode` 提供。stager 的可用性依赖 `windows` 常驻载荷已生成。

#### Scenario: 连续两次生成 windows 载荷

- **WHEN** master 连续两次发起 windows 类型的载荷生成请求
- **THEN** 两次响应返回同一个固定对象 key
- **AND** 第二次生成把该固定 key 下的内容替换为新的产物
- **AND** 生成 linux 类型加载器时，响应返回的是每次都不同的新对象 key

#### Scenario: 两类固定 key 的职责

- **WHEN** master 分别生成 windows 类型载荷与 stager 类型载荷
- **THEN** windows 产物 MUST 写入 `windows` 常驻 key
- **AND** stager 加载器 MUST 写入 `stager` 常驻 key
- **AND** `/api/v1/getcode` MUST 只把 `windows` 的内容交给 stager

#### Scenario: 先生成 stager 后补 windows 载荷

- **WHEN** 操作员先生成 stager、尚未生成 windows 载荷
- **THEN** stager 加载器 MUST 仍写入 `stager` 常驻 key 并可按对象 key 下载
- **AND** 在 windows 载荷生成前，`/api/v1/getcode` MUST 返回伪装 401
- **AND** 生成 windows 载荷后，同一 stager MUST 能拉取到该载荷
