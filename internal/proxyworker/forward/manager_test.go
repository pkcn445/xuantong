package forward

import (
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"xuantong/internal/testutil"
	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
)

const testLocalKey = "0123456789abcdef"

func setupDB(t *testing.T) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "proxy_worker.db")
	testutil.OpenDB(t, dbPath)
	if err := model.AutoMigrate(model.DB, model.ProxyModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := model.DB.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
}

// newTestManager 启动一个真实的 httptest 数据面，并返回管理器与控制 WS 基础地址。
func newTestManager(t *testing.T) (*Manager, string) {
	t.Helper()
	setupDB(t)
	gin.SetMode(gin.TestMode)

	var mgr *Manager
	router := gin.New()
	router.GET("/proxy/test", func(c *gin.Context) { mgr.HandleWS(c) })
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("解析 httptest 地址失败：%v", err)
	}
	mgr = NewManager(Config{
		LocalKey:   testLocalKey,
		Bind:       "127.0.0.1",
		PublicAddr: u.Host,
		RoutePath:  "/proxy/test",
		PublicHost: "127.0.0.1",
		PortMin:    1,
		PortMax:    65535,
	})
	wsBase := "ws://" + u.Host + "/proxy/test"
	return mgr, wsBase
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("取空闲端口失败：%v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func startEcho(t *testing.T) (string, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("启动 echo 失败：%v", err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(conn)
		}
	}()
	return ln.Addr().String(), func() { _ = ln.Close() }
}

// fakeBackdoor 模拟后门：连控制 WS、收 open、拨目标与数据 WS、AES 双向转发。
type fakeBackdoor struct {
	t         *testing.T
	wsBase    string
	accessKey string
	target    string
	control   *websocket.Conn
	// dynamic 为 true 时按 SOCKS5 语义解析 open 的目标段（第 4 段），
	// 而不是把第 4 段当密文格式版本。
	dynamic bool

	writeMu sync.Mutex
	mu      sync.Mutex
	conns   []net.Conn
	closed  bool
	tokens  chan string
}

func dialFakeBackdoor(t *testing.T, wsBase, accessKey, target string) *fakeBackdoor {
	t.Helper()
	return dialFakeBackdoorWith(t, wsBase, accessKey, target, false)
}

// dialFakeBackdoorDynamic 起一个按 SOCKS5 动态目标解析 open 帧的假后门。
func dialFakeBackdoorDynamic(t *testing.T, wsBase, accessKey string) *fakeBackdoor {
	t.Helper()
	return dialFakeBackdoorWith(t, wsBase, accessKey, "", true)
}

func dialFakeBackdoorWith(t *testing.T, wsBase, accessKey, target string, dynamic bool) *fakeBackdoor {
	t.Helper()
	u := wsBase + "?type=t&key=" + url.QueryEscape(accessKey)
	ws, _, err := websocket.DefaultDialer.Dial(u, nil)
	if err != nil {
		t.Fatalf("假后门连接控制 WS 失败：%v", err)
	}
	fb := &fakeBackdoor{t: t, wsBase: wsBase, accessKey: accessKey, target: target, control: ws, dynamic: dynamic, tokens: make(chan string, 16)}
	// hello 用旧格式：旧节点要求精确匹配 "hello|proxyv1"。
	if err := fb.writeControl("hello|proxyv1"); err != nil {
		t.Fatalf("发送 hello 失败：%v", err)
	}
	// 等 ready，确保 worker 已安装控制连接后再让外部客户端接入。
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, msg, err := ws.ReadMessage()
	if err != nil || !strings.HasPrefix(string(msg), "ready|") {
		t.Fatalf("未收到 ready：msg=%q err=%v", string(msg), err)
	}
	_ = ws.SetReadDeadline(time.Time{})
	go fb.loop()
	return fb
}

func (fb *fakeBackdoor) writeControl(msg string) error {
	fb.writeMu.Lock()
	defer fb.writeMu.Unlock()
	_ = fb.control.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return fb.control.WriteMessage(websocket.TextMessage, []byte(msg))
}

