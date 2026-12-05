// Package transport 是端点指令传输协议的注册表。
//
// 架构图与开发设想里端点的指令传输要支持多种协议（http / websocket / tcp）。
// 当前只实现了 HTTP；新增协议时实现 Handler 接口并在装配层注册即可，
// 端点其余部分（主机管理、任务队列、编译、终端）无需改动。
package transport

import (
	"sort"

	"github.com/gin-gonic/gin"
)

// Handler 是一种指令传输协议。
type Handler interface {
	// Protocol 返回协议名，与配置里的 endpoint.protocol 对应。
	Protocol() string
	// RegisterRoutes 把该协议的控制面路由注册到 gin 引擎上。
	// api 为该端点的随机路由数组（长度 ControlCount）。
	RegisterRoutes(app *gin.Engine, api []string) error
}

var registry = map[string]Handler{}

// Register 注册一种协议实现。
func Register(h Handler) {
	registry[h.Protocol()] = h
}

// Lookup 按协议名取实现。
func Lookup(name string) (Handler, bool) {
	h, ok := registry[name]
	return h, ok
}

// Supported 返回已注册的协议名（排序后）。
func Supported() []string {
	out := make([]string, 0, len(registry))
	for k := range registry {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
