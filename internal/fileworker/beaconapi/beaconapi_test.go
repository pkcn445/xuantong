package beaconapi

import (
	"bytes"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"xuantong/internal/fileworker/storage"
	"xuantong/internal/fileworker/storage/local"
	"xuantong/internal/fileworker/transfer"
	"xuantong/pkg/beacondp"
	pb "xuantong/sdk/proto"
)

const (
	routePull = "/c2/pull"
	routePush = "/c2/push"
	routeHPul = "/c2/hpull"
	routeHPsh = "/c2/hpush"
)

// newTestServer 起一个只挂数据面路由的测试服务。
func newTestServer(t *testing.T) (*httptest.Server, *Handler, storage.Driver) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	drv, err := local.NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("创建本地驱动失败: %v", err)
	}
	h := NewHandler(drv, transfer.NewManager(time.Minute))

	app := gin.New()
	// 数据面挂在 /api/v1 下（与真实文件节点一致：<地址>/api/v1<路由>）。
	v1 := app.Group("/api/v1")
	v1.GET(routePull, h.WSPull)
	v1.GET(routePush, h.WSPush)
	v1.POST(routeHPul, h.HttpPull)
	v1.POST(routeHPsh, h.HttpPush)

	srv := httptest.NewServer(app)
	t.Cleanup(srv.Close)
	return srv, h, drv
}

// wsDial 建立测试用 WebSocket 连接。
func wsDial(t *testing.T, srv *httptest.Server, route string) *websocket.Conn {
	t.Helper()
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1" + route
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("建立 WebSocket 失败: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

// wsHandshake 完成 WebSocket 侧的凭据握手，返回会话标识与会话密钥。
//
// 首帧以凭据加密；应答同样以凭据加密（服务端刚消费的那把）。
func wsHandshake(t *testing.T, conn *websocket.Conn, credential, op string) (string, []byte) {
	t.Helper()
	key, ok := beacondp.FSKey(credential)
	if !ok {
		t.Fatalf("凭据格式非法: %q", credential)
	}
	hello, err := beacondp.NewHelloFrame(credential, op)
	if err != nil {
		t.Fatalf("构造握手帧失败: %v", err)
	}
	pkt, err := sealFS(hello, nil, key, beacondp.FSAAD(beacondp.FSRequest, ""))
	if err != nil {
		t.Fatalf("加密握手帧失败: %v", err)
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, pkt); err != nil {
		t.Fatalf("发送握手帧失败: %v", err)
	}
	_, msg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("读取握手应答失败: %v", err)
	}
	ack, _, err := openFS(msg, key, beacondp.FSAAD(beacondp.FSResponse, ""))
	if err != nil {
		t.Fatalf("解密握手应答失败: %v", err)
	}
	if ack.Error != "" {
		t.Fatalf("握手被拒: %s", ack.Error)
	}
	if ack.Key == "" || ack.Session == "" {
		t.Fatalf("握手应答缺少会话信息: %+v", ack)
	}
	return ack.Session, decodeSessionKey(t, ack.Key)
}

// decodeSessionKey 解码握手应答里的会话密钥（hex → 16 字节原始密钥）。
func decodeSessionKey(t *testing.T, hexKey string) []byte {
	t.Helper()
	raw, err := hex.DecodeString(hexKey)
	if err != nil || len(raw) != 16 {
		t.Fatalf("会话密钥非法: %q", hexKey)
	}
	return raw
}

// wsSend 以会话密钥发送一帧。
func wsSend(t *testing.T, conn *websocket.Conn, f *beacondp.FSFrame, data []byte, key []byte, sessionID string) {
	t.Helper()
	pkt, err := sealFS(f, data, key, beacondp.FSAAD(beacondp.FSRequest, sessionID))
	if err != nil {
		t.Fatalf("封装帧失败: %v", err)
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, pkt); err != nil {
		t.Fatalf("发送帧失败: %v", err)
	}
}

// wsRecv 读取一帧并解密。
func wsRecv(t *testing.T, conn *websocket.Conn, key []byte, sessionID string) (*beacondp.FSFrame, []byte) {
	t.Helper()
	_, msg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("读取帧失败: %v", err)
	}
	f, data, err := openFS(msg, key, beacondp.FSAAD(beacondp.FSResponse, sessionID))
	if err != nil {
		t.Fatalf("解密帧失败: %v", err)
	}
	return f, data
}