func (fb *fakeBackdoor) loop() {
	for {
		_, msg, err := fb.control.ReadMessage()
		if err != nil {
			return
		}
		text := string(msg)
		if strings.HasPrefix(text, "open|") {
			// 控制帧：open|<stream_token>|<stream_key>[|<密文格式版本>]（固定模式），
			// 或 open|<token>|<stream_key>|<target>[|<密文格式版本>]（SOCKS5 模式）。
			parts := strings.Split(strings.TrimPrefix(text, "open|"), "|")
			if len(parts) < 2 {
				continue
			}
			target := fb.target
			cipherVer := 0
			if fb.dynamic {
				if len(parts) < 3 {
					continue
				}
				target = parts[2]
				if len(parts) >= 4 {
					cipherVer, _ = strconv.Atoi(parts[3])
				}
			} else if len(parts) >= 3 {
				cipherVer, _ = strconv.Atoi(parts[2])
			}
			go fb.serveStream(parts[0], parts[1], cipherVer, target)
		}
	}
}

func (fb *fakeBackdoor) serveStream(token, streamKey string, cipherVer int, target string) {
	select {
	case fb.tokens <- token:
	default:
	}
	tconn, err := net.DialTimeout("tcp", target, 5*time.Second)
	if err != nil {
		_ = fb.writeControl("error|" + token + "|target unreachable")
		return
	}
	u := fb.wsBase + "?type=d&key=" + url.QueryEscape(fb.accessKey) + "&stream=" + url.QueryEscape(token)
	dws, _, err := websocket.DefaultDialer.Dial(u, nil)
	if err != nil {
		_ = tconn.Close()
		return
	}
	// 帧密钥是代理节点经控制帧下发的 per-stream 密钥。
	raw, decErr := hex.DecodeString(streamKey)
	if decErr != nil || len(raw) != 16 {
		_ = tconn.Close()
		_ = dws.Close()
		return
	}
	key := string(raw)

	fb.mu.Lock()
	if fb.closed {
		fb.mu.Unlock()
		_ = tconn.Close()
		_ = dws.Close()
		return
	}
	fb.conns = append(fb.conns, tconn)
	fb.mu.Unlock()

	var once sync.Once
	closeAll := func() {
		once.Do(func() {
			_ = dws.Close()
			_ = tconn.Close()
		})
	}

	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := tconn.Read(buf)
			if n > 0 {
				// 后端发出的数据：AAD 方向为 req。
				frame := encryptFrame([]byte(buf[:n]), key, cipherVer, token, crypto.CipherAADDirectionRequest)
				_ = dws.SetWriteDeadline(time.Now().Add(5 * time.Second))
				if werr := dws.WriteMessage(websocket.TextMessage, []byte(frame)); werr != nil {
					closeAll()
					return
				}
			}
			if err != nil {
				if err == io.EOF {
					// 只发 FIN，等 worker 侧的 FIN/关闭再释放（与真实后门一致）。
					_ = dws.SetWriteDeadline(time.Now().Add(5 * time.Second))
					_ = dws.WriteMessage(websocket.TextMessage, []byte(finFrame))
					return
				}
				closeAll()
				return
			}
		}
	}()

	for {
		_, msg, err := dws.ReadMessage()
		if err != nil {
			closeAll()
			return
		}
		if string(msg) == finFrame {
			if tc, ok := tconn.(*net.TCPConn); ok {
				_ = tc.CloseWrite()
			}
			continue
		}
		// 节点发来的数据：AAD 方向为 rsp。
		plain, ok := decryptFrame(string(msg), key, cipherVer, token, crypto.CipherAADDirectionResponse)
		if !ok || len(plain) == 0 {
			closeAll()
			return
		}
		if _, err := tconn.Write([]byte(plain)); err != nil {
			closeAll()
			return
		}
	}
}

func (fb *fakeBackdoor) Close() {
	fb.mu.Lock()
	fb.closed = true
	conns := fb.conns
	fb.conns = nil
	fb.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
	_ = fb.control.Close()
}

func createForward(t *testing.T, mgr *Manager, target string) (*CreateResult, int) {
	t.Helper()
	port := freePort(t)
	res, err := mgr.Create(CreateRequest{
		ForwardID: "f1", ListenerWorker: "http1", HostID: "h1",
		HostName: "victim", HostIP: "127.0.0.1", HostOS: "linux",
		CreatedBy: "admin", ListenPort: port, Target: target, Remark: "test",
	})
	if err != nil {
		t.Fatalf("创建转发失败：%v", err)
	}
	if len(res.AccessKey) != 16 {
		t.Fatalf("access key 长度 = %d", len(res.AccessKey))
	}
	return res, port
}

