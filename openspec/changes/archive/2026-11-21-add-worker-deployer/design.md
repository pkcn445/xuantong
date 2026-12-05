# Design

## Context

见 proposal.md 的 Why。与设计相关的既有事实：

- master→worker 的 gRPC TLS 证书链由部署级 `rpc_token` 经 HKDF 派生的进程间 CA 校验（`sdk/rpc/tls.go`）——新节点的 `rpc_token` 不与 master 一致时，添加节点的状态探测必然失败（`x509` 证书链错误）。master 自身持有 `rpc_token`，部署链路可将其下发。
- 五类 worker 的 `--init` 是幂等离线引导（生成/补齐配置与 `key.txt` 后退出），支持 `--name/--rpc-listen/--rpc-addr/--rpc-token` 覆盖；正常首启也会自动生成。worker 配置的 `rpc_addr` 缺省回落 `127.0.0.1:<rpc_listen>`，跨机部署必须覆盖为可达地址。
- 控制台默认明文 HTTP（`console-transport` 规格：加密由运维显式开启），且浏览器 `crypto.subtle` 仅在 secure context（HTTPS 或 localhost）可用——前端加密不能只依赖 WebCrypto。
- 既有取包与登记设施：master 可经 `Registry.CallFile` 调 FileWorkerService 的 `StatObject/GetObject(stream)`；节点登记走 `Registry.Discover → AddNode`（upsert）。`--split` 分节点包 tar 根为单层 `./APP` 外壳。

## Goals / Non-Goals

**Goals**

- 操作员从选包到节点入台账全程零人工介入目标机；包标准公开，第三方 worker 可自制安装包。
- 口令与部署级令牌的暴露面最小化：口令全程密文/内存态，令牌只经 SSH 会话到目标机。
- 部署失败在每一步都有结构化、可读、可检索的原因；任务可观测（时间线+日志尾部）。

**Non-Goals**

- 不支持 Windows 目标机（install.sh 语义即 Linux；Windows 部署另立提案）。
- 不做 sudo 提权：SSH 用户须对安装目录有写权限；root 与否只影响服务化方式。
- 不做公钥/agent 认证、已知主机库与 HostKey 强校验（见 D3）。
- 不做断点续传、批量多目标并行部署、部署产物版本管理与回滚。
- 不新增存储桶、权限点、MCP 工具（部署含口令凭证流，不进 AI 路径）。
- 部署器不负责跨进程密钥对齐：`rpc_token` 之外（beacon `keys.key`、`dp_secret`）沿用各 worker 缺省值；自定义密钥部署由部署者按部署约定手编目标机配置（与手工部署一致）。
- 不改动 `worker-registry` 语义：自动登记是对既有添加节点路径的又一次调用，不是新的台账写路径。

## Decisions

### D1 SSH 客户端：x/crypto/ssh + 会话 stdin 上传，不引 sftp

`golang.org/x/crypto` 已是仓库间接依赖，只需提升为直接依赖并同步 vendor/（新增 `ssh`、`curve25519` 等子包）。上传用 SSH 会话把本地文件流接到远端 `cat > /tmp/<随机名>`，随后远端 `sha256sum` 与本地摘要比对（无该工具时降级 `md5sum`，再降级字节数比对并在结果中注明）。

*为什么不引 `github.com/pkg/sftp`*：上传是单文件顺序写，sftp 子协议换不来额外能力，却新增一个第三方模块与 vendor 面；仓库一贯倾向最小依赖（MCP 协议层同样是手写）。代价：进度只能按已写字节上报（够用），无远端随机读（不需要）。

### D2 口令加密：RSA-OAEP(SHA-256) + 前端双实现，后端只收密文

master 进程内惰性生成 RSA-2048 密钥对（仅内存，重启轮换），公钥以 SPKI DER + base64 下发；后端部署接口**只接受**密文字段，从根上杜绝明文口令进请求体。前端 `rsaEncrypt` 双实现、同一密文格式：

- `crypto.subtle` 可用（HTTPS/localhost）→ WebCrypto；
- 明文 HTTP 下（secure context 限制必然命中）→ 纯 JS 回退：BigInt 模幂 + 自实现 SHA-256/OAEP/MGF1（仅加密方向，零 npm 依赖）。

*为什么自己写而不是加 jsencrypt 依赖*：jsencrypt 只做 PKCS#1 v1.5（较弱填充）且引入供应链面；OAEP 加密方向实现面窄（无解密 oracle），用 NIST 官方向量测 SHA-256、用固定测试密钥对 + 前端生成密文的 fixture 由 Go 测试解密做跨语言交叉验证。诚实声明：Go 侧口令持 `[]byte`、线程结束逐字节清零是尽力而为——途中转成 string 的副本无法真正清零，设计上把口令的生命周期压到最短（解密后只进部署线程闭包）。

### D3 HostKey 不校验，记录指纹回显（TOFU-lite）

部署目标机常是临时开的 VPS/容器，无既有指纹基础设施；强校验（known_hosts）会让首次部署全部失败。选择：不校验、不阻断，但把 `SHA256:<指纹>` 写入部署记录与结果供操作员人工比对。*代价*：主动中间人可截获部署流量（不含口令明文——口令在 SSH 通道内，中间人若在 SSH 层则是完整会话劫持，属该取舍接受的残余风险）。生产环境缓解：运维对高价值目标先人工核对指纹。

### D4 接入密钥一次性回显（显式 reveal + key_shown 置位）

