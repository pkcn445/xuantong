# Tasks

> 每项后跟一句验证方式。模板树改动 MUST 成对同步（Linux ↔ ShellCode/Linux、Windows ↔ ShellCode/Windows），由 parity 测试守护逐字节一致。

## 1. 提案

- [x] 1.1 人工评审 proposal / design / 五份 delta，确认「架构校验双层」「exe 能力保留而加固」「凭据在 worker 侧脱敏落库」三条取舍（验证：评审意见并入 design.md 的 Decisions）

## 2. Linux 后门模板树

- [x] 2.1 `Linux/core/memfd_exec.go`：`runMemfd` 改用 `exec.CommandContext` + 300 秒超时，子进程 `Setpgid` 自成组，超时经 `cmd.Cancel` 整组终止并设 `WaitDelay`（验证：`Linux/core/memfd_exec_test.go` 超时用例通过）
- [x] 2.2 `Linux/core/memfd_exec.go`：标准输出与标准错误各接一个 512 KiB 封顶 writer，超出部分丢弃但返回完整写入长度（不打断子进程），结果末尾追加截断提示；区分正常退出 / 非零退出（附 stderr）/ 超时三种文案（验证：封顶与 stderr 用例通过）
- [x] 2.3 新增 `Linux/core/plugin_exec.go`：解析插件 ELF 头的 `e_machine`（含大小端判断），映射到 GOARCH 口径并与 `runtime.GOARCH` 比对，不符时返回含插件架构与目标主机架构的错误（验证：`plugin_exec_test.go` 覆盖一致 / 不一致 / 非法头）
- [x] 2.4 `Linux/core/plugin.go`：`LoadPlugin` 在内存拉取之后、建 memfd 之前调用架构校验，不符即回报并结束任务（验证：单测断言不匹配时不调用 `memfdLoad`）
- [x] 2.5 把 2.1–2.4 同步到 `ShellCode/Linux/core/` 下的同名文件（验证：`internal/httpworker/builder/linux_plugin_sync_test.go` 通过）
- [x] 2.6 `internal/httpworker/builder/linux_plugin_sync_test.go`：补 `plugin_exec.go` 的逐字节一致断言（验证：`go test ./internal/httpworker/builder/ -run LinuxPlugin` 通过）

## 3. Windows 后门模板树

- [x] 3.1 `Windows/core/plugin.go`：`getTempPath` 改用 `os.TempDir()`，`crypto/rand` 生成 16 位十六进制文件名，按 filetype 决定扩展名，删除硬编码 `C:\Windows\Temp` 与相对路径 `"a"` 分支（验证：`GOOS=windows go build -mod=vendor ./...` 通过）
- [x] 3.2 `Windows/core/plugin.go`：`DownPlugin` 建文件改用 `O_CREATE|O_EXCL` 与收紧的权限，防止被预置文件抢位（验证：同上编译通过，代码审阅确认 `O_EXCL`）
- [x] 3.3 `Windows/core/plugin.go`：`LoadPlugin` 的落地文件清理覆盖下载失败分支，成功与失败都不留残留（验证：同上编译通过，代码审阅确认清理位置）
- [x] 3.4 `Windows/core/bof/loader_windows.go`：入口调用移入独立线程执行并设 300 秒上限，超时则丢弃该 BOF 后续输出、给出可读结果、释放会话占用使后续 BOF 仍可下发（验证：`GOOS=windows go build -mod=vendor ./...` 通过；实机验证列入第 8 组）
- [x] 3.5 把 3.1–3.3 同步到 `ShellCode/Windows/core/plugin.go`，把 3.4 同步到 `ShellCode/Windows/core/bof/loader_windows.go`（验证：`go test ./internal/httpworker/builder/ -run BOF` 通过）

## 4. 文件节点与插件元数据

- [x] 4.1 新增 `pkg/pluginarch`：提供插件架构别名归一化（`x64`/`x86_64`→amd64、`aarch64`→arm64、未知→空串）与 GOARCH↔`e_machine` 映射（验证：`pkg/pluginarch` 单测覆盖各别名与未知值）
- [x] 4.2 `pkg/model/c2.go`：`Plugin` 结构体加 `Arch` 字段（验证：`go build ./pkg/...` 通过，GORM AutoMigrate 自动加列）
- [x] 4.3 `internal/fileworker/meta/meta.go`：`AddPlugin` 增加 arch 参数并写入记录（验证：`internal/fileworker/meta` 单测通过）
- [x] 4.4 `internal/fileworker/rpcserver/plugin.go`：`ProcessPlugin` 把 `config.json` 声明的架构传给 `AddPlugin`；`validateELF` 改用 `pkg/pluginarch` 归一化，去掉本地别名表（验证：`internal/fileworker/rpcserver` 的 ELF 校验单测通过）
- [x] 4.5 `internal/fileworker/rpcserver/server.go`：插件元数据列举的 `extra` 追加第 7 段（声明架构），前 6 段顺序不变（验证：单测断言 `extra` 结构与存量记录缺该段时返回空串）
- [x] 4.6 补充 fileworker 侧单测：ELF 架构归一化复用共享包、`extra` 第 7 段写入与读取（验证：`go test ./internal/fileworker/...` 通过）

## 5. master 编排前置校验

