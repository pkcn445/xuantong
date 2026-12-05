# Design

## Context

现状与约束见 `proposal.md`，行为契约见 `specs/deployment-bootstrap/spec.md` 与 `specs/beacon-protocol/spec.md`。实现上需要兼顾三条既有事实：

1. 四类 worker 已经通过 `internal/*/localcfg.LoadOrCreate` 在首启时生成配置与 `key.txt`，默认值、旧配置迁移、路由条数校验都集中在这里；master 则只走 `pkg/config.Load`，没有生成路径。
2. 路由前缀只用于拼出完整路由（`pkg/routes.Generate`），控制面/数据面下标与条数由 `pkg/routes/layout.go` 固定；后门编译时 `internal/httpworker/builder` 会把完整路由数组写入模板，模板里的 `ROUTE` 变量当前未被后门逻辑使用。
3. 存量配置、已编译后门与已下发终端地址都绑定在完整路由上，任何自动重生成都会造成失联。

## Goals / Non-Goals

**Goals:**

- 五个二进制都能在不启动网络与业务库的前提下生成配置；
- 五份配置可用命令行参数对齐 `rpc_token`，三个数据面节点可对齐 `keys.key`；
- 新配置的路由前缀不可预测，且不改变路由形状、条数与下标语义；
- 存量配置的行为零变化。

**Non-Goals:**

- 不新增统一入口二进制，不重构现有 `cmd/*/main.go` 的启动流程；
- 不自动迁移或重生成存量配置中的固定前缀；
- 不改变 Docker Compose、裸机 `start.sh` 的启动方式与打包布局；
- 不在 `--init` 时创建数据库、生成证书、连接 Redis 或执行任何业务初始化；
- 不提供统一的 `xuantong init all` 原子化引导（五条命令由部署文档串联）。

## Decisions

### 1. 用现有二进制的 `--init` 标志，而不是新增 CLI

**选择**：在五个 `cmd/*/main.go` 增加 `--init` 布尔标志，复用已有的 `flag` 解析、`LoadOrCreate`、命令行覆盖与 `Save` 流程；在覆盖项写回后、证书与服务启动前提前返回。

**理由**：worker 的配置生成与覆盖逻辑已经完整，新增入口只需一个早退分支；不引入新的构建目标、镜像层或包布局。master 只需在 `pkg/config` 增加一份默认值与生成函数。

**备选**：新增 `cmd/xuantong` 统一入口（需要把五个 `main` 下沉为可复用包，构建与发版脚本都要改）；shell 脚本包装（无法在 Go 进程内保证“不启动服务”，且跨平台差）。均不采用。

### 2. 随机前缀放在 `pkg/routes`，只影响首次生成

**选择**：新增 `routes.RandomPrefix()`，用现有 `util.RandomKey(8)`（crypto/rand，去掉易混淆字符）生成前缀；`localcfg.applyDefaults` 仅在 `route` 为空时调用。若 `route` 为空但已有 `routes` / `route_path`，先用新增的 `routes.PrefixOf` 从首条路由回填前缀，而不是生成新前缀。

**理由**：前缀只需不可预测且与业务无关，8 位字母数字足够避免误判；把随机性收敛在 `routes` 包，`Generate` 与条数校验不变。回填逻辑避免“配置里已有旧路由、却写入一个不匹配的新前缀”的不一致。

**备选**：随机前缀只在 fileworker 改（用户明确要求四类全改）；使用 UUID 作为前缀（过长且形状仍像随机 ID）；使用词表（仍可枚举）。均不采用。

### 3. 共享密钥只做显式覆盖，不改变内置默认值

**选择**：worker 新增 `--rpc-token`，http/pty/file 新增 `--beacon-key`；master 新增 `--session-key`、`--secure-key`、`--rpc-token`。未显式传入时保持现有默认值（`DefaultRPCToken` / `DefaultBeaconKey`），保证单机首次启动仍开箱即用。

**理由**：把默认值改成随机会让 http/file 首启各自生成不同的 `keys.key`，单机数据面直接不可用；显式覆盖让需要生产密钥的部署一次成型，而不影响联调路径。