密钥密文存 `deploy_record.key_cipher`（复用 `secure_key` AES）。回显条件三重叠加：持有 `worker:danger` + 请求显式 `reveal=1` + 记录 `key_shown=0`；返回即置位，之后永不再出。*为什么不随状态接口直接返回*：轮询会话会在终态瞬间把密钥"消费"给任何打开着的浏览器标签页；显式动作把泄露面收窄到操作员的一次点击。

### D5 安装包标准：剥壳解析 + 自家包在 APP 层注入

校验器解包后若根下无 `package.json` 且只有唯一子目录，则下钻（最多 2 层）——兼容自家 `--split` 包的 `./APP` 外壳与第三方的任意单层包裹。`package.sh` 仅在 `--split` 且非 master 时在 APP 层注入 `install.sh` + `package.json`（`kind` 用**台账类别**，打包短名 `http` 映射为 `listener`；`arch` 按构建机 `uname -m` 映射，`XT_PACKAGE_ARCH` 可覆盖；`version` 取日期+git short）。合包与 master 包不注入：一个标准包只描述一个节点。

### D6 部署结果双通道 + 实值脱敏

`install.sh` 把结果 JSON 同时写文件（0600）与 stdout 末行；master 优先读文件、失败从末行兜底。`--init` 的启动摘要本身会把 16 位密钥打进 stderr，故安装输出回传后先对**已知敏感实值**（口令、rpc_token、接入密钥）逐一替换再进入日志尾部/落库/响应——脱敏按实值匹配而非模式匹配，避免误伤与漏网。

### D7 自动登记失败不回滚，登记复用既有路径

部署成功即视为交付：注册（Discover→AddNode）失败只记 `register_error` 并引导手动添加（表单预填密钥），绝不停掉已启动的服务——SSH 可达而 gRPC 端口未放行是真实高频场景。登记代码路径与手动添加完全相同（`worker-registry` 规格的"除添加节点与探活外不得经其他路径写台账"不受影响）。

### D8 部署级令牌与地址的下发面

`rpc_token`、`XT_NAME/XT_RPC_LISTEN/XT_RPC_ADDR` 全部经 SSH 会话环境变量传给 `install.sh`（`rpc_token` 随 `--rpc-token` 参数传给 `--init`，argv 在目标机 `ps` 可见的窗口为秒级）；安装包本身不含任何密钥。`rpc_addr` 由 master 用 SSH 目标地址拼好下发，避免新节点自述不可达地址。

### D9 任务模型：内存态跑、跃迁落库、重启补偿

并发=全局 3 + 同主机互斥 1（超出返回占用提示）；总超时 15 分钟。轮询读内存快照（不打 DB），步骤跃迁时才写 `deploy_record`；终态 5 分钟后从内存淘汰，历史查库。master 重启时把 running 记录批量标 failed 并注明"目标机状态未知，请人工检查"——远端清理靠 install.sh 自身的 `trap rm -rf` 与超时自毁。

### D10 服务化：systemd 优先、自管回退、幂等升级

root 且有 systemd → 写 `xuantong-<name>.service`（`Restart=always`，WorkingDirectory=应用目录，与 `deploy/start.sh` 的相对 CWD 语义一致以保住 fileworker 的 `data/` 存储根）；否则 nohup + pgrep 看护循环。重复部署=升级：停服、换二进制与素材、**保留配置/key.txt/data**（节点身份不变，登记 upsert 天然契合）。既有 unit 的 ExecStart 指向别的目录时拒绝（防误覆盖他人服务）。

## Risks / Trade-offs

- [TOFU 不防主动中间人] → 指纹回显供人工比对；文档建议高价值目标预核对。
- [纯 JS OAEP 实现缺陷] → NIST 向量 + 固定密钥对的跨语言 fixture 测试；实现仅加密方向，无解密 oracle 风险。
- [明文 HTTP 下密文可被重放] → 重放需同时持有效会话令牌（与登录口令同信道同暴露面）；OAEP 随机化使密文不可推理，口令本体不泄露。彻底解法是开启控制台 TLS（既有能力）。
- [目标机环境差异（无 sha256sum、非 bash、磁盘布局）] → install.sh 用 POSIX sh + `LC_ALL=C`；摘要校验三级降级并注明；安装目录与 /tmp 空间预检。
- [SSH 通而 gRPC 端口不通] → 部署成功、注册失败不回滚，`register_error` + 手动添加路径兜底。
- [master 持 rpc_token 的下发面扩大] → 与手工部署等价（运维本就要把 token 写进每台机）；token 不落 master 任何日志与库。
- [口令内存清零的 Go 语言限制] → `[]byte` 清零 + 缩短生命周期；string 副本无法真正清零，如实接受。
- [部署期间目标机半完成状态（取消/超时）] → 远端临时目录自毁 + 终态提示人工确认；不做自动回滚（无法可靠判定已起服务归属）。

## Migration Plan

- 全部为新增面：`deploy_record` 随 AutoMigrate 建表，无存量数据迁移；升级 master 即得功能，五类 worker 与 fileworker 不需同步升级。
- 存量安装包（无清单）在部署器中校验不通过、给出"需用新版打包脚本产出"提示；文件管理页既有上传/下载语义不变。
- 回滚：还原 master 代码即可，`deploy_record` 表留存无害；已被部署的目标机不依赖 master 侧任何状态。

## Open Questions

- 目标机上的 `deploy-result.json` 是否在 master 成功读取后主动删除（当前设计保留、0600）——实施时定，不影响规格。
- 纯 JS SHA-256/OAEP 回退是否抽为 `web-client/src/utils/` 通用加密模块供后续口令类输入复用——实施时按代码量决定。
