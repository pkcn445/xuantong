# 玄同 Worker SDK

面向第三方开发者的 worker 节点开发套件。按 RPC 通讯规范分为五个包，每个包对应一类节点；你只需要实现一个 Go 接口，节点的身份声明、公开端点、能力清单、接入密钥、gRPC 鉴权与启动流程都由 SDK 承担。

- **SDK 版本**：见 [`VERSION`](VERSION)
- **契约版本**：`xt-worker-contract/v1`（见 [`spec/README.md`](spec/README.md)）
- **独立 Go 模块**：`module xuantong/sdk`，整个目录可交付；自带 `vendor/`，离线可构建

> 本项目是授权红队 / 安全教学工具的一部分，只应在取得明确书面授权的资产与隔离环境中使用。

## AI 辅助开发（推荐入口）

第三方开发者通常只拿到 **本 SDK** 和 **一个已部署的 master**（没有 master 源码）。如果你使用 AI agent 开发，把整个 `sdk/` 交给它，先说：

> 读 `AGENTS.md`，先列出可开发的项目与功能包，等我选择。

Agent 会运行菜单工具、展示「项目 + 功能包」两组选项，等你选择后再读对应提示词实现并逐项验收：

```bash
cd sdk
go run ./cmd/sdkguide                 # 终端菜单（项目 / 功能包）
go run ./cmd/sdkguide -json           # 机读目录
go run ./cmd/sdkguide show worker-listener
go run ./cmd/sdkguide pack file-data-plane
```

没有 Go 工具链时可直接读 [`ai/menu.md`](ai/menu.md)；没有 master 源码时先读 [`ai/master-contract.md`](ai/master-contract.md)（master 如何发现、调用、降级与门控节点）。AI 文档体系说明见 [`ai/README.md`](ai/README.md)，协作提示词模板见 [`ai/workflow.md`](ai/workflow.md)。

## 五类节点

| 包 | 节点类型 | 台账 `kind` | 规范标识 `spec` | RPC 服务 | 可选能力 |
|---|---|---|---|---|---|
| [`listenerworker`](listenerworker/) | 监听器节点（协议中立） | `listener` | 开发者声明（如 `tcp/v1`；内置 HTTP 为 `http/v1`） | `ListenerWorkerService` | `PagedLister`、`Builder`、`ConsoleProvider`、`HostCommandProvider`、`LateralProvider` |
| [`ptyworker`](ptyworker/) | 终端节点 | `pty` | `pty/v1` | `PtyWorkerService` | — |
| [`fileworker`](fileworker/) | 文件管理节点 | `file` | `file/v1` | `FileWorkerService` | `CurlUploadGranter`、`CredentialStore` |
| [`ncworker`](ncworker/) | NC 监听器节点 | `nc` | `nc/v1` | `NcWorkerService` | `SessionReleaser`、`AccessCredentialIssuer` |
| [`proxyworker`](proxyworker/) | 端口转发代理节点 | `proxy` | `proxy/v1` | `ProxyWorkerService` | `ClientKeyProvider`、`PortProber`、`ForwardTargetProber`、`UpstreamLinkProvider` |

## 三步接入

1. **实现业务接口** —— 各包的 `Service` 与 RPC 规范逐字对应（同名、同参、同返）。
2. **调用 `RunCLI`（或 `Run`）** —— `RunCLI` 解析 `-c/--config`、`--init`、`--set`、`--regen-key`，装载配置、确保 `key.txt`、装配明文 gRPC 与单令牌鉴权、启动并打印接入密钥；`Run` 是等价的库入口，适合自行解析命令行或嵌入既有进程。
3. **在 master 前端添加节点** —— 按「IP + gRPC 端口 + 16 位接入密钥」添加；master 现场拨号 `GetStatus` 自动发现类型与公开端点。

最小示例（终端节点）：

```go
package main

import (
	"context"
	"log"

	pb "xuantong/sdk/proto"
	"xuantong/sdk/ptyworker"
)

type myService struct{}

func (myService) CreateSession(ctx context.Context, req *pb.CreateSessionReq) (*pb.CreateSessionRsp, error) {
	return &pb.CreateSessionRsp{
		Ok:            true,
		SessionId:     "session-" + req.GetHostId(),
		WsAddr:        "ws://1.2.3.4:27004/<前缀>/<uuid>",
		BeaconKey:     "0123456789abcdef0123456789abcdef", // 32 位十六进制
		OperatorToken: "<一次性操作员凭证>",
	}, nil
}

func (myService) CloseSession(ctx context.Context, req *pb.SessionIdReq) (*pb.Ack, error) {
	return &pb.Ack{Ok: true}, nil
}

func main() {
	err := ptyworker.RunCLI(context.Background(), myService{}, ptyworker.Options{
		Name:       "my-pty",
		PublicAddr: "1.2.3.4:27004",
		Features:   []string{"dp_key_v1"}, // 不声明则 master 不编排超级终端
	})
	if err != nil {
		log.Fatalln(err)
	}
}
```

