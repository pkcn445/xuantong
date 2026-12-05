# Tasks

## 1. 共享密文实现（单一来源）

- [x] 1.1 在 `pkg/crypto/crypto.go` 增加 v3 格式：`"v3:" + hex(nonce12‖ct‖tag16)`，AES-128-GCM，AAD 由调用方传入；nonce 取 `crypto/rand`，每条消息独立。验证：新增用例覆盖加解密往返、篡改被检出、同一密钥两次加密密文不同且 nonce 不同。
- [x] 1.2 扩展 `pkg/crypto/crypto.go` 的自动判别逻辑：按前缀判别 v3 → v2 → v1，绝不按长度判别。验证：新增用例覆盖三种格式的自动判别，以及"长度合法但明文错误"的情形不被误判。
- [x] 1.3 在 `pkg/crypto/crypto.go` 增加「声明能力后拒绝降级」的判定辅助函数。验证：新增用例覆盖声明 v3 后收到旧格式即被拒、未声明时旧格式仍可解密。
- [x] 1.4 在 `pkg/crypto/crypto_test.go` 补齐 v3 相关用例文件内容。验证：`go test -mod=vendor ./pkg/crypto/` 通过。

## 2. 四棵模板树同步（parity 约束）

- [x] 2.1 把 `pkg/crypto/crypto.go` 的改动同步到四棵模板树的 `tools/aestools.go`（仅包名不同）。验证：`go test -mod=vendor ./internal/httpworker/builder/ -run TestCipherTemplatesStayInSync` 通过。
- [x] 2.2 把 `pkg/crypto/crypto_test.go` 的改动同步到四棵模板树的 `tools/aestools_test.go`。验证：同上 parity 测试通过。
- [x] 2.3 扩展 `internal/httpworker/builder/cipher_parity_test.go`：新增断言 v3 格式常量与 AAD 构造在四棵树与服务端同源。验证：parity 测试通过。
- [x] 2.4 改写 `TestProxyTunnelKeepsLegacyCipher`：代理面 MUST 支持认证格式，同时 MUST 仍能与未声明能力的存量后端以旧格式互通。验证：新断言通过。
- [x] 2.5 确认四棵模板树各自的 `go build` 通过（各树独立 module 与 vendor）。验证：逐树 `cd <tree> && go build -mod=vendor ./...` 成功。

## 3. 文件面握手与收发

- [x] 3.1 在 `pkg/beacondp/protocol.go` 的握手消息里增加格式能力字段（凭据加密的帧内，不可伪造）。验证：新增用例覆盖能力字段的编解码往返。
- [x] 3.2 **经复核后取消**：握手帧逐把试解 CBC **不存在可观察的 padding oracle**（服务端对所有候选的失败路径一致，链路观察者无法区分）。握手帧另有 Magic 与凭据指纹校验，篡改本就会被拒。改为记录该复核结论，不做握手帧 GCM 化。
- [x] 3.3 在 `internal/fileworker/beaconapi/common.go` 把 `X-VB-Cipher` 请求头降级为提示，回包格式改由握手帧声明决定。验证：新增用例断言请求头声明 v3 但握手帧未声明时仍回旧格式。
- [x] 3.4 在 `internal/fileworker/beaconapi/{http,pull,push}.go` 的收发路径接入 v3 与 AAD（绑定方向与对象 key）。验证：新增用例覆盖跨对象/跨方向重放被拒。
- [x] 3.5 在 `internal/fileworker/beaconapi/` 实现后端 fail-closed：声明 v3 后收到非 v3 回包即拒绝。验证：新增用例覆盖降级被拒。

## 4. 终端面与代理面

- [x] 4.1 在 `internal/ptyworker/pty/pty.go` 的终端面按受保护通道协商格式并接入 v3 与 AAD。验证：新增用例覆盖旧后端仍以旧格式回帧（既有兼容承诺）。
- [x] 4.2 在 `internal/proxyworker/forward/control.go` 的控制帧里携带格式能力，并按后端声明选择控制帧格式。验证：新增用例覆盖存量后端收到旧格式控制帧。
- [x] 4.3 在 `internal/proxyworker/forward/data.go` 与 `crypt.go` 接入 v3 与 AAD（绑定方向与 stream token）。验证：新增用例覆盖篡改帧被检出、跨 stream 重放被拒。
- [x] 4.4 在 `internal/proxyworker/forward/` 实现后端 fail-closed。验证：新增用例覆盖降级被拒。

## 5. master 侧

- [x] 5.1 **范围外**：master 与文件节点之间的产物推送（`pkg/beacondp`）不接入 v3——两端同属本平台、fileworker 侧校验对象 key 与内容，中间人篡改只会导致推送失败，且它没有能力协商通道。
- [x] 5.2 确认 master 侧主机能力（caps）是否需要新增「数据面支持 v3」标识；如需要，按既有 caps 命名与解析约定实现并同步前端展示。验证：新增用例覆盖 caps 解析。

## 6. 文档与规范同步

- [x] 6.1 同步 `docs/rpc-spec.md` §4.6/§4.7：v3 格式定义、能力协商改为受保护通道、后端 fail-closed 语义、代理面纳入范围。验证：文档描述与实现一致。
- [x] 6.2 同步 `sdk/docs/rpc-spec.md`（分发副本）。验证：两份文档的相关章节内容一致。
- [x] 6.3 同步 `CLAUDE.md` 中「数据面密文格式」段的描述。验证：人工复核。
- [x] 6.4 明确 `sdk/spec/` 是否需要补充数据面密文规范（当前 `sdk/spec/` 未覆盖数据面密文，第三方文件节点无规范可依）。验证：按结论更新 `sdk/spec/` 与 `sdk/CHANGELOG.md`。
- [x] 6.5 运行 `openspec validate --all` 确认 delta 合法。验证：命令输出无失败项。

## 7. 端到端验收

- [x] 7.1 本机起 fileworker 与 http_bind_worker：新后端走 v3，文件收发正常；篡改一个字节后节点拒绝该帧。验证：手工走查并记录。
- [x] 7.2 确认存量后门（不声明 v3）与新节点仍能文件互通。验证：手工走查并记录。
- [x] 7.3 本机起 proxy 节点与后端：转发数据走 v3，篡改帧被检出；旧格式后端仍能转发。验证：手工走查并记录。

## Workflow follow-up

- 归档：`openspec archive data-plane-aead-v3 -y`，归档前确认 tasks 全部勾选、代码已合入、四棵模板树与 parity 测试已同步、文档已更新。