// httpHello 完成 HTTP 侧的凭据握手，返回应答帧、会话标识与会话密钥。
func httpHello(t *testing.T, url, credential, op string) (*beacondp.FSFrame, string, []byte) {
	t.Helper()
	key, ok := beacondp.FSKey(credential)
	if !ok {
		t.Fatalf("凭据格式非法: %q", credential)
	}
	hello, err := beacondp.NewHelloFrame(credential, op)
	if err != nil {
		t.Fatalf("构造握手帧失败: %v", err)
	}
	pkt, err := sealFS(hello, nil, key, beacondp.FSAAD(beacondp.FSRequest, ""))
	if err != nil {
		t.Fatalf("加密握手帧失败: %v", err)
	}
	raw, status := httpPost(t, url, pkt, "")
	if status != http.StatusOK {
		t.Fatalf("握手被拒（HTTP %d）: %s", status, raw)
	}
	ack, _, err := openFS(raw, key, beacondp.FSAAD(beacondp.FSResponse, ""))
	if err != nil {
		t.Fatalf("解密握手应答失败: %v", err)
	}
	if ack.Error != "" {
		t.Fatalf("握手被拒: %s", ack.Error)
	}
	return ack, ack.Session, decodeSessionKey(t, ack.Key)
}

// httpExchange 发一帧并读回应答帧。
func httpExchange(t *testing.T, url string, f *beacondp.FSFrame, data []byte, key []byte, sessionID string) (*beacondp.FSFrame, []byte, int) {
	t.Helper()
	pkt, err := sealFS(f, data, key, beacondp.FSAAD(beacondp.FSRequest, sessionID))
	if err != nil {
		t.Fatalf("封装帧失败: %v", err)
	}
	raw, status := httpPost(t, url, pkt, sessionID)
	if status != http.StatusOK {
		return nil, nil, status
	}
	reply, payload, err := openFS(raw, key, beacondp.FSAAD(beacondp.FSResponse, sessionID))
	if err != nil {
		t.Fatalf("解密应答失败: %v", err)
	}
	return reply, payload, status
}

// httpPost 发一个原始包并读回原始应答。
func httpPost(t *testing.T, url string, pkt []byte, sessionID string) ([]byte, int) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(pkt))
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	if sessionID != "" {
		req.Header.Set(beacondp.SessionHeader, sessionID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("读取应答失败: %v", err)
	}
	return raw, resp.StatusCode
}

