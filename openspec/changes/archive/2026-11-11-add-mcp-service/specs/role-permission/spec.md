# Spec Delta

## MODIFIED Requirements

### Requirement: 权限点按模块与操作档位定义

控制台 MUST 提供按「模块 × 档位」组织的权限点目录。模块 MUST 覆盖仪表盘、节点管理、主机管理、后门生成器、文件管理、代理管理、执行日志、MCP 服务、用户管理与角色管理十项。业务模块（仪表盘、节点、主机、后门生成器、文件、代理、执行日志、MCP 服务）MUST 分为 `view`（查看）、`op`（操作）与 `danger`（危险操作）三档；用户管理与角色管理作为管理面 MUST 使用单档 `manage`（`user:manage` / `role:manage`）。权限点 MUST 以 `模块:档位` 形式的字符串标识，全目录共 23 个权限点。权限点目录 MUST 由代码定义并可被控制台查询接口返回，目录 MUST NOT 依赖数据库内容。

#### Scenario: 查询权限点目录

- **WHEN** 已登录操作员请求权限点目录接口
- **THEN** 返回按模块分组的全部权限点，含权限点标识、中文名称与所属档位
- **AND** 返回结果不依赖任何角色记录的存在

#### Scenario: 权限点标识不可自造

- **WHEN** 管理员提交的角色权限集包含不在目录中的权限点标识
- **THEN** 请求被拒绝并返回参数错误
- **AND** 该角色的权限集保持原样不被写入

### Requirement: 预置内置角色且内置角色不可修改与删除

系统 MUST 预置 `admin`、`operator`、`observer` 三个内置角色。`admin` MUST 拥有全部权限点；`operator` MUST 拥有各模块的 `view` 与 `op` 档；`observer` MUST 仅拥有各模块的 `view` 档。内置角色 MUST 标记为内置，MUST NOT 允许修改其权限集，MUST NOT 允许删除。内置 `admin` 角色的存在 MUST 保证系统中始终存在一个拥有全部权限点的角色。

#### Scenario: 尝试修改内置角色

- **WHEN** 管理员尝试修改内置角色的权限集
- **THEN** 请求被拒绝并返回不可修改的提示
- **AND** 该内置角色的权限集保持不变

#### Scenario: 尝试删除内置角色

- **WHEN** 管理员尝试删除内置角色
- **THEN** 请求被拒绝并返回不可删除的提示
- **AND** 该内置角色仍然存在

#### Scenario: 系统始终存在全量权限角色

- **WHEN** 管理员删除了全部自定义角色
- **THEN** 内置 `admin` 角色仍然存在且仍拥有全部权限点

#### Scenario: 内置角色获得 MCP 权限点

- **WHEN** 升级后查询内置 `operator` 与 `observer` 的权限集
- **THEN** `operator` 含 `mcp:view` 与 `mcp:op`，`observer` 含 `mcp:view`，二者均不含 `mcp:danger`
