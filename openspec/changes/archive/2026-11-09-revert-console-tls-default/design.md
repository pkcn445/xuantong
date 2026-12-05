# 设计：控制台默认回到明文，加密改为显式开启

## Context

见 proposal.md 的 Why。实现相关的现状与约束：

- `harden-console-api-tls` 已经把控制台的 TLS 能力做完并归档：配置段 `ssl{enabled *bool, cert_file, key_file, cert_dir, public_host}`、`PrepareConsoleCert` 自签/自带证书、HSTS 中间件、启动输出给 https 地址与证书指纹、`internal/master/console_tls.go` 与配套单测。
- 加密路径的开关只有一个入口：`internal/master/server.go` 的 `runConsole` 依据 `cfg.SSLEnabled()` 在 `serveTLS` 与 `serveHTTP` 之间二选一，其余分支（证书准备、HSTS、日志）都由 `consoleCert != nil` 驱动。**把缺省翻回明文只需要改配置层的判定，不需要动服务层。**
- `pkg/config.Normalize()` 目前在 `Enabled == nil` 时补 `true`，并只在加密开启时补 `cert_dir`；`Default()` 写 `Enabled: &true`。
- 前端开发代理：`web-client/.env.development` 的 `VITE_PROXY_TARGET` 现指向 `https://localhost:8080`，`vite.config.js` 配了 `secure: false` 接受自签证书。生产前端走相对路径，两种协议都不需要改。
- 容器：master 的配置由 `build/docker/entrypoint-master.sh` 首启 `--init` 生成（master 镜像无 jq/python，JSON 由 Go 侧写），入口脚本传 `--public-host` 与 `--console-cert-dir /data/console-certs`。
- 规格层面：`openspec/specs/console-transport/spec.md` 现有 4 条 requirement，其中第 1 条的标题与正文都写着"默认以 TLS 提供服务"；第 2、3 条（证书来源、HSTS）已经是条件式表述，回退后仍然成立；第 4 条（启动输出）要求"加密时含 https 协议"并给指纹，明文模式下没有证书，需要改成条件式。

## Goals / Non-Goals

**Goals:**

- 控制台缺省回到明文 HTTP，浏览器直连的终端与文件直传不再因控制台协议而触发混合内容拦截。
- 加密能力一字不删地保留：想要 https 的部署仍然可以用自签或自带证书开启。
- 回退面尽量小：不动服务层分支、不动证书生成逻辑、不动 HSTS 与指纹口径。

**Non-Goals:**

- 不在本变更里给 worker 数据面加 TLS（那是另一个跨进程接口变更，且其"混合内容"动机随本次回退消失）。
- 不删掉加密能力本身：删掉的话，想开加密的部署只能自己搭反代，等于把选项收窄。
- 不改 master 与前端的功能面、接口契约、鉴权语义。
- 不动 `pkg/proto`、后门模板、控制面/数据面协议。

## Decisions

### 决策 1：缺省明文，加密由运维显式开启

**选择**：`ssl.enabled` 缺省视为关闭；显式写 `true` 才开启加密。

**理由**：这是运维的直接要求。缺省值是产品替运维做的决定，而这次做的决定造成了"升级即断功能"的连带后果——加密与否应该由掌握部署网络的运维显式表达。

**代价**：admin 令牌在默认部署下仍以明文过网。这是本次明确接受的残余风险（内网工具 + 运维自选），需要在启动输出与安全基线文档里写明，不做无声降级。

### 决策 2：`ssl.enabled` 收敛为普通布尔

**选择**：`SSLConfig.Enabled` 由 `*bool` 改为 `bool`。

**理由**：`*bool` 存在的唯一理由是区分"没写"与"显式写了 false"——在"没写 = 开启"的语义下这两者必须区分。缺省翻回明文后，两者行为完全一致（都是明文），指针布尔失去存在理由，留着只会让读代码的人误以为还有语义。

**兼容**：JSON 形态不变（仍是布尔值）；存量配置里写了 `true` 的部署行为不变（仍然加密），没写或写了 `false` 的按缺省处理。改动只落在 Go 侧的类型与判定。

### 决策 3：保留整套加密路径，不做功能回退

