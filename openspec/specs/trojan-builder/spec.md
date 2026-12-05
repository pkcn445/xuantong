# 植入端二进制生成

## Purpose

本能力定义把后门源码模板编译成可投放植入物（可执行文件、shellcode、加载器）的完整链路。http_bind_worker 负责模板拷贝、配置注入、编译、后处理与产物封装，产物统一推送到所选 fileworker 的对象分区，master 只负责编排请求并传递结果。它负责"把源码变成产物并送达文件节点"，不负责后门上线后的主机管理、任务队列与结果回报，也不负责文件直传一次性 token 的铸造与消费——那些分属其他能力。

## Requirements

### Requirement: 生成走模板拷贝到临时目录再编译的固定流程

http_bind_worker 生成植入端二进制时 MUST 先把本节点所配指令传输协议与目标系统对应的后门源码模板整体拷贝到一个以纳秒时间戳命名的独立临时目录，在临时目录内写入本次编译的配置，再在临时目录内执行编译，产物写入独立的产物目录。

#### Scenario: 为 linux 目标生成一次植入端

- **WHEN** master 通过生成请求要求 http_bind_worker 编译一份 linux 植入端
- **THEN** http_bind_worker 把本节点所配协议下的 linux 源码模板整体复制到临时目录下以纳秒时间戳命名的子目录
- **AND** 编译在该临时目录内执行，产物文件落在独立的产物目录中

### Requirement: 编译产物输出路径必须是绝对路径

传给编译器的产物输出路径 MUST 是绝对路径，因为编译命令的工作目录是本次生成的临时目录，使用相对路径会把产物写进临时目录内部，造成编译"成功"却找不到产物文件。

#### Scenario: 计算产物在产物目录中的落盘路径

- **WHEN** http_bind_worker 解析产物相对产物目录的落盘路径
- **THEN** 该路径先被解析为绝对路径，再作为编译器的输出参数传入
- **AND** 编译成功后该绝对路径下确实存在产物文件

### Requirement: 编译子进程必须继承宿主进程环境变量

编译子进程的环境变量 MUST 在设定目标系统、目标架构与 cgo 开关之后追加当前进程的全部环境变量，否则编译会因找不到 HOME、构建缓存目录与 PATH 而失败。

#### Scenario: 为 windows 目标启动编译

- **WHEN** http_bind_worker 为 windows 目标启动一次编译
- **THEN** 传给编译器的环境包含目标系统、目标架构与 cgo 开关变量
- **AND** 这三个变量之后还跟有当前进程的全部环境变量

### Requirement: 生成编译必须串行化执行

http_bind_worker MUST 把所有生成请求串行化，同一时刻只允许一次编译在途，避免请求临时改写的编译配置在并发请求之间串味。

#### Scenario: 连续两次为不同文件节点生成

- **WHEN** master 连续两次为不同的 fileworker 发起植入端生成请求
- **THEN** 第二次请求必须等第一次生成完全结束后才开始
- **AND** 两次生成写入后门的数据面地址分别对应各自请求所选的文件节点

### Requirement: 数据面配置按请求临时写入并在编译后还原

每次生成请求 MUST 按请求携带的文件节点信息临时改写编译器的数据面回连地址、数据面路由与云函数回连地址，编译结束后 MUST 把这些字段还原为改写前的取值。

#### Scenario: 为两个文件节点先后生成

- **WHEN** master 先后为文件节点 A 与文件节点 B 发起两次植入端生成请求
- **THEN** 第一次生成写入后门的数据面地址是 A 的数据面地址与路由
- **AND** 第一次结束后编译器的数据面字段被还原，再由第二次请求改写为 B 的数据面地址与路由

### Requirement: 控制面与数据面路由随编译写入后门配置

写入后门配置时 MUST 同时写入控制面回连地址与端口、控制面路由数组、数据面回连地址与端口、数据面路由数组；两个路由数组 MUST 按固定下标顺序整体渲染，并带与实际条数一致的长度前缀。

#### Scenario: 写入六条控制面路由与七条数据面路由

