// Package version 是平台发布版本与 RPC 契约版本的单一事实来源。
//
// 版本语义：
//   - Version 是本次对外发布的平台/SDK 版本（master、五类内置 worker、SDK 包、
//     控制台与交付包一致），当前为 1.0.0；
//   - Contract 是面向第三方节点开发者的 RPC 契约版本；新增可选方法/字段不改变
//     主版本，删除方法或改变字段语义才需要提升。
//
// 节点规范标识（http/v1、pty/v1、file/v1、nc/v1、proxy/v1）是**协议能力版本**，
// 与产品版本无关，不随发布版本变化；同一类别内新增可选方法不提升标识。
package version

const (
	// Version 是当前平台发布版本（master、worker、SDK、控制台、交付包）。
	Version = "1.0.0"
	// RPCProtocolVersion 是 RPC 协议的本次发布语义版本；与契约主标识区分。
	RPCProtocolVersion = "1.0.0"
	// Contract 是 RPC 契约主标识；新增可选方法/additive 字段不改主版本。
	Contract = "xt-worker-contract/v1"
)