// grantForTest 给测试连接换一张票据。
//
// 票据单次使用且绑定源 IP：每次外部连接都要先换票。测试从 127.0.0.1 连，
// 因此按该来源换票即可。
func grantForTest(t *testing.T, mgr *Manager, forwardID string) {
	t.Helper()
	if _, ok := mgr.clientKeys.issueTicket(forwardID, "test-key", "127.0.0.1"); !ok {
		t.Fatal("换票失败")
	}
}

func echoRoundTrip(t *testing.T, mgr *Manager, forwardID string, port int, payload string) {
	t.Helper()
	// 外部客户端须先换票：票据单次使用且绑定源 IP。
	grantForTest(t, mgr, forwardID)
	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("连接转发端口失败：%v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte(payload)); err != nil {
		t.Fatalf("写入转发端口失败：%v", err)
	}
	buf := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatalf("读取回显失败：%v", err)
	}
	if string(buf) != payload {
		t.Fatalf("回显不一致：got %q want %q", string(buf), payload)
	}
}

func TestForwardRoundTripAndConcurrentClients(t *testing.T) {
	mgr, wsBase := newTestManager(t)
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	res, port := createForward(t, mgr, echoAddr)

	fb := dialFakeBackdoor(t, wsBase, res.AccessKey, echoAddr)
	defer fb.Close()

	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			echoRoundTrip(t, mgr, res.Row.Id, port, fmt.Sprintf("client-%d", i))
		}(i)
	}
	wg.Wait()

	views, err := mgr.List(false)
	if err != nil {
		t.Fatalf("列表失败：%v", err)
	}
	if len(views) != 1 || views[0].Status != StatusForwarding || !views[0].ControlConnected {
		t.Fatalf("列表状态异常：%+v", views)
	}
}

func TestForwardReconnectAndClose(t *testing.T) {
	mgr, wsBase := newTestManager(t)
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	res, port := createForward(t, mgr, echoAddr)

	fb := dialFakeBackdoor(t, wsBase, res.AccessKey, echoAddr)
	echoRoundTrip(t, mgr, res.Row.Id, port, "before-reconnect")
	fb.Close()

	// 控制断开后监听器仍在；后门用同一 key 重连后恢复。
	deadline := time.Now().Add(3 * time.Second)
	for {
		views, _ := mgr.List(false)
		if len(views) == 1 && !views[0].ControlConnected {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("控制断开后状态未回落：%+v", views)
		}
		time.Sleep(50 * time.Millisecond)
	}

	fb2 := dialFakeBackdoor(t, wsBase, res.AccessKey, echoAddr)
	echoRoundTrip(t, mgr, res.Row.Id, port, "after-reconnect")
	fb2.Close()

	if err := mgr.Close("f1"); err != nil {
		t.Fatalf("关闭转发失败：%v", err)
	}
	// 端口应释放，可重新绑定。
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("关闭后端口未释放：%v", err)
	}
	_ = ln.Close()

	// 旧 key 再次握手必须 401。
	u := wsBase + "?type=t&key=" + url.QueryEscape(res.AccessKey)
	ws, resp, err := websocket.DefaultDialer.Dial(u, nil)
	if ws != nil {
		_ = ws.Close()
	}
	if err == nil {
		t.Fatal("关闭后的 key 仍可建立控制连接")
	}
	if resp == nil || resp.StatusCode != 401 {
		t.Fatalf("期望 HTTP 401，实际 resp=%v err=%v", resp, err)
	}
}

func TestForwardHalfClose(t *testing.T) {
	mgr, wsBase := newTestManager(t)

	// 目标：读到 EOF 后回写字节数并关闭写方向。
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("启动半关闭目标失败：%v", err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				data, _ := io.ReadAll(c)
				_, _ = fmt.Fprintf(c, "got:%d", len(data))
				if tc, ok := c.(*net.TCPConn); ok {
					_ = tc.CloseWrite()
				}
			}(conn)
		}
	}()

	res, port := createForward(t, mgr, ln.Addr().String())
	fb := dialFakeBackdoor(t, wsBase, res.AccessKey, ln.Addr().String())
	defer fb.Close()

	// 外部客户端须先换票：票据单次使用且绑定源 IP。
	grantForTest(t, mgr, res.Row.Id)
	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("连接转发端口失败：%v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte("abc")); err != nil {
		t.Fatalf("写入失败：%v", err)
	}
	if tc, ok := conn.(*net.TCPConn); ok {
		if err := tc.CloseWrite(); err != nil {
			t.Fatalf("CloseWrite 失败：%v", err)
		}
	}
	got, err := io.ReadAll(conn)
	if err != nil {
		t.Fatalf("读取半关闭响应失败：%v", err)
	}
	if string(got) != "got:3" {
		t.Fatalf("半关闭响应 = %q want got:3", string(got))
	}
}