- **WHEN** http_bind_worker 已持有 6 条控制面路由与 7 条数据面路由
- **THEN** 写入后门配置的控制面路由数组长度为 6，数据面路由数组长度为 7
- **AND** 配置中同时存在控制面与数据面的回连地址和端口

### Requirement: 配置不完整时拒绝生成

编译前 MUST 校验控制面路由以及数据面回连地址、端口与路由均非空；任一缺失 MUST 返回明确错误并终止本次生成，MUST NOT 产出配置不完整、会在运行期因下标越界而崩溃的植入物。

#### Scenario: 请求未携带可用的文件节点信息

- **WHEN** master 发起的生成请求没有携带可解析的数据面地址或数据面路由
- **THEN** 请求以失败返回，错误信息指出文件管理节点的数据面地址或路由缺失
- **AND** 产物目录中不产生任何文件

### Requirement: 编译后处理支持混淆压缩与特征抹除

http_bind_worker MUST 按请求选项对产物执行混淆与压缩：windows 目标可选启用 garble 混淆构建，可选启用 UPX 压缩，并 MUST 对最终产物执行编译特征抹除处理；任一后处理步骤失败 MUST 删除半成品并以失败返回。

#### Scenario: 为 windows 目标开启 garble 与 UPX

- **WHEN** master 为 windows 目标发起同时开启 garble 与 UPX 的生成请求
- **THEN** 编译改用 garble 以字面量混淆与随机种子方式执行
- **AND** 编译成功后对产物依次执行 UPX 压缩与编译特征抹除
- **AND** 任一后处理失败时半成品被删除，请求以失败返回

### Requirement: stager 加载器由交叉编译工具链产出

http_bind_worker MUST 用 mingw 交叉编译工具链把 stager 的 C 源码编译为加载器，MUST 在编译前把文件节点的数据面地址与端口写入源码占位符，并把交叉编译产物转换为十六进制 shellcode 文本作为待推送的载荷内容。

#### Scenario: 生成 stager 类型的载荷

- **WHEN** master 发起 stager 类型的载荷生成请求
- **THEN** http_bind_worker 先把数据面地址与端口替换进 stager 源码，再交给 mingw 交叉编译器
- **AND** 交叉编译产物被转换为十六进制文本并作为待推送的载荷内容

### Requirement: 生成产物推送到文件节点分区且响应只带对象 key

通用 `GeneratePayload` MUST 把所有产物推送 trojan 分区并登记后门产物元数据，Windows shellcode 与 stager MUST 额外推送 shellcode 分区的常驻 key。响应 MUST 只携带对象 key、文件名、大小与摘要，MUST NOT 回传产物内容。legacy 生成接口（`GenerateTrojan`/`GenerateShellcode`）随本变更移除，MUST NOT 再作为产物来源存在。

当调用方为该次推送绑定了**非常驻**的对象 key（如注入流程绑定中转分区下的本次请求独立 key）时，产物 MUST 落在凭据绑定的那个 key 下，MUST NOT 落回常驻 key；响应中的 `shellcode_object_key` MUST 回填**本次实际落地的对象 key**，MUST NOT 回填与实际落点不符的常驻 key。

#### Scenario: 生成 shellcode 并推送

- **WHEN** master 通过 `GeneratePayload` 发起 shellcode 生成且文件节点可达
- **THEN** 产物被写入所选文件节点的 trojan 分区并登记后门产物元数据
- **AND** 同一内容写入 shellcode 分区的 `windows` 常驻 key
- **AND** 响应中只有对象 key、文件名、大小与摘要，不含产物字节与下载凭证

#### Scenario: 生成植入端二进制并推送

- **WHEN** master 通过 `GeneratePayload` 发起植入端生成且文件节点可达
- **THEN** 产物被写入所选文件节点的 trojan 分区并登记后门产物元数据
- **AND** 响应中只有对象 key、文件名与体积，推送成功后本地产物文件被删除

#### Scenario: 通用生成 Windows shellcode

- **WHEN** master 通过 `GeneratePayload` 生成 Windows shellcode
- **THEN** 产物写入 trojan 分区并登记后门产物元数据
- **AND** 同一内容写入 shellcode 分区的 `windows` 常驻 key
- **AND** 响应只含对象 key、文件名、大小与摘要，不含下载凭证