// waitObjectDeleted 等待服务端完成中转对象清理。WebSocket 的最后一帧
// 会先于服务端 defer 清理到达客户端，直接 Stat 存在竞态。
func waitObjectDeleted(t *testing.T, drv storage.Driver, bucket, key string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := drv.Stat(bucket, key); err != nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("中转文件应在拉取后被删除")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// seed 写入一个测试对象。
func seed(t *testing.T, drv storage.Driver, bucket, key string, data []byte) {
	t.Helper()
	w, err := drv.NewWriter(bucket, key)
	if err != nil {
		t.Fatalf("创建对象失败: %v", err)
	}
	if _, err := w.WriteAt(data, 0); err != nil {
		t.Fatalf("写入对象失败: %v", err)
	}
	w.Close()
	if err := drv.Truncate(bucket, key, int64(len(data))); err != nil {
		t.Fatalf("截断对象失败: %v", err)
	}
}

// TestWSPull 验证：铸凭据 -> 握手 -> 分片拉取 -> 内容一致 -> 中转文件被删除 -> 凭据一次性。
func TestWSPull(t *testing.T) {
	srv, h, drv := newTestServer(t)
	content := bytes.Repeat([]byte("A"), beacondp.FSWSChunkSize+1234) // 跨两个分片
	seed(t, drv, storage.BucketTemp, "abc123", content)

	cred, _ := h.Transfers.Grant(pb.TransferDirection_TRANSFER_PULL, storage.BucketTemp, "abc123", "")
	conn := wsDial(t, srv, routePull)
	sessionID, key := wsHandshake(t, conn, cred, beacondp.FSOpPull)

	var got bytes.Buffer
	var offset int64
	for {
		wsSend(t, conn, &beacondp.FSFrame{Type: beacondp.FSFrameGet, Offset: offset}, nil, key, sessionID)
		f, data := wsRecv(t, conn, key, sessionID)
		switch f.Type {
		case beacondp.FSFrameChunk:
			if f.Offset != offset {
				t.Fatalf("分片偏移 = %d，期望 %d", f.Offset, offset)
			}
			got.Write(data)
			offset += int64(len(data))
			if offset >= f.Total {
				// 取满即结束（服务端已把中转对象删掉）。
				if got.Len() != len(content) {
					t.Fatalf("取回长度 = %d，期望 %d", got.Len(), len(content))
				}
				if !bytes.Equal(got.Bytes(), content) {
					t.Fatal("取回内容与原文件不一致")
				}
				waitObjectDeleted(t, drv, storage.BucketTemp, "abc123")
				return
			}
		case beacondp.FSFrameEnd:
			if got.Len() != len(content) {
				t.Fatalf("取回长度 = %d，期望 %d", got.Len(), len(content))
			}
			if !bytes.Equal(got.Bytes(), content) {
				t.Fatal("取回内容与原文件不一致")
			}
			waitObjectDeleted(t, drv, storage.BucketTemp, "abc123")
			return
		default:
			t.Fatalf("意外帧类型: %s", f.Type)
		}
	}
}

// TestWSPullRejectsBadCredential 验证：无效凭据的握手被拒。
func TestWSPullRejectsBadCredential(t *testing.T) {
	srv, _, _ := newTestServer(t)
	conn := wsDial(t, srv, routePull)

	bad := "30313233343536373839616263646566"
	key, _ := beacondp.FSKey(bad)
	hello, _ := beacondp.NewHelloFrame(bad, beacondp.FSOpPull)
	pkt, err := sealFS(hello, nil, key, beacondp.FSAAD(beacondp.FSRequest, ""))
	if err != nil {
		t.Fatalf("加密握手帧失败: %v", err)
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, pkt); err != nil {
		t.Fatalf("发送握手帧失败: %v", err)
	}
	_, msg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("读取应答失败: %v", err)
	}
	// 失败回包是明文（服务端无法确定凭据就没有可用的加密密钥）。
	if !bytes.Contains(msg, []byte("凭据")) {
		t.Fatalf("失败回包应给出可读原因，实际: %s", msg)
	}
}

// TestWSPullRejectsClosedBucket 验证：不开放给被控端拉取的分区被拒。
func TestWSPullRejectsClosedBucket(t *testing.T) {
	srv, h, drv := newTestServer(t)
	seed(t, drv, storage.BucketTrojan, "trojan1", []byte("x"))

	cred, _ := h.Transfers.Grant(pb.TransferDirection_TRANSFER_PULL, storage.BucketTrojan, "trojan1", "")
	conn := wsDial(t, srv, routePull)
	key, _ := beacondp.FSKey(cred)
	hello, _ := beacondp.NewHelloFrame(cred, beacondp.FSOpPull)
	pkt, _ := sealFS(hello, nil, key, beacondp.FSAAD(beacondp.FSRequest, ""))
	conn.WriteMessage(websocket.BinaryMessage, pkt)

	_, msg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("读取应答失败: %v", err)
	}
	if !bytes.Contains(msg, []byte("不开放")) {
		t.Fatalf("分区白名单应给出可读原因，实际: %s", msg)
	}
}

// TestWSPullKeepsFileBucketSource 验证：存储文件分区取件不删源。
func TestWSPullKeepsFileBucketSource(t *testing.T) {
	srv, h, drv := newTestServer(t)
	content := []byte("persistent")
	seed(t, drv, storage.BucketFile, "keep1", content)

	cred, _ := h.Transfers.Grant(pb.TransferDirection_TRANSFER_PULL, storage.BucketFile, "keep1", "")
	conn := wsDial(t, srv, routePull)
	sessionID, key := wsHandshake(t, conn, cred, beacondp.FSOpPull)

	wsSend(t, conn, &beacondp.FSFrame{Type: beacondp.FSFrameGet, Offset: 0}, nil, key, sessionID)
	f, data := wsRecv(t, conn, key, sessionID)
	if f.Type != beacondp.FSFrameChunk || !bytes.Equal(data, content) {
		t.Fatalf("取回内容不对: %s / %q", f.Type, data)
	}
	if _, err := drv.Stat(storage.BucketFile, "keep1"); err != nil {
		t.Fatal("存储文件分区取件后源对象必须保留")
	}
}

