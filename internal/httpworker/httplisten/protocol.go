package httplisten

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"xuantong/sdk/routes"
)

// Protocol 返回协议名，与配置 endpoints[].protocol 对应。
func (h *Handler) Protocol() string { return "http" }

// RegisterRoutes 注册控制面路由（下标布局见 pkg/routes/layout.go）。
//
// 挂载前缀与 HTTP 方法来自 profile；6 条随机路由的值与下标保持不变。
// 下标 4（routes.IdxPTY）不挂载：未匹配路由返回伪装页。
//
// 每条控制面路由同时挂载两份：精确路径与"路径 + 任意后缀"的通配路径。
// 存量载荷不带后缀，命中精确路径；带 URI 后缀的新形态载荷命中通配路径。
// 两条路径指向同一个 handler，因此形状变更不影响存量载荷的连通性。
//
// 心跳路由（下标 1）在 profile 打开 GET 形态时额外挂载 GET：
// GET 请求的上行密封数据放在 query 参数里，下行任务仍在响应体。
//
// 本方法可以在新的 Gin 引擎上重复调用（热重挂载用），Handler 实例与
// 主机台账、数据库保持复用。
func (h *Handler) RegisterRoutes(app *gin.Engine, api []string) error {
	p := h.Profile()
	p.ApplyDefaults()
	p.Normalize()
	if err := p.Validate(); err != nil {
		return err
	}
	h.SetProfile(p)

	group := app.Group(p.MountPath())
	method := p.Transport.Method
	group.Handle(method, api[routes.IdxAlive], h.Alive)
	group.Handle(method, api[routes.IdxAlive]+"/*suffix", h.Alive)
	group.Handle(method, api[routes.IdxHeartbeat], h.TimeSync)
	group.Handle(method, api[routes.IdxHeartbeat]+"/*suffix", h.TimeSync)
	group.Handle(method, api[routes.IdxTaskResult], h.RstTask)
	group.Handle(method, api[routes.IdxTaskResult]+"/*suffix", h.RstTask)
	group.Handle(method, api[routes.IdxProcess], h.ProcessReport)
	group.Handle(method, api[routes.IdxProcess]+"/*suffix", h.ProcessReport)
	group.Handle(method, api[routes.IdxFileDir], h.FileDirReport)
	group.Handle(method, api[routes.IdxFileDir]+"/*suffix", h.FileDirReport)
	if p.Shapes.Heartbeat.MethodGET {
		group.Handle(http.MethodGet, api[routes.IdxHeartbeat], h.TimeSync)
		group.Handle(http.MethodGet, api[routes.IdxHeartbeat]+"/*suffix", h.TimeSync)
	}
	// 横向链路中继端点：独立随机路径，不占 API[] 下标。
	if h.Lateral != nil {
		app.GET(h.Lateral.Route(), gin.WrapH(h.Lateral.RelayHandler()))
	}
	return nil
}
