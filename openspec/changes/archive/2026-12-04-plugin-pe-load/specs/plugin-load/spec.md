# Spec Delta

## MODIFIED Requirements

### Requirement: 插件加载先校验后铸发凭据

master MUST 在向文件节点申请任何一次性凭据之前完成以下校验，且顺序固定为「节点 → 插件元数据 → 主机 → 参数包 → 对象存在 → 铸凭据 → 下发」：

- 目标主机存在且在线；
- `filetype=bof` 时主机 MUST 为 Windows 且 `cpu=amd64`；`filetype=elf` 时主机 MUST 为 Linux；`filetype=pe` 时主机 MUST 为 Windows、`cpu=amd64` 且 `caps` 含 `bof_pe_v1`；
- 主机 `caps` MUST 含 `file_cred_v1`；
- 插件元数据 MUST 存在且属于所选节点；
- BOF 与 PE 插件 MUST 能解析出合法 manifest，参数 MUST 能按 CS `bof_pack` 规则打包；非 BOF/PE 插件参数 MUST 为字符串。

任一校验不通过时 master MUST 返回可读错误，MUST NOT 铸发凭据、MUST NOT 下发 0xA8。

#### Scenario: 参数非法不消耗凭据

- **WHEN** BOF 请求缺少必填参数、参数类型不符或参数值越界
- **THEN** master MUST 在校验阶段拒绝
- **AND** MUST NOT 向文件节点申请 PULL 凭据
- **AND** MUST NOT 下发 0xA8

#### Scenario: 主机离线

- **WHEN** 目标主机不在线
- **THEN** master MUST 返回「主机不在线」并 MUST NOT 下发任务

#### Scenario: 平台不符

- **WHEN** 对 Linux 主机加载 BOF，或对非 amd64 的 Windows 主机加载 BOF，或对非 Linux 主机加载 ELF，或对无 `bof_pe_v1` 能力 / 非 Windows amd64 的主机加载 PE
- **THEN** master MUST 拒绝并说明目标平台要求（PE 需重新编译部署后门时 MUST 如实提示）

### Requirement: 插件对象存在性确认与单次凭据

master MUST 在下发前向所选文件节点查询 `plugin` 分区中该插件对象的存在性；对象不存在或大小不大于 0 时 MUST 拒绝下发并提示重新上传加工插件。

确认通过后 master MUST 申请绑定该对象的 PULL 一次性凭据，凭据 TTL MUST 按目标主机心跳间隔放大并限制在 900–3600 秒；master MUST 把数据面地址、凭据、文件类型、执行方式与参数按 0xA8 五段格式下发，MUST NOT 把凭据、对象 key 或参数正文写入日志。

#### Scenario: 插件对象已被删除

- **WHEN** 插件元数据存在但对象已被清理
- **THEN** master MUST 返回可读错误
- **AND** MUST NOT 铸发凭据、MUST NOT 下发 0xA8

#### Scenario: 正常加载

- **WHEN** 节点、主机、manifest、参数与对象全部校验通过
- **THEN** master MUST 铸发绑定插件对象的单次 PULL 凭据
- **AND** 下发的 0xA8 内容 MUST 为 `数据面地址|凭据|文件类型|执行方式|参数`
- **AND** BOF 与 PE 的第四段 MUST 为入口符号/导出名、第五段 MUST 为 base64(bof_pack 字节)

### Requirement: 插件清单与参数打包必须使用 SDK 的共享实现

master 与文件节点在插件链路上对 `config.json` 的解析、BOF/PE 清单的校验、CS `bof_pack` 参数打包与架构别名归一化 MUST 使用插件 SDK 提供的共享实现，主仓 MUST NOT 保留第二份实现。共享实现 MUST 与 SDK 对外暴露的同一份代码一致，插件作者 MUST 能用同一实现本地预览参数包字节。

#### Scenario: 平台侧只有一份实现

- **WHEN** 检查 master 的插件下发路径与文件节点的插件加工路径
- **THEN** 二者的清单解析、参数打包与架构归一化 MUST 调用 SDK 的共享实现
- **AND** 主仓 MUST NOT 存在等价的第二份实现

#### Scenario: 作者预览与平台下发一致

- **WHEN** 插件作者用 SDK 预览一组 BOF 参数的打包字节
- **THEN** 该字节 MUST 与 master 对同一组参数打包后写入 0xA8 第五段的内容一致
- **AND** 两端 MUST NOT 因各自维护实现而漂移
