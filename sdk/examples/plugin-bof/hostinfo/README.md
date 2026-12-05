# hostinfo —— BOF 主机信息 API 验证样例

调用 5 个主机信息 Beacon API 与 3 个工具 API，作为这些 API 的实机验证载体：

| API | 输出行 |
|---|---|
| `BeaconGetUserName` + `toWideChar` 往返 | `user   : 域\用户 (toWideChar roundtrip N wide chars)` |
| `BeaconGetComputerName` | `host   : 主机名` |
| `BeaconGetProcessId` + `BeaconFormatInt` 拼装 | `pid    : <pid>` |
| `BeaconGetSessionId` | `session: <sid>` |
| `BeaconGetNamedPipeName` | `pipe   : \\.\pipe\...`（直连后门为 `(direct beacon, no lateral pipe)`） |

参数读取走 `BeaconDataPtr`（原始指针、不拷贝），演示工具 API 的第三处用法。

## selftest 回调自检

`selftest=1` 时额外发出：

- 内嵌 1×1 透明 PNG（68 字节，**md5 `c5af1d0eb19ee8b9d16078c7a855efe5`**），
  走 `CALLBACK_SCREENSHOT`(0x03)——任务结果应出现
  `[VB-SCREENSHOT:png-base64 len=68]` … `[/VB-SCREENSHOT]` 标记块，前端渲染成
  图片；提取 base64 解码后应与上述 md5 一致：
  `grep -A1 'VB-SCREENSHOT' result.txt | tail -1 | tr -d '\r' | base64 -d | md5sum`
- **回调注册/注销自检**：用 `BEACON_CALLBACK` typedef 注册一个
  `CALLBACK_KEYSTROKES`(0x04) 回调，注册前后各发一条键击：
  - 注册前的 `keystrokes: before callback registration` 与注销后的
    `keystrokes: after callback unregistration` **应出现在任务结果**；
  - 注册期间的两条 `keystrokes: intercepted line N` **不应出现在任务结果**，
    而是被回调攒进上下文，最后由 `callback: intercepted 2 call(s), 64 bytes`
    加原文回显证明拦截生效。
  - 注册/注销都检查返回值（成功为 TRUE）。

## 构建与验证

```bash
./build.sh        # 需 x86_64-w64-mingw32-gcc；先 bofcheck 预检，再出 dist/hostinfo.zip
```

上传插件包到文件管理节点后，在 Windows x64 主机详情「加载插件」执行：
不填参数核对 5 行主机信息；`selftest` 填 1 核对回调链路。参数打包预览：

```bash
cd <sdk> && go run ./cmd/pluginbuild packargs \
  -src ../examples/plugin-bof/hostinfo -args '{"selftest":1}'
# 01000000
```

出包前也可以单独跑黑盒检查（入口、Beacon API 导入、回调类型、系统导入）：

```bash
cd <sdk> && go run ./cmd/bofcheck -src ../examples/plugin-bof/hostinfo/dist/stage/hostinfo
# 或直接检查对象
cd <sdk> && go run ./cmd/bofcheck -file ../examples/plugin-bof/hostinfo/dist/stage/hostinfo/main.o
```

规范文档见 [`../../../spec/plugin-development.md`](../../../spec/plugin-development.md)
第 7 章（入口与导入）、第 8 章（Beacon API）、第 10 章（bofcheck）。
