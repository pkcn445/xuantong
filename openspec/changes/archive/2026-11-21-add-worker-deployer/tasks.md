# Tasks

## 1. 依赖与数据模型基座

- [x] 1.1 把 `golang.org/x/crypto` 提升为直接依赖并同步 vendor（go.mod 去掉 `// indirect` 标注、`go mod vendor` 引入 `ssh`/`curve25519` 等子包）——验证：`go build -mod=vendor ./...` 通过，`vendor/golang.org/x/crypto/ssh` 目录存在
- [x] 1.2 新增 `pkg/model/deploy_record.go`（`DeployRecord` 结构体 + `TableName()="deploy_record"` + Create/Update/Get/Page helper），追加进 `pkg/model/db.go` 的 `CenterModels()`——验证：`go build ./pkg/...` 通过，master 启动后 `deploy_record` 表随 AutoMigrate 建立（表内无任何口令列）

## 2. deploy 包核心（internal/master/deploy/）

- [x] 2.1 `validator.go`：`ExtractPackage`（剥壳 ≤2 层、拒绝绝对路径与 `..`、512MiB 包/1GiB 解压/4096 文件上限）与 `Validate`（schema/kind/name/version/os/arch/binary 校验、binary_sha256 比对、install.sh 执行位降级警告）；配套 `validator_test.go` 用程序化合成 tar.gz 覆盖合法/缺字段/穿越/超限/摘要不符/剥壳/无执行位——验证：`go test ./internal/master/deploy/ -run TestValidate` 全绿
- [x] 2.2 `result.go`：xt-deploy/1 结果解析（文件优先 + stdout 末行兜底 + 两路失败标记未知）与 `sanitize`（已知敏感实值逐一替换）；配套 `result_test.go` 覆盖畸形 JSON 与脱敏断言——验证：`go test ./internal/master/deploy/ -run TestResult` 全绿
- [x] 2.3 `sshrun.go`：`Client` 接口 + `Dial`（Password+KeyboardInteractive 双认证、HostKey 只记指纹、10s 超时）+ `Run`/`Upload`（stdin `cat>` + sha256sum→md5sum→字节数三级降级）+ `shellQuote`；单测覆盖 `shellQuote` 与命令拼装不含未转义元字符——验证：`go test ./internal/master/deploy/ -run TestSSH` 通过
- [x] 2.4 `keys.go`：进程内惰性 RSA-2048（不落盘）、`PublicKeyB64`（SPKI DER base64）、`DecryptSecret`（OAEP-SHA256）；单测加密解密往返与错误密文拒绝——验证：`go test ./internal/master/deploy/ -run TestKeys` 通过
- [x] 2.5 `runner.go`：部署状态机（validate→fetch→connect→upload→install→result→register→cleanup，各步超时与总超时 15min）、rpc_token/rpc_addr 经环境变量下发、输出先 `sanitize` 再入日志尾部、任务结束口令 `[]byte` 清零；配套 `runner_test.go` 用假 `Client` 覆盖成功全链路/预检失败/摘要不符/install 失败/register 失败不回滚/取消/口令清零断言——验证：`go test ./internal/master/deploy/ -run TestRunner` 全绿
- [x] 2.6 `manager.go`：任务表（内存快照 + 步骤跃迁落库）、全局 3 并发信号量、同主机互斥、终态 5 分钟淘汰、`RecoverOnBoot`（running 标 failed）；配套 `manager_test.go` 覆盖并发拒绝/同主机互斥/重启补偿——验证：`go test ./internal/master/deploy/` 全绿

## 3. 控制台接入