#### Scenario: 通用生成 Linux 加载器

- **WHEN** master 通过 `GeneratePayload` 生成 Linux 加载器
- **THEN** 产物只写入 trojan 分区并登记后门产物元数据
- **AND** 不写入 shellcode 分区

#### Scenario: 绑定非常驻 key 时落绑定 key 并如实回填

- **WHEN** 调用方为常驻载荷那次推送绑定了中转分区下的本次请求独立对象 key
- **THEN** 该份载荷 MUST 写入绑定的独立 key 下，MUST NOT 写入 shellcode 分区的常驻 key
- **AND** 响应中的 `shellcode_object_key` MUST 等于该独立 key

### Requirement: stager 与 windows 载荷使用固定常驻对象 key

stager 与 windows 两类载荷 MUST 使用固定的对象 key 常驻在文件节点的 shellcode 分区，其余类型 MUST 每次生成使用新的对象 key。`windows` 常驻 key MUST 保存 Windows 全量载荷，供 stager 经 RAPI[5] 分段拉取取用；文件节点 MUST NOT 提供任何固定路径的免凭据取用入口，`windows` 只经路由数组里的 RAPI[5] 随机路由下发。进程注入（0xB4）与进程克隆（0xA3）MUST NOT 以无凭证的 key 取用路径获得该载荷，MUST 使用本次请求专属的、绑定到中转分区独立对象 key 的一次性 PULL 凭证取用；MUST NOT 按产物台账解析常驻对象 key。`stager` 常驻 key MUST 保存 stager 加载器产物本身，MUST NOT 被 RAPI[5] 或任何其它下载路径作为 shellcode 下发。stager 的可用性依赖 `windows` 常驻载荷已生成。

#### Scenario: 连续两次生成 windows 载荷

- **WHEN** master 连续两次发起 windows 类型的载荷生成请求
- **THEN** 两次响应返回同一个固定对象 key
- **AND** 第二次生成把该固定 key 下的内容替换为新的产物
- **AND** 生成 linux 类型加载器时，响应返回的是每次都不同的新对象 key

#### Scenario: 两类固定 key 的职责

- **WHEN** master 分别生成 windows 类型载荷与 stager 类型载荷
- **THEN** windows 产物 MUST 写入 `windows` 常驻 key
- **AND** stager 加载器 MUST 写入 `stager` 常驻 key
- **AND** 数据面 MUST NOT 存在任何固定路径入口取用这两个 key

#### Scenario: 先生成 stager 后补 windows 载荷

- **WHEN** 操作员先生成 stager、尚未生成 windows 载荷
- **THEN** stager 加载器 MUST 仍写入 `stager` 常驻 key 并可按对象 key 下载
- **AND** 在 windows 载荷生成前，RAPI[5] MUST 返回同形诱饵、stager 拉取失败退出
- **AND** 生成 windows 载荷后，同一 stager MUST 能经 RAPI[5] 拉取到该载荷

#### Scenario: 注入与克隆不借用常驻 key 取用

- **WHEN** master 编排进程注入或进程克隆
- **THEN** 载荷 MUST 经一次性 PULL 凭证取用
- **AND** MUST NOT 通过无凭证的常驻 key 路径取用
- **AND** MUST NOT 取用 shellcode 分区的常驻对象 key，注入 MUST NOT 覆盖 stager 的常驻载荷

### Requirement: 回连公网地址变更对后续编译生效

http_bind_worker MUST 在收到回连公网地址变更后立即更新编译使用的控制面回连地址与端口，使之后编译的植入端按新地址回连。

#### Scenario: 改地址后紧接着生成

- **WHEN** master 修改监听节点的回连公网地址后紧接着发起一次生成请求
- **THEN** 写入后门配置的控制面回连地址与端口是修改后的新地址
- **AND** 该变更在同一进程后续的生成中持续生效，直到再次修改

### Requirement: 编译临时目录与产物目录相互隔离

http_bind_worker MUST 把编译临时目录与产物落地目录分开，编译只在临时目录内进行；植入端二进制产物只写入产物目录，中间编译文件只存在于临时目录，临时目录 MUST 在生成结束后（含失败路径）被清理。

