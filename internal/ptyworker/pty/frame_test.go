package pty

import (
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"xuantong/pkg/crypto"
)

// TestEmptyFrameDoesNotKillSession 断言浏览器的空文本帧不会打断终端会话。
//
// 空明文经加密后是一段合法密文，后端无法据密文区分「空输入」与「解密失败」：
// 若把它转发过去，后端会判成解密失败并杀掉子进程、关闭连接，整条会话就此销毁。
func TestEmptyFrameDoesNotKillSession(t *testing.T) {
	m := NewManager(0)
	srv := newTestServer(t, m)
	s, err := m.Create("host-empty", "admin", 0)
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

	// 先发一个空文本帧，再发一条正常命令。
	if err := browser.WriteMessage(websocket.TextMessage, nil); err != nil {
		t.Fatalf("浏览器写入空帧失败：%v", err)
	}
	if err := browser.WriteMessage(websocket.TextMessage, []byte("whoami")); err != nil {
		t.Fatalf("浏览器写入失败：%v", err)
	}

	beacon.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, msg, err := beacon.ReadMessage()
	if err != nil {
		t.Fatalf("后门侧读取失败：%v", err)
	}
	plain, ok := crypto.AESDecryptSafe(string(msg), string(s.DataKey))
	if !ok {
		t.Fatalf("后门侧收到的帧应能解密")
	}
	if plain != "whoami" {
		t.Fatalf("后门侧收到 %q，期望 whoami（空帧不应被转发）", plain)
	}
}

// TestExitTextIsNotIntercepted 断言终端输入里的 exit 不会被劫持成「退出会话」。
//
// 此前硬编码的 "exit" 魔术字符串拦在浏览器输入通道上：xterm 的 onData 对粘贴
// 一次给出整串，粘贴 "exit" 就会直接杀掉会话——用户既没按回车也没有退出意图。
func TestExitTextIsNotIntercepted(t *testing.T) {
	m := NewManager(0)
	srv := newTestServer(t, m)
	s, err := m.Create("host-exit", "admin", 0)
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

	if err := browser.WriteMessage(websocket.TextMessage, []byte("exit")); err != nil {
		t.Fatalf("浏览器写入失败：%v", err)
	}

	beacon.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, msg, err := beacon.ReadMessage()
	if err != nil {
		t.Fatalf("后门侧读取失败：%v", err)
	}
	plain, ok := crypto.AESDecryptSafe(string(msg), string(s.DataKey))
	if !ok {
		t.Fatalf("后门侧收到的帧应能解密")
	}
	if plain != "exit" {
		t.Fatalf("后门侧收到 %q，期望 exit（应作为普通终端输入转发）", plain)
	}

	// 会话必须仍然可用。
	if _, ok := m.Get(s.ID); !ok {
		t.Fatal("输入 exit 后会话不应被销毁")
	}
}
