package fileworker

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"xuantong/internal/fileworker/api"
	"xuantong/internal/fileworker/beaconapi"
	"xuantong/internal/fileworker/curlapi"
	"xuantong/internal/fileworker/localcfg"
	"xuantong/internal/fileworker/storage"
	"xuantong/internal/fileworker/storage/local"
	"xuantong/internal/fileworker/transfer"
	"xuantong/internal/testutil"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/routes"
)

// TestDataPlaneExposesOnlyRandomRoutes 守护数据面路由表。
//
// 曾经的固定免凭据路径 /api/v1/getcode 会把 shellcode 常驻载荷（内含 RSA 公钥、
// beacon salt、payload salt/key）交给任意请求方，进而可伪造控制面握手。该端点
// 已删除，数据面只允许出现路由数组里的随机路由；把固定路径加回来必须先让这条
// 测试失败。
func TestDataPlaneExposesOnlyRandomRoutes(t *testing.T) {
	cfg := &localcfg.Config{
		Routes:    routes.Generate("AbCdEfGh", routes.DataCount),
		CurlRoute: "curlRouteForTest",
	}
	router := newBeaconRouter(beaconapi.NewHandler(nil, nil), curlapi.NewHandler(nil, nil, 1024), cfg)

	stagePath := "/api/v1" + cfg.Routes[routes.IdxStage]
	curlPath := "/api/v1/curl/" + cfg.CurlRoute
	var hasStage, hasCurl bool
	for _, rt := range router.Routes() {
		if rt.Path == "/api/v1/getcode" {
			t.Fatalf("固定免凭据路径 %q 不得出现在数据面路由表里", rt.Path)
		}
		if rt.Path == stagePath {
			hasStage = true
		}
		if rt.Path == curlPath {
			hasCurl = true
		}
	}
	if !hasStage {
		t.Fatalf("stage 分段拉取路由 %q 未挂载：stager 将没有任何载荷下发通道", stagePath)
	}
	if !hasCurl {
		t.Fatalf("临时上传端点 %q 未挂载", curlPath)
	}
}

// TestOperatorPlaneResumeOverRealRoutes 端到端跑一遍操作员面的断点续传。
//
// 走真实路由与共享 CORS 基座：HEAD 路由漏挂、Range 头没进预检白名单、
// 跨源响应没暴露 Content-Range——这三样任缺一样，浏览器里的续传就发不出去。
func TestOperatorPlaneResumeOverRealRoutes(t *testing.T) {
	testutil.OpenDB(t, filepath.Join(t.TempDir(), "fileworker.db"))
	if err := model.AutoMigrate(model.DB, model.ResourceModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	st, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建本地存储失败：%v", err)
	}
	transfers := transfer.NewManager(0)
	router := newOperatorRouter(api.NewHandler(st, transfers))

	// 先直传一份内容，再从中途续取。
	pushCred, _ := transfers.GrantOperator(storage.BucketFile,
		pb.TransferDirection_TRANSFER_PUSH, "obj-1", "a.bin", "bob", 0)
	body, contentType := multipartBody(t, "offset", "0", []byte("0123456789abcdef"))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/object", bytes.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	req.Header.Set(api.CredHeader, pushCred)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("上传应成功，实际 %d：%s", w.Code, w.Body.String())
	}

	pullCred, _ := transfers.GrantOperator(storage.BucketFile,
		pb.TransferDirection_TRANSFER_PULL, "obj-1", "a.bin", "bob", 0)

	// HEAD：下载方向回大小与 ETag。
	req = httptest.NewRequest(http.MethodHead, "/api/v1/object", nil)
	req.Header.Set(api.CredHeader, pullCred)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("HEAD 应回 200，实际 %d", w.Code)
	}
	if got := w.Header().Get("Content-Length"); got != "16" {
		t.Fatalf("Content-Length = %q，期望 16", got)
	}
	etag := w.Header().Get("ETag")
	if etag == "" {
		t.Fatal("HEAD 应带 ETag")
	}

	// GET + Range：回 206 与对应的一段。
	req = httptest.NewRequest(http.MethodGet, "/api/v1/object", nil)
	req.Header.Set(api.CredHeader, pullCred)
	req.Header.Set("Range", "bytes=8-")
	req.Header.Set("Origin", "http://console.example")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusPartialContent {
		t.Fatalf("带 Range 的下载应回 206，实际 %d", w.Code)
	}
	if got := w.Header().Get("Content-Range"); got != "bytes 8-15/16" {
		t.Fatalf("Content-Range = %q，期望 bytes 8-15/16", got)
	}
	if w.Body.String() != "89abcdef" {
		t.Fatalf("响应体 = %q，期望 89abcdef", w.Body.String())
	}
	// 跨源响应必须暴露 Content-Range，否则浏览器读不到该从哪儿继续。
	if !bytes.Contains([]byte(w.Header().Get("Access-Control-Expose-Headers")), []byte("Content-Range")) {
		t.Fatalf("跨源响应未暴露 Content-Range：%q", w.Header().Get("Access-Control-Expose-Headers"))
	}

	// 预检：HEAD 与 Range 都得放行。
	req = httptest.NewRequest(http.MethodOptions, "/api/v1/object", nil)
	req.Header.Set("Origin", "http://console.example")
	req.Header.Set("Access-Control-Request-Method", "HEAD")
	req.Header.Set("Access-Control-Request-Headers", "range")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("预检应回 204，实际 %d", w.Code)
	}
	if !bytes.Contains([]byte(w.Header().Get("Access-Control-Allow-Methods")), []byte("HEAD")) {
		t.Fatalf("预检未放行 HEAD：%q", w.Header().Get("Access-Control-Allow-Methods"))
	}
	if !bytes.Contains([]byte(w.Header().Get("Access-Control-Allow-Headers")), []byte("Range")) {
		t.Fatalf("预检未放行 Range：%q", w.Header().Get("Access-Control-Allow-Headers"))
	}
}

// multipartBody 造一个带单字段的 multipart 请求体。
func multipartBody(t *testing.T, field, value string, data []byte) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", "chunk.bin")
	if err != nil {
		t.Fatalf("构造 multipart 失败：%v", err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatalf("写分片失败：%v", err)
	}
	if err := mw.WriteField(field, value); err != nil {
		t.Fatalf("写字段失败：%v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("关闭 multipart 失败：%v", err)
	}
	return buf.Bytes(), mw.FormDataContentType()
}
