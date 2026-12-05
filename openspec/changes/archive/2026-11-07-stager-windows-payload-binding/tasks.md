# Tasks

## 1. fileworker `/getcode` 修复

- [x] 1.1 在 `internal/fileworker/beaconapi/getcode.go` 把读取的常驻 key 从 `stager` 改为 `windows`（常量改名并更新注释与日志），验证：`go build ./internal/fileworker/beaconapi/` 通过，且 `grep -n 'windows\|stager' internal/fileworker/beaconapi/getcode.go` 显示 `windows` 为读取目标。
- [x] 1.2 把 `GetCode` 成功响应改为先 marshal `{code,message,data}`、显式设置 `Content-Length` 后用 `c.Data` 写出，验证：1.4 的大载荷测试断言响应无 `Transfer-Encoding: chunked`。
- [x] 1.3 更新 `internal/fileworker/beaconapi/common.go` 的 `residentShellcode` 注释，白名单内容保持不变，验证：`git diff` 仅注释变化，且 `go test ./internal/fileworker/beaconapi/...` 通过。
- [x] 1.4 新增 `internal/fileworker/beaconapi/getcode_test.go`，覆盖 windows 内容、缺 windows、伪装 Host 不匹配、非法 hex、超过 2048 字节不分块，验证：`go test ./internal/fileworker/beaconapi/... -run TestGetCode -v` 全部通过。

## 2. 控制台提示

- [x] 2.1 在 `web-client/src/views/implant/index.vue` 的 shellcode 按钮区增加提示（stager 运行时会拉取 windows 常驻载荷；请先用同一监听器与文件节点生成 Windows Shellcode），验证：`cd web-client && npm run build` 成功，且构建产物可用 `grep -r '常驻载荷' dist` 找到该文案。
- [x] 2.2 确认按钮逻辑、权限与接口调用不变，验证：`git diff web-client/src/views/implant/index.vue` 仅新增提示节点。

## 3. 文档

- [x] 3.1 更新 `docs/rpc-spec.md`：shellcode 桶行与 §5「生成即下载」段落说明 `/getcode` 读取 `windows`、响应必须带 `Content-Length`、`stager` key 保存加载器本身，验证：`grep -n 'getcode\|windows\|stager' docs/rpc-spec.md` 显示新增说明。
- [x] 3.2 更新 `CLAUDE.md` 对应段落（`/getcode` 读取 `windows`；`stager` key 存加载器；先生成 Windows Shellcode 再生成 stager），验证：`grep -n 'getcode' CLAUDE.md` 显示更新后的表述。

## 4. 集成验证

- [x] 4.1 运行 `go test ./internal/fileworker/beaconapi/... ./internal/httpworker/builder/...`、`go build ./...`、`openspec validate --all`、`cd web-client && npm run build`，全部通过。
- [x] 4.2 启动 fileworker，向 `data/shellcode/windows` 与 `data/shellcode/stager` 写入不同且合法的 hex（windows 超过 8 KiB），执行 `curl -s -i -H 'Host: 360.net' http://127.0.0.1:27003/api/v1/getcode`，验证：响应体为 windows 内容、带 `Content-Length`、无 `Transfer-Encoding: chunked`；删除 windows 后重试返回 `{code:401}`。
- [ ] 4.3 控制台回归：添加监听器与文件节点 → 生成 Windows Shellcode → 生成 stager → 下载 stager，验证：两次生成均成功，文件节点上 `windows` 与 `stager` 两个对象均存在。
- [x] 4.4 在 Windows 测试机运行 stager（如环境可用），验证：stager 拉取到全量载荷并成功上线，不再自我循环；无 Windows 环境时以 4.2 的 curl 结果作为替代验证，并在交付说明中注明。
- [x] 4.5 确认未改动协议面，验证：`git diff --stat` 不包含 `pkg/proto/`、`pkg/routes/`、`internal/httpworker/builder/beacons/` 与 Beacons 模板路径。

## Workflow follow-up

- 提案评审通过后运行 `/opsx:apply "stager-windows-payload-binding"` 实施。
- 实施与验证完成后运行 `/opsx:archive "stager-windows-payload-binding"` 合并 delta。
