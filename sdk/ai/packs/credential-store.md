---
id: credential-store
type: pack
title: 平台级凭据本
---

# 功能包：平台级凭据本（`PutCredential` / `ListCredentials` / `GetCredential` / `DelCredential`）

## 适用项目

`worker-file`。

## 它解决什么

凭据本是**平台级凭据资产层**：一条凭据 = `cred` 桶里的一个密文对象（对象 key 即凭据 id）+ 一行 `file_cred` 元数据（元数据表不含任何明文或密文列）。持有方唯一化为文件节点，因此任何监听器的父级都能引用同一条凭据做横向投递，不再绑定监听器。

四个方法都是**可选方法**：不实现时凭据本入口回「节点未升级」，横向投递的凭据本引用不可用。

## 规范与 SDK

| 内容 | 位置 |
|---|---|
| 四方法语义 | `spec/rpc/fileworker.md` §6.4 |
| 桶权限（`cred` 拒绝一切数据面凭据） | `spec/rpc/fileworker.md` §2/§6.4 |
| 控制台/MCP 读取口径 | `docs/rpc-spec.md` §10.2 |
| SDK 接口 | `fileworker.CredentialStore` |
| feature | `workersdk.FeatureCredStoreV1`（`cred_store_v1`） |
| 能力操作 | `file.cred.list` / `file.cred.get` / `file.cred.put` / `file.cred.del` |

## 实现步骤

### 1. 接口与 feature

实现 `fileworker.CredentialStore`，在 `Options.Features` 加 `cred_store_v1`；SDK 启动期校验实现与声明一致。

### 2. 存储模型

- `file_cred` 元数据表：`id`、`username`、`kind`、`remark`、`created_by`、`created_at`、`last_used_at`、`use_count`；**不得有明文/密文列**。
- `cred` 桶对象：密文。加密密钥由节点本地秘密经**域分离**（信息域 `xt-cred/v1/store-key`）派生 AES-256-GCM；
  - 该密钥 **MUST NOT 轮换**（轮换即全部凭据不可解密——必须在文档声明该后果）；
  - **MUST NOT 与接入密钥绑定**（`--regen-key` 不应毁掉凭据本）。

### 3. 四个方法

| 方法 | 要点 |
|---|---|
| `PutCredential{id, username, kind, secret, remark, operator}` | `id` 空=新建、非空=替换；`username`/`secret` 非空且不含分隔符；`kind` 取 `pw`（缺省）/`hash`/`sshkey`，校验宽松；单条材料 ≤64 KiB；应答只回 `id`，**不回显明文** |
| `ListCredentials` | 只回元数据（id/username/kind/remark/created_by/created_at/last_used_at/use_count），**不含明文/密文** |
| `GetCredential{id, operator}` | 回 `{username, kind, secret}` 明文；每次读取必须写节点系统日志（只记 id 与操作员）并更新 `last_used_at`/`use_count` |
| `DelCredential` | 幂等：删除不存在的 id 也 `ok=true`（记录与对象一并删除） |

业务失败（空 username/secret、kind 不支持、id 不存在等）用 `ok=false + message`，不用 gRPC 错误码。

### 4. 桶权限（强制）

- `GrantTransfer` 与 `GrantOperatorAccess` 遇 `bucket=cred` **必须拒绝签发**（任何角色、任何方向）。
- 被控端数据面不得存在能命中 `cred` 桶对象的路径；凭据唯一读写路径是本组控制面方法。
- 授权方法不要因为新增 `cred` 桶而放宽既有桶校验。

## 验收

- [ ] `workercheck -kind file` 对四个方法报 `PASS`（不实现时 `DEGRADED` 合规）；
- [ ] 新建/替换/列举/读取/删除各一次；`id` 为空新建，非空替换；
- [ ] 列表无明文/密文；`GetCredential` 返回明文且 `use_count`/`last_used_at` 更新；
- [ ] 节点系统日志只记 id 与操作员，不记明文；
- [ ] `cred` 桶对 `GrantTransfer`/`GrantOperatorAccess` 一律拒绝；
- [ ] `--regen-key` 后凭据仍可解密（密钥不绑定接入密钥）；
- [ ] 控制台凭据本页与 MCP `file.cred.*` 工具可用（探活后刷新能力）。

## 常见错误

- 元数据表里存明文或密文（密文只应放 `cred` 桶对象）。
- 加密密钥从 `access_key` 派生 → 轮换密钥毁掉全部凭据。
- 每次读取不写审计/不累计 use_count。
- `ListCredentials` 返回 `secret`。
- 允许数据面凭据访问 `cred` 桶（凭据泄漏）。
- 未实现却声明 `cred_store_v1`（控制台入口出现但调用失败）。