## 监听器：协议中立 + 插件加载标准

监听器是唯一协议中立的节点：**master 不关心监听器如何与后门交互**。传输协议、加密封装、上线握手、心跳机制全部由你定义；你向 master 声明的只有协议标识与能力清单。

```go
err := listenerworker.RunCLI(ctx, myService{}, listenerworker.Options{
	Name:       "my-tcp-listener",
	Protocol:   "tcp/v1",            // 你的协议标识，master 据此区分同类节点
	PublicAddr: "1.2.3.4:27001",     // 后门回连地址
	ExtraMeta:  map[string]any{"port": 4444},
	Capability: capability,          // 完整清单；nil 用最小缺省清单（核心操作 + 已实现可选接口）
})
```

监听器最容易实现错的两块，SDK 给了标准与工具：

| 主题 | 文档 | 要点 |
|---|---|---|
| **插件加载 `0xA8`** | [`spec/listener-plugin-loading.md`](spec/listener-plugin-loading.md) | 监听器只做**不透明中转**：不解析、不改写、不消费凭据；`SendCommand` 返回稳定 `task_id` |
| **载荷生成 `builder-menu/v1`** | [`spec/listener-builder.md`](spec/listener-builder.md) | 可选 `Builder` 接口；产物经 `push_grants` 走文件节点数据面；未实现回 `UNIMPLEMENTED` |

`listenerworker.PluginLoadTask` 提供 0xA8 五段内容的编解码，**只用于测试、诊断与工具**；转发路径必须原样透传 `content`。

## 命令行与安装引导

五类包的 `RunCLI` 统一实现了 `xt-package/1` 安装脚本需要的命令行契约：

```bash
# 只生成/补齐配置与 key.txt 后退出（不监听），供安装脚本读取接入密钥
./my-worker --init --config /opt/xuantong/my-worker/config.json \
  --set name=my-worker --set rpc_listen=127.0.0.1:7970 --set public_addr=1.2.3.4:27900

# 正常启动（配置文件已由 --init 生成）
./my-worker --config /opt/xuantong/my-worker/config.json

# 轮换接入密钥后退出；需重启节点并在 master 重新添加
./my-worker --regen-key --config /opt/xuantong/my-worker/config.json
```

规则：

- `-c` 与 `--config` 等价，均指向同一份配置；`--set` 可重复，值按目标字段类型解析并**写回**配置。
- `--set` 在 `Options` 之后生效：安装器注入的 `name` / `rpc_listen` / `public_addr` 不会被代码里写死的 `Options` 盖掉。
- `Options` 里的 `Name` / `PublicAddr` 等只在**配置文件首次创建**时作为初始值；已有配置以文件为准。
- `--set` 单独用于正常启动会被拒绝：运行期覆盖不落盘会让下一次重启回到旧值，应当直接改配置文件。
- `--init` / `--regen-key` 只输出路径与密钥（密钥仅在 `--regen-key` 时回显一次），不把密钥正文写进安装日志。
- 不使用 `RunCLI`、自行解析命令行的实现，也必须满足同样的契约；否则安装脚本无法完成初始化。
- `RunCLI` 会接管命令行；需要自己的业务参数时，改用 `Run` 并在你的 `main` 里解析后再调用。

## 插件开发 SDK

除了做节点，SDK 也覆盖**做插件**。[`pluginsdk`](pluginsdk/) 是插件包格式的唯一事实来源：平台侧（master、文件节点）与作者侧用的是同一份实现。

| 包 / 命令 | 用途 |
|---|---|
| [`pluginsdk`](pluginsdk/) | 统一的 `config.json` 模型、插件分类目录与归一化、BOF 清单与 `bof_pack` 参数打包、架构归一、载荷（COFF / ELF / PE）校验、插件包打包 |
| [`pluginsdk/include/xuantong_beacon.h`](pluginsdk/include/xuantong_beacon.h) | C 语言 BOF 作者的 Beacon API 声明（不必手写 `__declspec(dllimport)`；含 `BEACON_CALLBACK` 回调原型） |
| [`cmd/pluginbuild`](cmd/pluginbuild/) | 校验并产出插件包；预览 BOF 参数的打包字节 |
| [`cmd/bofcheck`](cmd/bofcheck/) | BOF 黑盒检查：入口符号、Beacon API 导入、回调类型、系统导入 |
| [`bof`](bof/) | BOF 的 COFF 解析、布局/重定位、Data/Format/输出（平台与作者共用的唯一一份实现） |