// TestWSPush 验证：铸凭据 -> 握手 -> 分片推送 -> 落盘 -> 元数据登记。
func TestWSPush(t *testing.T) {
	srv, h, drv := newTestServer(t)
	content := bytes.Repeat([]byte("B"), beacondp.FSWSChunkSize+77)

	var uploaded []UploadInfo
	h.Uploaded = func(u UploadInfo) { uploaded = append(uploaded, u) }

	cred, _ := h.Transfers.Grant(pb.TransferDirection_TRANSFER_PUSH, storage.BucketSync, "", "")
	conn := wsDial(t, srv, routePush)
	sessionID, key := wsHandshake(t, conn, cred, beacondp.FSOpPush)

	wsSend(t, conn, &beacondp.FSFrame{
		Type:  beacondp.FSFrameOpen,
		Name:  "回传.txt",
		Total: int64(len(content)),
	}, nil, key, sessionID)
	f, _ := wsRecv(t, conn, key, sessionID)
	if f.Type != beacondp.FSFrameOpenOK || f.ObjectKey == "" {
		t.Fatalf("打开传输失败: %+v", f)
	}
	objectKey := f.ObjectKey

	var offset int64
	for offset < int64(len(content)) {
		end := offset + int64(beacondp.FSWSChunkSize)
		if end > int64(len(content)) {
			end = int64(len(content))
		}
		chunk := content[offset:end]
		wsSend(t, conn, &beacondp.FSFrame{
			Type:   beacondp.FSFrameChunk,
			Seq:    offset / int64(beacondp.FSWSChunkSize),
			Offset: offset,
			Length: int64(len(chunk)),
			Total:  int64(len(content)),
		}, chunk, key, sessionID)
		f, _ = wsRecv(t, conn, key, sessionID)
		if f.Type != beacondp.FSFrameChunkOK {
			t.Fatalf("分片确认异常: %+v", f)
		}
		offset = end
	}
	wsSend(t, conn, &beacondp.FSFrame{Type: beacondp.FSFrameEnd, Total: int64(len(content))}, nil, key, sessionID)
	f, _ = wsRecv(t, conn, key, sessionID)
	if f.Type != beacondp.FSFrameEndOK {
		t.Fatalf("结束回执异常: %+v", f)
	}

	st, err := drv.Stat(storage.BucketSync, objectKey)
	if err != nil {
		t.Fatalf("对象未落盘: %v", err)
	}
	if st.Size != int64(len(content)) {
		t.Fatalf("落盘长度 = %d，期望 %d", st.Size, len(content))
	}
	got, err := drv.NewReader(storage.BucketSync, objectKey)
	if err != nil {
		t.Fatalf("读取对象失败: %v", err)
	}
	defer got.Close()
	buf := make([]byte, len(content))
	if _, err := got.ReadAt(buf, 0); err != nil {
		t.Fatalf("读取对象内容失败: %v", err)
	}
	if !bytes.Equal(buf, content) {
		t.Fatal("落盘内容与推送内容不一致")
	}
	if len(uploaded) != 1 || uploaded[0].Filename != "回传.txt" {
		t.Fatalf("元数据登记不对: %+v", uploaded)
	}
}

// TestHTTPPull 验证：HTTP 通道的握手与取件。
func TestHTTPPull(t *testing.T) {
	srv, h, drv := newTestServer(t)
	content := bytes.Repeat([]byte("C"), beacondp.FSHTTPChunkSize+999)
	seed(t, drv, storage.BucketTemp, "http1", content)

	cred, _ := h.Transfers.Grant(pb.TransferDirection_TRANSFER_PULL, storage.BucketTemp, "http1", "")
	url := srv.URL + "/api/v1" + routeHPul
	_, sessionID, key := httpHello(t, url, cred, beacondp.FSOpPull)

	var got bytes.Buffer
	var offset int64
	for {
		reply, data, status := httpExchange(t, url, &beacondp.FSFrame{Type: beacondp.FSFrameGet, Offset: offset}, nil, key, sessionID)
		if status != http.StatusOK {
			t.Fatalf("取件被拒（HTTP %d）", status)
		}
		switch reply.Type {
		case beacondp.FSFrameChunk:
			got.Write(data)
			offset += int64(len(data))
			if offset >= reply.Total {
				if !bytes.Equal(got.Bytes(), content) {
					t.Fatal("取回内容与原文件不一致")
				}
				waitObjectDeleted(t, drv, storage.BucketTemp, "http1")
				return
			}
		case beacondp.FSFrameEnd:
			if !bytes.Equal(got.Bytes(), content) {
				t.Fatal("取回内容与原文件不一致")
			}
			waitObjectDeleted(t, drv, storage.BucketTemp, "http1")
			return
		default:
			t.Fatalf("意外帧类型: %s", reply.Type)
		}
	}
}

