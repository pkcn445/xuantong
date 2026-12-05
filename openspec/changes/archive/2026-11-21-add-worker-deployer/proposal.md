# Proposal

## Why

五类 worker 节点目前的扩容链路是纯手工的：scp 拷包、登目标机起进程、抄终端上的 16 位接入密钥、回 master 前端手填添加——每加一台节点要四次人工介入，密钥靠人眼抄写极易出错，多机扩容与灾备重建的成本居高不下。不做这个能力的后果：横向扩容与节点替换始终是全手工链路，操作员自研的第三方 worker（SDK 已支持）也没有一条标准化的分发安装路径，定制节点「编译→打包→上传→装机→入台账」无法闭环。

## What Changes

- **新增标准安装包格式 `xt-package/1`**：tar.gz 内含 `package.json` 清单（kind/name/version/os/arch/binary/可选 binary_sha256）与 `install.sh` 自动安装脚本；`build/scripts/package.sh` 在 `--split` 分节点打包时为五类 worker 自动注入清单与安装脚本（合包与 master 包不注入），第三方开发者按 `sdk/docs/worker-package.md` 规范自制安装包。
- **新增 master 控制台「worker 自动部署器」**：操作员在节点管理页选择文件节点 file 桶里的安装包，master 先在本地校验包是否符合标准（清单/执行位/binary/摘要/防穿越/防解压超限），校验通过后经 SSH 口令登录目标 Linux 机器自动完成「上传→解压→install.sh→读部署结果」全流程，全程零人工介入目标机。
- **新增部署结果契约 `xt-deploy/1`**：install.sh 在目标机写标准格式 `deploy-result.json`（status/step/message/access_key/rpc_listen/service 等），部署器解析后向操作员返回结构化部署情况。
- **新增部署口令机密性链路**：目标机 SSH 口令由前端 RSA-OAEP(SHA-256) 加密后提交，master 用内存态私钥解密；口令只在部署线程存活、线程结束即清零，绝不落地（库/日志/审计均无口令）。
- **部署成功自动注册台账**：部署器用结果里的 gRPC 端口与 16 位接入密钥复用既有添加节点链路（Discover→AddNode upsert）自动登记，同时向操作员一次性回显接入密钥；并把与 master 一致的 `rpc_token` 经 SSH 会话写入新节点配置（进程间 CA 派生种子必须对齐，否则 master 拨号必失败）。
- **新增部署任务状态机与历史**：并发上限、同主机互斥、步骤时间线、取消、master 重启补偿；部署记录落 master 库新表 `deploy_record`（无口令列，接入密钥以密文保存）。
- **新增审计动作** `worker_deploy` / `worker_deploy_cancel`；前端节点管理页新增「自动部署」弹窗（选包→校验→填目标→实时进度→结果与历史）。

**不改任何协议面**：sdk/proto、路由下标、任务类型、token 传输位置、桶权限全部零改动——部署器只消费既有 FileWorkerService RPC（GetObject/StatObject）与既有添加节点链路；Beacons 模板零改动。

## Capabilities

### New Capabilities
- `worker-deploy`: master 侧 worker 节点自动部署器——标准安装包 `xt-package/1` 的定义与本地校验、SSH 口令自动部署、`xt-deploy/1` 部署结果回读、部署成功自动注册台账、SSH 口令全链路机密性、部署任务状态机与部署记录。

### Modified Capabilities
- `console-webui`: 节点管理页新增「自动部署」入口与部署弹窗（选包校验、目标信息、进度时间线、密钥一次性回显、部署历史），操作入口按 `worker:danger` 档位开放。
- `auth-session`: 「登录与关键操作必须落审计日志」的动作枚举加入部署发起与取消，且日志禁录清单加入目标机 SSH 口令（含密文）与部署级 rpc_token。

## Impact

- **进程**：仅 master 变更（新增 `internal/master/deploy/` 包、控制台 6 条新路由 `/api/v1/c2/worker/deploy/*`、master 库新表 `deploy_record`、启动装配）；五类 worker 与 fileworker **零代码改动**。
- **协议面**：控制面 / 数据面 / RPC / 后门模板**全部零改动**。不涉路由下标、任务类型、token 位置、桶权限，故无需 Beacons 同步；`docs/rpc-spec.md` 不动。
- **权限**：复用既有权限点（查看 `worker:view`、部署 `worker:danger`），`pkg/perm` 目录零改动；MCP 工具集零新增（部署涉及 SSH 口令凭证流，不进 AI 路径）。
- **依赖**：`golang.org/x/crypto` 由 indirect 提升为直接依赖并同步 vendor/（新增 `ssh` 等子包）；不引入 sftp 等新模块。
- **打包**：`build/scripts/package.sh` 分节点包注入 `install.sh` + `package.json`；`build/scripts/install-worker.sh` 新模板；`sdk/docs/worker-package.md` 新增第三方打包规范文档。
- **前端**：`web-client` 新增 rsa 加密工具、deploy API 层、部署弹窗组件；节点管理页加入口；不动路由表与侧栏。
- **兼容性**：全部为新增面，无破坏性变更；存量安装包（无清单）在部署器中校验不通过但文件管理页的既有上传/下载语义不变。
- **与既有能力的关系**：自动注册复用 `worker-registry` 的添加节点登记路径（同一条 Discover→AddNode upsert，语义等同操作员添加），`worker-registry` 规格自身零改动；安装包存放复用 `object-storage` 的 file 分区（操作员上传的任意文件），不新增分区。
