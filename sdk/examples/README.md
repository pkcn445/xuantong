# 示例

两类示例：**节点示例**演示「实现 `Service` → 装配 → 在 master 添加」的接入路径；
**插件示例**演示「写插件 → 打成插件包 → 上传加载」的接入路径。

## 节点示例

| 示例 | 类型 | 演示内容 |
|---|---|---|
| [`listener-tcp`](listener-tcp/) | `listener`（`tcp/v1`） | 9 个业务方法（第 10 个 `GetStatus` 由 SDK 组装）、任务队列、`0xA8` 插件加载的不透明中转、能力清单裁剪、`HostExec` / `ConsoleExec` |
| [`beacon-tcp`](beacon-tcp/) | beacon（示例私有 TCP 协议） | 与 `listener-tcp` 成对的最小 beacon：hello/poll/result 控制循环、`0xA1` 命令、`0xA5`/`0xA6` 文件面（`FSClient`）、caps 如实声明、未知类型降级 |

运行：

```bash
cd sdk
go run ./examples/listener-tcp
```

启动后终端会打印 16 位接入密钥。它不会真的连接后门——示例的后门侧交互是空的；这正是监听器协议中立的体现：master 只经 `ListenerWorkerService` 管主机、下发任务、取结果，怎么送达后门由实现者决定。

验证：

```bash
# 另开一个终端，用示例打印的密钥检查契约
go run ./cmd/workercheck -addr 127.0.0.1:7970 -key <16位密钥> -kind listener
```

> 示例默认监听 `127.0.0.1:7970`、配置文件 `./listener_sdk.json`、密钥文件 `./key.txt`。
> 这些运行时文件已在 `.gitignore` 中忽略。

## 插件示例

| 示例 | 类型 | 演示内容 |
|---|---|---|
| [`plugin-bof/msgbox`](plugin-bof/msgbox/) | `bof`（Windows x64） | COFF 对象编译、`config.json` 的带类型参数、Beacon API 头文件的使用 |
| [`plugin-bof/hostinfo`](plugin-bof/hostinfo/) | `bof`（Windows x64） | 主机信息/工具 API、截图输出、`BEACON_CALLBACK` 注册与注销自检 |
| [`plugin-elf/hostinfo`](plugin-elf/hostinfo/) | `elf`（Linux） | 静态编译、ELF 头与声明架构、`config.json` 的字符串参数 |

构建（BOF 示例先用 `bofcheck` 预检，再用 `pluginbuild` 校验并出包）：

```bash
cd sdk/examples/plugin-bof/msgbox && ./build.sh    # 需要 mingw-w64
cd sdk/examples/plugin-bof/hostinfo && ./build.sh  # 需要 mingw-w64
cd sdk/examples/plugin-elf/hostinfo && ./build.sh
```

BOF 出包前也可以单独做黑盒检查（入口符号、Beacon API 导入、回调类型）：

```bash
cd sdk
# 先跑示例的 build.sh；载荷在 dist/stage/hostinfo/main.o
go run ./cmd/bofcheck -src ./examples/plugin-bof/hostinfo/dist/stage/hostinfo
```

插件的开发规范见 [`../spec/plugin-development.md`](../spec/plugin-development.md)；
`bofcheck` 的检查项与局限见第 10 章。
