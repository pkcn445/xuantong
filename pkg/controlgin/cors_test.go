package controlgin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// TestCORSPreflightAllowsCredentialHeaders 断言预检放行各数据面的凭据请求头。
//
// 浏览器直连文件节点的操作员面（:27002）与数据面（:27003）是跨源请求，
// 凭据分别走 X-VB-Cred 与 X-VB-Curl-Key 头。带自定义头的跨源请求必须先过
// 预检，预检响应里没有该头时浏览器按 Fetch 规范直接拒绝——控制台的文件
// 上传/下载在浏览器里根本发不出去（前端 e2e 用 page.route 拦截 /api/v1/**，
// 永远碰不到文件节点，测不出来）。
func TestCORSPreflightAllowsCredentialHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	app := New()
	app.POST("/api/v1/object", func(c *gin.Context) { c.String(200, "ok") })

	for _, header := range []string{"x-vb-cred", "x-vb-curl-key", "x-vb-session"} {
		req := httptest.NewRequest(http.MethodOptions, "/api/v1/object", nil)
		req.Header.Set("Origin", "http://console.example")
		req.Header.Set("Access-Control-Request-Method", "POST")
		req.Header.Set("Access-Control-Request-Headers", header)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		allow := strings.ToLower(w.Header().Get("Access-Control-Allow-Headers"))
		if !strings.Contains(allow, header) {
			t.Errorf("预检未放行 %s（实际 %q）", header, allow)
		}
		if w.Code != http.StatusNoContent {
			t.Errorf("预检应返回 204，实际 %d", w.Code)
		}
	}
}

// TestCORSPreflightAllowsResumeHeaders 断言预检放行断点续传所需的方法与头。
//
// 操作员面的续传要发 HEAD 查询与 Range 头：HEAD 不在放行的方法表里、
// Range 不在放行的头表里时，浏览器的跨源预检会直接拒绝请求——控制台里的
// 断点续传根本发不出去。
func TestCORSPreflightAllowsResumeHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	app := New()
	app.HEAD("/api/v1/object", func(c *gin.Context) { c.Status(200) })

	for _, header := range []string{"range", "if-range"} {
		req := httptest.NewRequest(http.MethodOptions, "/api/v1/object", nil)
		req.Header.Set("Origin", "http://console.example")
		req.Header.Set("Access-Control-Request-Method", "GET")
		req.Header.Set("Access-Control-Request-Headers", header)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		allow := strings.ToLower(w.Header().Get("Access-Control-Allow-Headers"))
		if !strings.Contains(allow, header) {
			t.Errorf("预检未放行 %s（实际 %q）", header, allow)
		}
	}

	req := httptest.NewRequest(http.MethodOptions, "/api/v1/object", nil)
	req.Header.Set("Origin", "http://console.example")
	req.Header.Set("Access-Control-Request-Method", "HEAD")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	methods := strings.ToUpper(w.Header().Get("Access-Control-Allow-Methods"))
	if !strings.Contains(methods, "HEAD") {
		t.Errorf("预检未放行 HEAD（实际 %q）", methods)
	}
}

// TestCORSExposesResumeHeaders 断言跨源响应暴露续传所需的响应头。
//
// 跨源响应默认只暴露简单响应头：读不到 Content-Range 就不知道该从哪个字节
// 继续，读不到 ETag 就发现不了对象已被覆盖写。
func TestCORSExposesResumeHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	app := New()
	app.GET("/api/v1/object", func(c *gin.Context) { c.String(200, "ok") })

	req := httptest.NewRequest(http.MethodGet, "/api/v1/object", nil)
	req.Header.Set("Origin", "http://console.example")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	expose := strings.ToLower(w.Header().Get("Access-Control-Expose-Headers"))
	for _, header := range []string{"content-range", "etag", "x-vb-received"} {
		if !strings.Contains(expose, header) {
			t.Errorf("跨源响应未暴露 %s（实际 %q）", header, expose)
		}
	}
}
