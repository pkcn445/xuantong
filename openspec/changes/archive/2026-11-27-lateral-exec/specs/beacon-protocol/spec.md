# Spec Delta

## ADDED Requirements

### Requirement: 横向投递任务 0xB8

`0xB8`（`LATERAL_EXEC`）由 master 在横向投递编排时下发，内容 MUST 为：

```
xtle1|<technique>|<target_host>|<cred>|<dp_addr>|<pull_route>|<pull_credential>|<filename>|<sha256>|<remote_name>|<cleanup>|<link_id>|<extra>
```

字段约束：`technique` MUST 为 `psexec`/`ssh`；`cred` MUST 为 `pw:<b64(user)>:<b64(pass)>` 或 `token:`（base64 规避 `|` 冲突）；`cleanup` MUST 为 `full`/`service`/`none`；`extra` 承载技术专属参数（ssh 端口缺省 22）。`http_bind_worker` MUST 只排队与送达，内容由 master 拼装。父级 MUST 经 RAPI[3] 分段拉取并校验 `sha256`（载荷上限 128 MiB）、以 `link_id` 去重并发投递、执行总时长上限 300 秒；结果 MUST NOT 回显 `cred`、`pull_credential` 或任务原文。未声明对应技术能力的存量后门收到 0xB8 MUST 回报「不支持该功能」并继续心跳；master MUST 只向声明对应能力的在线父级下发。

#### Scenario: 拉取校验失败

- **WHEN** 父端拉取的字节 sha256 与任务第 9 段不符
- **THEN** 任务 MUST 回报校验失败且 MUST NOT 在目标侧写入任何文件
- **AND** 链路保持 pending

#### Scenario: 非法字段拒绝

- **WHEN** 0xB8 内容的 `technique`、`cleanup` 或 `cred` 形态不合法，或 `target_host` 含 `|` 与空白
- **THEN** 父级 MUST 回报参数错误且 MUST NOT 建立任何连接

#### Scenario: 远端名缺省生成

- **WHEN** `remote_name` 为空
- **THEN** 父端 MUST 以密码学随机生成目标侧文件/服务名并在结果中回报

#### Scenario: 并发去重

- **WHEN** 同一 `link_id` 的投递仍在执行，又收到一条 0xB8
- **THEN** 父级 MUST 回报「投递任务已在运行」且 MUST NOT 重复投递

#### Scenario: 凭据段脱敏

- **WHEN** 0xB8 任务被节点落库或 master 展示
- **THEN** 第 4 段（cred）与第 7 段（pull_credential）MUST 掩码为 `***`
- **AND** 其余段 MUST 原样保留（与 0xB6 的 relay_key 掩码同规）

#### Scenario: 旧后门降级

- **WHEN** 未声明技术能力标识的旧后门收到 0xB8
- **THEN** 它 MUST 回报「不支持该功能」并继续心跳
- **AND** MUST NOT 关闭进程或中断已有任务

### Requirement: 令牌任务 0xB9

`0xB9`（`TOKEN`）内容 MUST 为 `steal|<pid>` / `make|<b64(user)>|<b64(pass)>|<logontype>` / `revert` / `status` 四种子动作之一；语义、线程亲和与门控见 `token-operations` 能力。`http_bind_worker` MUST 只排队与送达；`make` 口令段与 0xB8 凭据段共用同一张脱敏规则表。

#### Scenario: 子动作分发

- **WHEN** 后门收到内容为 `status` 的 0xB9
- **THEN** 任务结果 MUST 回报当前有效身份（用户名/来源）
- **AND** MUST NOT 含任何句柄或秘密

### Requirement: 横向投递与令牌能力标识

后门 MUST 在 `caps` 中新增以下标识，master 按标识 fail-closed 门控：

| 标识 | 含义 |
|---|---|
| `lateral_exec_psexec_v1` | 能执行 0xB8 的 psexec 技术（Windows 树声明） |
| `lateral_exec_ssh_v1` | 能执行 0xB8 的 ssh 技术（Linux 树声明） |
| `token_ops_v1` | 能执行 0xB9 令牌操纵（Windows 树声明） |

控制面 6 条路由、数据面 7 条路由、`0xA1`–`0xB7` 内容格式与 `(host_id, token)` 结果匹配 MUST NOT 因 0xB8/0xB9 改变。

#### Scenario: caps 门控

- **WHEN** master 向 `caps` 不含 `lateral_exec_ssh_v1` 的主机下发 ssh 技术的 0xB8
- **THEN** 下发前校验 MUST 拒绝（fail-closed）
- **AND** 提示需重新编译部署后门
