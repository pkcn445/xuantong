# 任务清单

## 1. 配置层

- [x] 1.1 `pkg/config/config.go`：`SSLConfig.Enabled` 由 `*bool` 改为普通 `bool`；`SSLEnabled()` 缺省返回 false；`Normalize()` 不再补 `Enabled`（仍只在加密开启时补 `cert_dir`）；`Default()` 写 `enabled=false`；`Validate()` 保持"证书路径成对"与"加密开启时 `cert_dir` 非空"两条校验。验证：`go test ./pkg/config/...` 通过。
- [x] 1.2 `pkg/config/ssl_test.go`：把"缺省按开启处理"的期望改为"缺省按关闭处理"，并补"显式写 true 开启加密""显式写 false 保持明文"用例。验证：单测全绿且覆盖三种组合。

## 2. 服务层与启动参数

- [x] 2.1 `internal/master`：明文分支的启动输出明确说明控制台当前未加密、不带 HSTS 头；加密分支（证书准备、`serveTLS`、指纹输出）行为不变。验证：`go test ./internal/master/...` 通过，且把 `internal/master/console_tls_test.go` 里"缺省即加密"的用例改为"显式开启才加密"。
- [x] 2.2 `cmd/master/main.go`：`--public-host` 与 `--console-cert-dir` 参数保留（加密路径仍需要），确认 `--init` 写出的配置里 `ssl.enabled` 为 false。验证：跑一次 `master --init --config <临时路径>`，检查生成的 JSON 字段。

## 3. 仓库配置与前端

- [x] 3.1 `Config/master.json` 的 `ssl.enabled` 置为 false（用 jq 改写，全程不回显文件里的密钥字段）。验证：`jq -r '.ssl.enabled' Config/master.json` 输出 false。
- [x] 3.2 `web-client/.env.development` 的开发代理目标改回 `http://localhost:8080`；`web-client/vite.config.js` 保留 `secure: false`（本机临时开启加密时仍能代理）。验证：`cd web-client && npm run build` 通过。

## 4. 容器部署

- [x] 4.1 `build/docker/entrypoint-master.sh`：确认首启生成的配置里 `ssl.enabled` 为 false、`ssl.cert_dir` 仍指向 `/data/console-certs`（将来开启加密时不换证书）。验证：脚本审查 + 用桩 master 模拟一次首启，检查 `--init` 参数与生成结果。
- [x] 4.2 `build/docker/docker-compose.yml` 与 `build/docker/.env.example`：控制台访问地址与"混合内容提醒"注释改回 http 表述。验证：全文检索不再出现 https 形式的控制台地址。

## 5. 文档

- [x] 5.1 `README.md`：控制台访问地址改回 `http://<XT_PUBLIC_HOST>:8080/app/#/login`；删掉"默认 TLS / 混合内容拦截"的警告块，改为"缺省明文；想开加密怎么开、开启后数据面要怎么处理"。验证：README 里的地址、配置字段名与实现一致。
- [x] 5.2 `build/README.md`：控制台地址与加密说明同步。验证：同上。
- [x] 5.3 `docs/deployment.md`：§2.2、§3.4、§5.4、§10.x 等段落把"控制台默认 TLS"改回"缺省明文"，并保留加密为可选方案的完整说明（证书来源、指纹核对、HSTS、混合内容处置）。验证：文档字段名、默认值、路径与实现逐项对得上。
- [x] 5.4 `CLAUDE.md`：配置段（`ssl` 字段形态与缺省语义）与部署章节同步。验证：同上。
- [x] 5.5 `docs/security-hardening.md`：记录本变更为"控制台默认 TLS 已回退"，把控制台明文列为**已接受的残余风险**，并写清想加密的部署怎么配；同时标注 worker 数据面 TLS 提案的"混合内容"动机已作废。验证：状态表与实施记录与本变更一致。

## 6. 规格同步

- [x] 6.1 直接编辑 `openspec/specs/console-transport/spec.md` 的 `## Purpose`：把"控制台默认以 TLS 提供服务"改为"控制台默认以明文 HTTP 提供服务，加密由运维显式开启"。验证：Purpose 与新的 requirement 表述一致。

## 7. 集成检查

- [x] 7.1 `go build ./...` 与 `go test ./...` 全绿。验证：命令输出无失败项。
- [x] 7.2 `openspec validate --all` 通过。验证：命令输出 0 failed。
- [x] 7.3 端到端冒烟：缺省配置启动 master → `http://` 访问控制台返回 200 且响应头无 HSTS、启动输出说明未加密；把 `ssl.enabled` 显式置 true 后重启 → `https://` 访问返回 200 且带 HSTS、启动输出给出 https 地址与 64 位指纹。验证：手工执行并贴出两组输出。

## Workflow follow-up

- 实施完成后归档本变更（`/opsx:archive revert-console-tls-default`），归档时把 delta 合并回 `console-transport` 主规格。