// TestHTTPPullRejectsReusedCredential 验证：凭据一次性——用过的凭据再握手被拒。
func TestHTTPPullRejectsReusedCredential(t *testing.T) {
	srv, h, drv := newTestServer(t)
	seed(t, drv, storage.BucketTemp, "http2", []byte("x"))

	cred, _ := h.Transfers.Grant(pb.TransferDirection_TRANSFER_PULL, storage.BucketTemp, "http2", "")
	url := srv.URL + "/api/v1" + routeHPul
	httpHello(t, url, cred, beacondp.FSOpPull)

	key, _ := beacondp.FSKey(cred)
	hello, _ := beacondp.NewHelloFrame(cred, beacondp.FSOpPull)
	pkt, _ := sealFS(hello, nil, key, beacondp.FSAAD(beacondp.FSRequest, ""))
	raw, status := httpPost(t, url, pkt, "")
	if status == http.StatusOK {
		t.Fatalf("用过的凭据必须被拒，实际应答: %s", raw)
	}
}

// TestHTTPPush 验证：HTTP 通道的推送。
func TestHTTPPush(t *testing.T) {
	srv, h, drv := newTestServer(t)
	content := bytes.Repeat([]byte("D"), beacondp.FSHTTPChunkSize+321)

	var uploaded []UploadInfo
	h.Uploaded = func(u UploadInfo) { uploaded = append(uploaded, u) }

	cred, _ := h.Transfers.Grant(pb.TransferDirection_TRANSFER_PUSH, storage.BucketSync, "", "")
	url := srv.URL + "/api/v1" + routeHPsh
	_, sessionID, key := httpHello(t, url, cred, beacondp.FSOpPush)

	reply, _, status := httpExchange(t, url, &beacondp.FSFrame{
		Type:  beacondp.FSFrameOpen,
		Name:  "http.txt",
		Total: int64(len(content)),
	}, nil, key, sessionID)
	if status != http.StatusOK || reply.Type != beacondp.FSFrameOpenOK {
		t.Fatalf("打开传输失败: %+v（HTTP %d）", reply, status)
	}
	objectKey := reply.ObjectKey

	var offset int64
	for offset < int64(len(content)) {
		end := offset + int64(beacondp.FSHTTPChunkSize)
		if end > int64(len(content)) {
			end = int64(len(content))
		}
		chunk := content[offset:end]
		reply, _, status = httpExchange(t, url, &beacondp.FSFrame{
			Type:   beacondp.FSFrameChunk,
			Seq:    offset / int64(beacondp.FSHTTPChunkSize),
			Offset: offset,
			Length: int64(len(chunk)),
			Total:  int64(len(content)),
		}, chunk, key, sessionID)
		if status != http.StatusOK || reply.Type != beacondp.FSFrameChunkOK {
			t.Fatalf("分片确认异常: %+v（HTTP %d）", reply, status)
		}
		offset = end
	}
	reply, _, status = httpExchange(t, url, &beacondp.FSFrame{Type: beacondp.FSFrameEnd}, nil, key, sessionID)
	if status != http.StatusOK || reply.Type != beacondp.FSFrameEndOK {
		t.Fatalf("结束回执异常: %+v（HTTP %d）", reply, status)
	}

	st, err := drv.Stat(storage.BucketSync, objectKey)
	if err != nil {
		t.Fatalf("对象未落盘: %v", err)
	}
	if st.Size != int64(len(content)) {
		t.Fatalf("落盘长度 = %d，期望 %d", st.Size, len(content))
	}
	if len(uploaded) != 1 || uploaded[0].Filename != "http.txt" {
		t.Fatalf("元数据登记不对: %+v", uploaded)
	}
}

