---
id: curl-upload
type: pack
title: 临时上传凭证（curl）
---

# 功能包：临时上传凭证（`GrantCurlUpload` / `ListCurlUploads` / `RevokeCurlUpload`）

## 适用项目

`worker-file`。

## 它解决什么

目标机上只有 `curl`、没有后门时的文件回传通道：操作员申请一把一次性上传凭证，目标端用 `curl` 把文件推到文件节点的**独立随机上传端点**，文件落回传分区（`sync`），之后按普通回传文件处理。

三个方法都是**可选方法**：不实现时 master 提示「文件节点未升级」，控制台申请入口不可用；能力清单不得声明 `file.curlkey.*`。

## 规范与 SDK

| 内容 | 位置 |
|---|---|
| 三方法语义 | `spec/rpc/fileworker.md` §6.3 |
| 临时上传协议与端点 | `docs/rpc-spec.md` §6.8 |
| SDK 接口 | `fileworker.CurlUploadGranter` |
| 配置文件字段 | `curl_route`（独立随机路径段）、`curl_key_ttl_seconds`、`curl_max_bytes` |
| 能力操作 | `file.curlkey.create` / `file.curlkey.list` / `file.curlkey.revoke` |

## 实现步骤

### 1. 接口与启动校验

实现 `fileworker.CurlUploadGranter` 并把方法加进 `Service` 实现类型；SDK 启动期校验「实现 ⇔ 能力清单声明」。实现后可在完整清单里保留对应操作（缺省清单由 SDK 按实现裁剪）。

### 2. `GrantCurlUpload`

请求 `{username, ttl_seconds, capabilities, use_capabilities, role}`：

- 目标分区固定 `sync`；`use_capabilities=true` 时需 `file:op`（清单为空必须拒绝，fail-closed）；`false` 回落按 `role`（兼容旧 master）。
- 铸发 32 位十六进制一次性凭证（16 字节），只存内存、TTL 有界（参考 60–3600 秒）。
- 应答 `{ok, credential, key_id, upload_url, expires, evicted}`：
  - `credential` 只在本次应答出现一次；
  - `key_id` 是非秘密标识；
  - `upload_url` 是裸上传端点（含随机 `curl_route`）；
  - 存活凭证有上限（参考 100，`credential_limit`），超限淘汰最早创建且未占用的凭证，`evicted=true`。

### 3. `ListCurlUploads`

只返回 `{id, username, created_at, expires, state}`。**MUST NOT** 返回 `credential` 或 `upload_url`。

### 4. `RevokeCurlUpload`

按 `key_id` 撤销；不存在时幂等 `ok=true`；已被用掉的凭证撤销失败并给可读原因。

### 5. 独立上传端点

- 路径段取配置 `curl_route`，**独立于 `routes[7]`**，不出现在任何后门二进制里，也不占用 `RAPI` 下标。
- 鉴权：`X-VB-Curl-Key` 请求头（或查询参数，按你的协议；推荐头，避免进命令历史）；凭证一次性，校验后立即失效。
- 上传大小上限（`curl_max_bytes`，参考 64 MiB）与超限拒绝；分片/一次性上传按你的实现，成功后写 `sync` 桶并登记 `file_sync` 元数据。
- 未匹配路径/凭证错误返回伪装响应（不要暴露路由存在性）；不得把凭证写日志。

## 验收

- [ ] `workercheck -kind file` 对三个方法报 `PASS`（不实现时 `DEGRADED` 合规）；
- [ ] 申请凭证返回 32 位 hex 与可直接执行的 `curl` 命令；凭证只在本次响应出现；
- [ ] `curl` 实机上传一次，文件出现在回传分区且可下载/删除；
- [ ] 凭证只能用一次；撤销后立即失效；列表永不回显凭证与 URL；
- [ ] 存活上限淘汰最老未占用凭证；
- [ ] `use_capabilities=true` + 空清单被拒。

## 常见错误

- 列表回显 `credential` / `upload_url`。
- 凭证落库/写日志/出现在任务摘要。
- `curl_route` 占用 `routes[]` 下标或写进后门二进制。
- 上传端点接受任意大小/任意文件名，覆盖他人对象。
- 凭证可复用或撤销后仍可用。
- 未实现却声明 `file.curlkey.*`（控制台出现入口但调用必失败）。