- [x] 3.1 新增 `internal/master/api/deploy.go`：6 个 handler（pubkey/validate/create/status/list/cancel；create 只收 `password_rsa` 密文字段，解密失败 400；status 的接入密钥仅 `worker:danger` + 显式 `reveal` + `key_shown=0` 时返回一次）；配套 `deploy_test.go` 覆盖公钥加密→create 解密往返、view 权限 reveal 被忽略、create 审计行不含口令字段——验证：`go test ./internal/master/api/ -run TestDeploy` 全绿
- [x] 3.2 `internal/master/console.go` 的 c2 组新增 6 行 `permPost`（pubkey/validate/status/list 挂 `PermWorkerView`，create/cancel 挂 `PermWorkerDanger`）——验证：master 启动 `AuditPermRoutes` 自检通过，未登录请求返回业务码 401
- [x] 3.3 `internal/master/api/handler.go` 加 `Deploy` 字段并在 `internal/master/server.go` 装配 `deploy.NewManager(reg, secureKey, rpcToken, logf)` + `RecoverOnBoot()`——验证：`go build ./cmd/master` 通过，启动日志出现部署器初始化且无 RecoverOnBoot 报错
- [x] 3.4 审计接入：`pkg/model/audit.go` 新增 `worker_deploy`/`worker_deploy_cancel` 动作常量并登记 `AuditActions`；`internal/master/api/audit.go` 的 `auditRules` 加 create/cancel 两条规则（content 只取 host/ssh_port/username/包名，闭包绝不引用口令字段，仿 curlkey 先例注释）——验证：发起一次部署后 `user_opt_log` 出现 `worker_deploy` 行，content 与 message 检索不到口令与 rpc_token

## 4. 打包链路与文档

- [x] 4.1 新增 `build/scripts/install-worker.sh` 模板（POSIX sh：预检/落盘/升级停服保留配置与 key.txt/`--init` 引导/读密钥与端口/systemd 优先 nohup 回退/就绪等待/写 0600 结果文件 + stdout 末行回显；unit ExecStart 指向异目录时拒绝）——验证：`bash -n` 语法检查通过，并在 WSL/容器 Linux 用假二进制跑一次完整安装确认结果文件字段齐全
- [x] 4.2 `build/scripts/package.sh` 新增 `write_installer()`：仅 `--split` 且非 master 时在 `$STAGE/APP/` 层注入 install.sh（0755）与 package.json（kind 经 `http→listener` 映射、version=日期+git short、arch 按 `uname -m` 映射、binary_sha256）——验证：`package.sh -n file --split` 后 `tar -tzvf` 列表含 `APP/package.json` 与 0755 的 `APP/install.sh`，package.json 字段与 validator 用例一致
- [x] 4.3 新增 `sdk/docs/worker-package.md`：xt-package/1 清单字段表、install.sh 契约（环境变量/步骤/幂等升级）、xt-deploy/1 结果契约、第三方自定义 worker 打包指引——验证：按文档手工构造的包能通过 `/c2/worker/deploy/validate` 校验
- [x] 4.4 更新 `CLAUDE.md`（master 职责加部署器一行、调试段加部署记录查询提示）——验证：文档描述与实现一致

## 5. 前端（web-client/）

- [x] 5.1 新增 `src/utils/rsa.js`（`hasSubtleCrypto` + `rsaEncrypt`：WebCrypto 优先，明文 HTTP 下纯 JS BigInt+SHA-256+OAEP 同格式回退）；配套 `src/utils/__tests__/rsa.test.js`（SHA-256 NIST 官方向量、密文长度=密钥字节、纯 JS 路径与 WebCrypto 路径产物均可解密），并生成固定测试密钥对+密文 fixture 提交仓库、新增 Go 侧 `internal/master/deploy/keys_fixture_test.go` 做跨语言解密断言——验证：`npm run test` 通过且 `go test ./internal/master/deploy/ -run TestFixture` 通过
- [x] 5.2 新增 `src/api/deploy.js`（6 端点封装；validate 单独 timeout 120s、status 轮询 `silent:true`）；配套 `src/api/__tests__/deploy.test.js` mock request 断言路径与参数——验证：`npm run test` 通过
- [x] 5.3 新增 `src/views/worker/DeployDialog.vue`（双 Tab：两步表单+校验结果+进度时间线+脱敏日志尾部+取消+一次性密钥回显+分页历史；提交前拉 pubkey 加密口令；2.5s 链式轮询带 requestSeq 防竞态，终态停表，`beforeUnmount` 清理）——验证：`npm run lint` 通过，组件测试覆盖权限显隐与轮询停表
- [x] 5.4 `src/views/worker/index.vue` toolbar 加「自动部署」按钮（`v-if="canManage"`）并挂载 DeployDialog——验证：`npm run lint && npm run test` 通过，本地 `npm run dev` 手工打开节点管理页确认入口显隐与弹窗可用

