// Package mcp 实现 master 的 MCP（Model Context Protocol）接入面。
//
// 传输为无状态的 Streamable HTTP（POST /mcp），协议为 JSON-RPC 2.0，只实现
// initialize / ping / tools/list / tools/call 与通知应答。鉴权使用操作员在控制台
// 创建的 16 位 MCP key；危险操作不直接执行，而是落审批记录等待人工批准。
package mcp

import (
	"encoding/json"
	"fmt"
)

// JSONRPCVersion 是协议版本标识。
const JSONRPCVersion = "2.0"

// JSON-RPC 标准错误码。
const (
	ErrParse          = -32700
	ErrInvalidRequest = -32600
	ErrMethodNotFound = -32601
	ErrInvalidParams  = -32602
	ErrInternal       = -32603
)

// 服务端自定义错误码（-32000 ~ -32099）。
const (
	ErrUnauthorized     = -32001 // key 缺失/无效/绑定账号不存在
	ErrServiceDisabled  = -32002 // MCP 服务总开关关闭
	ErrPermissionDenied = -32003 // 绑定账号缺少权限点
	ErrToolNotFound     = -32004 // 工具不存在或当前不可用
	ErrUnsupportedOp    = -32005 // 能力清单声明但 master 未实现该操作
	ErrApprovalNotFound = -32006 // 审批记录不存在或不属于调用方
	ErrTooManyRequests  = -32007 // 预留：并发/频率限制
)

// SupportedProtocolVersions 是服务端支持的 MCP 协议版本，首项为最新。
var SupportedProtocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

// Request 是 JSON-RPC 2.0 请求。ID 为空表示通知（无响应）。
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// ErrorObject 是 JSON-RPC 错误。
type ErrorObject struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

// Error 实现 error 接口，便于内部传递。
func (e *ErrorObject) Error() string { return fmt.Sprintf("%d: %s", e.Code, e.Message) }

// Response 是 JSON-RPC 2.0 响应。
type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  interface{}     `json:"result,omitempty"`
	Error   *ErrorObject    `json:"error,omitempty"`
}

// NewResult 构造成功响应。
func NewResult(id json.RawMessage, result interface{}) *Response {
	return &Response{JSONRPC: JSONRPCVersion, ID: id, Result: result}
}

// NewError 构造错误响应。
func NewError(id json.RawMessage, code int, message string, data interface{}) *Response {
	return &Response{JSONRPC: JSONRPCVersion, ID: id, Error: &ErrorObject{Code: code, Message: message, Data: data}}
}

// IsNotification 判断请求是否为通知（无 id）。
func (r *Request) IsNotification() bool { return len(r.ID) == 0 }
