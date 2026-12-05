# Spec Delta

## ADDED Requirements

### Requirement: SDK 配置模型支持插件分类声明

SDK 的统一 `config.json` 模型 MUST 增加 `category` 字段，MUST 支持解析、别名归一化与序列化；平台侧（文件节点加工、master 列表）MUST 使用 SDK 的归一化结果，MUST NOT 各自维护分类映射。平台的接受口径 MUST 保持宽松：缺分类或未知分类的插件包 MUST 仍被受理并归入 `other`，MUST NOT 因此被拒绝。

SDK 的作者侧严格校验（`pluginbuild` 出包前调用的 `Validate`）MUST 要求 `category` 显式声明且属于分类目录；缺失或非法时 MUST 拒绝出包，错误信息 MUST 列出六个规范 ID。`category` 的展示字段 MUST NOT 改变既有 `pluginname` / `filetype` / `arch` / `entry` / `args` 的语义。

#### Scenario: 平台解析与登记分类

- **WHEN** 文件节点加工一个 `category=credential_access` 的插件包
- **THEN** 文件节点 MUST 用 SDK 的解析与归一化结果登记该分类
- **AND** 主仓 MUST NOT 存在第二份分类别名映射

#### Scenario: 作者侧缺分类拒绝出包

- **WHEN** 插件作者对一个未声明 `category` 的源码目录执行 `pluginbuild build`
- **THEN** 构建 MUST 失败并提示必须声明分类
- **AND** MUST NOT 产出插件包

#### Scenario: 平台侧宽松受理

- **WHEN** 一个缺少 `category` 或声明了未知分类的存量插件包被加工
- **THEN** 文件节点 MUST 受理并登记为 `other`
- **AND** MUST NOT 返回分类相关的拒绝错误

### Requirement: SDK 提供插件分类目录与别名归一化

SDK MUST 提供分类目录与归一化函数，目录 MUST 固定为 `privilege_escalation`、`lateral_movement`、`credential_access`、`persistence`、`proxy`、`other` 六项，顺序 MUST 与《插件分类目录固定为六个互斥主分类》一致。归一化 MUST 不区分大小写、忽略首尾空白，并把 `-` / `_` / 空白分隔的写法与中文别名映射到规范 ID；无法识别时 MUST 返回空串，由调用方决定兜底为 `other`。

SDK MUST 提供按规范 ID 取中文名与目录项的访问方法，供 master 的分类目录接口与前端兜底使用。

#### Scenario: 别名归一化

- **WHEN** 传入 `PrivEsc`、`privilege-escalation`、`提权` 或 `权限提升`
- **THEN** 归一化结果 MUST 为 `privilege_escalation`

#### Scenario: 未知分类返回空串

- **WHEN** 传入目录之外的值
- **THEN** 归一化 MUST 返回空串
- **AND** 调用方 MUST 能把空串按 `other` 兜底
