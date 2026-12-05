package curlapi

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/internal/fileworker/meta"
	"xuantong/internal/fileworker/storage"
	"xuantong/internal/fileworker/storage/local"
	"xuantong/internal/fileworker/transfer"
	"xuantong/internal/testutil"
	"xuantong/pkg/model"
	"xuantong/sdk/safedog"
)

const testRoute = "AbCdEf0123456789"

// countingDriver 记录 Truncate 调用次数，用于断言写完确实收尾截断。
type countingDriver struct {
	storage.Driver
	truncates int
}

func (d *countingDriver) Truncate(bucket, key string, size int64) error {
	d.truncates++
	return d.Driver.Truncate(bucket, key, size)
}

// newTestServer 起一个只挂临时上传端点的测试服务。
func newTestServer(t *testing.T, maxBytes int64) (*httptest.Server, *Handler, *countingDriver, *transfer.Manager) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	base, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建本地驱动失败：%v", err)
	}
	drv := &countingDriver{Driver: base}

	transfers := transfer.NewManager(time.Minute)
	h := NewHandler(drv, transfers, maxBytes)
	h.Uploaded = func(filename, key, sizeText string) {
		if err := meta.AddSyncFile(filename, key, sizeText); err != nil {
			t.Fatalf("登记回传文件失败：%v", err)
		}
	}

	app := gin.New()
	path := "/api/v1/curl/" + testRoute
	app.Any(path, h.Upload)

	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)
	return srv, h, drv, transfers
}

// openTestDB 连一个临时库并迁移（供 file_sync 断言用）。
func openTestDB(t *testing.T) {
	t.Helper()
	testutil.OpenDB(t, filepath.Join(t.TempDir(), "fileworker.db"))
	if err := model.AutoMigrate(model.DB, model.ResourceModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
}

// issueKey 铸一把临时上传凭证。
func issueKey(t *testing.T, m *transfer.Manager) string {
	t.Helper()
	token, _, _, _ := m.GrantCurl("admin", time.Minute)
	return token
}

// post 上传一次裸请求体。
func post(t *testing.T, srv *httptest.Server, query string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/curl/"+testRoute+query, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/octet-stream")
	w := httptest.NewRecorder()
	srv.Config.Handler.ServeHTTP(w, req)
	return w
}

// assertJSONError 断言响应是结构化 JSON 错误（不是伪装页）。
func assertJSONError(t *testing.T, w *httptest.ResponseRecorder, wantCode int) map[string]any {
	t.Helper()
	body := w.Body.String()
	if strings.Contains(body, "拦截页面") || strings.Contains(body, safedog.HTML) {
		t.Fatalf("错误响应落到了伪装页：%s", body)
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("错误响应不是 JSON（Content-Type=%q）：%s", ct, body)
	}
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("错误响应不是合法 JSON：%v（%s）", err, body)
	}
	if got := int(out["code"].(float64)); got != wantCode {
		t.Fatalf("业务码 = %d，期望 %d（%s）", got, wantCode, body)
	}
	if msg, _ := out["message"].(string); msg == "" {
		t.Fatalf("错误响应缺少 message：%s", body)
	}
	return out
}

