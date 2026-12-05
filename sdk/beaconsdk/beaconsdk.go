// Package beaconsdk 是 beacon（植入体）开发的契约层：任务类型与内容编解码、
// 植入端能力标识（caps）注册表、任务结果信封、主机信息与进程快照模型、文件面
// 帧协议与数据面密文原语、最小文件面客户端。
//
// # 定位
//
// 平台里 beacon 与监听器节点成对开发：监听器用 sdk/listenerworker 接入 master，
// beacon 经监听器定义的控制通道收任务、回结果。任务内容（type + content 的格式
// 契约）由 master 拼好、监听器只做不透明中转——**解析与执行的义务在 beacon 侧**，
// 本包把这些「错了不报错、只是静默不通」的契约变成可直接复用的代码。
//
// 规范正文见 sdk/spec/beacon-development.md（xt-worker-contract/v1 的一部分）；
// 与 openspec/specs/beacon-protocol、docs/rpc-spec.md 冲突时以事实来源为准。
//
// # 能力边界
//
// 本包只覆盖**契约层**：不提供控制面传输（由你的监听器协议决定）、不提供任务
// 执行体、终端 / 代理 / 横向隧道客户端与调度循环（规范文档给全线格式，实现由
// 你按需完成）。文件面客户端只实现 HTTP 传输（WebSocket 传输的帧格式相同，
// 规范文档有自实现指引）。
//
// # 最小用法
//
//	task := beaconsdk.Task{Type: beaconsdk.TaskDeliver, Time: token, Content: content}
//	switch task.Type {
//	case beaconsdk.TaskDeliver:
//	    d, err := beaconsdk.ParseDeliver(task.Content)
//	    if err != nil {
//	        report(task, err.Error()) // 解析失败也要回报，不能静默丢弃
//	        continue
//	    }
//	    client, err := beaconsdk.NewFSClient(d.Server, routeFromYourConfig)
//	    ...
//	}
//
// 结果必须原样回带任务的 time 令牌；未实现的任务类型回报「不支持该功能」并
// 继续运行。caps 必须如实声明：声明了做不到会导致任务失败，做得到不声明则
// 对应操作对 master 不可见（fail-closed）。
package beaconsdk