```bash
cd sdk
# 校验并打出插件包（BOF 与 ELF 同一套命令）
go run ./cmd/pluginbuild build -src ./examples/plugin-elf/hostinfo -out hostinfo.zip

# 预览 BOF 参数的打包字节，供 C 作者核对 BeaconDataParse 的解析结果
go run ./cmd/pluginbuild packargs -src ./examples/plugin-bof/msgbox -args '{"text":"hi"}'
# 020000006869

# 出包前做 BOF 黑盒检查：入口符号、Beacon API 导入、回调类型、系统导入
# （-src 指向含 config.json 与已编译 main.o 的目录；示例先跑 build.sh）
go run ./cmd/bofcheck -src ./examples/plugin-bof/hostinfo/dist/stage/hostinfo
# 也可以直接检查对象：go run ./cmd/bofcheck -file main.o
# 退出码 0=通过，1=发现问题，2=用法/读取/解析错误
```

两类插件形态（Windows x64 的 BOF、Linux 的 ELF）共用同一个包结构与同一份
`config.json` 模型，开发规范见 [`spec/plugin-development.md`](spec/plugin-development.md)，
可运行的示例见 [`examples/plugin-bof`](examples/plugin-bof/) 与
[`examples/plugin-elf`](examples/plugin-elf/)。

> `pluginsdk` 只覆盖插件的**开发与校验**面，不覆盖插件的运行——插件由后门在目标机上
> 加载执行，`0xA8` 的协议见 [`docs/rpc-spec.md`](docs/rpc-spec.md)。

## 固定 RPC 与合规

SDK 的目标不是"能编译"，而是"能被 master 稳定调用"。为此：

| 机制 | 位置 | 作用 |
|---|---|---|
| 固定方法表 | [`spec/rpc-manifest.json`](spec/rpc-manifest.json) | 5 套服务、63 个方法、24 个可选方法，从 proto 生成（菜单校验工具会与它逐项比对，不要手写数字） |
| 启动期自检 | [`conformance/`](conformance/) | SDK 注册后校验方法集与 proto 逐项一致，不一致拒绝启动 |
| 外部检查 | [`cmd/workercheck`](cmd/workercheck/) | 对任意节点拨号探测：鉴权、身份、meta、能力清单、必需/可选方法 |
| 逐方法规范 | [`spec/rpc/`](spec/rpc/) | 请求/应答语义、错误边界、可选方法降级、反例 |

```bash
# 对运行中的节点做合规检查（示例里打印的密钥）
go run ./cmd/workercheck -addr 127.0.0.1:7970 -key <16位密钥> -kind listener
```

退出码：`0` 合规、`1` 不合规、`2` 无法连接/用法错误。合规等级与检查清单见 [`spec/conformance.md`](spec/conformance.md)。

### 错误语义（最容易踩的坑）

- 业务失败（主机离线、对象不存在、参数非法）→ `ok=false` + `message`，gRPC error 为 `nil`；
- 可选方法未实现 → `codes.Unimplemented`，master 走降级，**不写台账离线原因**；
- 令牌错误 → gRPC `UNAUTHENTICATED`；
- 传输失败/超时 → 由 gRPC 传输层产生；
- **禁止**用 `Unavailable`/`Internal`/`Unknown` 表达业务失败——master 会把活着的节点误标离线。

## 构建与测试

```bash
cd sdk
make check          # 格式化 + vet + 单测（含契约漂移）
make build          # 编译全部包与命令
make bofcheck       # 编译 BOF 黑盒检查命令到 dist/bofcheck
make spec           # proto 改了之后重新生成 spec/rpc-manifest.json
make dist           # 打独立分发包
```

或者直接：

```bash
go test ./...
go build ./...
go run ./examples/listener-tcp
```

## 目录