// TestUploadSuccess 断言好凭证上传成功、文件落回传分区、字节一致、元数据登记。
func TestUploadSuccess(t *testing.T) {
	openTestDB(t)
	srv, _, drv, m := newTestServer(t, 1<<20)

	content := []byte("hello from the other side")
	token := issueKey(t, m)
	w := post(t, srv, "?key="+token+"&name=passwd.txt", content)
	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200：%s", w.Code, w.Body.String())
	}

	var rsp struct {
		Code int `json:"code"`
		Data struct {
			Key      string `json:"key"`
			Filename string `json:"filename"`
			Size     int64  `json:"size"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &rsp); err != nil {
		t.Fatalf("回包不是合法 JSON：%v", err)
	}
	if rsp.Code != 200 {
		t.Fatalf("业务码 = %d，期望 200", rsp.Code)
	}
	if rsp.Data.Filename != "passwd.txt" {
		t.Fatalf("展示名 = %q，期望 passwd.txt", rsp.Data.Filename)
	}
	if rsp.Data.Size != int64(len(content)) {
		t.Fatalf("大小 = %d，期望 %d", rsp.Data.Size, len(content))
	}
	if rsp.Data.Key == "" {
		t.Fatal("回包缺少对象 key")
	}
	// 响应里绝不能出现凭证本体。
	if strings.Contains(w.Body.String(), token) {
		t.Fatal("上传响应不得回显凭证本体")
	}

	// 文件落回传分区，内容一致。
	r, err := drv.NewReader(storage.BucketSync, rsp.Data.Key)
	if err != nil {
		t.Fatalf("回传分区取不到对象：%v", err)
	}
	got, _ := io.ReadAll(r)
	r.Close()
	if !bytes.Equal(got, content) {
		t.Fatalf("落盘内容不一致：%q", got)
	}
	// 只落回传分区，不落别的分区。
	if objs, _ := drv.List(storage.BucketTemp, ""); len(objs) != 0 {
		t.Fatalf("temp 分区不该有对象，实际 %d 个", len(objs))
	}

	// 元数据：记录主键与对象 key 相互独立。
	var recs []model.SyncFile
	if err := model.DB.Find(&recs).Error; err != nil {
		t.Fatalf("查回传记录失败：%v", err)
	}
	if len(recs) != 1 {
		t.Fatalf("回传记录数 = %d，期望 1", len(recs))
	}
	if recs[0].Path != rsp.Data.Key {
		t.Fatalf("记录 Path = %q，期望 %q", recs[0].Path, rsp.Data.Key)
	}
	if recs[0].Id == recs[0].Path {
		t.Fatal("记录主键与对象 key 应相互独立")
	}
	if recs[0].Filename != "passwd.txt" {
		t.Fatalf("记录文件名 = %q，期望 passwd.txt", recs[0].Filename)
	}
}

// TestUploadTruncatesObject 断言写完调用了 Truncate（本地驱动 NewWriter 不带 O_TRUNC）。
func TestUploadTruncatesObject(t *testing.T) {
	openTestDB(t)
	srv, _, drv, m := newTestServer(t, 1<<20)

	token := issueKey(t, m)
	w := post(t, srv, "?key="+token, []byte("abc"))
	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200", w.Code)
	}
	if drv.truncates == 0 {
		t.Fatal("写完应调用 Truncate 收尾")
	}
}

// TestUploadMultipart 断言 multipart（curl -F）形式上传成功。
func TestUploadMultipart(t *testing.T) {
	openTestDB(t)
	srv, _, drv, m := newTestServer(t, 1<<20)

	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	fw, err := mw.CreateFormFile("file", "report.txt")
	if err != nil {
		t.Fatalf("构造 multipart 失败：%v", err)
	}
	payload := []byte("multipart payload")
	fw.Write(payload)
	mw.Close()

	token := issueKey(t, m)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/curl/"+testRoute+"?key="+token, body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	srv.Config.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200：%s", w.Code, w.Body.String())
	}

	var rsp struct {
		Data struct {
			Key      string `json:"key"`
			Filename string `json:"filename"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &rsp); err != nil {
		t.Fatalf("回包不是合法 JSON：%v", err)
	}
	if rsp.Data.Filename != "report.txt" {
		t.Fatalf("展示名 = %q，期望 report.txt（取 multipart 文件名）", rsp.Data.Filename)
	}
	r, err := drv.NewReader(storage.BucketSync, rsp.Data.Key)
	if err != nil {
		t.Fatalf("回传分区取不到对象：%v", err)
	}
	got, _ := io.ReadAll(r)
	r.Close()
	if !bytes.Equal(got, payload) {
		t.Fatalf("落盘内容不一致：%q", got)
	}
}

// TestUploadTooLargeKeepsKey 断言体积超限时返回 413 且**凭证未被消费**。
func TestUploadTooLargeKeepsKey(t *testing.T) {
	openTestDB(t)
	srv, _, _, m := newTestServer(t, 8)

	token := issueKey(t, m)
	w := post(t, srv, "?key="+token, bytes.Repeat([]byte("x"), 64))
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("状态码 = %d，期望 413：%s", w.Code, w.Body.String())
	}
	assertJSONError(t, w, http.StatusRequestEntityTooLarge)

	// 凭证必须还在：换小文件用同一把 key 应成功。
	w2 := post(t, srv, "?key="+token, []byte("ok"))
	if w2.Code != http.StatusOK {
		t.Fatalf("凭证被误消费：状态码 %d：%s", w2.Code, w2.Body.String())
	}
}