#### Scenario: 一次生成成功结束

- **WHEN** 一次生成成功结束
- **THEN** 临时目录下不再残留本次的模板副本与中间编译文件
- **AND** 产物目录中存在以纳秒时间戳命名、并按目标系统带 .exe 或 .elf 后缀的植入端二进制产物文件

### Requirement: 生成失败必须返回明确错误

模板缺失、编译工具链未配置、配置缺失、编译失败或产物推送失败时，http_bind_worker MUST 向调用方返回失败状态与可定位的错误原因，MUST NOT 静默返回成功或产出空文件。

#### Scenario: 目标协议没有提供源码模板

- **WHEN** 监听节点所配协议下没有可用的源码模板树
- **THEN** 请求以失败返回，错误信息指出该协议的模板树尚未提供并列出现有可用协议
- **AND** 产物目录中不产生任何文件

#### Scenario: 节点未配置编译工具链

- **WHEN** 监听节点没有装配编译工具链
- **THEN** 请求以失败返回，错误信息指出节点未配置编译工具链
- **AND** 不产生任何产物

### Requirement: stager 编译期嵌入分段拉取路由

http_bind_worker 编译 stager 时 MUST 把目标文件节点的数据面地址、端口与 RAPI[5] 分段拉取路由写入 C 源码占位符；目标数据面路由不足 7 条或取不到下标 5 时 MUST 返回明确错误并中止生成，MUST NOT 产出会访问错误路径的加载器。生成的 stager MUST 只使用该路由分段拉取，MUST NOT 内置任何固定拉取路径或回退分支。

#### Scenario: 生成带分段路由的 stager

- **WHEN** master 选择了一个已上报 7 条数据面路由的文件节点并请求生成 stager
- **THEN** 编译前的 C 源码 MUST 被替换为目标节点的地址、端口与 RAPI[5] 路由
- **AND** 产物 MUST 仍以十六进制文本推送到该文件节点的 shellcode 分区
- **AND** 生成的源码 MUST NOT 含固定拉取路径

#### Scenario: 数据面路由不足

- **WHEN** 目标文件节点的 meta 中数据面路由少于 7 条
- **THEN** http_bind_worker MUST 返回明确错误并中止生成
- **AND** MUST NOT 产出会因下标越界或错误路由而失联的 stager

#### Scenario: 旧文件节点回退

- **WHEN** stager 请求 RAPI[5] 路由但目标文件节点未挂载该通道
- **THEN** stager MUST 判定拉取失败并退出
- **AND** MUST NOT 回退到任何固定路径（文件节点不再提供固定路径入口）

### Requirement: http_bind_worker 按标准菜单键分派内置载荷

http_bind_worker MUST 按 `payload` 菜单键分派内置生成能力：`trojan` 走模板编译，`windows_shellcode`/`stager`/`linux_loader` 走对应 shellcode/加载器构建；目标系统/架构与载荷不匹配时 MUST 返回失败且不产生产物。编译仍 MUST 串行化，并按请求临时写入控制面/数据面配置后还原。

#### Scenario: 生成内置木马

- **WHEN** 请求 payload=`trojan` 且 os/arch 合法
- **THEN** 按既有模板编译流程产出可执行文件

#### Scenario: 生成不匹配的载荷

- **WHEN** 请求 payload=`linux_loader` 但目标系统为 windows
- **THEN** 请求以失败返回且不产生任何产物

### Requirement: 可注入载荷响应必须带摘要与常驻 key

通用生成返回 `artifact_role` 非空的载荷（`windows`/`stager`）时，响应 MUST 同时携带 `shellcode_object_key`、`size_bytes` 与非空 `sha256`。`shellcode_object_key` MUST 为本次实际落地的对象 key。master MUST 仅在三者齐全且该 key 合法时登记可注入产物台账；任一缺失或非法 MUST NOT 登记为可注入产物。

#### Scenario: Windows shellcode 返回可注入元信息

- **WHEN** 通用生成成功产出 Windows shellcode
- **THEN** 响应包含 `artifact_role=windows`、`shellcode_object_key=windows`、字节数与非空 SHA256

