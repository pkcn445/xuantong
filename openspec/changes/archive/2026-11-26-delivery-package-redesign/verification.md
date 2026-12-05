
## 验证记录（2026-11-26，测试机 192.168.178.155 / Ubuntu 26.04）

实体交付包在测试机上从源码重建（Go 1.27.4 用仓库内 `build/tools/go.tar.gz`，前端在 Windows 侧
`build.sh frontend` 构建后随源码上传），随后按最终用户视角走了一遍完整链路：

| 验证项 | 结果 |
|---|---|
| `./build.sh package --version v1.0.0` | 产出 `xuantong_release_v1.0.0/`：master.zip 24MB、http_bind_worker.zip 103MB、其余四个 22MB、SDK.zip 3.4MB、README.md、SHA256SUMS.txt |
| `sha256sum -c SHA256SUMS.txt` | 7/7 OK |
| 包内容与权限 | zip 内 install.sh / 二进制为 0755；无 `key.txt` / `*.db` / `admin_bootstrap.txt`；`config.json` 六个密钥字段全为空 |
| `master.zip` → `./start.sh --daemon` | `--init` 补齐 16 位随机密钥（0600），控制台登录成功；再次执行 `--init` 配置 md5 不变（幂等） |
| `fileworker.zip` 手工 `install.sh` | 成功；`public_addr_api/beacon` 自动推导为 `192.168.178.155:27002/27003`；systemd 单元起服务；控制台添加节点成功（`file/v3`） |
| 平台安装器部署 `http_bind_worker.zip` | 校验 `format=zip`、`valid=true`（2728 文件）；安装器把 zip 转成 tar.gz 上传 → SSH 安装 → 自动登记（`xuantong-http`，`listener`，`features=[builder_v1, console_v1]`） |
| 监听器节点工具链 | `tools/go` 摊开成功（`go version go1.27.4`）、`tools/bin/go` 软链就位、`builder.*` 指向安装目录绝对路径、systemd 单元带 `GOROOT/GOPATH/GOCACHE/PATH` |
| 真实编译一次载荷 | `/c2/builder/generate` 生成 Linux 后门成功（7.14 MB，`trojan` 分区可列），即包内工具链端到端可用 |
| 其余四个 worker zip | 平台安装器逐个部署成功并自动登记（pty/nc/proxy/file） |
| 同目录升级 | 安装器对 fileworker / http_bind_worker 覆盖安装：接入密钥与 `config.json` 的 md5 均不变（节点身份保留） |
| 前端质量门禁 | `npm run lint` 通过；`npm run test` 124/124 通过 |
| 后端质量门禁 | `go vet ./...` 无输出；`go test ./...` 全绿（在 Linux 等价检出的行尾下运行——Windows 检出会把 `sdk/bof/coff.go` 等模板切成 CRLF，触发逐字节比对类测试的检出差异） |
| OpenSpec | `openspec validate --all`：35 项全部通过 |

过程中发现并修掉的两个真实缺陷（均已补回归测试）：

1. **部署器并发槽位泄漏**：`Start` 申请槽位后没有任何路径归还，连续部署满 3 个（`maxConcurrent`）
   之后队列永久报「部署队列已满」。修复：任务结束时 `releaseSlot`，并新增
   `TestStartReleasesSlotAfterTask`（连续 `maxConcurrent+1` 次部署全部被接受）。
2. **监听器节点编译缺 GOCACHE**：systemd 单元没有 `HOME`，`go build` 直接报
   `GOCACHE is not defined`。修复：`install.sh` 建 `tools/gocache`、`tools/gopath` 并写进服务环境
   （自管模式写进 `monitor.sh`）。实测该修复后同一节点成功编译出后门。
