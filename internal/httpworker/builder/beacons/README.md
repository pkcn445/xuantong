# 后门源码模板（端点自带）

这里的模板按**端点类型（指令传输协议）**分目录，端点编译植入物时用自己配置里的
`protocol` 选对应的模板树：

```
beacons/
├── http/            HTTP 控制面（当前实现）
│   ├── Linux/       独立 module（trojan_for_linux），自带 vendor
│   ├── Windows/     独立 module（trojan_for_windows），自带 vendor
│   └── ShellCode/   shellcode 与 stager：C stager 源码、Linux/Windows shellcode 模板
├── websocket/       预留：WebSocket 控制面模板树（尚未提供）
├── tcp/             预留：TCP 控制面模板树（尚未提供）
├── temp/            编译临时目录（运行时创建，编译完即清理）
└── out/             编译产物落地目录（运行时创建，推送资源中心后删除）
```

约定：

- **四棵模板树各自是独立 Go module，编译时用 `-mod=vendor`**，所以 vendor 目录必须随模板一起移动；
  根模块的 `go build ./...` 会自动忽略它们。
- 每棵模板树里的 `config/conf.go` 是编译期生成的占位文件：端点写入 `KEY/HTTP/YUN/SERVER/PORT/ROUTE/API[6]`
  与 `RSERVER/RPORT/RAPI[7]`（见 `internal/endpoint/builder`）。
- 新增协议时在这里建同名目录（如 `websocket/Linux`），并在 `internal/endpoint/transport` 里实现对应协议；
  两边都齐了，端点的 `--protocol` 才有得选。
- `temp/` 与 `out/` 的位置可用端点的 `--beacons-dir` 改变根目录，二者总是相对该根目录。