**备选**：`--init` 时默认生成随机密钥并打印（会让“直接启动”和“先 init 再启动”得到不同安全级别，行为不一致）；新增共享密钥文件（引入第六份配置与额外分发问题）。均不采用。

### 4. master 引导默认不覆盖，`--force` 先备份

**选择**：`pkg/config` 增加 `Bootstrap(path, force)`：文件不存在时写入带随机 `session_key` / `secure_key` / `rpc_token` 的默认配置；文件存在时直接加载返回；`force` 为真时先把原文件复制为 `master.json.bak` 再写入新配置。`--init` 打印路径与本次使用的 `rpc_token`；`--force` 额外打印 `secure_key` 轮换警告。

**理由**：`Config/master.json` 是入库文件，release 包也会携带；默认覆盖会静默破坏已有用户口令与 worker 台账密文。备份加显式 `--force` 把不可逆操作留给操作员确认。

**备选**：`--init` 一律拒绝已有文件（release 包内永远无法用该功能）；直接覆盖（风险过高）。均不采用。

### 5. 引导输出只到终端，不落业务库

**选择**：`--init` 使用 `log.Printf` 输出配置绝对路径、16 位接入密钥、`key.txt` 路径、路由前缀与监听地址；master 额外输出 `rpc_token`。不写数据库、不写文件日志。

**理由**：接入密钥本来就在 worker 启动就绪后打印到终端，`--init` 只是把同一信息提前到不启动服务时；不引入新的持久化面，避免密钥进入审计日志。

**备选**：把密钥写入独立报告文件（多一份敏感文件）；只在 `key.txt` 里保留、不回显（部署时还要额外 `cat`，不简洁）。

### 6. 后门模板只改 `ROUTE` 占位字面量

**选择**：四棵模板树 `config/conf.go` 的 `var ROUTE = "c2"` 改为 `var ROUTE = ""`；`internal/httpworker/builder` 继续在编译时整段重写该文件。API/RAPI 数组、下标与后门源码不动。

**理由**：`ROUTE` 在当前后门模板中没有被引用，完整路由来自 API/RAPI；改占位字面量只是去掉源码里的明显业务词，不改变编译产物行为。

**备选**：保留 `"c2"`（源码仍可被指纹识别）；删除 `ROUTE` 变量（builder 仍会写，模板与生成结果结构不一致）。均不采用。

## Risks / Trade-offs

- **[存量节点仍显示固定前缀]** → 这是“存量不动”的刻意选择；文档说明如何主动轮换（清空 `route` + `routes` 后重启，代价是存量后门失联），不在启动时自动迁移。
- **[五份配置仍需五条命令]** → 文档给出成组命令模板；`--init` 打印的 `rpc_token` 可直接用于后续四条命令，避免手工抄配置文件。
- **[`--force` 轮换 master 密钥导致既有用户无法登录]** → 强制先备份 `master.json.bak` 并打印警告；数据库不删，恢复备份即可回滚。
- **[随机前缀理论上可能与其他路径冲突]** → 前缀只作为 worker 自身路由的第一段，且路由是逐条显式注册，不存在通配冲突；真出现冲突时清空 `route` + `routes` 重新生成即可。
- **[`--init` 与正常启动共用代码路径，误打印密钥]** → 只在 `--init` 分支打印接入密钥；正常启动仍在 gRPC 监听就绪后打印，顺序不变。
- **[终端输出中的密钥被 CI/终端日志留存]** → 文档提示 `--init` 输出按敏感信息处理；`--force` 与生成密钥只在本机执行。

## Migration Plan

1. 升级二进制后直接启动：存量配置原样加载，路由、前缀、接入密钥均不变。
2. 新节点：`--init` 生成配置后再正常启动；或直接启动（首启同样生成随机前缀）。
3. 需要给存量节点换随机前缀：停止进程 → 清空配置中的 `route` 与 `routes`（pty/nc 清空 `route` 与 `route_path`）→ 重启；接受存量后门/终端地址失联的代价。
4. 回滚：恢复旧二进制与旧配置即可；新二进制生成的配置字段与旧版兼容（`route` / `routes` 结构未变）。
