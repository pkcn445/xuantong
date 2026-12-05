package api

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"xuantong/internal/fileworker/storage"
	"xuantong/internal/fileworker/storage/local"
	"xuantong/internal/fileworker/transfer"
	"xuantong/internal/testutil"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

func init() { gin.SetMode(gin.TestMode) }

// newTestHandler 造一个带本地存储与授权表的操作员面 handler。
func newTestHandler(t *testing.T) (*Handler, storage.Driver) {
	t.Helper()
	st, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建本地存储失败：%v", err)
	}
	testutil.OpenDB(t, filepath.Join(t.TempDir(), "fileworker.db"))
	if err := model.AutoMigrate(model.DB, model.ResourceModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	return NewHandler(st, transfer.NewManager(0)), st
}

// postChunk 发起一次分片上传请求。
func postChunk(t *testing.T, h *Handler, credential string, index int, data []byte) *httptest.ResponseRecorder {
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
	if err := mw.WriteField("index", itoa(index)); err != nil {
		t.Fatalf("写 index 失败：%v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("关闭 multipart 失败：%v", err)
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/object", &buf)
	c.Request.Header.Set("Content-Type", mw.FormDataContentType())
	c.Request.Header.Set(CredHeader, credential)
	h.ObjectPost(c)
	return w
}

// postChunkAt 按字节偏移发起一次分片上传（续传形态）。
func postChunkAt(t *testing.T, h *Handler, credential string, offset int64, data []byte) *httptest.ResponseRecorder {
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
	if err := mw.WriteField("offset", strconv.FormatInt(offset, 10)); err != nil {
		t.Fatalf("写 offset 失败：%v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("关闭 multipart 失败：%v", err)
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/object", &buf)
	c.Request.Header.Set("Content-Type", mw.FormDataContentType())
	c.Request.Header.Set(CredHeader, credential)
	h.ObjectPost(c)
	return w
}

// getObject 发起一次下载请求，可带额外请求头。
func getObject(t *testing.T, h *Handler, credential string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/v1/object", nil)
	c.Request.Header.Set(CredHeader, credential)
	for k, v := range headers {
		c.Request.Header.Set(k, v)
	}
	h.ObjectGet(c)
	return w
}

// headObject 发起一次只读查询。
func headObject(t *testing.T, h *Handler, credential string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("HEAD", "/api/v1/object", nil)
	c.Request.Header.Set(CredHeader, credential)
	h.ObjectHead(c)
	return w
}

// putObject 往存储里直接写一份内容（不经凭据，模拟既有对象）。
func putObject(t *testing.T, st storage.Driver, bucket, key string, data []byte) {
	t.Helper()
	w, err := st.NewWriter(bucket, key)
	if err != nil {
		t.Fatalf("创建写句柄失败：%v", err)
	}
	if _, err := w.WriteAt(data, 0); err != nil {
		t.Fatalf("写入失败：%v", err)
	}
	w.Close()
}

// itoa 是测试内的整数转字符串（避免为一个断言引入 strconv 之外的依赖差异）。
func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// TestObjectPostTruncatesOverwrittenObject 覆盖写不留旧内容的尾巴。
//
// 写句柄是 O_CREATE 而非 O_TRUNC：短内容覆盖长内容时，旧内容的尾部会留在
// 对象里，下载下来是「前半新、后半旧」的混合文件，而元数据完全不变。
func TestObjectPostTruncatesOverwrittenObject(t *testing.T) {
	h, st := newTestHandler(t)

	// 先在目标 key 上写一份长内容（模拟既有文件）。
	w, err := st.NewWriter(storage.BucketFile, "obj-1")
	if err != nil {
		t.Fatalf("创建写句柄失败：%v", err)
	}
	if _, err := w.WriteAt(bytes.Repeat([]byte("A"), 4096), 0); err != nil {
		t.Fatalf("写入失败：%v", err)
	}
	w.Close()

	credential, _, _, _ := h.Transfers.GrantCurl("bob", 0)
	// curl 凭据不是操作员面凭据：操作员面 MUST 拒绝它。
	if resp := postChunk(t, h, credential, 0, []byte("short")); resp.Code != http.StatusUnauthorized {
		t.Fatalf("curl 凭据不应被操作员面接受，实际 %d", resp.Code)
	}

	opCredential, _ := h.Transfers.GrantOperator(storage.BucketFile,
		pb.TransferDirection_TRANSFER_PUSH, "obj-1", "a.bin", "bob", 0)
	if resp := postChunk(t, h, opCredential, 0, []byte("short")); resp.Code != http.StatusOK {
		t.Fatalf("分片上传应成功，实际 %d：%s", resp.Code, resp.Body.String())
	}

	info, err := st.Stat(storage.BucketFile, "obj-1")
	if err != nil {
		t.Fatalf("读取对象失败：%v", err)
	}
	if info.Size != 5 {
		t.Fatalf("对象长度 = %d，期望 5（旧内容的尾巴必须被截掉）", info.Size)
	}
}

// TestObjectPostRejectsOversizedIndex 分片序号必须封顶。
//
// 无上限时 index=1073741824 会在 1 TiB 处写出表观 1 TB 的稀疏对象。
func TestObjectPostRejectsOversizedIndex(t *testing.T) {
	h, _ := newTestHandler(t)
	credential, _ := h.Transfers.GrantOperator(storage.BucketFile,
		pb.TransferDirection_TRANSFER_PUSH, "obj-2", "a.bin", "bob", 0)
	resp := postChunk(t, h, credential, 1<<30, []byte("x"))
	if resp.Code != http.StatusBadRequest {
		t.Fatalf("超限分片序号应被拒，实际 %d", resp.Code)
	}
}

// TestObjectPostRejectsOversizedOffset 字节偏移也受单对象长度上限约束。
//
// 分片序号上限原本就间接限住了对象长度；开放字节偏移后必须补一道总长闸，
// 否则一把上传凭据能把节点磁盘无限写满。
func TestObjectPostRejectsOversizedOffset(t *testing.T) {
	h, _ := newTestHandler(t)
	credential, _ := h.Transfers.GrantOperator(storage.BucketFile,
		pb.TransferDirection_TRANSFER_PUSH, "obj-3", "a.bin", "bob", 0)
	resp := postChunkAt(t, h, credential, maxObjectBytes+1, []byte("x"))
	if resp.Code != http.StatusBadRequest {
		t.Fatalf("超限字节偏移应被拒，实际 %d", resp.Code)
	}
}

// TestOperatorPlaneRejectsNonOperatorCredentials 断言操作员面只认操作员面凭据。
//
// 三类凭据共用一张授权表，而 curl 凭据与产物推送凭据的方向同样是 PUSH：
// 只比对方向会让它们被操作员面接受，绕开「trojan/shellcode 不开放 PUSH」的保证。
func TestOperatorPlaneRejectsNonOperatorCredentials(t *testing.T) {
	h, _ := newTestHandler(t)

	curlCred, _, _, _ := h.Transfers.GrantCurl("bob", 0)
	if resp := postChunk(t, h, curlCred, 0, []byte("x")); resp.Code != http.StatusUnauthorized {
		t.Fatalf("curl 凭据不应被操作员面接受，实际 %d", resp.Code)
	}

	beaconCred, _ := h.Transfers.GrantPush(storage.BucketShellcode, "windows", "x.bin", 0)
	if resp := postChunk(t, h, beaconCred, 0, []byte("x")); resp.Code != http.StatusUnauthorized {
		t.Fatalf("产物推送凭据不应被操作员面接受，实际 %d", resp.Code)
	}
}

// TestObjectGetSupportsRangeResume 断点续传下载：只取缺失的那一段。
//
// 此前操作员面不解析 Range，下载只有「整份重来」一种形态——几十 MB 的产物
// 在弱网环境下重下多次是常态。
func TestObjectGetSupportsRangeResume(t *testing.T) {
	h, st := newTestHandler(t)
	content := []byte("0123456789abcdef")
	putObject(t, st, storage.BucketFile, "obj-r", content)
	cred, _ := h.Transfers.GrantOperator(storage.BucketFile,
		pb.TransferDirection_TRANSFER_PULL, "obj-r", "r.bin", "bob", 0)

	resp := getObject(t, h, cred, map[string]string{"Range": "bytes=4-"})
	if resp.Code != http.StatusPartialContent {
		t.Fatalf("带 Range 的下载应回 206，实际 %d", resp.Code)
	}
	if got := resp.Header().Get("Content-Range"); got != "bytes 4-15/16" {
		t.Fatalf("Content-Range = %q，期望 bytes 4-15/16", got)
	}
	if got := resp.Body.String(); got != "456789abcdef" {
		t.Fatalf("响应体 = %q，期望 456789abcdef", got)
	}
	if resp.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("206 响应应声明 Accept-Ranges: bytes，实际 %q", resp.Header().Get("Accept-Ranges"))
	}
	if resp.Header().Get("ETag") == "" {
		t.Fatal("206 响应应带 ETag")
	}
}

// TestObjectGetRangeUnsatisfiable 范围整体落在对象之外时回 416。
func TestObjectGetRangeUnsatisfiable(t *testing.T) {
	h, st := newTestHandler(t)
	putObject(t, st, storage.BucketFile, "obj-r", []byte("0123456789abcdef"))
	cred, _ := h.Transfers.GrantOperator(storage.BucketFile,
		pb.TransferDirection_TRANSFER_PULL, "obj-r", "r.bin", "bob", 0)

	resp := getObject(t, h, cred, map[string]string{"Range": "bytes=100-"})
	if resp.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("越界范围应回 416，实际 %d", resp.Code)
	}
	if got := resp.Header().Get("Content-Range"); got != "bytes */16" {
		t.Fatalf("Content-Range = %q，期望 bytes */16", got)
	}
	if resp.Body.Len() != 0 {
		t.Fatalf("416 响应不应带对象内容，实际 %q", resp.Body.String())
	}
}

// TestObjectGetIgnoresUnusableRange 非法 Range 与不认识的范围单位一律忽略。
//
// 回 416 会让客户端把「我发错了」误读成「资源变了」，反而更坏。
func TestObjectGetIgnoresUnusableRange(t *testing.T) {
	h, st := newTestHandler(t)
	content := []byte("0123456789abcdef")
	putObject(t, st, storage.BucketFile, "obj-r", content)
	cred, _ := h.Transfers.GrantOperator(storage.BucketFile,
		pb.TransferDirection_TRANSFER_PULL, "obj-r", "r.bin", "bob", 0)

	for _, spec := range []string{"bytes=abc", "items=0-1", "bytes=9-2", "bytes="} {
		resp := getObject(t, h, cred, map[string]string{"Range": spec})
		if resp.Code != http.StatusOK {
			t.Fatalf("Range %q 应被忽略并回 200，实际 %d", spec, resp.Code)
		}
		if resp.Body.String() != string(content) {
			t.Fatalf("Range %q 被忽略后应回全量内容，实际 %q", spec, resp.Body.String())
		}
	}
}

// TestObjectGetIfRangeFallsBackToFullBody 对象变了就不得按旧偏移续传。
//
// If-Range 与当前 ETag 不一致时回全量：否则客户端会把新旧两段拼成一个坏文件。
func TestObjectGetIfRangeFallsBackToFullBody(t *testing.T) {
	h, st := newTestHandler(t)
	content := []byte("0123456789abcdef")
	putObject(t, st, storage.BucketFile, "obj-r", content)
	cred, _ := h.Transfers.GrantOperator(storage.BucketFile,
		pb.TransferDirection_TRANSFER_PULL, "obj-r", "r.bin", "bob", 0)

	first := getObject(t, h, cred, nil)
	etag := first.Header().Get("ETag")
	if etag == "" {
		t.Fatal("全量下载应带 ETag")
	}

	stale := getObject(t, h, cred, map[string]string{"Range": "bytes=4-", "If-Range": `"stale"`})
	if stale.Code != http.StatusOK {
		t.Fatalf("If-Range 不匹配应回 200 全量，实际 %d", stale.Code)
	}
	if stale.Body.String() != string(content) {
		t.Fatalf("If-Range 不匹配应回全量内容，实际 %q", stale.Body.String())
	}

	fresh := getObject(t, h, cred, map[string]string{"Range": "bytes=4-", "If-Range": etag})
	if fresh.Code != http.StatusPartialContent {
		t.Fatalf("If-Range 匹配应回 206，实际 %d", fresh.Code)
	}
	if fresh.Body.String() != "456789abcdef" {
		t.Fatalf("If-Range 匹配应回剩余部分，实际 %q", fresh.Body.String())
	}
}

// TestObjectGetETagChangesAfterOverwrite 覆盖写后指纹必须变。
func TestObjectGetETagChangesAfterOverwrite(t *testing.T) {
	h, st := newTestHandler(t)
	putObject(t, st, storage.BucketFile, "obj-r", []byte("0123456789abcdef"))
	cred, _ := h.Transfers.GrantOperator(storage.BucketFile,
		pb.TransferDirection_TRANSFER_PULL, "obj-r", "r.bin", "bob", 0)

	before := getObject(t, h, cred, nil).Header().Get("ETag")
	putObject(t, st, storage.BucketFile, "obj-r", []byte("0123"))
	after := getObject(t, h, cred, nil).Header().Get("ETag")
	if before == after {
		t.Fatal("对象被覆盖写后 ETag 必须变化")
	}
}

// TestObjectPostResumesFromOffset 上传中断后按偏移续传。
func TestObjectPostResumesFromOffset(t *testing.T) {
	h, st := newTestHandler(t)
	cred, _ := h.Transfers.GrantOperator(storage.BucketFile,
		pb.TransferDirection_TRANSFER_PUSH, "obj-up", "u.bin", "bob", 0)

	first := postChunkAt(t, h, cred, 0, []byte("abc"))
	if first.Code != http.StatusOK {
		t.Fatalf("首次写入应成功，实际 %d：%s", first.Code, first.Body.String())
	}
	if !strings.Contains(first.Body.String(), `"received":3`) {
		t.Fatalf("响应应回带已收字节数 3，实际 %s", first.Body.String())
	}

	second := postChunkAt(t, h, cred, 3, []byte("def"))
	if second.Code != http.StatusOK {
		t.Fatalf("续写应成功，实际 %d：%s", second.Code, second.Body.String())
	}

	info, err := st.Stat(storage.BucketFile, "obj-up")
	if err != nil {
		t.Fatalf("读取对象失败：%v", err)
	}
	if info.Size != 6 {
		t.Fatalf("对象长度 = %d，期望 6", info.Size)
	}
	r, err := st.NewReader(storage.BucketFile, "obj-up")
	if err != nil {
		t.Fatalf("打开对象失败：%v", err)
	}
	defer r.Close()
	buf := make([]byte, 6)
	if _, err := r.ReadAt(buf, 0); err != nil {
		t.Fatalf("读取对象失败：%v", err)
	}
	if string(buf) != "abcdef" {
		t.Fatalf("对象内容 = %q，期望 abcdef", string(buf))
	}
}

// TestObjectPostRejectsGap 写入位置越过已收长度即拒绝，不留空洞。
//
// 允许空洞的话，对象长度不再等价于「已收到的连续字节数」，客户端无法从
// 服务端状态推断该从哪儿继续。
func TestObjectPostRejectsGap(t *testing.T) {
	h, st := newTestHandler(t)
	cred, _ := h.Transfers.GrantOperator(storage.BucketFile,
		pb.TransferDirection_TRANSFER_PUSH, "obj-gap", "g.bin", "bob", 0)

	if resp := postChunkAt(t, h, cred, 0, []byte("abc")); resp.Code != http.StatusOK {
		t.Fatalf("首次写入应成功，实际 %d", resp.Code)
	}
	resp := postChunkAt(t, h, cred, 10, []byte("x"))
	if resp.Code != http.StatusConflict {
		t.Fatalf("越过已收长度的写入应回 409，实际 %d", resp.Code)
	}
	if !strings.Contains(resp.Body.String(), `"expected_offset":3`) {
		t.Fatalf("409 响应应给出期望写入位置，实际 %s", resp.Body.String())
	}

	info, err := st.Stat(storage.BucketFile, "obj-gap")
	if err != nil {
		t.Fatalf("读取对象失败：%v", err)
	}
	if info.Size != 3 {
		t.Fatalf("被拒的写入不应改动对象，长度 = %d，期望 3", info.Size)
	}
}

// TestObjectPostKeepsExistingBytesOnResume 续写不得截断已落盘的字节。
func TestObjectPostKeepsExistingBytesOnResume(t *testing.T) {
	h, st := newTestHandler(t)
	cred, _ := h.Transfers.GrantOperator(storage.BucketFile,
		pb.TransferDirection_TRANSFER_PUSH, "obj-keep", "k.bin", "bob", 0)

	postChunkAt(t, h, cred, 0, []byte("abc"))
	postChunkAt(t, h, cred, 3, []byte("def"))

	info, err := st.Stat(storage.BucketFile, "obj-keep")
	if err != nil {
		t.Fatalf("读取对象失败：%v", err)
	}
	if info.Size != 6 {
		t.Fatalf("对象长度 = %d，期望 6", info.Size)
	}
}

// TestObjectHeadReportsReceived HEAD 查询上传方向的真值。
func TestObjectHeadReportsReceived(t *testing.T) {
	h, st := newTestHandler(t)
	cred, _ := h.Transfers.GrantOperator(storage.BucketFile,
		pb.TransferDirection_TRANSFER_PUSH, "obj-head", "h.bin", "bob", 0)

	postChunkAt(t, h, cred, 0, []byte("abc"))

	resp := headObject(t, h, cred)
	if resp.Code != http.StatusOK {
		t.Fatalf("HEAD 应回 200，实际 %d", resp.Code)
	}
	if got := resp.Header().Get("X-VB-Received"); got != "3" {
		t.Fatalf("X-VB-Received = %q，期望 3", got)
	}
	info, err := st.Stat(storage.BucketFile, "obj-head")
	if err != nil {
		t.Fatalf("读取对象失败：%v", err)
	}
	if info.Size != 3 {
		t.Fatalf("HEAD 查询不得改动对象，长度 = %d，期望 3", info.Size)
	}
}

// TestObjectHeadReportsDownloadMeta HEAD 查询下载方向的元信息。
func TestObjectHeadReportsDownloadMeta(t *testing.T) {
	h, st := newTestHandler(t)
	putObject(t, st, storage.BucketFile, "obj-h", []byte("0123456789abcdef"))
	cred, _ := h.Transfers.GrantOperator(storage.BucketFile,
		pb.TransferDirection_TRANSFER_PULL, "obj-h", "h.bin", "bob", 0)

	resp := headObject(t, h, cred)
	if resp.Code != http.StatusOK {
		t.Fatalf("HEAD 应回 200，实际 %d", resp.Code)
	}
	if got := resp.Header().Get("Content-Length"); got != "16" {
		t.Fatalf("Content-Length = %q，期望 16", got)
	}
	if resp.Header().Get("ETag") == "" {
		t.Fatal("HEAD 应带 ETag")
	}
	if resp.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("HEAD 应声明 Accept-Ranges: bytes，实际 %q", resp.Header().Get("Accept-Ranges"))
	}
	if resp.Body.Len() != 0 {
		t.Fatalf("HEAD 不应回字节流，实际 %q", resp.Body.String())
	}
}

// TestObjectHeadRejectsNonOperatorCredentials HEAD 同样只认操作员面凭据。
func TestObjectHeadRejectsNonOperatorCredentials(t *testing.T) {
	h, _ := newTestHandler(t)
	curlCred, _, _, _ := h.Transfers.GrantCurl("bob", 0)
	if resp := headObject(t, h, curlCred); resp.Code != http.StatusUnauthorized {
		t.Fatalf("curl 凭据不应被操作员面接受，实际 %d", resp.Code)
	}
}
