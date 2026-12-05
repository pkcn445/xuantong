package pty

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"xuantong/pkg/crypto"
)

// dialBeacon 建立一条带密文能力通告头的后门侧连接。
func dialBeacon(t *testing.T, srv *httptest.Server, s *Session, declare bool) *websocket.Conn {
	t.Helper()
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/pty/test?type=t&key=" + s.BeaconKey
	var hdr http.Header
	if declare {
		hdr = http.Header{}
		hdr.Set(crypto.CipherHeader, crypto.CipherVersion2)
	}
	conn, _, err := websocket.DefaultDialer.Dial(url, hdr)
	if err != nil {
		t.Fatalf("后门侧连接失败：%v", err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

// TestCipherReplyFormatFollowsCapability 验证终端通道的回帧格式按后门侧
// 握手请求头的能力通告选：未声明的一律旧格式（旧后门解不开新格式）。
func TestCipherReplyFormatFollowsCapability(t *testing.T) {
	m := NewManager(0)
	srv := newTestServer(t, m)
	s, err := m.Create("host-1", "admin", 0)
	if err != nil {
		t.Fatalf("创建会话失败：%v", err)
	}

	browser, _, err := dial(t, srv, s.ID, "c", s.OperatorToken)
	if err != nil {
		t.Fatalf("浏览器侧连接失败：%v", err)
	}
	defer browser.Close()

	beacon := dialBeacon(t, srv, s, false)
	if err := browser.WriteMessage(websocket.TextMessage, []byte("whoami")); err != nil {
		t.Fatalf("浏览器写入失败：%v", err)
	}
	beacon.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, msg, err := beacon.ReadMessage()
	if err != nil {
		t.Fatalf("后门侧读取失败：%v", err)
	}
	if strings.HasPrefix(string(msg), crypto.CipherV2Prefix) {
		t.Fatalf("未声明能力时回帧不应是新格式：%s", string(msg))
	}
	if plain, ok := crypto.AESDecryptSafe(string(msg), string(s.DataKey)); !ok || plain != "whoami" {
		t.Fatalf("回帧解密结果异常：%q ok=%v", plain, ok)
	}
}

// TestCipherDeclaredEnablesNewFormat 验证后门侧声明能力后回帧切到随机 IV 新格式。
func TestCipherDeclaredEnablesNewFormat(t *testing.T) {
	m := NewManager(0)
	srv := newTestServer(t, m)
	s, err := m.Create("host-1", "admin", 0)
	if err != nil {
		t.Fatalf("创建会话失败：%v", err)
	}

	browser, _, err := dial(t, srv, s.ID, "c", s.OperatorToken)
	if err != nil {
		t.Fatalf("浏览器侧连接失败：%v", err)
	}
	defer browser.Close()

	beacon := dialBeacon(t, srv, s, true)
	if err := browser.WriteMessage(websocket.TextMessage, []byte("whoami")); err != nil {
		t.Fatalf("浏览器写入失败：%v", err)
	}
	beacon.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, msg, err := beacon.ReadMessage()
	if err != nil {
		t.Fatalf("后门侧读取失败：%v", err)
	}
	if !strings.HasPrefix(string(msg), crypto.CipherV2Prefix) {
		t.Fatalf("声明能力后回帧应是新格式：%s", string(msg))
	}
	if plain, ok := crypto.AESDecryptSafe(string(msg), string(s.DataKey)); !ok || plain != "whoami" {
		t.Fatalf("回帧解密结果异常：%q ok=%v", plain, ok)
	}
}

// TestCipherAcceptsBothUplinkFormats 验证终端通道能解开两种上行密文格式。
func TestCipherAcceptsBothUplinkFormats(t *testing.T) {
	for _, v2 := range []bool{false, true} {
		m := NewManager(0)
		srv := newTestServer(t, m)
		s, err := m.Create("host-1", "admin", 0)
		if err != nil {
			t.Fatalf("创建会话失败：%v", err)
		}

		browser, _, err := dial(t, srv, s.ID, "c", s.OperatorToken)
		if err != nil {
			t.Fatalf("浏览器侧连接失败：%v", err)
		}
		defer browser.Close()

		beacon := dialBeacon(t, srv, s, true)
		encrypted := crypto.AESEncrypt("echo-me", string(s.DataKey))
		if v2 {
			encrypted = crypto.AESEncryptV2("echo-me", string(s.DataKey))
		}
		if err := beacon.WriteMessage(websocket.TextMessage, []byte(encrypted)); err != nil {
			t.Fatalf("后门侧写入失败：%v", err)
		}
		browser.SetReadDeadline(time.Now().Add(3 * time.Second))
		msgType, msg, err := browser.ReadMessage()
		if err != nil {
			t.Fatalf("浏览器侧读取失败：%v", err)
		}
		if msgType != websocket.BinaryMessage {
			t.Fatalf("浏览器侧应收到二进制帧（终端输出），实际类型 %d", msgType)
		}
		// 浏览器侧是明文通道：节点解密后直接转发终端输出。
		if string(msg) != "echo-me" {
			t.Fatalf("上行格式 %v 未被接受：%q", v2, string(msg))
		}
	}
}

// sendCapabilityFrame 发一条能力声明帧（用会话密钥加密）。
//
// 终端面没有凭据握手，但双方都持有会话密钥——因此能力声明走加密的首帧：
// 链路上的攻击者没有密钥，无法伪造声明，也就没法谎称对端不支持新格式。
func sendCapabilityFrame(t *testing.T, conn *websocket.Conn, s *Session, ver int) {
	t.Helper()
	aad := crypto.CipherAAD(crypto.CipherAADDirectionRequest, crypto.CipherSubjectFromKey(string(s.DataKey)))
	frame := crypto.AESEncryptV3(crypto.CipherCapabilityFrame(ver), string(s.DataKey), aad)
	if err := conn.WriteMessage(websocket.TextMessage, []byte(frame)); err != nil {
		t.Fatalf("发送能力声明帧失败：%v", err)
	}
}

// TestCipherV3CapabilityFrameEnablesAuthenticatedFormat 断言能力声明帧
// 让终端通道切到认证加密格式。
func TestCipherV3CapabilityFrameEnablesAuthenticatedFormat(t *testing.T) {
	m := NewManager(0)
	srv := newTestServer(t, m)
	s, err := m.Create("host-1", "admin", 0)
	if err != nil {
		t.Fatalf("创建会话失败：%v", err)
	}

	browser, _, err := dial(t, srv, s.ID, "c", s.OperatorToken)
	if err != nil {
		t.Fatalf("浏览器侧连接失败：%v", err)
	}
	defer browser.Close()

	beacon := dialBeacon(t, srv, s, false)
	sendCapabilityFrame(t, beacon, s, crypto.CipherVersion3Int)

	if err := browser.WriteMessage(websocket.TextMessage, []byte("whoami")); err != nil {
		t.Fatalf("浏览器写入失败：%v", err)
	}
	beacon.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, msg, err := beacon.ReadMessage()
	if err != nil {
		t.Fatalf("后门侧读取失败：%v", err)
	}
	if !strings.HasPrefix(string(msg), crypto.CipherV3Prefix) {
		t.Fatalf("能力声明后回帧应是认证加密格式：%.20s", string(msg))
	}
	aad := crypto.CipherAAD(crypto.CipherAADDirectionResponse, crypto.CipherSubjectFromKey(string(s.DataKey)))
	plain, ok := crypto.AESDecryptV3Safe(strings.TrimPrefix(string(msg), crypto.CipherV3Prefix), string(s.DataKey), aad)
	if !ok || plain != "whoami" {
		t.Fatalf("回帧解密结果异常：%q ok=%v", plain, ok)
	}
}

// TestCipherV3CapabilityFrameNotEchoedAsInput 断言能力声明帧不会被当作
// 终端输入投递给被控端。
func TestCipherV3CapabilityFrameNotEchoedAsInput(t *testing.T) {
	m := NewManager(0)
	srv := newTestServer(t, m)
	s, err := m.Create("host-1", "admin", 0)
	if err != nil {
		t.Fatalf("创建会话失败：%v", err)
	}

	browser, _, err := dial(t, srv, s.ID, "c", s.OperatorToken)
	if err != nil {
		t.Fatalf("浏览器侧连接失败：%v", err)
	}
	defer browser.Close()

	beacon := dialBeacon(t, srv, s, false)
	sendCapabilityFrame(t, beacon, s, crypto.CipherVersion3Int)

	// 浏览器侧发一条普通输入：后门侧收到的应只有这条输入。
	if err := browser.WriteMessage(websocket.TextMessage, []byte("real-input")); err != nil {
		t.Fatalf("浏览器写入失败：%v", err)
	}
	beacon.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, msg, err := beacon.ReadMessage()
	if err != nil {
		t.Fatalf("后门侧读取失败：%v", err)
	}
	aad := crypto.CipherAAD(crypto.CipherAADDirectionResponse, crypto.CipherSubjectFromKey(string(s.DataKey)))
	plain, ok := crypto.AESDecryptV3Safe(strings.TrimPrefix(string(msg), crypto.CipherV3Prefix), string(s.DataKey), aad)
	if !ok {
		t.Fatalf("回帧解密失败")
	}
	if strings.Contains(plain, crypto.CipherCapabilityMagic) {
		t.Fatalf("能力声明帧不应被当作终端输入回显：%q", plain)
	}
}

// TestCipherLegacyBeaconStillWorks 断言未发能力声明帧的存量后门仍能互通。
//
// 能力声明帧解不开时按旧格式数据帧处理，因此存量后门不受影响。
func TestCipherLegacyBeaconStillWorks(t *testing.T) {
	m := NewManager(0)
	srv := newTestServer(t, m)
	s, err := m.Create("host-1", "admin", 0)
	if err != nil {
		t.Fatalf("创建会话失败：%v", err)
	}

	browser, _, err := dial(t, srv, s.ID, "c", s.OperatorToken)
	if err != nil {
		t.Fatalf("浏览器侧连接失败：%v", err)
	}
	defer browser.Close()

	beacon := dialBeacon(t, srv, s, false)
	if err := browser.WriteMessage(websocket.TextMessage, []byte("legacy")); err != nil {
		t.Fatalf("浏览器写入失败：%v", err)
	}
	beacon.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, msg, err := beacon.ReadMessage()
	if err != nil {
		t.Fatalf("后门侧读取失败：%v", err)
	}
	if strings.HasPrefix(string(msg), crypto.CipherV3Prefix) {
		t.Fatalf("未声明能力时回帧不应是认证加密格式：%.20s", string(msg))
	}
	plain, ok := crypto.AESDecryptSafe(string(msg), string(s.DataKey))
	if !ok || plain != "legacy" {
		t.Fatalf("回帧解密结果异常：%q ok=%v", plain, ok)
	}
}
