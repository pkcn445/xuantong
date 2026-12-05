# Spec Delta

## MODIFIED Requirements

### Requirement: 六个进程均提供离线配置引导入口

master、http_bind_worker、pty_worker、fileworker、nc_worker、proxy_worker 六个进程 MUST 支持 `--init`：按命令行覆盖项生成或补齐本地 JSON 配置与（worker 的）`key.txt` 后立即退出，退出码 MUST 为 0。引导 MUST NOT 建立任何网络监听、MUST NOT 打开或创建业务数据库、MUST NOT 生成证书。配置已存在时，`--init` MUST 复用并补齐其中缺失的字段，MUST NOT 重置已有路由、接入密钥或公开地址。生成或补齐的配置 MUST NOT 包含任何需要跨进程对齐的部署级共享秘密。

#### Scenario: worker 在空目录执行引导

- **WHEN** 操作员在空目录执行 `xuantong-fileworker --init` 或 `xuantong-proxy-worker --init`
- **THEN** 进程生成对应的 JSON 配置与 `key.txt` 后以 0 退出
- **AND** 进程 MUST NOT 绑定 gRPC、数据面或转发端口
- **AND** 进程 MUST NOT 创建业务数据库

#### Scenario: master 在无 Redis 环境执行引导

- **WHEN** 操作员在空目录执行 `xuantong-master --init`
- **THEN** 进程生成 `Config/master.json` 后以 0 退出
- **AND** 进程 MUST NOT 因任何外部依赖不可达而失败

#### Scenario: 对已有配置执行引导

- **WHEN** 操作员对已存在的 worker 配置执行 `--init`
- **THEN** 配置中的 `route`、`routes` / `route_path`、端口区间、`keys.access_key` 与接入密钥文件 MUST 保持原值
- **AND** 只有缺失字段被按默认值补齐

#### Scenario: 引导配置不含部署级共享秘密

- **WHEN** 操作员引导 master 或任一 worker
- **THEN** 生成的配置 MUST NOT 含任何需要其它进程对齐才能工作的共享令牌字段
- **AND** 操作员 MUST NOT 需要用同一个参数引导多个节点