// TestUploadBadKeyKeepsKey 断言坏凭证返回 401 且不影响其它凭证。
func TestUploadBadKeyKeepsKey(t *testing.T) {
	openTestDB(t)
	srv, _, _, m := newTestServer(t, 1<<20)

	w := post(t, srv, "?key=not-a-real-key", []byte("x"))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d，期望 401：%s", w.Code, w.Body.String())
	}
	out := assertJSONError(t, w, http.StatusUnauthorized)
	if msg, _ := out["message"].(string); !strings.Contains(msg, "无效") {
		t.Fatalf("错误文案 = %q，期望含「无效」", msg)
	}

	// 坏凭证不会影响好凭证。
	token := issueKey(t, m)
	w2 := post(t, srv, "?key="+token, []byte("x"))
	if w2.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200：%s", w2.Code, w2.Body.String())
	}
}

// TestUploadKeyIsOneShot 断言凭证受理一次后即失效，重复上传被拒。
func TestUploadKeyIsOneShot(t *testing.T) {
	openTestDB(t)
	srv, _, _, m := newTestServer(t, 1<<20)

	token := issueKey(t, m)
	if w := post(t, srv, "?key="+token, []byte("first")); w.Code != http.StatusOK {
		t.Fatalf("首次上传状态码 = %d：%s", w.Code, w.Body.String())
	}

	w := post(t, srv, "?key="+token, []byte("second"))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("二次上传状态码 = %d，期望 401：%s", w.Code, w.Body.String())
	}
	out := assertJSONError(t, w, http.StatusUnauthorized)
	if msg, _ := out["message"].(string); !strings.Contains(msg, "已被使用") {
		t.Fatalf("错误文案 = %q，期望含「已被使用」", msg)
	}
}

// TestUploadKeyInHeader 断言凭证也可以放在请求头里。
func TestUploadKeyInHeader(t *testing.T) {
	openTestDB(t)
	srv, _, _, m := newTestServer(t, 1<<20)

	token := issueKey(t, m)
	req := httptest.NewRequest(http.MethodPut, "/api/v1/curl/"+testRoute, bytes.NewReader([]byte("put body")))
	req.Header.Set(HeaderKey, token)
	w := httptest.NewRecorder()
	srv.Config.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("状态码 = %d，期望 200：%s", w.Code, w.Body.String())
	}
}

// TestUploadMissingKey 断言没带凭证时返回 401。
func TestUploadMissingKey(t *testing.T) {
	openTestDB(t)
	srv, _, _, _ := newTestServer(t, 1<<20)

	w := post(t, srv, "", []byte("x"))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d，期望 401：%s", w.Code, w.Body.String())
	}
	assertJSONError(t, w, http.StatusUnauthorized)
}

// TestUploadRejectsPathInName 断言带路径分隔符的展示名被拒（且不消费凭证）。
func TestUploadRejectsPathInName(t *testing.T) {
	openTestDB(t)
	srv, _, _, m := newTestServer(t, 1<<20)

	token := issueKey(t, m)
	w := post(t, srv, "?key="+token+"&name=../../etc/passwd", []byte("x"))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d，期望 400：%s", w.Code, w.Body.String())
	}
	assertJSONError(t, w, http.StatusBadRequest)

	// 凭证没被烧掉：换成合法名字仍可用。
	w2 := post(t, srv, "?key="+token+"&name=ok.txt", []byte("x"))
	if w2.Code != http.StatusOK {
		t.Fatalf("凭证被误消费：状态码 %d：%s", w2.Code, w2.Body.String())
	}
}

// TestUploadMethodNotAllowed 断言不支持的方法返回 405。
func TestUploadMethodNotAllowed(t *testing.T) {
	openTestDB(t)
	srv, _, _, _ := newTestServer(t, 1<<20)

	req := httptest.NewRequest(http.MethodDelete, "/api/v1/curl/"+testRoute, nil)
	w := httptest.NewRecorder()
	srv.Config.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("状态码 = %d，期望 405：%s", w.Code, w.Body.String())
	}
	assertJSONError(t, w, http.StatusMethodNotAllowed)
}
