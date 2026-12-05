# Tasks

## 1. 文件节点：分发物的识别与时效清理

- [x] 1.1 在 `internal/fileworker/tempgc`（或等价新包）定义分发物前缀常量 `vb-inject-` 与识别函数，并在包文档里写明「只按对象 key 前缀识别、节点重启后仍适用、不依赖进程内状态或数据库记录」。验证：新增单测断言 `vb-inject-<uuid>` 判为分发物、插件包等其它 temp key 不判为分发物。
- [x] 1.2 在该包的清扫逻辑里加入 30 分钟时效清理：分发物按最后修改时间满 30 分钟即删除，删除不存在的对象视为成功（幂等）。验证：新增单测断言「到期分发物被删」「未到期分发物保留」。
- [x] 1.3 保持非分发物 temp 对象的既有保留期语义不变（插件包 staging 等仍按原保留期处理，不因新规则被提前删除）。验证：新增单测断言一个超过 30 分钟但未超过原保留期的非分发物对象仍存在。
- [x] 1.4 时效清理写节点系统日志：记录对象 key、字节数与最后修改时间，MUST NOT 包含凭据、密钥或路由。验证：新增单测断言日志文本含 key 与字节数，且不含任何 32 位十六进制凭据串。

## 2. 文件节点：容量上限与最老优先淘汰

- [x] 2.1 实现容量核算与淘汰：在清扫轮次里统计 temp 分区中分发物的合计字节数，超过 100 MiB 时按最后修改时间从最老开始删除，直至合计回到上限以内。验证：新增单测断言「超限后最老的分发物先被删」「总量回到上限内即停止淘汰」。
- [x] 2.2 单份分发物自身超过 100 MiB 时照常落地并清空全部更老的分发物，同时在系统日志留痕。验证：新增单测断言新分发物保留、全部更老分发物被删、日志含该情况。
- [x] 2.3 容量核算只统计分发物：插件包等非分发物 temp 对象不计入额度、不被淘汰。验证：新增单测断言 temp 分区存在大体积非分发物时，分发物额度核算与淘汰结果不受其影响。
- [x] 2.4 时效清理排在容量核算之前执行，容量淘汰只在仍然有效的分发物集合里挑选对象。验证：新增单测断言「一批已过期分发物 + 一批有效分发物」的场景下，淘汰优先命中有效集合中最老的对象而非过期对象。
- [x] 2.5 淘汰动作幂等且留痕可区分：重复清扫不报错，日志能区分「时效到期删除」与「容量淘汰删除」。验证：新增单测断言二次清扫无错误、日志原因字段可区分。

## 3. master：注入取件凭据窗口与失败语义

- [x] 3.1 在 `internal/master/api/inject.go` 的 `grantInjectPull` 把注入/克隆的 PULL 凭据有效期钳制为 `min(credentialTTL(sleep), 1800)`，保证凭据不比分发物活得久。验证：`internal/master/api/inject_test.go` 新增用例断言心跳较慢时 TTL 仍不超过 1800 秒。
- [x] 3.2 确认文件节点在分发物已被时效清理、被容量淘汰或已被取走时返回可读的失败原因，MUST NOT 长时间挂起等待对象出现（复用 `internal/fileworker/beaconapi` 取件路径的既有错误帧）。验证：新增单测断言对象不存在时返回失败帧而非等待。
- [x] 3.3 保留编排失败时的显式清理（`discardInjectArtifact`），并确认它与新的时效/容量规则并存时重复删除不报错。验证：`internal/master/api/inject_test.go` 新增用例断言编排失败后临时对象被删除、再次删除视为成功。

## 4. SDK 规范同步

- [x] 4.1 改 `sdk/spec/rpc/fileworker.md`：在 §2 六桶表的 temp 行与新增的「中转分区分发物的生命周期」小节里载明分发物前缀、30 分钟自动失效、100 MiB 合计上限与最老优先淘汰规则。验证：人工复核该节语义与 `openspec/specs/object-storage` 的新增要求一致。
- [x] 4.2 改 `sdk/spec/listener-builder.md`：§3 产物推送第 3 条补「`shellcode_credential` 绑定非常驻 key 时产物落在该绑定 key 下、`shellcode_object_key` 如实回填本次实际落地的 key」；§4 删改「常驻 key 是注入/克隆链路的取件地址」这一与主仓冲突的表述。验证：人工复核该文件不再把常驻 key 说成注入取件地址。
- [x] 4.3 在 `sdk/CHANGELOG.md` 的 `[Unreleased]` 段记录该规范变化，并声明 RPC 方法集与 `rpc-manifest.json` 未变。验证：`cd sdk && make check` 通过（格式化、vet、单测、契约漂移检查全绿）。

## 5. 主仓规范文档同步

- [x] 5.1 改 `docs/rpc-spec.md`：§5.2 的桶表 temp 行与 §6.5 产物推送凭据章节补分发物的失效与容量规则，并注明注入取件凭据窗口上限 1800 秒。验证：人工复核正文与三份 delta 的语义一致。
- [x] 5.2 同步 `sdk/docs/rpc-spec.md` 分发副本（仅路径前缀按 SDK 模块根目录改写，正文语义一致）。验证：逐节比对两份文档，除路径前缀外无内容差异。

## 6. 收尾核对

- [x] 6.1 协议面零变更核对：`sdk/proto/*.proto`、`sdk/routes/layout.go`、四棵 Beacons 模板树（`internal/httpworker/builder/beacons/http/*`）、任务类型常量与桶权限矩阵均无改动，`sdk/spec/rpc-manifest.json` 未重新生成。验证：`git diff --stat` 逐项复核 + `cd sdk && make check` 通过。
- [x] 6.2 跑全量校验：`openspec validate --all` 与 `go test ./internal/fileworker/... ./internal/master/api/...`。验证：两条命令均无失败项。

## Workflow follow-up

- 提案评审通过后运行 `/opsx:apply shellcode-dispatch-lifecycle` 实施本变更。
- 实施完成后运行 `/opsx:archive shellcode-dispatch-lifecycle` 把三份 delta 合并回 `openspec/specs/`。
