package httplimit

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func init() { gin.SetMode(gin.TestMode) }

// TestLimitBodyRejectsOversize 按 Content-Length 超限的请求应被 413 拦下。
func TestLimitBodyRejectsOversize(t *testing.T) {
	app := gin.New()
	app.Use(LimitBody(16))
	app.POST("/x", func(c *gin.Context) {
		body := make([]byte, 4096)
		_, _ = c.Request.Body.Read(body)
		c.JSON(200, gin.H{"ok": true})
	})

	req := httptest.NewRequest("POST", "/x", strings.NewReader(strings.Repeat("a", 4096)))
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("应返回 413，实际 %d", w.Code)
	}
}

// TestLimitBodyAllowsNormal 正常体积的请求不受影响。
func TestLimitBodyAllowsNormal(t *testing.T) {
	app := gin.New()
	app.Use(LimitBody(1 << 20))
	app.POST("/x", func(c *gin.Context) {
		buf := make([]byte, 128)
		n, _ := c.Request.Body.Read(buf)
		c.JSON(200, gin.H{"n": n})
	})

	req := httptest.NewRequest("POST", "/x", strings.NewReader("hello"))
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("应返回 200，实际 %d", w.Code)
	}
}

// TestLimitBodyCapsChunked 无 Content-Length 的 chunked 请求读取量被卡死。
func TestLimitBodyCapsChunked(t *testing.T) {
	app := gin.New()
	app.Use(LimitBody(16))
	app.POST("/x", func(c *gin.Context) {
		buf := make([]byte, 4096)
		total := 0
		for {
			n, err := c.Request.Body.Read(buf)
			total += n
			if err != nil {
				break
			}
		}
		c.JSON(200, gin.H{"total": total})
	})

	// ContentLength 设为 -1 模拟 chunked 传输。
	req := httptest.NewRequest("POST", "/x", strings.NewReader(strings.Repeat("a", 4096)))
	req.ContentLength = -1
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("chunked 请求不应被长度检查拦下，实际 %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "\"total\":16") {
		t.Fatalf("读取量应被卡在 16 字节，实际 %s", w.Body.String())
	}
}

// TestMaxBytes 超限请求应被判定为不可继续解析。
func TestMaxBytes(t *testing.T) {
	app := gin.New()
	app.POST("/x", func(c *gin.Context) {
		if !MaxBytes(c, 8) {
			c.JSON(413, gin.H{"code": 413})
			return
		}
		c.JSON(200, gin.H{"ok": true})
	})

	req := httptest.NewRequest("POST", "/x", strings.NewReader(strings.Repeat("a", 64)))
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("应返回 413，实际 %d", w.Code)
	}

	req2 := httptest.NewRequest("POST", "/x", strings.NewReader("short"))
	w2 := httptest.NewRecorder()
	app.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("正常请求应放行，实际 %d", w2.Code)
	}
}