```
sdk/
├── README.md                  项目首页
├── AGENTS.md                  **AI agent 总入口**（先列菜单再开发）
├── VERSION  CHANGELOG.md      版本与变更记录
├── Makefile                   格式化/测试/契约/打包入口
├── ai/                        AI 文档体系（catalog/menu/prompts/packs/master 契约）
├── spec/                      **规范标准**（RPC 总则、五类服务、插件加载、合规）
├── conformance/               契约校验（启动期 + 外部黑盒）
├── cmd/specgen/               从 proto 生成机读契约
├── cmd/sdkguide/              AI 菜单生成与校验 CLI
├── cmd/workercheck/           节点合规检查 CLI
├── cmd/pluginbuild/           插件包构建与校验 CLI
├── cmd/bofcheck/              BOF 黑盒检查 CLI（入口/Beacon 导入/回调类型）
├── cmd/fmtcheck/              跨平台 gofmt 检查（忽略 CRLF 差异）
├── examples/listener-tcp/     可运行的 tcp 监听器示例
├── examples/beacon-tcp/       与 listener-tcp 成对的最小 beacon 示例
├── examples/plugin-bof/       Windows x64 BOF 插件示例
├── examples/plugin-elf/       Linux ELF 插件示例
├── proto/                     protobuf 消息与服务（package pb）
├── workersdk/                 公共底座（配置/密钥/能力清单/meta/菜单校验）
├── pluginsdk/                 插件开发 SDK（配置模型/参数打包/载荷校验/打包）
├── listenerworker/ ptyworker/ fileworker/ ncworker/ proxyworker/
├── rpc/ rpcclient/ routes/ sysinfo/ util/ safedog/ beaconcrypto/ bof/
├── internal/node/             SDK 内部共享脚手架（使用者不导入）
├── templates/install-worker.sh  xt-package/1 安装脚本模板
├── templates/install-systemd.sh systemd 单元安装器模板（渲染并安装节点单元）
├── docs/                      RPC 规范与安装包规范的分发副本
└── vendor/                    第三方依赖（离线构建）
```

## 引入 SDK

```bash
# go.mod
require xuantong/sdk v0.0.0

replace xuantong/sdk => ../xuantong-sdk   # 换成你放 SDK 目录的相对路径
```

或用 `go.work`：

```bash
go work use ../xuantong-sdk
```

```go
import (
	pb "xuantong/sdk/proto"
	"xuantong/sdk/listenerworker"
)
```

> `vendor/` 已随包分发，**只在 SDK 自己作为主模块时生效**。用 `replace xuantong/sdk => ../xuantong-sdk` 把它引入自己的工程后，构建走你的模块，Go 不会读取 SDK 的 `vendor/`：依赖必须已在你的 `go.sum` 与模块缓存里。
>
> 离线消费者请把 SDK 的校验和并入自己的 `go.sum` 后再构建（这是最省事且可复现的方式）：
>
> ```bash
> cat ../xuantong-sdk/go.sum >> go.sum
> GOFLAGS=-mod=mod GOPROXY=off GOSUMDB=off go build ./...
> ```
>
> 如果先联网执行过一次 `go mod tidy`，后续离线构建可沿用已生成的 `go.sum` 与模块缓存；不要只删除 SDK 的 `vendor/` 而不补 `go.sum`，否则会报 `missing go.sum entry`。
>
> **关于独立发布**：主仓固定 `require xuantong/sdk v0.0.0` + `replace => ./sdk`，master 永远使用仓内那份底座。若把 SDK 改成一个新的 module path 单独发布，第三方用的会是另一份代码副本，“底座全仓只有一份”不再成立，只能靠 `xt-worker-contract/v1` 与 `VERSION` 对齐。**不建议只改 `go.mod` 的 module 一行就发布**；长期同源发布更稳的是保留 `xuantong/sdk` 路径，或用 git submodule / 版本化依赖把同一份代码引到主仓与第三方工程，并同步更新 `CHANGELOG.md`、`VERSION` 与契约测试。

## 配置与密钥

每个包首次运行生成一份本地配置（0600，含密钥），并在同目录生成 `key.txt`。缺省文件名是 `<kind>_sdk.json`（如 `pty_sdk.json`）；安装包通过 `-c/--config` 指向 `<安装目录>/config.json`，两种方式等价：

```json
{
  "name": "my-pty",
  "rpc_listen": "127.0.0.1:7930",
  "rpc_addr": "1.2.3.4:7930",
  "listen": ":27004",
  "public_addr": "1.2.3.4:27004",
  "route_path": "/<前缀>/<uuid>",
  "keys": { "access_key": "..." }
}
```

| 字段 | 含义 |
|---|---|
| `name` | 节点名；台账按 `(kind, name)` 幂等更新 |
| `rpc_listen` | gRPC 监听地址；缺省只绑回环，跨机部署改成 `0.0.0.0:<端口>` 或具体网卡 |
| `rpc_addr` | 对外可达地址，跨机部署填真实 IP |
| `listen` | 数据面本地监听地址（SDK 不启动该服务，供实现者绑定；安装脚本按它推导 `public_addr`） |
| `public_addr` | 节点对浏览器/被控端可见的地址（进 `meta_json`） |
| `route_path` | 数据面随机路由（终端/NC/代理节点用），重启复用 |
| `keys.access_key` | 接入密钥；**`key.txt` 才是唯一事实来源** |

