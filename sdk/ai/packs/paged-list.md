---
id: paged-list
type: pack
title: 服务端分页列举主机
---

# 功能包：服务端分页列举主机（`ListHostsPaged`）

## 适用项目

`worker-listener`。

## 它解决什么

主机会话很多时，`ListHosts` 整表返回会让 master 与浏览器都变慢。实现 `ListHostsPaged` 后由节点侧完成过滤、统计与分页；master 优先走这条路径。

**不实现也合规**：master 会降级为「整表列举 + master 侧过滤分页」，且不写节点离线原因。

## 规范与 SDK

| 内容 | 位置 |
|---|---|
| 方法语义 | `spec/rpc/listenerworker.md` §4.1 |
| 总则/降级 | `spec/rpc-contract.md` §3、`spec/conformance.md` §6 |
| SDK 接口 | `sdk/listenerworker/sdk.go` 的 `PagedLister` |
| 方法表 | `spec/rpc-manifest.json`（`ListHostsPaged` 为 optional） |

## 请求/应答

请求 `ListHostsReq{limit, offset, keyword, status}`，应答 `ListHostsRsp{hosts, total, all, online, offline}`：

- `limit<=0` 取缺省 20；超过上限 200 按 200 截断；`offset<0` 取 0。
- `keyword` 对本地 IP、出口 IP、主机名、运行账户、备注做**大小写不敏感**模糊匹配；`%`/`_` 按字面匹配（不要当 SQL 通配符）。
- `status` 取 `online`/`offline`；空或未知值不过滤。
- 排序必须与 `ListHosts` 一致（最近心跳倒序）。
- 在线判定必须用节点侧内存会话状态；master 拿不到这份状态，不得在 master 侧重算。
- 统计口径：`all`/`online`/`offline` 是**关键字过滤后**的集合；`total` 是关键字与状态共同命中的条数。

## 实现步骤

1. 实现 `listenerworker.PagedLister` 接口，并把它加进你的 `Service` 实现类型（用类型断言让同一对象同时满足两个接口）。
2. 复用你已有的主机台账/会话状态；不要为分页另建一份数据。
3. 按上面的 limit/offset 截断规则实现；统计与返回同一快照。
4. 未实现该方法时**必须**返回 `codes.Unimplemented`（由 SDK 的注册逻辑处理），**不得**返回全量结果伪装分页。

```go
type myService struct{ /* 你的台账/会话 */ }

func (s *myService) ListHostsPaged(ctx context.Context, req *pb.ListHostsReq) (*pb.ListHostsRsp, error) {
    // 1) 取快照；2) 关键字过滤；3) 统计 all/online/offline；4) 状态过滤得 total；
    // 5) 分片返回 hosts；limit/offset 按规范夹取。
    return &pb.ListHostsRsp{Hosts: page, Total: total, All: all, Online: online, Offline: offline}, nil
}
```

## 验收

- [ ] `workercheck -kind listener` 对 `ListHostsPaged` 报 `PASS`；不实现时报 `DEGRADED` 也算合规；
- [ ] 分页结果与整表过滤结果一致（同一快照下逐条比对）；
- [ ] `limit/offset` 边界、关键字特殊字符、状态过滤各有用例；
- [ ] 大量主机（如 1000+）时 master 不再退回整表列举。

## 常见错误

- 未实现却返回全量结果（不是 `Unimplemented`）→ 被判不合规。
- 统计口径错误：把关键字过滤前的计数当成 `all`。
- 在线判定复制了 master 侧逻辑（应使用节点内存会话状态）。
- 分页与 `ListHosts` 排序不一致，导致前端翻页重复/丢项。
