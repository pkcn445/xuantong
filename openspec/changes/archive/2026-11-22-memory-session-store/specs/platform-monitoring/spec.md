# Spec Delta

## MODIFIED Requirements

### Requirement: 监控数据仅存 master 本地

master MUST NOT 把资源采样、任务统计或日快照写入 worker 数据库、会话存储或后门侧存储；相关数据 MUST 落在 master 自有数据库表中，并 MUST 随 master 启动自动迁移，MUST 在已有数据库上增量创建而不破坏既有记录。

#### Scenario: 旧库升级

- **WHEN** master 在已有数据库上启动新版本
- **THEN** 自动创建任务统计与日快照表，既有用户、台账与日志记录保持不变

#### Scenario: 资源数据不落 worker

- **WHEN** master 采集平台资源或累计任务统计
- **THEN** 数据只写入 master 自有数据库，不产生面向 worker 的写入调用
