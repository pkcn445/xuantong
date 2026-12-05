# Spec Delta

## ADDED Requirements

### Requirement: 主机信息与工具 Beacon API

加载器 MUST 向 BOF 提供主机信息 API：`BeaconGetUserName`、`BeaconGetComputerName`、`BeaconGetProcessId`、`BeaconGetSessionId`、`BeaconGetNamedPipeName`，以及工具 API：`toWideChar`、`BeaconFormatInt`、`BeaconDataPtr`。签名按玄同头文件约定：字符串类 API 为 `(char *buffer, int length)` 写入调用方缓冲区并按长度截断补 NUL。BOF 引用加载器未提供的 Beacon API 符号时，MUST 返回提示需重新编译部署后门的可读错误。

#### Scenario: 直连后门读取主机信息

- **WHEN** 直连后门上的 BOF 依次调用 `BeaconGetUserName`、`BeaconGetComputerName`、`BeaconGetProcessId`、`BeaconGetSessionId`
- **THEN** 四个 API MUST 返回与该后门进程一致的用户名（SAM 风格 `域\用户`）、计算机名、PID 与会话 ID
- **AND** 缓冲区不足时 MUST 截断补 NUL，失败时返回 FALSE

#### Scenario: 冒充后用户名跟随变化

- **WHEN** 后门经 `BeaconUseToken` 或 0xB9 冒充其它身份后调用 `BeaconGetUserName`
- **THEN** 返回的 MUST 是当前线程有效令牌对应的被冒充身份
- **AND** 还原（revert）后再次调用 MUST 恢复为原进程身份

#### Scenario: 管道名按横向角色返回

- **WHEN** 横向 SMB 叶子后门调用 `BeaconGetNamedPipeName`
- **THEN** MUST 返回该叶子配置的管道地址（如 `\\.\pipe\...`）
- **AND** 直连后门调用时 MUST 返回 FALSE 且不写缓冲区

#### Scenario: 工具 API 行为

- **WHEN** BOF 调用 `BeaconDataPtr` 取指定长度原始指针、`BeaconFormatInt` 追加整数、`toWideChar` 转换 UTF-8 字符串
- **THEN** `BeaconDataPtr` MUST 返回解析器缓冲区内指针并推进游标（不拷贝）
- **AND** `BeaconFormatInt` MUST 以十进制追加；`toWideChar` MUST 按 UTF-8 口径转换并保证 NUL 结尾

#### Scenario: 旧后门加载新 BOF 的可读错误

- **WHEN** 不含新 API 的存量后门收到引用 `BeaconGetUserName` 等新符号的 BOF
- **THEN** 加载 MUST 失败并返回包含符号名与「需重新编译部署后门」提示的错误
- **AND** 后门 MUST 继续按心跳节奏运行

## MODIFIED Requirements

### Requirement: 输出聚合、编码与上限

加载器 MUST 把一次 BOF 任务的输出聚合为单条任务结果：UTF-8 输出原样，GBK/OEM 输出转 UTF-8 并回退，未知二进制输出以十六进制呈现，错误输出带错误前缀；总输出 MUST 不超过 512 KiB，超限 MUST 截断并追加提示。截图回调（`CALLBACK_SCREENSHOT` 0x03）MUST 以带标记的 base64 块呈现（含字节长度，绕过文本编码转换），键击回调（`CALLBACK_KEYSTROKES` 0x04）MUST 按文本呈现；两者计入同一输出上限。

#### Scenario: 多段输出聚合

- **WHEN** BOF 连续多次调用 `BeaconOutput` 或 `BeaconPrintf`
- **THEN** 加载器 MUST 按调用顺序聚合成一条结果
- **AND** 任务 MUST 只回写一次结果

#### Scenario: 编码转换

- **WHEN** BOF 输出 GBK 中文或非 UTF-8 二进制
- **THEN** 加载器 MUST 尝试 GBK 转 UTF-8
- **AND** 无法转换时 MUST 以十六进制呈现而不是丢弃

#### Scenario: 输出超限

- **WHEN** 聚合输出超过 512 KiB
- **THEN** 加载器 MUST 截断并追加“输出超过上限”的提示
- **AND** MUST NOT 因超限导致任务无结果

#### Scenario: 截图回调呈现为 base64 标记块

- **WHEN** BOF 以 `CALLBACK_SCREENSHOT` 类型输出图片字节（PNG/JPEG）
- **THEN** 任务结果 MUST 包含 `[VB-SCREENSHOT:png-base64]` 起止标记的 base64 块并注明字节长度
- **AND** 该块 MUST 不经过 GBK/十六进制等文本转换，解码后与 BOF 输出的原始字节一致

#### Scenario: 键击回调按文本呈现

- **WHEN** BOF 以 `CALLBACK_KEYSTROKES` 类型输出击键文本
- **THEN** 加载器 MUST 按输出文本的编码规则（UTF-8 直通、GBK 回退）呈现
- **AND** MUST NOT 被当作未知二进制以十六进制呈现
