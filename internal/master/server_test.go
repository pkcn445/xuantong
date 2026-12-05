package master

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/webui"
)

// TestStaticCacheHeaders 校验控制台静态资源的缓存策略：
// index.html 每次回源，带哈希的 assets 长缓存。
func TestStaticCacheHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "index-abc123.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatal(err)
	}

	app := gin.New()
	app.Use(staticCache("app"))
	app.StaticFS("/app", http.Dir(dir))

	cases := []struct {
		path       string
		wantStatus int
		want       string
	}{
		// FileServer 会把 /app/index.html 301 到 ./，浏览器实际请求的是 /app/
		{"/app/", http.StatusOK, "no-store"},
		{"/app/index.html", http.StatusMovedPermanently, "no-store"},
		{"/app/assets/index-abc123.js", http.StatusOK, "public, max-age=31536000, immutable"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		if w.Code != tc.wantStatus {
			t.Fatalf("%s 状态码 = %d，期望 %d", tc.path, w.Code, tc.wantStatus)
		}
		if got := w.Header().Get("Cache-Control"); got != tc.want {
			t.Errorf("%s Cache-Control = %q，期望 %q", tc.path, got, tc.want)
		}
	}
}

// fixtureFrontend 造一份与前端构建产物同形的前端目录。
func fixtureFrontend(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>console</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "index-abc123.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestConsoleAssetsSameAsDisk 前端资源改由二进制内嵌提供后，控制台的路由行为
// MUST 与改前从磁盘目录提供时一致：首页、静态资源、目录跳转、缺失文件都要对齐。
//
// 这条用例是"换资源来源不改行为"的护栏：内嵌文件系统与 http.Dir 的细节差异
// （空路径、目录索引、跳转）都会在这里露出来。
func TestConsoleAssetsSameAsDisk(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dir := fixtureFrontend(t)

	disk := gin.New()
	disk.Use(staticCache("app"))
	disk.StaticFS("/app", http.Dir(dir))

	fsys, ok := webui.AssetsFrom(os.DirFS(dir), ".")
	if !ok {
		t.Fatal("临时目录里的前端产物应能作为资源源")
	}
	embedded := gin.New()
	embedded.Use(staticCache("app"))
	mountAssets(embedded, "app", fsys)

	paths := []string{
		"/app/",
		"/app",
		"/app/index.html",
		"/app/assets/index-abc123.js",
		"/app/assets/missing.js",
		"/app/nope",
	}
	for _, p := range paths {
		dw := httptest.NewRecorder()
		disk.ServeHTTP(dw, httptest.NewRequest(http.MethodGet, p, nil))
		ew := httptest.NewRecorder()
		embedded.ServeHTTP(ew, httptest.NewRequest(http.MethodGet, p, nil))

		if dw.Code != ew.Code {
			t.Errorf("%s 状态码：磁盘 %d，内嵌 %d", p, dw.Code, ew.Code)
		}
		if got, want := ew.Header().Get("Cache-Control"), dw.Header().Get("Cache-Control"); got != want {
			t.Errorf("%s Cache-Control：磁盘 %q，内嵌 %q", p, want, got)
		}
		if dw.Body.String() != ew.Body.String() {
			t.Errorf("%s 响应体不一致：磁盘 %q，内嵌 %q", p, dw.Body.String(), ew.Body.String())
		}
	}
}

// TestConsoleAssetsPromptWhenNotBuilt 前端资源没内嵌时 MUST 给 503 提示页，
// 不能落到未匹配路由的伪装页——操作员看不出是构建漏了前端。
func TestConsoleAssetsPromptWhenNotBuilt(t *testing.T) {
	gin.SetMode(gin.TestMode)
	app := gin.New()
	app.NoRoute(noRoute)
	mountAssetsPrompt(app, "app")

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/app/", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("状态码 = %d，期望 %d", w.Code, http.StatusServiceUnavailable)
	}
	if !strings.Contains(w.Body.String(), "前端资源未内嵌") {
		t.Fatalf("响应体应是提示页，实际：%q", w.Body.String())
	}
}