- [x] 5.1 `internal/master/api/plugin.go`：`pluginFile` 增加 `Arch` 字段，从插件元数据 `extra` 第 7 段读取，段位缺失时为空串（验证：`internal/master/api` 单测通过）
- [x] 5.2 `internal/master/api/plugin.go`：`checkPluginHost` 的 ELF 分支增加架构比对，用 `pkg/pluginarch` 归一化后与主机 `cpu` 比较，不符返回含插件架构与目标主机架构的错误（验证：单测断言架构不符被拒）
- [x] 5.3 `internal/master/api/plugin.go`：架构不符 MUST NOT 铸发凭据、不下发任务（验证：单测断言未发生 `GrantTransfer` 调用）

## 6. 监听器节点任务日志脱敏

- [x] 6.1 新增 `pkg/taskredact`：提供 `StripCredentials`（只把凭据段换成 `***`，其余结构原样保留）与 `ForDisplay`（从 master 侧迁入的展示脱敏，含 base64 参数字节数计算）（验证：`pkg/taskredact` 单测覆盖各任务类型的段位）
- [x] 6.2 `internal/master/api/cmd.go`：`redactTaskContent` 改为委托 `pkg/taskredact.ForDisplay`，删除本地 `redactBOFContent` 实现（验证：`internal/master/api` 现有脱敏用例全绿）
- [x] 6.3 `internal/master/api/tasksummary.go`：`bofParamBytes` 迁入共享包并改为调用（验证：编译通过，摘要用例全绿）
- [x] 6.4 `internal/httpworker/rpcserver/server.go`：任务日志落库改用 `StripCredentials`，内存队列内容保持原文不变，并在写库处注释说明「原文只在内存队列」（验证：单测断言落库值为脱敏版、队列取出的仍是原文）
- [x] 6.5 核对控制台与 MCP 展示的 `task_content` 与改造前逐字一致（验证：`pkg/taskredact` 的 `TestStripThenDisplayMatchesDirectDisplay` 断言经落库副本再展示的结果等于改造前的展示值）

## 7. 文档与规范同步

- [x] 7.1 `docs/linux-plugin.md`：补执行超时（300 秒）、输出上限（512 KiB）、架构校验（后端权威 + master 前置）与截断/超时文案（验证：`grep -n "超时" docs/linux-plugin.md` 命中）
- [x] 7.2 `docs/bof-plugin.md`：补 BOF 入口超时与超时后释放占用的语义、Windows 非 BOF 插件的落地路径要求、插件 `extra` 第 7 段架构（验证：`grep -n "extra" docs/bof-plugin.md` 命中）
- [x] 7.3 `docs/rpc-spec.md`：0xA8 段补执行期约束（超时、输出上限、架构校验、Windows 落盘路径）（验证：`grep -n "0xA8" docs/rpc-spec.md` 命中新口径）
- [x] 7.4 `CLAUDE.md`：插件加载相关段落补执行期护栏与架构前置校验口径（验证：`grep -n "插件" CLAUDE.md` 命中）
- [x] 7.5 `sdk/spec/rpc/fileworker.md`：补插件 `extra` 第 7 段为可选声明架构、缺省时 master 不做架构前置校验；`sdk/CHANGELOG.md` 记一笔（验证：`cd sdk && make check` 通过）
- [x] 7.6 `openspec/config.yaml` 的 `context`：0xA8 相关句补执行期约束（验证：`grep -n "0xA8" openspec/config.yaml` 命中）

## 8. 验证

- [x] 8.1 `go build ./... && go test ./internal/... ./pkg/...` 全绿（验证：命令输出无 FAIL；`internal/master/deploy` 的两个 SSH 上传用例在**未含本变更的基线上同样失败**，属本机 SSH 测试服务端环境问题，已在验收文档记录）
- [x] 8.2 `cd sdk && make check` 通过（验证：格式化、vet、单测、契约漂移检查全绿）
- [x] 8.3 `openspec validate --all` 通过（验证：命令输出无 invalid）
- [x] 8.4 Linux 实机：正常插件、输出超限被截断（524310 字节 + 截断提示）、挂死插件 300 秒超时终止、架构不符被 master 前置拒绝与后端兜底拒绝、超时后同主机仍可执行（验证：任务结果与实机观察已记录到验收文档）
- [x] 8.5 监听器节点实机：下发一次 0xA8 后查节点库 `c2_task_log`，凭据段 MUST 为 `***`；控制台任务日志展示与改造前逐字一致（验证：sqlite 查询为 `192.168.124.19:27003|***|elf||`，控制台接口返回同样内容）
- [x] 8.6 Windows 实机：正常 BOF 加载、BOF 入口超时后任务拿到结果且后续 BOF 仍可下发、exe 插件落地路径落在临时目录且文件名不可预测（验证：验收文档 §4 记录任务标识、结果与落盘/清理观测；超时期间 `whoami` 任务正常返回，证明心跳未被拖住）
- [x] 8.7 新增 `docs/verification-2026-11-22-plugin-chain-hardening.md` 记录实机步骤与结果，含 Windows 待验项清单（验证：文档含 §实际结果）

## Workflow follow-up

- 评审通过并实施完成后运行 `openspec archive 2026-11-22-plugin-chain-hardening -y` 合并 delta 回基线 spec。
- 归档后 `grep` 基线 spec，确认旧的「按对象 key 直取」「不消耗一次性 token」等表述已不在基线中。