func TestCreateIdempotentAndPortConflict(t *testing.T) {
	mgr, _ := newTestManager(t)
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	res, port := createForward(t, mgr, echoAddr)

	again, err := mgr.Create(CreateRequest{
		ForwardID: "f1", ListenerWorker: "http1", HostID: "h1", ListenPort: port, Target: echoAddr,
	})
	if err != nil {
		t.Fatalf("幂等重试失败：%v", err)
	}
	if again.AccessKey != res.AccessKey {
		t.Fatal("幂等重试返回了不同的 key")
	}

	if _, err := mgr.Create(CreateRequest{
		ForwardID: "f2", ListenerWorker: "http1", HostID: "h1", ListenPort: port, Target: echoAddr,
	}); err == nil {
		t.Fatal("重复端口未被拒绝")
	}

	task, err := mgr.GetForwardTask("f1")
	if err != nil {
		t.Fatalf("GetForwardTask 失败：%v", err)
	}
	// 0xB5 六段：ws|key|target|forward_id|mode|relay_transport。
	parts := strings.Split(task, "|")
	if len(parts) != 6 || parts[1] != res.AccessKey || parts[2] != echoAddr ||
		parts[3] != "f1" || parts[4] != "port" || parts[5] != "direct" {
		t.Fatalf("任务内容异常：%q", task)
	}
}

func TestDataTokenSingleUse(t *testing.T) {
	mgr, wsBase := newTestManager(t)
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	res, port := createForward(t, mgr, echoAddr)
	fb := dialFakeBackdoor(t, wsBase, res.AccessKey, echoAddr)
	defer fb.Close()

	// 外部客户端须先换票：票据单次使用且绑定源 IP。
	grantForTest(t, mgr, res.Row.Id)
	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("连接转发端口失败：%v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte("x")); err != nil {
		t.Fatalf("写入失败：%v", err)
	}
	buf := make([]byte, 1)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatalf("首条 stream 未打通：%v", err)
	}

	var token string
	select {
	case token = <-fb.tokens:
	case <-time.After(3 * time.Second):
		t.Fatal("未收到 open token")
	}
	u := wsBase + "?type=d&key=" + url.QueryEscape(res.AccessKey) + "&stream=" + url.QueryEscape(token)
	ws, resp, err := websocket.DefaultDialer.Dial(u, nil)
	if ws != nil {
		_ = ws.Close()
	}
	if err == nil {
		t.Fatal("已消费的 stream token 仍可复用")
	}
	if resp == nil || resp.StatusCode != 401 {
		t.Fatalf("期望 HTTP 401，实际 resp=%v err=%v", resp, err)
	}
}

func TestRestoreMarksBindError(t *testing.T) {
	setupDB(t)
	blocker, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("占用端口失败：%v", err)
	}
	defer blocker.Close()
	port := blocker.Addr().(*net.TCPAddr).Port

	key := "0123456789abcdef"
	row := model.ProxyForward{
		Id: "f1", ListenerWorker: "http1", HostID: "h1", HostName: "victim",
		Target: "127.0.0.1:1", ListenPort: port,
		KeyCipher: crypto.AESEncrypt(key, testLocalKey),
		Status:    model.ProxyForwardActive, CreatedAt: time.Now().Unix(),
	}
	if err := model.CreateProxyForward(&row); err != nil {
		t.Fatalf("写入记录失败：%v", err)
	}

	mgr := NewManager(Config{
		LocalKey: testLocalKey, Bind: "127.0.0.1", PublicAddr: "127.0.0.1:1",
		RoutePath: "/x", PublicHost: "127.0.0.1", PortMin: 1, PortMax: 65535,
	})
	defer mgr.Shutdown()
	if err := mgr.Restore(); err != nil {
		t.Fatalf("Restore 失败：%v", err)
	}

	views, err := mgr.List(false)
	if err != nil || len(views) != 1 {
		t.Fatalf("列表异常：views=%+v err=%v", views, err)
	}
	if views[0].Status != StatusBindError {
		t.Fatalf("状态 = %q，期望 bind_error", views[0].Status)
	}
	stored, err := model.GetProxyForward("f1")
	if err != nil || stored.Status != model.ProxyForwardBindError {
		t.Fatalf("持久状态 = %+v err=%v", stored, err)
	}
}
