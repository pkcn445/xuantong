# token-operations Specification

## Purpose
后门侧令牌操纵任务（0xB9）：Windows 父级窃取进程令牌或铸造网络凭据令牌并模拟，使后续远程操作（尤其 0xB8 的 psexec 技术）以该身份认证——对齐「steal-token → jump」的作业流。令牌只存在于后门进程内存，进程退出即失效。

## Requirements

### Requirement: 令牌任务 0xB9 的内容格式

`0xB9`（`TOKEN`）内容 MUST 为以下子动作之一：`steal|<pid>`（从指定进程窃取令牌并模拟）、`make|<b64(user)>|<b64(pass)>|<logontype>`（铸造令牌并模拟，用户与口令段 base64，logontype 缺省为仅网络凭据）、`revert`（恢复进程自身身份）、`status`（回报当前有效身份）。内容由 master 拼装、`http_bind_worker` 只排队。`make` 的口令段 MUST 在任务落库与展示中掩码。单一活跃模拟槽：`steal`/`make` MUST 替换前一个模拟并回报被替换者；`revert` MUST 清除模拟。令牌句柄 MUST 只存在于后门进程内存，MUST NOT 落盘或写入任何结果正文。

#### Scenario: make 的缺省登录类型

- **WHEN** master 下发 `make|<user>|<pass>|`（logontype 为空）
- **THEN** 后门 MUST 以「仅网络凭据」类型铸造令牌（等价 runas /netonly）
- **AND** 本地进程身份 MUST 保持不变

#### Scenario: 口令不落库

- **WHEN** 0xB9 make 任务被节点落库或 master 展示
- **THEN** 口令段 MUST 显示为掩码
- **AND** 任务结果正文 MUST NOT 含口令

### Requirement: 模拟的线程亲和与派发

Windows 模拟是线程级语义，后门 MUST 以一条固定 OS 线程承载模拟状态，所有依赖模拟身份的操作（令牌任务的模拟/恢复、0xB8 `token:` 凭据形态下的 SMB 会话建立与服务操作）MUST 在该线程上执行；MUST NOT 依赖跨线程隐式继承。0xB8 的 `token:` 凭据形态 MUST 要求父级声明 `token_ops_v1`，执行时若当前无活跃模拟 MUST 回报可读错误且 MUST NOT 尝试匿名连接。

#### Scenario: token 形态走模拟线程

- **WHEN** 0xB8 以 `token:` 凭据形态执行 psexec
- **THEN** SMB 会话建立与 SCM 操作 MUST 在承载模拟的固定线程上执行
- **AND** MUST 以当前模拟身份完成远程认证

#### Scenario: 无模拟时明确失败

- **WHEN** 父级未持有任何活跃模拟却收到 `token:` 形态的 0xB8
- **THEN** 任务 MUST 回报「当前无模拟令牌」类可读错误
- **AND** MUST NOT 以匿名或进程身份尝试连接

### Requirement: 平台可用性与门控

`token_ops_v1` 能力仅 Windows 后门声明；Linux 后门收到 0xB9 的任何子动作 MUST 回报「不支持该功能」并继续心跳（对齐 0xB4 在 Linux 的降级）。master MUST 只向 `caps` 含 `token_ops_v1` 的在线 Windows 主机下发 0xB9；0xB9 任务路由权限为 `host:op`。审计动作 `token_steal` / `token_make` / `token_revert` MUST 记录操作人、目标 PID 或用户名，MUST NOT 记录口令。

#### Scenario: Linux 降级

- **WHEN** Linux 后门收到 0xB9
- **THEN** 它 MUST 回报「不支持该功能」并继续心跳
- **AND** MUST NOT 关闭进程

#### Scenario: 审计不含口令

- **WHEN** 操作员下发 0xB9 make
- **THEN** 审计 MUST 记录动作、操作人与目标用户名
- **AND** MUST NOT 含口令或任务原始内容
