# msgbox —— Windows x64 BOF 插件示例

一个最小可用的 BOF 弹窗插件，用来验证整条插件链路：

- 插件包上传、文件节点加工与 manifest 登记；
- 前端按 `config.json` 渲染参数表单；
- master 的 `bof_pack` 参数打包；
- 后门内存加载 COFF、解析导入并调用入口 `go`；
- `BeaconPrintf` 回显与任务结果落库。

## 构建

```bash
cd sdk/examples/plugin-bof/msgbox
./build.sh
```

产物：

```
dist/stage/msgbox/main.o   # x86-64 COFF 对象
dist/msgbox.zip            # 插件包（顶层目录 msgbox/，含 config.json 与 main.o）
```

`build.sh` 用 `x86_64-w64-mingw32-gcc` 编译，参数与
[`sdk/spec/plugin-development.md`](../../../spec/plugin-development.md) 推荐一致；
可用 `CC=/path/to/gcc ./build.sh` 覆盖编译器。

打包用玄同插件 SDK 的 `pluginbuild`，它会先校验 `config.json` 与 COFF 载荷，
不合规就不出包——插件作者不需要上传到平台才知道包写错了。

## Beacon API 声明

源码直接包含 SDK 提供的头文件，不必手写 `__declspec(dllimport)` 声明：

```c
#include "xuantong_beacon.h"
```

头文件在 [`sdk/pluginsdk/include/`](../../../pluginsdk/include/)，
声明的 API 集合与后门加载器实际提供的集合一一对应（由平台的一致性测试守护）。

## 使用

1. 前端「文件管理」选择在线文件管理节点，点「上传插件包」，选择 `dist/msgbox.zip`；
   上传后自动进入「插件」分区（文件节点完成加工登记）。
2. 「主机管理」选择一台**在线 Windows x64** 主机，进入主机详情 →「加载插件」。
3. 选择 `msgbox`，`text` 参数可留空（用 `config.json` 的默认文本）或自定义；
   下发后被控端桌面弹出消息框。
4. 点击「确定」后任务结果回显 `msgbox: MessageBoxW 返回 1`；任务日志中同时可见
   `msgbox: 即将弹窗，文本 N 字节`。

> 弹窗是同步调用：在点击确定之前该插件任务一直处于执行中，但后门心跳在独立
> goroutine 中运行，不受影响。若被控端 session 没有可见桌面（如 Session 0），
> 消息框不会显示，任务会一直等待，建议只在交互式登录会话中做该测试。

## 预期输出

```
msgbox: 即将弹窗，文本 74 字节
msgbox: MessageBoxW 返回 1
```

`MessageBoxW` 返回值 1 对应 `IDOK`。
