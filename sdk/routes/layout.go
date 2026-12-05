package routes

// 路由数组的下标布局。
//
// 这套下标是三个进程与后门之间的契约：编译后门时按顺序写入配置里的
// API（控制面）与 RAPI（数据面）数组，后门按同一下标回连。
// 调整顺序会让已生成的木马失效，必须同步修改 Beacons 源码。

// 控制面（端点注册，写入后门配置的 API 数组）。
const (
	IdxAlive      = 0 // 上线握手
	IdxHeartbeat  = 1 // 心跳 + 取任务
	IdxTaskResult = 2 // 任务结果回报
	IdxProcess    = 3 // 进程列表回报
	IdxPTY        = 4 // 预留槽位（超级终端走独立 pty 节点，后门直连其 WebSocket）
	IdxFileDir    = 5 // 目录列表回报

	// ControlCount 是控制面路由条数。
	ControlCount = 6
)

// 数据面（fileworker 提供，写入后门配置的 RAPI 数组）。
const (
	IdxPull       = 0 // WebSocket 拉取对象（中转文件 / shellcode 产物）
	IdxPluginPull = 1 // WebSocket 拉取插件二进制
	IdxPush       = 2 // WebSocket 推送回传文件
	IdxHTTPPull   = 3 // HTTP 兜底：拉取
	IdxHTTPPush   = 4 // HTTP 兜底：推送
	IdxStage      = 5 // stage 分段拉取（C stager；纯二进制分片，不走 AES 信封）

	// DataCount 是数据面路由条数（含预留，下标 6 继续保留）。
	DataCount = 7
)