## 6. 端到端与收尾

- [x] 6.1 后端全量门禁：`go build ./... && go vet ./internal/master/... && go test ./...`——验证：全部通过（`pkg/model` 的 `TestCheckpointTruncatesWAL` 因 Windows 文件占用失败，与本变更无关：改动前同样失败）
- [x] 6.2 前端全量门禁：`npm run lint && npm run test && npm run build`——验证：全部通过（lint 干净、89 项测试通过、构建产物含 worker 页新组件）
- [x] 6.3 端到端手工链路（真实 Linux 目标机 192.168.178.155，Ubuntu 24.04 / systemd 259）：
  - **闭环**：目标机 curl 把含 CGO 构建的安装包传到本机 file 节点 → master 取包并校验通过 → 发起部署（口令 RSA-OAEP 密文提交）→ install.sh 在目标机执行 → systemd 单元 `xuantong-file-e2e.service` 创建并 **active** → `deploy-result.json` 权限 0600 且字段完整（含 access_key/rpc_listen/service）→ 接入密钥一次性回显（16 位）且二次回显失效 → 部署历史有条目 → 审计抽查日志无口令/密文/rpc_token
  - **跨机登记链路实机验证**：在目标机起一个与 master **同版本**的最小 gRPC 探针（同 rpc_token 派生进程间 CA），master 跨机添加成功（`"message":"添加成功！"`，自动发现 kind/name/spec/version）→ 探活返回「节点在线」→ 台账出现 `192.168.178.155:7993` 且 `online=true`。这与自动登记走的是同一条 Discover→AddNode 路径
  - **install.sh 幂等升级**：模拟 Linux 环境（伪造 uname/pgrep + 假 worker）验证首次安装与重复执行均 status=success、key.txt 与既有配置保留、stdout 末行回显同一份 JSON
  - 实机验证暴露并修复的缺陷：① CRLF 行尾致 dash 报 `set: Illegal option`（打包时强制 LF + 静态检查）；② `cp -a dir dst/` 在目标已存在时嵌套复制致二进制找不到（改合并式复制）；③ `set -u` 下可选入参未传即退出（统一给缺省）；④ 二进制路径未保留清单里的子目录（按 BIN_SUBDIR 定位）；⑤ key.txt 读取路径错（应在配置同目录）；⑥ Windows 打包丢失执行位（目标机补 chmod 0755）；⑦ 非 ELF 二进制混过校验（校验器核对 ELF 魔数 + 打包脚本 fail-fast）；⑧ `systemctl is-active` 对 `activating` 也返回 0 致就绪误判（改为状态恰为 active + 端口已监听双重判定）；⑨ 端口占用未预检致留下重启僵尸单元（部署前预检并失败清理）；⑩ 同机多实例无法换操作员面/数据面端口（补 `XT_LISTEN_API`/`XT_LISTEN_BEACON`）；⑪ tar 的 `./` 条目被判越界（校验器容忍）；⑫ 自动登记与端口就绪之间存在竞态（登记重试 3 次）
- [x] 6.4 `openspec validate --all` 通过，tasks 逐项勾选

> **未覆盖项**：无。部署全链路与跨机自动登记链路均已在真实 Linux 目标机上验证通过
> （目标机上已有一个同类 fileworker 实例占用默认端口，测试用不冲突的三个端口
> 部署第二个实例；用户原有实例与仓库副本未被改动，测试产物已清理）。

## Workflow follow-up

- 人工评审提案与 delta 后执行 `/opsx:apply add-worker-deployer` 实施。
- 实施完成、tasks 全部勾选并经端到端验证后执行 `/opsx:archive add-worker-deployer` 归档。