#### Scenario: 摘要缺失

- **WHEN** 响应声明了 `artifact_role` 但缺少 SHA256 或常驻 key
- **THEN** master MUST NOT 登记可注入台账

### Requirement: profile 与握手材料在编译期写入

http_bind_worker MUST 在每次生成时把 profile、RSA 公钥、beacon salt 与 TLS pin 写入后门配置。所有写入 Go 源码的字符串 MUST 使用安全转义。数据面地址与路由 MUST 仍按请求临时写入并在编译后还原。profile 缺失或非法时 MUST 中止生成，MUST NOT 产出会在运行期静默失联的植入物。

#### Scenario: 写入完整 profile

- **WHEN** worker 使用有效 profile 生成后门
- **THEN** 生成的 `config/conf.go` MUST 包含 mount prefix、method、UA/headers、信封字段、编码、padding、状态码、TLS、RSA 公钥、beacon salt 与调度参数
- **AND** 编译产物 MUST 能使用这些字段连接控制面

#### Scenario: 字符串安全转义

- **WHEN** profile 的 UA 或请求头包含引号、反斜杠或换行
- **THEN** 生成的配置 MUST 仍是合法 Go 源码
- **AND** 编译 MUST 不因字符串注入失败

#### Scenario: 非法 profile 中止生成

- **WHEN** profile 缺少 RSA 公钥、salt、TLS pin，或字段校验失败
- **THEN** 生成请求 MUST 以失败返回并指出原因
- **AND** 产物目录中 MUST NOT 产生任何文件

#### Scenario: 数据面仍按请求切换

- **WHEN** master 先后为不同文件节点生成后门
- **THEN** 数据面地址与 RAPI[7] MUST 分别对应各自请求选择的文件节点
- **AND** 编译结束后 MUST 还原为改写前的值

### Requirement: shellcode 产物使用构建级独立 BeaconSalt

http_bind_worker 编译 `windows` shellcode 载荷时，MUST 为本次构建生成一个独立的 16 字节随机 BeaconSalt 并写入该产物的后门配置，MUST NOT 复用监听器级的 BeaconSalt。由此每份 windows 产物在目标机上的 `beacon_id` 互不相同，被注入或克隆出的实例可作为独立主机上线并接受任务。监听器级 BeaconSalt MUST 继续用于常规植入端二进制产物，其身份语义不变。构建级 BeaconSalt MUST NOT 改变 `payload_salt` 与 `payload_key` 的派生方式，也 MUST NOT 影响 payload 绑定与摘要校验的既有口径。stager 载荷自身不含后门配置，其部署实例的身份继承自它拉取的 `windows` 载荷。

#### Scenario: 每次生成使用新的 BeaconSalt

- **WHEN** 同一监听器连续两次生成 `windows` 产物
- **THEN** 两次产物写入后门配置的 BeaconSalt MUST 互不相同且均非空
- **AND** 监听器配置中的 BeaconSalt MUST 保持不变

#### Scenario: 常规植入端身份不变

- **WHEN** master 生成常规植入端二进制产物
- **THEN** 该产物 MUST 继续使用监听器级 BeaconSalt
- **AND** 其 `beacon_id` 语义与本变更前一致

#### Scenario: 注入实例具备独立身份

- **WHEN** 一份 shellcode 产物被注入到目标进程或用于克隆
- **THEN** 该实例的 `beacon_id` MUST 区别于同一监听器编译出的其它产物在同一台机器上的 `beacon_id`
- **AND** 该实例 MUST 能作为独立主机上线并接受任务

#### Scenario: stager 继承 windows 载荷身份

- **WHEN** 操作员生成 stager 加载器并部署到目标机
- **THEN** stager MUST 拉取文件节点的 `windows` 常驻载荷执行
- **AND** 该实例的 `beacon_id` MUST 由该 `windows` 载荷的构建级 BeaconSalt 导出
- **AND** MUST NOT 由监听器级 BeaconSalt 导出

### Requirement: 编译能力的可观测与提示

