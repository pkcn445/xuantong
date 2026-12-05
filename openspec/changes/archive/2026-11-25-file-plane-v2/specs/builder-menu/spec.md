# Spec Delta

## ADDED Requirements

### Requirement: 编译选项支持互斥单选组

生成参数菜单的编译选项 SHALL 支持互斥单选组：带同一互斥组标识的选项 MUST 至多选中一项。菜单 MUST 为每个选项声明其互斥组标识（无组者按普通复选项处理），前端 MUST 把同一组的选项渲染为单选而非复选。master 与监听器节点 MUST 在受理生成请求时双向校验所选编译选项，同组多选 MUST 被拒绝且不产生任何产物。

#### Scenario: 内置监听器提供文件传输单选组

- **WHEN** 操作员请求内置 http 监听器的生成菜单
- **THEN** 编译选项段 MUST 提供一个文件传输单选组，含 HTTP 与 WebSocket 两项
- **AND** 其中一项 MUST 标记为默认选择

#### Scenario: 同组多选被拒

- **WHEN** 生成请求同时携带同一互斥组的两个选项
- **THEN** master MUST 拒绝该请求并说明同组只能选一项
- **AND** 监听器节点 MUST 同样拒绝该请求且不产生任何产物

#### Scenario: 前端按组渲染为单选

- **WHEN** 控制台渲染带互斥组标识的编译选项
- **THEN** 同组选项 MUST 以单选形式呈现
- **AND** 选中其中一项后 MUST 自动取消同组其它项

#### Scenario: 菜单刷新后同组只保留一项

- **WHEN** 菜单刷新后此前选中的互斥组选项仍然可用
- **THEN** 前端 MUST 保留该组至多一项的选中状态
- **AND** MUST NOT 出现同组多项同时选中
