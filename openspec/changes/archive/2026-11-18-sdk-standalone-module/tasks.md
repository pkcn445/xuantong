# Tasks

## 1. SDK 模块骨架

- [x] 1.1 新建 `sdk/go.mod`（`module xuantong/sdk`、`go 1.27`），require `google.golang.org/grpc v1.85.0`、`google.golang.org/protobuf v1.36.12`、`github.com/pborman/uuid v1.2.1`（与主仓同版本）——验证：`cd sdk && go mod edit -json` 读回模块名与依赖版本符合预期
- [x] 1.2 生成 `sdk/go.sum`（`cd sdk && go mod tidy`；本机缓存只有 grpc v1.62.0/protobuf v1.34.2，需联网拉新版本）——验证：`sdk/go.sum` 存在且 `cd sdk && go list -m all` 不报错

## 2. 底座迁入 SDK

- [x] 2.1 `git mv` 九个底座包：`pkg/proto`→`sdk/proto`、`pkg/workersdk`→`sdk/workersdk`、`pkg/rpc`→`sdk/rpc`、`pkg/rpcclient`→`sdk/rpcclient`、`pkg/routes`→`sdk/routes`、`pkg/sysinfo`→`sdk/sysinfo`、`pkg/util`→`sdk/util`、`pkg/safedog`→`sdk/safedog`、`pkg/beaconcrypto`→`sdk/beaconcrypto`——验证：`git status` 显示为重命名而非新增+删除
- [x] 2.2 改写 `sdk/` 内所有 import：`"xuantong/pkg/X"` → `"xuantong/sdk/X"`（X ∈ proto/workersdk/rpc/rpcclient/routes/sysinfo/util/safedog/beaconcrypto，带引号精确匹配避免 `rpc` 误伤 `rpcclient`）——验证：`grep -rn '"xuantong/pkg/' sdk/` 无命中
- [x] 2.3 改写底座包彼此之间的 import（`sdk/workersdk` → `sdk/proto`/`sdk/rpc`/`sdk/safedog`/`sdk/util`；`sdk/rpc` → `sdk/beaconcrypto`/`sdk/proto`；`sdk/rpcclient` → `sdk/proto`/`sdk/rpc`；`sdk/routes` → `sdk/util`）——验证：`grep -rn '"xuantong/pkg/' sdk/` 无命中

## 3. proto 契约同步

- [x] 3.1 七个 `.proto` 的 `option go_package` 由 `xuantong/pkg/proto;pb` 改为 `xuantong/sdk/proto;pb`——验证：`grep -n go_package sdk/proto/*.proto` 全部为新值
- [x] 3.2 十三个 `.pb.go` 的 rawDesc 内嵌字面量 `xuantong/pkg/proto;pb` 同步替换为 `xuantong/sdk/proto;pb`（等长替换，长度前缀 `\x15` 不变）——验证：`grep -rn 'xuantong/pkg/proto' sdk/proto/` 无命中
- [x] 3.3 改 `sdk/proto/protogen.sh`：`--go_out=../.. --go_opt=module=xuantong` → `--go_out=.. --go_opt=module=xuantong/sdk`——验证：脚本内容复核输出路径落在 `sdk/proto/`
- [x] 3.4 新增描述符往返测试（`sdk/proto` 内）：用 `protodesc.ToFileDescriptorProto` 断言每个文件的 `GetOptions().GetGoPackage() == "xuantong/sdk/proto;pb"`——验证：`cd sdk && go test ./proto/` 通过

## 4. 拆出 gin 控制面基座

- [x] 4.1 在主仓新建 `pkg/controlgin/controlgin.go`，把 `ControlGin()` 与 `cors()` 从 `sdk/workersdk/server.go` 移入（`cors()` 保持包内私有；控制面外观逐字不变）——验证：`grep -rn "gin" sdk/workersdk/` 无命中
- [x] 4.2 改 5 处调用点为 `controlgin.New()`：`internal/fileworker/server.go`（两处）、`internal/httpworker/dispatcher.go`、`internal/ncworker/server.go`、`internal/proxyworker/server.go`、`internal/ptyworker/server.go`——验证：`grep -rn "workersdk.ControlGin" internal/` 无命中
- [x] 4.3 `pkg/controlgin` 改用 `xuantong/sdk/safedog` 的伪装页常量——验证：`grep -n "safedog" pkg/controlgin/controlgin.go` 指向新路径