**选择**：证书准备、自签/自带证书语义、HSTS、指纹输出、`--public-host` / `--console-cert-dir` 两个启动参数、`ssl.cert_dir` 的缺省与容器卷位置，全部保留。

**理由**：回退的起因是"默认 https 会断掉浏览器直连"，不是"https 不该存在"。保留 opt-in 意味着两种部署形态都可达：内网明文（缺省）、显式加密（自签或自带证书）。删除实现的收益只是少几百行代码，代价是失去选项。

### 决策 4：规格用「移除 + 新增」而不是改名

**选择**：在 delta 里把"控制台默认以 TLS 提供服务"整条 **REMOVED**（带 Reason 与 Migration），再 **ADDED** "控制台默认以明文提供服务且加密由运维显式开启"。

**理由**：`openspec validate` 拒绝 MODIFIED 块里删除既有场景名或改需求标题——归档时 MODIFIED 是整块替换，场景名对不上就报错。REMOVED + ADDED 是唯一能同时改标题与场景名的表达方式，且 REMOVED 强制写 Reason 与 Migration，正好把"为什么回退、怎么迁移"落到规格里。

### 决策 5：规格层面直接改主规格的 Purpose

**选择**：`console-transport` 主规格的 `## Purpose` 里"控制台默认以 TLS 提供服务"改为"控制台默认以明文 HTTP 提供服务，加密由运维显式开启"，直接编辑 `openspec/specs/console-transport/spec.md`。

**理由**：OpenSpec 的既有能力 delta 不带 `## Purpose`（delta 的 Purpose 对既有能力无效），改既有 Purpose 的唯一途径就是直接编辑主规格。

### 决策 6：前端开发代理改回 http，但保留 `secure: false`

**选择**：`web-client/.env.development` 的 `VITE_PROXY_TARGET` 改回 `http://localhost:8080`；`vite.config.js` 的 `secure: false` 保留。

**理由**：开发环境默认对应 master 的默认行为（明文）。`secure: false` 对 http 目标无副作用，保留它意味着本机调试时若临时开启加密，代理不用再改一行。

### 决策 7：worker 数据面 TLS 提案的前提作废，但不在本变更里处理

**选择**：`harden-worker-data-plane-tls` 保留在 `openspec/changes/` 里不动（不实施、不归档），其"控制台 https 引发混合内容"这一动机随本次回退消失。

**理由**：该提案还有一条独立成立的动机（操作员凭证明文过网），但优先级与取舍已经变了——那是另一个跨进程接口变更，不该塞进本次回退。

## Risks / Trade-offs

- **已升级到 https 控制台的部署回退后地址变 http** → 书签与文档里的 https 地址失效；缓解：启动输出给出明文地址，文档同步更新。
- **默认明文 = admin 令牌明文过网** → 本次明确接受的取舍；缓解：启动输出明确打印"控制台当前未加密"，`docs/security-hardening.md` 把它记为已接受的残余风险并给出"想加密怎么配"的路径。
- **存量配置里显式写了 `ssl.enabled: true` 的部署保持加密** → 行为不变，符合"不静默改已有显式配置"的取向；但这类部署仍会遇到混合内容拦截 → 文档写清该场景的处置。
- **缺省翻转会让人误以为加密能力被删了** → 缓解：README 与部署文档保留"加密为可选"的完整说明（含证书来源、HSTS、指纹），CLAUDE.md 的配置段同步说明缺省语义。
- **类型从 `*bool` 收敛为 `bool`** → 若有外部脚本读 `master.json`，JSON 形态不变，无影响；Go 侧引用 `SSLConfig.Enabled` 的地方需要一并改（仓库内只有 config 包与测试）。

## Migration Plan

1. **替换 master 二进制**即可：存量配置写了 `ssl.enabled: true` 的保持加密；没写或写了 `false` 的按缺省走明文。
2. **想加密**：把 `ssl.enabled` 置为 `true`（证书来源、HSTS、指纹语义不变）；容器部署需要 `ssl.cert_dir` 指向数据卷内目录（入口脚本已写 `/data/console-certs`）。
3. **回滚**：还原旧二进制即可。

## Open Questions

无。