编译能力以 `builder_v1` 特征进入台账后，控制台 MUST 在节点列表为声明该特征的监听器节点展示标识，并在后门生成器页的监听器选择处标注；生成菜单 MUST 仍是编译可用性的权威探测——特征声明只用于提前提示，MUST NOT 作为生成调用的前置阻断条件。MCP 生成类工具的描述 MUST 说明依赖具备编译能力的监听器节点。

#### Scenario: 节点列表展示编译能力

- **WHEN** 台账中某监听器节点的 features 含 `builder_v1`
- **THEN** 节点列表与后门生成器页的监听器选择处展示编译能力标识

#### Scenario: 未声明节点不阻断生成

- **WHEN** 操作员对未声明 `builder_v1` 的监听器节点拉取菜单
- **THEN** 页面照常展示菜单（缺工具链时为全禁用菜单及原因）
- **AND** 不因缺少声明而禁止选择该节点或调用生成

### Requirement: Windows 载荷可选用兼容旧系统的工具链

http_bind_worker MUST 支持为 Windows 载荷选择「兼容旧系统」的编译工具链：节点配置
`builder.go_legacy` 给出旧版 Go（≤1.21）路径，`builder.legacy_windows` 给出默认策略，
生成请求的编译选项 `legacy_windows` 可逐次覆盖。

选择规则 MUST 为：请求显式 `yes` → 用旧工具链；显式 `no` → 用默认工具链；请求未携带
该选项 → 按节点配置 `legacy_windows` 决定。**未勾选 MUST NOT 被解释为关闭**——横向叶子
不带编译选项，必须能继承节点级默认值。

旧工具链 MUST 同时作用于可执行后门与横向链路叶子（二者共用同一 Builder）。
选择旧工具链时 MUST 忽略 garble 选项（garble 绑定当前工具链，混用会产出不可控字节）。
未配置 `builder.go_legacy` 时，该编译选项 MUST 不可选（菜单置灰并给出原因），
节点不得因此拒绝生成。

#### Scenario: 节点默认开启旧系统兼容

- **WHEN** 节点配置 `builder.go_legacy` 非空且 `builder.legacy_windows=true`
- **AND** 生成请求未携带 `legacy_windows` 选项
- **THEN** 编译 MUST 使用 `go_legacy` 指向的工具链
- **AND** 产物的 PE 子系统版本 MUST 不高于 6.1

#### Scenario: 生成页显式勾选

- **WHEN** 节点 `legacy_windows=false`，生成请求携带 `legacy_windows`
- **THEN** 本次编译 MUST 使用旧工具链
- **AND** 同一请求里的 garble 选项 MUST 被忽略

#### Scenario: 横向叶子继承节点默认

- **WHEN** 节点 `legacy_windows=true`，创建横向链路编译叶子载荷
- **THEN** 叶子 MUST 用旧工具链编译（叶子请求不带编译选项）

#### Scenario: 未配置旧工具链

- **WHEN** 节点未配置 `builder.go_legacy`
- **THEN** 菜单里的 `legacy_windows` MUST 置灰并给出「未配置旧版工具链」原因
- **AND** 其余载荷生成 MUST 不受影响

### Requirement: 旧系统产物必须校验 PE 子系统版本

选择旧工具链编译时，http_bind_worker MUST 在编译产物落盘后、UPX 压缩与特征抹除之前
解析 PE 可选头的 `MajorSubsystemVersion`；版本高于 6.1 时 MUST 判定本次生成失败、
删除产物，并返回可读错误提示检查 `builder.go_legacy`。

校验 MUST NOT 修改产物字节。未选择旧工具链时 MUST NOT 做该校验。

#### Scenario: 工具链配错

- **WHEN** `builder.go_legacy` 实际指向 Go ≥1.21 的工具链
- **AND** 本次生成选择旧系统兼容
- **THEN** 生成 MUST 失败，错误信息包含实际子系统版本与 `go_legacy` 提示
- **AND** 不得把该产物推送到文件节点

#### Scenario: 正常旧工具链

- **WHEN** `builder.go_legacy` 指向 Go 1.20
- **AND** 本次生成选择旧系统兼容
- **THEN** 校验通过，产物子系统版本为 6.1
- **AND** 产物按既有流程推送并登记
