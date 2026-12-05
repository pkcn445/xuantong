# 任务清单

## 1. 配置面

- [x] 1.1 `pkg/config/config.go` 新增 `ssl` 段（`enabled *bool`、`cert_file`、`key_file`、`cert_dir`、`public_host`）与 `Normalize()`：未配置 `enabled` 时按开启处理、缺省 `cert_dir` 为 `./Config/console-certs`；`Load` 与 `Bootstrap` 都调用 `Normalize()`。验证：单元测试——旧配置（无 ssl 段）加载后 `enabled` 为开启、缺省证书目录已补齐；显式写 `false` 时保持关闭。
- [x] 1.2 `Validate()` 增加校验：`cert_file` 与 `key_file` 必须成对出现，只给一个时报错；`enabled` 开启且未给证书时 `cert_dir` 不得为空。验证：单元测试覆盖三种非法组合。

## 2. 证书准备与指纹

- [x] 2.1 在 `pkg/rpc` 增加"从证书文件计算 SHA-256/SPKI 指纹"的辅助函数，控制台与节点指纹共用同一口径。验证：单元测试——同一证书两次计算结果一致、不同证书结果不同、结果为 64 位十六进制。
- [x] 2.2 master 启动时按配置准备控制台证书：运维提供 `cert_file`/`key_file` 时原样使用并校验可加载；否则调 `EnsureCerts` 在 `cert_dir` 生成/复用自签证书，SAN 含 `public_host`、监听地址与回环名。验证：单元测试——未提供证书时生成出含 `public_host` 的证书且目录内文件存在；二次调用复用同一证书（指纹不变）；私钥文件权限为 0600。

## 3. 控制台服务

- [x] 3.1 `internal/master/server.go`：`runConsole` 按配置选择 `ListenAndServeTLS` 或 `ListenAndServe`；TLS 模式下所有响应附带 HSTS 头，明文模式不附带。验证：单元测试——TLS 模式下用 `https` 客户端请求，响应头含 `Strict-Transport-Security`；明文模式下响应头不含该头。
- [x] 3.2 证书缺失或无法加载时终止启动，不回落明文：启动路径在准备证书失败时返回错误。验证：单元测试——指定不存在的证书文件时启动返回错误且没有监听端口被占用。
- [x] 3.3 启动输出给出 https 访问地址与证书指纹（沿用节点指纹的呈现格式），明文模式下明确提示控制台未加密。验证：单元测试断言输出文本含 `https://` 与 64 位指纹。

## 4. 命令行与容器入口

- [x] 4.1 `cmd/master/main.go` 新增 `--public-host` 参数（覆盖配置里的对外主机名），并把控制台证书准备接入启动流程。验证：手工执行 `master --init` 与一次正常启动，确认参数生效且证书准备失败时进程以明确错误退出。
- [x] 4.2 `build/docker/entrypoint-master.sh` 在首启生成 master 配置时写入 `ssl` 段：`enabled=true`、`cert_dir=/data/console-certs`、`public_host=$XT_PUBLIC_HOST`；配置已存在时不改动。验证：脚本审查 + 容器首启后检查 `/data/master.json` 的 `ssl` 段与 `/data/console-certs` 下的证书文件。

## 5. 前端开发环境

- [x] 5.1 `web-client/.env.development` 的代理目标改为 `https://localhost:8080`，`web-client/vite.config.js` 的代理加 `secure: false`（接受本机自签证书）。验证：`cd web-client && npm run build` 通过；本地起 master 与 dev server 后 `/api/v1/login` 可达。

## 6. 文档同步

- [x] 6.1 更新 `README.md`、`build/README.md`、`docs/deployment.md`：控制台访问地址改为 https，补充证书来源、指纹核对方式与 `ssl.enabled=false` 的唯一正确用法（反代终止 TLS）。验证：文档中不再出现 `http://<XT_PUBLIC_HOST>:8080` 形式的控制台地址。
- [x] 6.2 更新 `CLAUDE.md` 的部署与配置章节（master 配置段新增 ssl、容器卷、启动输出）与 `docs/security-hardening.md`（本变更的落地要点与状态行）。验证：文档与实现一致（配置字段名、路径、默认值逐项对得上）。

## 7. 集成检查

- [x] 7.1 `go build ./...` 与 `go test ./...` 全绿。验证：命令输出无失败项。
- [x] 7.2 `openspec validate --all` 通过。验证：命令输出 0 failed。

---

## 实施记录

- **`ssl.enabled` 用 `*bool`**：普通布尔分不清"没写"与"写了 false"，存量配置会静默保持明文，这个变更等于对存量部署无效。`Normalize()` 在内存里补齐，不回写磁盘。
- **证书目录与对外主机名由 master 自己写进 JSON**：master 镜像里没有 jq/python，用 sed 改 JSON 是拿"看起来对"换"下次就坏"。`--init` 新增 `--public-host` 与 `--console-cert-dir` 两个参数（与既有的 `--session-key`/`--secure-key`/`--rpc-token` 同规格：**只在 `--init` 写配置时生效**，正常启动只在内存里覆盖）；入口脚本把 `XT_PUBLIC_HOST` 与 `/data/console-certs` 交给它。入口脚本用子 shell 组装参数，`set --` 不会污染脚本自身的位置参数（`exec "$MASTER_BIN" --config ... "$@"` 仍只拿到原始参数）。
- **`runConsole` 拆出 `newConsoleMiddleware`**：中间件链（HSTS 的有无在这里决定）可以脱离 handler 与令牌服务单独测试。
- **已知副作用（已写进 proposal / design 决策 9 / delta spec / 部署文档）**：控制台变 https 后，浏览器直连的终端（`ws://`）与文件直传（`http://`）属混合内容，会被浏览器拦截。worker 数据面加 TLS 属跨进程接口变更，需单开变更；本次在 `docs/deployment.md` §2.2 / §3.4 / §5.4 / §10.3 与 README 里给出成因与三条处置路径。
- **实测**：`master --init` 写出的 `ssl` 段正确；真实启动后 `https://127.0.0.1:8080/app/` 返回 200 且带 `strict-transport-security`，同一端口的明文请求被拒（400），证书落在 `ssl.cert_dir` 且私钥 0600，启动输出含 `https://` 地址与 64 位指纹。