轮换密钥用 `RunCLI --regen-key`（或程序内的 `<pkg>.RegenKey(configPath)`）：旧密钥立即失效，需重启节点并在 master 前端用新密钥重新添加。

## 部署与安全边界

- **进程间 gRPC 明文**：节点身份只由 16 位 `access_key` 以 `Bearer` 形式承担。抓包即得该节点控制权——管理端口必须限制在受信网络，跨机部署走内网 / VPN / SSH 隧道。
- **安全默认**：五类 `Run` 的缺省 `rpc_listen` 都是 `127.0.0.1:<端口>`，只有显式改成 `0.0.0.0` 或具体网卡才会对外监听；配置文件与 `key.txt` 在 Unix 上收紧到 0600（Windows 的访问控制由 ACL 承担，见 `workersdk` 注释）。
- **单令牌、fail-closed**：服务端只认本节点 `access_key`；令牌为空时拒绝全部调用；没有部署级共享令牌，也没有"关闭鉴权"的开关。
- **数据面不在 SDK 内**：终端 WebSocket、文件直传、代理隧道、裸 TCP 反弹、监听器与后门的交互，按 [`docs/rpc-spec.md`](docs/rpc-spec.md) 对应章节自行实现。
- **不主动注册**：worker 启动时不联系 master、没有周期心跳；master 按需拨号、用完即关。节点与 master 的启动顺序无关。

## 文档索引

| 文档 | 内容 |
|---|---|
| [`AGENTS.md`](AGENTS.md) | **AI agent 总入口**：强制先列项目/功能包菜单，再按提示词开发 |
| [`ai/README.md`](ai/README.md) | AI 文档体系说明、菜单/提示词/完成定义、维护规则 |
| [`ai/master-contract.md`](ai/master-contract.md) | 没有 master 源码时的行为契约摘要（发现、错误、降级、门控、任务、数据面、升级） |
| [`ai/menu.md`](ai/menu.md) | 由 catalog 生成的可选项目与功能包菜单（只读） |
| [`ai/workflow.md`](ai/workflow.md) | 与 AI 协作的分阶段提示词、上下文策略、常见失败模式 |
| [`spec/README.md`](spec/README.md) | 规范体系、契约版本、术语、阅读顺序 |
| [`spec/rpc-contract.md`](spec/rpc-contract.md) | 固定 RPC 总则（服务名、鉴权、错误、GetStatus、禁止事项） |
| [`spec/rpc/`](spec/rpc/) | 五类服务逐方法规范 |
| [`spec/listener-plugin-loading.md`](spec/listener-plugin-loading.md) | 监听器插件加载（0xA8）标准 |
| [`spec/listener-builder.md`](spec/listener-builder.md) | 监听器载荷生成（builder-menu/v1）标准 |
| [`spec/plugin-development.md`](spec/plugin-development.md) | 插件开发标准（包结构、config.json、参数打包、Beacon API） |
| [`spec/beacon-development.md`](spec/beacon-development.md) | beacon 开发标准（caps、任务目录、数据面） |
| [`spec/lateral-movement.md`](spec/lateral-movement.md) | 横向链路标准（xt-lateral/v1） |
| [`spec/data-plane-cipher.md`](spec/data-plane-cipher.md) | 数据面密文格式与协商 |
| [`spec/conformance.md`](spec/conformance.md) | 合规等级、检查矩阵、workercheck 用法 |
| [`docs/rpc-spec.md`](docs/rpc-spec.md) | 平台 RPC 通讯规范的分发副本（事实来源是主仓） |
| [`docs/worker-package.md`](docs/worker-package.md) | `xt-package/1` 安装包规范（包结构与 `install.sh` 契约） |
| [`templates/install-worker.sh`](templates/install-worker.sh) | `xt-package/1` 安装脚本模板（随 SDK 分发） |
| [`templates/install-systemd.sh`](templates/install-systemd.sh) | systemd 单元安装器模板（随 SDK 分发；节点服务只有 systemd 一条托管路径） |

## 版本策略

- `VERSION` 是 SDK 版本，`CHANGELOG.md` 记录每版的契约变化。
- 新增可选方法 / additive 字段不升契约主版本；删除方法、改变字段语义、改变令牌位置或任务内容格式必须提升契约主版本并走 OpenSpec。
- `spec/rpc-manifest.json` 与 proto 的漂移由 `go test ./conformance/` 拦截；提交前请跑 `make check`。
