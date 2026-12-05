# Windows 反斜杠 zip 插件包兼容性修复（plugin-zip-separator）

- 日期：2026-11-22
- 类型：缺陷修复（不涉及 RPC 契约、`0xA8` 内容格式、路由下标与配置项）
- 问题：Windows 资源管理器 / PowerShell `Compress-Archive` 生成的 zip 把条目名写成
  `exe-plugin\config.json`；`util.Unzip` 按 `"/"` 计算顶层目录前缀后直接
  `strings.TrimPrefix(f.Name, prefix)`，反斜杠条目匹配不上，`config.json` 被解到
  `exe-plugin/` 子目录，`plugin.info` 回报「读取插件配置文件失败」。
- 修复：`sdk/util/unzip.go` 在剥离顶层目录前把条目名中的 `\` 归一化为 `/`（Zip-Slip
  校验仍针对原始条目名，越界语义不变）；主仓 `vendor/xuantong/sdk/util/unzip.go` 同步。
- 兼容性：正斜杠包行为不变；带 `\` 的越界条目（如 `..\evil.txt`）仍被拒绝。

## 1. 单元测试

`cd sdk && go test ./util/ -run TestUnzip -v`：

| 用例 | 结果 |
|---|---|
| 新增 `TestUnzipBackslashSeparators`：全反斜杠、无目录条目的包 | 通过：`config.json` / `main.o` 落在根目录，`whoami/` 子目录不存在 |
| 新增 `TestUnzipMixedSeparators`：混合分隔符与多级子目录（`pkg\sub\readme.txt`） | 通过 |
| 空包、Zip-Slip（含 `..\escape.txt`）、顶层剥离、文件权限等既有用例 | 全部通过（权限用例在 Windows 上按既有逻辑跳过） |

## 2. Windows 实机复验

- 平台：`192.168.178.155` 的 `/APP/xuantong`；按修复后的源码重建 fileworker
  （`-mod=vendor`，旧二进制备份在 `backup-20261122-zipfix/`），重启后探活在线。
- 复现包：用 `Compress-Archive` 打包同一个 exe 插件目录为 `plugin-exe-bs.zip`，
  python `zipfile` 确认条目名为 `exe-plugin\config.json`、`exe-plugin\main.exe`。
- 修复前（上一轮同类包）：`plugin.info` → `读取插件配置文件失败`。
- 修复后：

| 步骤 | 实测 |
|---|---|
| 加工 | `plugin.info` → `添加插件成功`，插件 id `a8c586dc-2b5b-4663-99b6-1d906ae5efd3` |
| 下发 | `plugin.load` 受理，任务 `fb55b176-be94-4e13-ab1e-9b27bdacae5f` |
| 结果 | `plugin-exe: exe=C:\Users\15277\AppData\Local\Temp\b57106cdbc77ef30.exe args=["zipfix"]` / `slept 20s, exit` |
| 任务日志 | `task_content=192.168.178.155:27003\|***\|exe\|exec\|zipfix` |

被控端为 Windows 11 `DESKTOP-1AM242Q`（主机标识 `6fdae084…`，后门 PID 8408）。

## 3. 质量门禁

| 项 | 结果 |
|---|---|
| `cd sdk && make check` | 通过（fmt-check / vet / test） |
| 测试机 `go build -mod=vendor ./cmd/fileworker` | 通过（Linux amd64） |
| `openspec validate --all` | 32 项通过，0 失败（本次不涉及 spec 变更） |
