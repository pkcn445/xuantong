// Package httplimit 提供请求体体积上限中间件。
//
// 全仓此前没有任何一处限制请求体体积：master 的审计中间件、http_bind_worker
// 的控制面信封解析、fileworker 的数据面信封解析都用无界读取
// （io.ReadAll / ShouldBindJSON），未认证的请求即可用超大 body 把进程 OOM。
package httplimit

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// LimitBody 返回限制请求体体积的 gin 中间件。
//
// Content-Length 超限时直接 413；否则用 http.MaxBytesReader 包住请求体，
// 挡住 chunked 传输（没有 Content-Length）绕过长度检查。
//
// 必须挂在读取请求体的中间件之前——gin 的中间件按注册顺序执行，
// 父组中间件先于子组执行。
func LimitBody(limit int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request == nil || c.Request.Body == nil {
			c.Next()
			return
		}
		if c.Request.ContentLength > limit {
			c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{
				"code": 413, "message": "请求体过大",
			})
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		c.Next()
	}
}

// MaxBytes 把当前请求体限制在 limit 字节内。
//
// 返回 false 表示按 Content-Length 已可判定超限，调用方应立即返回错误。
// 返回 true 表示可以继续解析（读取过程中仍可能被 MaxBytesReader 截断）。
//
// 供在解析前先按长度拒绝的 handler 使用，而非中间件场景。
func MaxBytes(c *gin.Context, limit int64) bool {
	if c.Request == nil || c.Request.Body == nil {
		return true
	}
	if c.Request.ContentLength > limit {
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
	return true
}
