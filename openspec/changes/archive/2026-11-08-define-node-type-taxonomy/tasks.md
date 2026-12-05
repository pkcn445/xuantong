# Tasks

## 1. 规格写入

- [x] 1.1 在 `specs/worker-registry/spec.md` 增加「节点类别固定为五类且后续 worker 按功能归属」requirement，覆盖五类名称、kind 映射、后续 worker 归属规则与无法归类时的处理。验证：`openspec validate define-node-type-taxonomy` 通过。
- [x] 1.2 核对 `worker-registry` 现有 requirement 无冲突：现有 kind 白名单、探活、台账与规范标识要求保持原样，本变更只新增 requirement。验证：`openspec validate --all` 通过，主规格中原有 requirement 数量与内容不变。

## Workflow follow-up

- 归档本变更并把 requirement 合并进 `openspec/specs/worker-registry/spec.md`。
- 归档后确认 `openspec list` 不再列出本变更，`openspec validate --all` 通过。
