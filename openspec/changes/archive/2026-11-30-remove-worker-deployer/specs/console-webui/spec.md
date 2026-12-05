# Spec Delta

## REMOVED Requirements

### Requirement: 节点管理提供自动部署入口

**Reason**: 节点管理页的「自动部署」入口与其部署面板（选包校验、填目标机信息、实时进度、
分页历史、取消任务、口令 RSA 加密）随自动部署器整体下线。

**Migration**: 无需迁移。节点纳管仍走既有路径——「添加节点」表单按 IP + gRPC 端口 + 16 位
接入密钥登记（属 `console-webui` 的「节点添加、探活与移除」要求）；节点安装改为在目标机上
手工执行包内 `install.sh`（属 `worker-package` 能力）。
