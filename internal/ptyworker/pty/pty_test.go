package pty

import (
	"bytes"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

const testKey = "pkcnpkcnpkcnpkcn"

// newTestServer 起一个只挂终端端点的测试服务器。
func newTestServer(t *testing.T, m *Manager) *httptest.Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/pty/test", m.HandleWS)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

// dial 建立一条测试用 WebSocket 连接。
func dial(t *testing.T, srv *httptest.Server, id, typ, key string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/pty/test?type=" + typ + "&key=" + key
	return websocket.DefaultDialer.Dial(url, nil)
}

// TestEitherSideMayConnectFirst 断言浏览器先连、后门后到也能完成配对（会话预建模型）。
func TestEitherSideMayConnectFirst(t *testing.T) {
	m := NewManager(0)
	srv := newTestServer(t, m)
	s, err := m.Create("host-1", "admin", 0)
	if err != nil {
		t.Fatalf("创建会话失败：%v", err)
	}

	// 浏览器先连
	browser, _, err := dial(t, srv, s.ID, "c", s.OperatorToken)
	if err != nil {
		t.Fatalf("浏览器侧连接失败：%v", err)
	}
	defer browser.Close()

	// 后门后到
	beacon, _, err := dial(t, srv, s.ID, "t", s.BeaconKey)
	if err != nil {
		t.Fatalf("后门侧连接失败：%v", err)
	}
	defer beacon.Close()

	// 双向透传：浏览器 -> 后门
	if err := browser.WriteMessage(websocket.TextMessage, []byte("whoami")); err != nil {
		t.Fatalf("浏览器写入失败：%v", err)
	}
	beacon.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, msg, err := beacon.ReadMessage()
	if err != nil {
		t.Fatalf("后门侧读取失败：%v", err)
	}
	// 后门侧收到的是密文（pty 节点负责解密与再加密）
	if string(msg) == "whoami" {
		t.Fatalf("后门侧不应收到明文")
	}
}

// TestBeaconFirstAlsoWorks 断言后门先连同样可配对。
func TestBeaconFirstAlsoWorks(t *testing.T) {
	m := NewManager(0)
	srv := newTestServer(t, m)
	s, err := m.Create("host-2", "admin", 0)
	if err != nil {
		t.Fatalf("创建会话失败：%v", err)
	}

	beacon, _, err := dial(t, srv, s.ID, "t", s.BeaconKey)
	if err != nil {
		t.Fatalf("后门侧连接失败：%v", err)
	}
	defer beacon.Close()

	browser, _, err := dial(t, srv, s.ID, "c", s.OperatorToken)
	if err != nil {
		t.Fatalf("浏览器侧连接失败：%v", err)
	}
	defer browser.Close()
}

// TestCredentialSingleUse 断言同一侧凭证不可复用（第二次连接被拒）。
func TestCredentialSingleUse(t *testing.T) {
	m := NewManager(0)
	srv := newTestServer(t, m)
	s, err := m.Create("host-3", "admin", 0)
	if err != nil {
		t.Fatalf("创建会话失败：%v", err)
	}

	first, _, err := dial(t, srv, s.ID, "t", s.BeaconKey)
	if err != nil {
		t.Fatalf("首次后门侧连接失败：%v", err)
	}
	defer first.Close()

	// 第二次用同一凭证连：应被拒绝
	if _, _, err := dial(t, srv, s.ID, "t", s.BeaconKey); err == nil {
		t.Fatalf("同一后门侧凭证第二次连接应被拒绝")
	}
}

// TestWrongCredentialRejected 断言错误凭证被拒。
func TestWrongCredentialRejected(t *testing.T) {
	m := NewManager(0)
	srv := newTestServer(t, m)
	s, err := m.Create("host-4", "admin", 0)
	if err != nil {
		t.Fatalf("创建会话失败：%v", err)
	}

	if _, _, err := dial(t, srv, s.ID, "t", "0000000000000000"); err == nil {
		t.Fatalf("错误的后门侧密钥应被拒绝")
	}
	if _, _, err := dial(t, srv, s.ID, "c", "0000000000000000"); err == nil {
		t.Fatalf("错误的操作员凭证应被拒绝")
	}
}

// TestUnknownSessionRejected 断言不存在的会话被拒。
func TestUnknownSessionRejected(t *testing.T) {
	m := NewManager(0)
	srv := newTestServer(t, m)

	if _, _, err := dial(t, srv, "not-exist", "t", "0000000000000000"); err == nil {
		t.Fatalf("不存在的会话应被拒绝")
	}
}

// TestUnpairedSessionRecycled 断言未配对会话超过配对窗口后被回收、凭证随即失效。
func TestUnpairedSessionRecycled(t *testing.T) {
	m := NewManager(30 * time.Millisecond)
	srv := newTestServer(t, m)
	s, err := m.Create("host-5", "admin", 0)
	if err != nil {
		t.Fatalf("创建会话失败：%v", err)
	}
	if _, ok := m.Get(s.ID); !ok {
		t.Fatalf("会话应已建立")
	}
	if m.TTL() != 30*time.Millisecond {
		t.Fatalf("TTL 未按配置生效：%v", m.TTL())
	}
	time.Sleep(50 * time.Millisecond)
	m.sweepExpired(time.Now())
	if _, ok := m.Get(s.ID); ok {
		t.Fatalf("未配对会话应在配对窗口后被回收")
	}
	// 回收后两侧凭证都不可用
	if _, _, err := dial(t, srv, s.ID, "t", s.BeaconKey); err == nil {
		t.Fatalf("已回收会话的后门侧凭证应被拒绝")
	}
	if _, _, err := dial(t, srv, s.ID, "c", s.OperatorToken); err == nil {
		t.Fatalf("已回收会话的操作员凭证应被拒绝")
	}
}

// TestPairedSessionSurvivesTTL 断言已完成配对的长会话不会因为超过 TTL 被误杀。
func TestPairedSessionSurvivesTTL(t *testing.T) {
	m := NewManager(50 * time.Millisecond)
	srv := newTestServer(t, m)
	s, err := m.Create("host-6", "admin", 0)
	if err != nil {
		t.Fatalf("创建会话失败：%v", err)
	}

	browser, _, err := dial(t, srv, s.ID, "c", s.OperatorToken)
	if err != nil {
		t.Fatalf("浏览器侧连接失败：%v", err)
	}
	defer browser.Close()
	beacon, _, err := dial(t, srv, s.ID, "t", s.BeaconKey)
	if err != nil {
		t.Fatalf("后门侧连接失败：%v", err)
	}
	defer beacon.Close()

	// 等两侧 markConnected 落定，再模拟 janitor 在远超 TTL 的时刻扫描。
	time.Sleep(100 * time.Millisecond)
	m.sweepExpired(time.Now().Add(time.Hour))
	if _, ok := m.Get(s.ID); !ok {
		t.Fatalf("已配对会话不应被配对窗口回收")
	}

	// 管道仍然可用：浏览器 -> 后门
	if err := browser.WriteMessage(websocket.TextMessage, []byte("whoami")); err != nil {
		t.Fatalf("已配对会话写入失败：%v", err)
	}
	beacon.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err := beacon.ReadMessage(); err != nil {
		t.Fatalf("已配对会话读取失败：%v", err)
	}
}

// TestExpiredCredentialRejectedBeforeSweep 断言 janitor 尚未扫描时过期凭证也立即被拒。
func TestExpiredCredentialRejectedBeforeSweep(t *testing.T) {
	m := NewManager(20 * time.Millisecond)
	srv := newTestServer(t, m)
	s, err := m.Create("host-7", "admin", 0)
	if err != nil {
		t.Fatalf("创建会话失败：%v", err)
	}

	time.Sleep(30 * time.Millisecond)
	if _, _, err := dial(t, srv, s.ID, "t", s.BeaconKey); err == nil {
		t.Fatalf("超过配对窗口的后门侧凭证应被拒绝")
	}
	if _, _, err := dial(t, srv, s.ID, "c", s.OperatorToken); err == nil {
		t.Fatalf("超过配对窗口的操作员凭证应被拒绝")
	}
}

// TestBeaconDisconnectEndsSession 断言任一端断开都会结束会话并让凭证立即失效。
func TestBeaconDisconnectEndsSession(t *testing.T) {
	m := NewManager(0)
	srv := newTestServer(t, m)
	s, err := m.Create("host-8", "admin", 0)
	if err != nil {
		t.Fatalf("创建会话失败：%v", err)
	}

	beacon, _, err := dial(t, srv, s.ID, "t", s.BeaconKey)
	if err != nil {
		t.Fatalf("后门侧连接失败：%v", err)
	}
	browser, _, err := dial(t, srv, s.ID, "c", s.OperatorToken)
	if err != nil {
		t.Fatalf("浏览器侧连接失败：%v", err)
	}
	defer browser.Close()

	beacon.Close()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, ok := m.Get(s.ID); !ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("后门断开后会话应被立即回收")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// 会话回收后凭证不可再使用
	if _, _, err := dial(t, srv, s.ID, "c", s.OperatorToken); err == nil {
		t.Fatalf("已结束会话的操作员凭证应被拒绝")
	}
}

// TestResizeControlForwardedToBeacon 断言浏览器尺寸控制帧经 Ping 载荷下发给
// 已声明 resize 能力的后门，且不会混入终端数据流。
func TestResizeControlForwardedToBeacon(t *testing.T) {
	m := NewManager(0)
	srv := newTestServer(t, m)
	s, err := m.Create("host-10", "admin", 0)
	if err != nil {
		t.Fatalf("创建会话失败：%v", err)
	}

	beacon, _, err := dial(t, srv, s.ID, "t", s.BeaconKey)
	if err != nil {
		t.Fatalf("后门侧连接失败：%v", err)
	}
	defer beacon.Close()

	resizePing := make(chan string, 4)
	beacon.SetPingHandler(func(appData string) error {
		select {
		case resizePing <- appData:
		default:
		}
		return beacon.WriteControl(websocket.PongMessage, []byte(appData), time.Now().Add(time.Second))
	})
	// PingHandler 由读循环触发，必须持续读。
	go func() {
		for {
			if _, _, err := beacon.ReadMessage(); err != nil {
				return
			}
		}
	}()

	browser, _, err := dial(t, srv, s.ID, "c", s.OperatorToken)
	if err != nil {
		t.Fatalf("浏览器侧连接失败：%v", err)
	}
	defer browser.Close()

	// 浏览器先连并发送尺寸（此时后门尚未声明能力，尺寸应先被缓存）。
	if err := browser.WriteMessage(websocket.BinaryMessage, []byte(`{"t":"resize","c":120,"r":40}`)); err != nil {
		t.Fatalf("发送 resize 控制帧失败：%v", err)
	}
	time.Sleep(100 * time.Millisecond)

	// 后门随后声明支持窗口尺寸调整，pty_worker 应补发缓存的尺寸。
	if err := beacon.WriteControl(websocket.PingMessage, []byte("vbpty1:hello:resize"), time.Now().Add(time.Second)); err != nil {
		t.Fatalf("发送 hello 失败：%v", err)
	}

	select {
	case got := <-resizePing:
		if got != "vbpty1:resize:120:40" {
			t.Fatalf("resize 载荷不符：%q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("后门未收到 resize 控制帧")
	}

	// 控制帧不能进入终端数据流（浏览器侧不应收到任何消息）。
	_ = browser.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	if _, msg, err := browser.ReadMessage(); err == nil {
		t.Fatalf("控制帧不应转发给浏览器：%q", msg)
	}
}

// TestPerSessionTTL 断言 Create 可覆盖默认配对窗口。
func TestPerSessionTTL(t *testing.T) {
	m := NewManager(time.Hour)
	s, err := m.Create("host-9", "admin", 20*time.Millisecond)
	if err != nil {
		t.Fatalf("创建会话失败：%v", err)
	}
	if s.TTL != 20*time.Millisecond {
		t.Fatalf("会话 TTL 未按参数生效：%v", s.TTL)
	}
	time.Sleep(30 * time.Millisecond)
	m.sweepExpired(time.Now())
	if _, ok := m.Get(s.ID); ok {
		t.Fatalf("按会话覆盖的 TTL 应生效")
	}
}

// TestCreateSessionKey 验证会话密钥的铸发语义：
// 恒为 32 个十六进制字符（解码后 16 字节，作为该会话的帧密钥）；
// 不同会话的密钥互不相同；凭证能按密钥反查到会话。
func TestCreateSessionKey(t *testing.T) {
	m := NewManager(time.Minute)

	s1, err := m.Create("host-s1", "admin", 0)
	if err != nil {
		t.Fatalf("创建会话失败：%v", err)
	}
	if len(s1.BeaconKey) != 32 {
		t.Fatalf("会话密钥长度 = %d，期望 32", len(s1.BeaconKey))
	}
	raw, decErr := hex.DecodeString(s1.BeaconKey)
	if decErr != nil || len(raw) != 16 {
		t.Fatalf("会话密钥必须是 16 字节的十六进制文本: %v", decErr)
	}
	if !bytes.Equal(raw, s1.DataKey) {
		t.Fatal("DataKey 必须与十六进制密钥解码后一致")
	}
	if _, ok := m.lookup(s1.BeaconKey, true); !ok {
		t.Fatal("后门侧凭证必须能反查到会话")
	}

	s2, err := m.Create("host-s2", "admin", 0)
	if err != nil {
		t.Fatalf("创建会话失败：%v", err)
	}
	if s2.BeaconKey == s1.BeaconKey {
		t.Fatal("不同会话必须铸发不同密钥")
	}

	// 会话密钥是终端面的唯一形式：不得再出现 16 字符的共享密钥。
	if len(s1.BeaconKey) == 16 {
		t.Fatal("会话密钥不得退化为部署级共享密钥")
	}
}