// TestHTTPPushRejectsUnknownSession 验证：未知会话标识被拒。
func TestHTTPPushRejectsUnknownSession(t *testing.T) {
	srv, _, _ := newTestServer(t)
	key := []byte("0123456789abcdef")
	pkt, _ := sealFS(&beacondp.FSFrame{Type: beacondp.FSFrameGet}, nil, key, beacondp.FSAAD(beacondp.FSRequest, "nosuch"))
	raw, status := httpPost(t, srv.URL+"/api/v1"+routeHPul, pkt, "nosuch")
	if status == http.StatusOK {
		t.Fatalf("未知会话必须被拒，实际应答: %s", raw)
	}
}

// TestPushIdempotentResend 验证：同一偏移的分片重传覆盖同一段字节，
// 已收字节数不重复累加。
func TestPushIdempotentResend(t *testing.T) {
	srv, h, drv := newTestServer(t)
	content := []byte("0123456789")

	cred, _ := h.Transfers.Grant(pb.TransferDirection_TRANSFER_PUSH, storage.BucketSync, "", "")
	url := srv.URL + "/api/v1" + routeHPsh
	_, sessionID, key := httpHello(t, url, cred, beacondp.FSOpPush)

	reply, _, _ := httpExchange(t, url, &beacondp.FSFrame{Type: beacondp.FSFrameOpen, Total: int64(len(content))}, nil, key, sessionID)
	objectKey := reply.ObjectKey

	// 同一分片发两次。
	for i := 0; i < 2; i++ {
		reply, _, _ = httpExchange(t, url, &beacondp.FSFrame{
			Type:   beacondp.FSFrameChunk,
			Offset: 0,
			Length: int64(len(content)),
		}, content, key, sessionID)
		if reply.Type != beacondp.FSFrameChunkOK {
			t.Fatalf("分片确认异常: %+v", reply)
		}
		if reply.Received != int64(len(content)) {
			t.Fatalf("已收字节数 = %d，期望 %d（重传不得重复累加）", reply.Received, len(content))
		}
	}
	httpExchange(t, url, &beacondp.FSFrame{Type: beacondp.FSFrameEnd}, nil, key, sessionID)

	st, err := drv.Stat(storage.BucketSync, objectKey)
	if err != nil {
		t.Fatalf("对象未落盘: %v", err)
	}
	if st.Size != int64(len(content)) {
		t.Fatalf("落盘长度 = %d，期望 %d", st.Size, len(content))
	}
}

// TestHTTPRejectsOversizedPacket 验证：超过线上包上限的请求被拒。
func TestHTTPRejectsOversizedPacket(t *testing.T) {
	srv, _, _ := newTestServer(t)
	big := make([]byte, beacondp.FSHTTPFrameLimit+1)
	_, status := httpPost(t, srv.URL+"/api/v1"+routeHPul, big, "")
	if status != http.StatusRequestEntityTooLarge {
		t.Fatalf("超限请求应回 413，实际 HTTP %d", status)
	}
}

// TestWSRejectsOversizedMessage 验证：超过线上包上限的 WebSocket 消息被断连。
func TestWSRejectsOversizedMessage(t *testing.T) {
	srv, h, _ := newTestServer(t)
	cred, _ := h.Transfers.Grant(pb.TransferDirection_TRANSFER_PUSH, storage.BucketSync, "", "")
	conn := wsDial(t, srv, routePush)
	sessionID, key := wsHandshake(t, conn, cred, beacondp.FSOpPush)

	big := make([]byte, beacondp.FSWSFrameLimit+1024)
	pkt, err := sealFS(&beacondp.FSFrame{Type: beacondp.FSFrameChunk, Length: int64(len(big))}, big, key, beacondp.FSAAD(beacondp.FSRequest, sessionID))
	if err != nil {
		t.Fatalf("封装失败: %v", err)
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, pkt); err != nil {
		// 写入时就可能被对端断开（读限流触发），同样算拒绝。
		return
	}
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("超限消息必须被拒绝")
	}
}

// TestCredBucketNotInDataPlaneWhitelist 断言凭据分区不在被控端数据面的
// 拉取/推送白名单里：被控端拿不到任何能命中 cred 分区的凭证形态。
func TestCredBucketNotInDataPlaneWhitelist(t *testing.T) {
	if pullBucketAllowed("cred") {
		t.Fatal("凭据分区不应出现在被控端拉取白名单")
	}
	if pushBucketAllowed("cred") {
		t.Fatal("凭据分区不应出现在被控端推送白名单")
	}
}
