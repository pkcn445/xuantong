# hostinfo —— Linux ELF 插件示例

一个最小可用的 ELF 插件（打印主机名、内核版本、架构与当前用户），用来验证
Linux 插件链路：插件包上传加工 → 主机详情「加载插件」→ 后门把对象读进内存 →
`memfd_create` 承载 → 以 `/proc/self/fd/3` 为可执行路径在子进程中执行 → 回收标准输出。

## 构建

```bash
cd sdk/examples/plugin-elf/hostinfo
./build.sh
```

产物：

```
dist/stage/hostinfo/main   # 静态链接的 Linux 可执行文件
dist/hostinfo.zip          # 插件包（顶层目录 hostinfo/，含 config.json 与 main）
```

优先静态链接，避免目标机 glibc/musl 版本不匹配：

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o main .
```

需要 arm64 目标机时用 `GOARCH=arm64 ./build.sh`，并把 `config.json` 的 `arch`
改成 `arm64`——声明的架构会与插件 ELF 头的 `e_machine` 比对，不一致会被拒。

打包同样走 SDK 的 `pluginbuild`，出包前会校验 ELF 头与声明架构。

## 使用

1. 前端「文件管理」选择在线文件管理节点，上传 `dist/hostinfo.zip`；
2. 「主机管理」选择一台**在线 Linux** 主机，进入主机详情 →「加载插件」；
3. 选择 `hostinfo`，参数可留空（会作为单个 argv 传入并回显），下发。

## 预期输出

```
hostinfo: arch=linux/amd64
hostinfo: hostname=<主机名>
hostinfo: kernel=Linux <版本> ...
hostinfo: uid=0 gid=0
hostinfo: arg=<操作员填写的参数>
```

## 已知限制

- 目标机若启用了 `vm.memfd_noexec`（内核 6.3+）或隐藏了 `/proc`，插件执行会失败——
  后门会回报具体原因，**不会回退到落盘执行**。
- 插件在独立子进程中运行，崩溃或非零退出不影响后门心跳；执行时间上限 300 秒，
  标准输出与标准错误各封顶 512 KiB。
