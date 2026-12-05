// Package controlgin 是内置 worker 控制面的 Gin 基座：Recovery + CORS +
// 未匹配路由的伪装拦截页。
//
// 只有内置 worker（http_bind_worker / fileworker / pty_worker / nc_worker /
// proxy_worker）会挂控制面 HTTP 路由——后门回连接听面、文件节点的数据面与
// 操作面都靠这套外观统一。第三方用 SDK 写的节点不挂这些路由，因此本基座
// 留在平台主仓，不随 SDK 分发。
package controlgin

import (
	"github.com/gin-gonic/gin"

	"xuantong/sdk/safedog"
)

// New 返回控制面 Gin 基座：Recovery + CORS + 未匹配路由的伪装拦截页。
// 两处控制面（后门监听、数据面/操作面）共用这一套外观。
func New() *gin.Engine {
	app := gin.New()
	app.Use(gin.Recovery())
	app.Use(cors())
	app.NoRoute(func(c *gin.Context) {
		c.Data(200, "text/html; charset=utf-8", []byte(safedog.HTML))
	})
	return app
}

// cors 是控制台 API 的宽松跨域中间件（与旧实现一致）。
//
// Allow-Headers 必须覆盖各数据面承载凭据的自定义请求头：浏览器直连文件节点
// 的操作员面（:27002）与数据面（:27003）都是跨源请求，凭据分别走
// X-VB-Cred 与 X-VB-Curl-Key 头——带自定义头的跨源请求必须先过预检，
// 预检响应里没有该头时浏览器会直接拒绝，控制台的文件上传/下载根本发不出去。
//
// 断点续传要额外放行三处：HEAD 方法（操作员面用它只读查询对象大小与已收
// 字节数）、Range/If-Range 请求头（下载续传），以及 Expose-Headers
// （跨源响应默认只暴露简单响应头，读不到 Content-Range 与 ETag 就无法
// 判断该从哪个字节继续，也发现不了对象已被覆盖写）。
func cors() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, HEAD, POST, PUT, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers",
			"Content-Type, Authorization, X-VB-Cred, X-VB-Curl-Key, X-VB-Session, Range, If-Range")
		c.Header("Access-Control-Expose-Headers",
			"Content-Range, Content-Length, ETag, Accept-Ranges, X-VB-Received")
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}
		c.Next()
	}
}