## 5. 主仓改接 SDK 模块

- [x] 5.1 主仓 `go.mod` 增加 `require xuantong/sdk v0.0.0` 与 `replace xuantong/sdk => ./sdk`——验证：`go mod edit -json | grep -A2 Replace` 读回替换项
- [x] 5.2 改写主仓全部 import：`"xuantong/pkg/X"` → `"xuantong/sdk/X"`（约 200 个文件，九个包）——验证：`grep -rn '"xuantong/pkg/\(proto\|workersdk\|rpc\|rpcclient\|routes\|sysinfo\|util\|safedog\|beaconcrypto\)"' --include=*.go .` 无命中（排除 `vendor/`）
- [x] 5.3 主仓 `go mod tidy` 并 `go mod vendor`——验证：`vendor/modules.txt` 出现 `# xuantong/sdk v0.0.0` 与 `=> ./sdk` 替换标记，且 `vendor/xuantong/sdk/` 下有迁入的包
- [x] 5.4 主仓全量构建与测试：`go build ./... && go vet ./... && go test ./...`——验证：全部通过，无回归

## 6. SDK 分发形态

- [x] 6.1 `cd sdk && go mod vendor` 生成 `sdk/vendor/`——验证：`sdk/vendor/modules.txt` 存在且不含 `gin-gonic/gin`
- [x] 6.2 复制 `docs/rpc-spec.md` → `sdk/docs/rpc-spec.md`，副本顶部标注「本文件是主仓 `docs/rpc-spec.md` 的分发副本，事实来源是主仓」——验证：`head -3 sdk/docs/rpc-spec.md` 可见标注
- [x] 6.3 重写 `sdk/README.md` 的接入章节：模块化导入方式（`replace xuantong/sdk => ../xuantong-sdk` / `go work use`）、`proto` 导入前缀改为 `xuantong/sdk/proto`、分发包内容清单、离线构建说明、测试命令改为 `cd sdk && go test ./...`——验证：README 中示例代码的 import 与实际包路径一致，`cd sdk && go vet ./...` 通过
- [x] 6.4 `.gitignore` 补 `*_sdk.json`（SDK 运行时写到 CWD 的含密钥配置；`key.txt` 已被现有规则覆盖）——验证：`git check-ignore -v pty_sdk.json` 命中

## 7. SDK 独立性与收尾验证

- [x] 7.1 SDK 模块独立构建与测试：`cd sdk && go build ./... && go vet ./... && go test ./...`——验证：全部通过
- [x] 7.2 离线构建自证：`cd sdk && GOFLAGS=-mod=vendor GOPROXY=off go build ./...`——验证：无网络下仍构建成功
- [x] 7.3 端到端起节点：`cd sdk && go run ./listenerworker/demo_tcp`，确认打印 16 位接入密钥与「到 master 前端添加节点」提示——验证：启动横幅内容符合预期
- [x] 7.4 同步 `CLAUDE.md` 目录约定段（`pkg/{...}` 迁入 `sdk/{...}`、写明 `sdk/` 是独立 Go 模块 `xuantong/sdk` 且主仓通过 replace 引用、分发包内容）与 `docs/rpc-spec.md` 中的 `pkg/proto` 路径字样——验证：`grep -rn "pkg/proto" CLAUDE.md docs/` 无过时路径
- [x] 7.5 `openspec validate --all`——验证：校验通过

## Workflow follow-up

- 提案与 delta 经人工评审后运行 `/opsx:apply sdk-standalone-module`。
- 全部任务勾选、代码合入后运行 `/opsx:archive sdk-standalone-module`，把 delta 合并回 `openspec/specs/worker-sdk/spec.md`。
