# Spec Delta

## ADDED Requirements

### Requirement: Linux 插件对象全内存拉取

Linux 后门处理非 BOF 的 0xA8 任务时 MUST 经数据面下标 1 按对象 key 拉取插件对象到内存，MUST NOT 把插件对象写入任何文件系统路径（临时目录、当前工作目录或可执行文件均不允许）。单个插件对象 MUST 不超过 16 MiB；分片下标或分片长度越界 MUST 视为失败，MUST NOT 用越界数据覆盖或扩展内存缓冲。拉取完成后 MUST 关闭数据面连接。

#### Scenario: 内存拉取而不落盘

- **WHEN** Linux 后门收到内容为 `地址|对象key|elf|执行方式|参数` 的 0xA8
- **THEN** 后门 MUST 通过数据面下标 1 按对象 key 拉取完整插件对象到内存
- **AND** MUST NOT 在目标机文件系统中创建插件文件
- **AND** MUST NOT 在拉取阶段消耗一次性 token

#### Scenario: 超限对象被拒绝

- **WHEN** 文件节点回报的插件对象总大小超过 16 MiB，或分片下标指向缓冲之外
- **THEN** 后门 MUST 回报可读的失败原因
- **AND** MUST NOT 执行任何插件字节

#### Scenario: 拉取失败不执行

- **WHEN** 数据面连接失败、分片为空或对象不存在
- **THEN** 后门 MUST 回报具体的拉取失败原因
- **AND** MUST NOT 创建 memfd 或启动子进程


### Requirement: 以 memfd_create 承载并经文件描述符路径执行

后门 MUST 使用 `memfd_create` 创建匿名内存文件并把插件对象字节完整写入该文件描述符，再把该描述符以确定的下标（fd 3）传给子进程，以 `/proc/self/fd/3` 作为可执行路径启动子进程。该路径 MUST 在 exec 时解析到 memfd 本身，MUST NOT 依赖临时路径、`/dev/shm`、`O_TMPFILE` 或任何具名文件。执行 MUST 不要求 cgo、`dlopen` 或动态链接后门。

执行方式 MUST 保持既有语义：`sh` 与 `bash` MUST 以对应解释器执行该 fd 路径并把参数串拼接在其后；其它执行方式 MUST 直接 exec 该 fd 并把参数作为子进程参数传入；`shellcode` 执行方式 MUST 继续回报“不支持”。执行结束（无论成功、失败或超时返回）后 MUST 关闭 memfd 描述符，MUST NOT 遗留打开的描述符。

#### Scenario: 默认执行方式

- **WHEN** 执行方式为空或为未知值，且插件对象是合法的 Linux ELF
- **THEN** 后门 MUST 以 `/proc/self/fd/3` 为可执行路径启动子进程
- **AND** MUST 把参数作为该子进程的参数传入
- **AND** 子进程 MUST 是独立进程，插件崩溃 MUST NOT 终止后门

#### Scenario: 解释器执行方式

- **WHEN** 执行方式为 `sh` 或 `bash`
- **THEN** 后门 MUST 以对应解释器执行 memfd 路径并把参数串拼接在其后
- **AND** MUST NOT 把插件对象写入磁盘供解释器读取

#### Scenario: 解释器执行方式不再支持

- **WHEN** 执行方式为 `shellcode`
- **THEN** 后门 MUST 回报该执行方式不受支持
- **AND** MUST NOT 启动子进程


### Requirement: 执行失败必须可见且不得回落落盘

`memfd_create`、写入、exec 任一步失败时，后门 MUST 回报包含失败原因的可读结果，MUST NOT 静默成功。若 `memfd_create` 失败或 exec 返回“权限不足/操作不允许”，结果 MUST 提示目标内核可能启用了 `vm.memfd_noexec` 或等价策略。任何失败路径 MUST NOT 退化为把插件写入磁盘后执行。

#### Scenario: 内核禁止 memfd 执行

- **WHEN** 目标内核的 `vm.memfd_noexec` 策略拒绝执行 memfd
- **THEN** 后门 MUST 回报包含该策略可能原因的可读失败信息
- **AND** MUST NOT 创建临时文件来替代执行

#### Scenario: 子进程非零退出

- **WHEN** 插件子进程以非零状态退出
- **THEN** 后门 MUST 回报退出状态与已捕获的标准输出或标准错误
- **AND** 后门自身 MUST 继续按心跳节奏运行


### Requirement: Linux 后门上报无文件加载能力

Linux 后门 MUST 在上报主机信息的 `caps` 串中包含 `linux_memfd_v1`。该标识 MUST 仅表示后门具备内存拉取与 memfd 执行能力，MUST NOT 改变任务类型、路由下标或结果匹配方式。未上报该标识的旧后门 MUST 被视为不具备该能力；master 与前端 MUST NOT 因缺少该标识而拒绝既有的非 BOF 插件任务。

#### Scenario: 新 Linux 后门上报能力

- **WHEN** 新编译的 Linux 后门上线
- **THEN** `caps` MUST 包含 `linux_memfd_v1`
- **AND** MUST 同时保留既有的 `proc_list_v2`、`proc_kill_v1` 等能力标识

#### Scenario: 旧后门仍可加载插件

- **WHEN** 未上报 `linux_memfd_v1` 的旧 Linux 后门收到 elf 插件任务
- **THEN** 该后门 MUST 按原有落盘方式执行并回报结果
- **AND** master MUST NOT 因缺少 `linux_memfd_v1` 而拒绝下发
