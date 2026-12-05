package beaconapi

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/internal/fileworker/storage"
	"xuantong/internal/fileworker/storage/local"
	"xuantong/internal/fileworker/transfer"
)

func newStageServer(t *testing.T) (*httptest.Server, storage.Driver) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	drv, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建本地驱动失败: %v", err)
	}
	h := NewHandler(drv, transfer.NewManager(time.Minute))

	app := gin.New()
	app.GET("/stage", h.StagePull)
	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)
	return srv, drv
}

func stageGet(t *testing.T, srv *httptest.Server, offset int64, checksum string) (*http.Response, []byte) {
	t.Helper()
	url := fmt.Sprintf("%s/stage?offset=%d&checksum=%s", srv.URL, offset, checksum)
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("读取响应失败: %v", err)
	}
	return resp, body
}

func stagePayload(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*31 + 7)
	}
	return b
}

func seedStage(t *testing.T, drv storage.Driver, payload []byte) {
	t.Helper()
	seed(t, drv, storage.BucketShellcode, ResidentPayloadKey, []byte(hex.EncodeToString(payload)))
}

func TestStageCRC32Vector(t *testing.T) {
	if got := crc32.ChecksumIEEE([]byte("123456789")); got != 0xCBF43926 {
		t.Fatalf("CRC32 测试向量不符: %08x", got)
	}
}

func TestStagePullChunks(t *testing.T) {
	srv, drv := newStageServer(t)
	payload := stagePayload(stageChunkSize + 1000)
	seedStage(t, drv, payload)

	resp, first := stageGet(t, srv, 0, "00000000")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("状态码 = %d", resp.StatusCode)
	}
	if len(resp.TransferEncoding) != 0 {
		t.Fatalf("不应使用 chunked: %v", resp.TransferEncoding)
	}
	if resp.ContentLength != int64(len(first)) {
		t.Fatalf("Content-Length = %d，body = %d", resp.ContentLength, len(first))
	}
	if !bytes.Equal(first, payload[:stageChunkSize]) {
		t.Fatal("首片内容不一致")
	}
	if got := resp.Header.Get("X-Stage-Total"); got != fmt.Sprint(len(payload)) {
		t.Fatalf("X-Stage-Total = %q", got)
	}
	if got := resp.Header.Get("X-Stage-CRC32"); got != fmt.Sprintf("%08x", crc32.ChecksumIEEE(payload)) {
		t.Fatalf("X-Stage-CRC32 = %q", got)
	}

	prefixCRC := crc32.ChecksumIEEE(payload[:stageChunkSize])
	resp2, second := stageGet(t, srv, stageChunkSize, fmt.Sprintf("%08x", prefixCRC))
	if len(resp2.TransferEncoding) != 0 {
		t.Fatalf("续传不应使用 chunked: %v", resp2.TransferEncoding)
	}
	if !bytes.Equal(second, payload[stageChunkSize:]) {
		t.Fatal("续片内容不一致")
	}
	if got := resp2.Header.Get("X-Stage-Offset"); got != fmt.Sprint(stageChunkSize) {
		t.Fatalf("X-Stage-Offset = %q", got)
	}

	got := append(append([]byte{}, first...), second...)
	if !bytes.Equal(got, payload) {
		t.Fatal("拼接结果与载荷不一致")
	}
}

func TestStagePullWrongChecksumDecoy(t *testing.T) {
	srv, drv := newStageServer(t)
	payload := stagePayload(stageChunkSize + 1000)
	seedStage(t, drv, payload)

	resp, body := stageGet(t, srv, 0, "00000001")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("诱饵状态码 = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("X-Stage-Total"); got != fmt.Sprint(len(payload)) {
		t.Fatalf("诱饵应沿用真实总长: %q", got)
	}
	if len(body) != stageChunkSize {
		t.Fatalf("诱饵长度 = %d", len(body))
	}
	if bytes.Equal(body, payload[:stageChunkSize]) {
		t.Fatal("错误校验和不应返回真实分片")
	}
	// 同一偏移的诱饵可复现，便于排查
	_, again := stageGet(t, srv, 0, "00000001")
	if !bytes.Equal(body, again) {
		t.Fatal("同偏移诱饵应可复现")
	}
}

func TestStagePullMissingPayload(t *testing.T) {
	srv, _ := newStageServer(t)
	resp, body := stageGet(t, srv, 0, "00000000")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("状态码 = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("X-Stage-Total"); got != fmt.Sprint(stageDecoyTotal) {
		t.Fatalf("缺载荷应伪造稳定总长: %q", got)
	}
	if len(body) != stageChunkSize {
		t.Fatalf("诱饵长度 = %d", len(body))
	}
}

func TestStagePullNonAlignedOffset(t *testing.T) {
	srv, drv := newStageServer(t)
	seedStage(t, drv, stagePayload(stageChunkSize+1000))

	resp, body := stageGet(t, srv, 123, "00000000")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("状态码 = %d", resp.StatusCode)
	}
	if len(body) != stageChunkSize {
		t.Fatalf("诱饵长度 = %d", len(body))
	}
}

func TestStagePullBeyondTotal(t *testing.T) {
	srv, drv := newStageServer(t)
	payload := stagePayload(stageChunkSize + 1000)
	seedStage(t, drv, payload)

	resp, body := stageGet(t, srv, 2*stageChunkSize, "deadbeef")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("状态码 = %d", resp.StatusCode)
	}
	if len(body) != 0 {
		t.Fatalf("越界应返回空 body，实际 %d", len(body))
	}
	if got := resp.Header.Get("X-Stage-Total"); got != fmt.Sprint(len(payload)) {
		t.Fatalf("X-Stage-Total = %q", got)
	}
}

func TestStageIndexInvalidatedOnOverwrite(t *testing.T) {
	srv, drv := newStageServer(t)
	oldPayload := stagePayload(stageChunkSize + 1000)
	seedStage(t, drv, oldPayload)
	if _, first := stageGet(t, srv, 0, "00000000"); !bytes.Equal(first, oldPayload[:stageChunkSize]) {
		t.Fatal("覆盖前首片不一致")
	}

	newPayload := bytes.Repeat([]byte{0xBB}, stageChunkSize+3000)
	seedStage(t, drv, newPayload)
	resp, body := stageGet(t, srv, 0, "00000000")
	if !bytes.Equal(body, newPayload[:stageChunkSize]) {
		t.Fatal("覆盖后应重建索引并返回新载荷")
	}
	if got := resp.Header.Get("X-Stage-Total"); got != fmt.Sprint(len(newPayload)) {
		t.Fatalf("覆盖后 X-Stage-Total = %q", got)
	}
}
