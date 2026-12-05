# Tasks

## 1. 安装器支持 zip 安装包（master 侧）

- [x] 1.1 `internal/master/deploy/validator.go`：按魔数识别 tar.gz / zip，抽出公共的条目名校验与落盘函数；zip 条目拒绝符号链接与硬链接。验证：`go test ./internal/master/deploy/ -run TestExtract`
- [x] 1.2 同上：`PackageInfo` 增加 `format` 字段并在校验响应里带回。验证：`curl` 校验一个 zip 包，响应含 `format: "zip"`
- [x] 1.3 `internal/master/deploy/runner.go`：zip 包在校验后重新打成 tar.gz 再上传，tar.gz 包路径不变。验证：`go test ./internal/master/deploy/ -run TestRun`
- [x] 1.4 单测：合法 zip 通过、路径穿越拒绝、符号链接拒绝、未知格式拒绝、转封装后上传内容是 gzip。验证：`go test ./internal/master/deploy/`
- [x] 1.5 `web-client/src/views/worker/DeployDialog.vue`：安装包列表接受 `.zip`，校验提示文案同步。验证：`cd web-client && npm run lint && npm run test`

## 2. master 引导补齐空密钥

- [x] 2.1 `pkg/config/config.go`：`Bootstrap` 在既有配置的密钥为空时生成 16 位随机值并落盘（非空保持原值）。验证：`go test ./pkg/config/`
- [x] 2.2 单测：空密钥补齐、非空不轮换、非法长度仍拒绝、权限 0600。验证：`go test ./pkg/config/`

## 3. 交付物打包脚本

- [x] 3.1 新增 `build/release/configs/*.json` 六份初始配置模板（密钥留空、只写运维调参字段）。验证：打包脚本的模板自检步骤通过
- [x] 3.2 新增 `build/release/master-start.sh`、`build/release/master-README.md`、`build/release/README-release.md`。验证：交付目录里 master.zip 内三件齐全
- [x] 3.3 重写 `build/scripts/package.sh`：缺省产出 `build/dist/xuantong_release_<版本>/`（六个 zip + SDK.zip + README + SHA256SUMS），保留 `--combined`/`--split`；zip 创建按 `zip`→`python3 -m zipfile`→报错降级。验证：`./build.sh package` 后 `unzip -l` 逐个 zip
- [x] 3.4 打包期模板自检：每份 `config.json` 模板用对应二进制 `--init` 跑一遍，master 模板断言补齐后密钥为 16 位。验证：模板字段写错时打包失败
- [x] 3.5 `build/scripts/release.sh` / `build/scripts/build.sh` / `build/scripts/common.sh`：转发 `--version` 与 `--combined`，帮助文本同步。验证：`./build.sh release --help`、`./build.sh package --help`
- [x] 3.6 密钥与运行数据扫地：交付目录 MUST NOT 含 `key.txt`/`*.db`/`admin_bootstrap.txt`/带密钥的 `config.json`。验证：打包脚本的断言分支 + 手工 `grep -r session_key` 非空即失败

## 4. install.sh 升级

- [x] 4.1 首次安装把包内 `config.json` 落盘为运行配置（0600）并保留 `config.json.template`；升级不覆盖既有配置。验证：目标机连续装两次，比对 `key.txt` 与 `config.json`
- [x] 4.2 工具链：解 `tools/go.tar.gz`、建 `tools/bin/go`、写 `builder.*` 绝对路径、服务环境带 `GOROOT`/`PATH`。验证：安装后 `systemctl show -p Environment` 与 `config.json` 的 `builder` 段
- [x] 4.3 mingw 尽力补齐（`XT_SKIP_MINGW=1` 关），失败只警告。验证：无 mingw 的目标机上安装，结果为 success 且日志有警告
- [x] 4.4 对外地址自动推导（`XT_PUBLIC_ADDR` / `XT_NO_AUTO_PUBLIC_ADDR`）。验证：安装后 `config.json` 的 `public_addr` 为默认路由源地址:端口
- [x] 4.5 保持既有契约：结果文件 `xt-deploy/1`、端口预检、systemd/nohup 双路径、升级保留身份。验证：`docs/deployment.md` 部署流程走一遍

## 5. 文档

- [x] 5.1 `build/README.md`：交付目录结构、三种打包模式、构建宿主依赖（Go/node/zip 或 python3）。
- [x] 5.2 `docs/deployment.md` §6：新的交付包部署流程（master 手工 + worker 一键 + 首个文件节点的手工引导）。
- [x] 5.3 `sdk/docs/worker-package.md`：`install.sh` 的包内 `config.json`/工具链/对外地址语义与 zip 安装包。
- [x] 5.4 `CLAUDE.md`：构建与发版命令、交付物形态、安装器支持的归档格式。

## 6. 验证

- [x] 6.1 测试虚拟机（192.168.178.155）上编译前端 + 后端，产出交付目录并核对 sha256。验证：`sha256sum -c SHA256SUMS.txt`
- [x] 6.2 手工装 master（`start.sh`）→ 控制台可登录；配置两把密钥为 16 位随机值且两次部署不同。
- [x] 6.3 手工 `install.sh` 装 fileworker 并添加进台账；确认 `key.txt` 前后不变（重复安装）。
- [x] 6.4 用平台安装器部署 `http_bind_worker.zip`：校验通过、SSH 安装成功、自动登记、`builder_v1` 徽标出现、`builder.*` 指向包内工具链。
- [x] 6.5 用平台安装器部署其余四类 worker zip，确认 `public_addr` 推导正确、数据面端口可达。
- [x] 6.6 `go build ./... `、`go vet ./...`、`go test ./...`（Linux 侧）、前端 `lint` + `test` 全绿；`openspec validate --all` 通过。
