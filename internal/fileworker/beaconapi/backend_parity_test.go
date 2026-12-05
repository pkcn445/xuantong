package beaconapi

import (
	"bytes"
	"encoding/hex"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"xuantong/internal/fileworker/storage"
	"xuantong/pkg/beacondp"
	"xuantong/pkg/crypto"
	pb "xuantong/sdk/proto"
)

// 本文件是**跨实现的端到端校验**：用后端侧（被控端/监听器）的算法模拟客户端，
// 与文件节点实际通信。
//
// 单侧测试只能证明「一侧自洽」，证不了「两侧口径一致」——两侧各写一份实现
// 时，字段名或 AAD 口径差一个字符，症状是文件通道整体失效且极难定位。
// 这里让两侧真的对话一次。
//
// 后端侧用的帧编解码来自 pkg/beacondp/fsproto.go：它就是四棵后门模板树
// tools/fsproto.go 的事实来源（builder 的 parity 测试守护四棵树与它逐字节
// 一致），因此这里跑通的流程与被控端实际会走的流程是同一条。

// backendHello 构造后端侧的握手首帧明文。
func backendHello(credential, op string) *beacondp.FSFrame {
	frame, err := beacondp.NewHelloFrame(credential, op)
	if err != nil {
		panic(err)
	}
	return frame
}

// backendSeal 按文件面协议封装一帧（认证加密格式，AAD 绑定方向与会话）。
func backendSeal(t *testing.T, frame *beacondp.FSFrame, data []byte, key []byte, aad string) []byte {
	t.Helper()
	pkt, err := beacondp.EncodeFrame(frame, data, key, aad, crypto.SealV3Raw)
	if err != nil {
		t.Fatalf("封装帧失败: %v", err)
	}
	return pkt
}

// backendOpen 解封一帧。
func backendOpen(t *testing.T, pkt []byte, key []byte, aad string) (*beacondp.FSFrame, []byte) {
	t.Helper()
	frame, data, err := beacondp.DecodeFrame(pkt, key, aad, crypto.OpenV3Raw)
	if err != nil {
		t.Fatalf("解封帧失败: %v", err)
	}
	return frame, data
}

// backendHandshake 完成一次凭据握手，返回会话标识与会话密钥。
func backendHandshake(t *testing.T, credential, op string, exchange func([]byte) []byte) (string, []byte) {
	t.Helper()
	key, ok := beacondp.FSKey(credential)
	if !ok {
		t.Fatalf("凭据格式非法: %q", credential)
	}
	hello := backendHello(credential, op)
	pkt := backendSeal(t, hello, nil, key, beacondp.FSAAD(beacondp.FSRequest, ""))
	raw := exchange(pkt)
	ack, _ := backendOpen(t, raw, key, beacondp.FSAAD(beacondp.FSResponse, ""))
	if ack.Error != "" {
		t.Fatalf("握手被拒: %s", ack.Error)
	}
	if ack.Session == "" || ack.Key == "" {
		t.Fatalf("握手应答缺少会话信息: %+v", ack)
	}
	rawKey, err := hex.DecodeString(ack.Key)
	if err != nil || len(rawKey) != 16 {
		t.Fatalf("会话密钥非法: %q", ack.Key)
	}
	return ack.Session, rawKey
}

// TestBackendWSHandshakeAndPull 断言后端侧在 WebSocket 通道上完成握手与取件。
func TestBackendWSHandshakeAndPull(t *testing.T) {
	srv, h, drv := newTestServer(t)
	content := bytes.Repeat([]byte("Z"), beacondp.FSWSChunkSize+321)
	seed(t, drv, storage.BucketTemp, "obj1", content)

	credential, _ := h.Transfers.Grant(pb.TransferDirection_TRANSFER_PULL, storage.BucketTemp, "obj1", "")
	conn := wsDial(t, srv, routePull)

	var sessionID string
	var sessionKey []byte
	sessionID, sessionKey = backendHandshake(t, credential, beacondp.FSOpPull, func(pkt []byte) []byte {
		if err := conn.WriteMessage(websocket.BinaryMessage, pkt); err != nil {
			t.Fatalf("发送握手帧失败: %v", err)
		}
		_, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("读取握手应答失败: %v", err)
		}
		return msg
	})

	var got bytes.Buffer
	var offset int64
	for {
		req := &beacondp.FSFrame{Type: beacondp.FSFrameGet, Offset: offset}
		pkt := backendSeal(t, req, nil, sessionKey, beacondp.FSAAD(beacondp.FSRequest, sessionID))
		if err := conn.WriteMessage(websocket.BinaryMessage, pkt); err != nil {
			t.Fatalf("发送取件请求失败: %v", err)
		}
		_, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("读取分片失败: %v", err)
		}
		frame, data := backendOpen(t, msg, sessionKey, beacondp.FSAAD(beacondp.FSResponse, sessionID))
		switch frame.Type {
		case beacondp.FSFrameChunk:
			got.Write(data)
			offset += int64(len(data))
			if offset >= frame.Total {
				if !bytes.Equal(got.Bytes(), content) {
					t.Fatal("取回内容与原文件不一致")
				}
				waitObjectDeleted(t, drv, storage.BucketTemp, "obj1")
				return
			}
		case beacondp.FSFrameEnd:
			if !bytes.Equal(got.Bytes(), content) {
				t.Fatal("取回内容与原文件不一致")
			}
			waitObjectDeleted(t, drv, storage.BucketTemp, "obj1")
			return
		default:
			t.Fatalf("意外帧类型: %s", frame.Type)
		}
	}
}

// TestBackendHTTPHandshakeAndPush 断言后端侧在 HTTP 通道上完成握手与推送。
func TestBackendHTTPHandshakeAndPush(t *testing.T) {
	srv, h, drv := newTestServer(t)
	content := bytes.Repeat([]byte("Y"), beacondp.FSHTTPChunkSize+77)

	credential, _ := h.Transfers.Grant(pb.TransferDirection_TRANSFER_PUSH, storage.BucketSync, "", "")
	url := srv.URL + "/api/v1" + routeHPsh

	post := func(pkt []byte, sessionID string) []byte {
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
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("请求被拒（HTTP %d）: %s", resp.StatusCode, raw)
		}
		return raw
	}

	sessionID, sessionKey := backendHandshake(t, credential, beacondp.FSOpPush, func(pkt []byte) []byte {
		return post(pkt, "")
	})

	open := &beacondp.FSFrame{Type: beacondp.FSFrameOpen, Name: "产物.bin", Total: int64(len(content))}
	raw := post(backendSeal(t, open, nil, sessionKey, beacondp.FSAAD(beacondp.FSRequest, sessionID)), sessionID)
	ack, _ := backendOpen(t, raw, sessionKey, beacondp.FSAAD(beacondp.FSResponse, sessionID))
	if ack.Type != beacondp.FSFrameOpenOK || ack.ObjectKey == "" {
		t.Fatalf("打开传输失败: %+v", ack)
	}
	objectKey := ack.ObjectKey

	var offset int64
	for offset < int64(len(content)) {
		end := offset + int64(beacondp.FSHTTPChunkSize)
		if end > int64(len(content)) {
			end = int64(len(content))
		}
		chunk := content[offset:end]
		frame := &beacondp.FSFrame{
			Type:   beacondp.FSFrameChunk,
			Seq:    offset / int64(beacondp.FSHTTPChunkSize),
			Offset: offset,
			Length: int64(len(chunk)),
			Total:  int64(len(content)),
		}
		raw = post(backendSeal(t, frame, chunk, sessionKey, beacondp.FSAAD(beacondp.FSRequest, sessionID)), sessionID)
		ack, _ = backendOpen(t, raw, sessionKey, beacondp.FSAAD(beacondp.FSResponse, sessionID))
		if ack.Type != beacondp.FSFrameChunkOK {
			t.Fatalf("分片确认异常: %+v", ack)
		}
		offset = end
	}
	raw = post(backendSeal(t, &beacondp.FSFrame{Type: beacondp.FSFrameEnd}, nil, sessionKey, beacondp.FSAAD(beacondp.FSRequest, sessionID)), sessionID)
	ack, _ = backendOpen(t, raw, sessionKey, beacondp.FSAAD(beacondp.FSResponse, sessionID))
	if ack.Type != beacondp.FSFrameEndOK {
		t.Fatalf("结束回执异常: %+v", ack)
	}

	st, err := drv.Stat(storage.BucketSync, objectKey)
	if err != nil {
		t.Fatalf("对象未落盘: %v", err)
	}
	if st.Size != int64(len(content)) {
		t.Fatalf("落盘长度 = %d，期望 %d", st.Size, len(content))
	}
}

// TestBackendRejectsCrossDirectionFrame 断言跨方向重放被拒：
// 用请求方向的附加认证数据加密的帧，在应答方向解不开。
func TestBackendRejectsCrossDirectionFrame(t *testing.T) {
	srv, h, _ := newTestServer(t)
	credential, _ := h.Transfers.Grant(pb.TransferDirection_TRANSFER_PUSH, storage.BucketSync, "", "")
	conn := wsDial(t, srv, routePush)
	sessionID, sessionKey := backendHandshake(t, credential, beacondp.FSOpPush, func(pkt []byte) []byte {
		if err := conn.WriteMessage(websocket.BinaryMessage, pkt); err != nil {
			t.Fatalf("发送握手帧失败: %v", err)
		}
		_, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("读取握手应答失败: %v", err)
		}
		return msg
	})

	// 用**应答**方向的 AAD 加密一帧：节点按请求方向解，必然失败。
	pkt := backendSeal(t, &beacondp.FSFrame{Type: beacondp.FSFrameOpen}, nil, sessionKey, beacondp.FSAAD(beacondp.FSResponse, sessionID))
	if err := conn.WriteMessage(websocket.BinaryMessage, pkt); err != nil {
		t.Fatalf("发送帧失败: %v", err)
	}
	// 节点解不开该帧：要么不回包，要么直接断连。
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, msg, err := conn.ReadMessage(); err == nil {
		if _, _, derr := beacondp.DecodeFrame(msg, sessionKey, beacondp.FSAAD(beacondp.FSResponse, sessionID), crypto.OpenV3Raw); derr == nil {
			t.Fatal("跨方向帧不应被接受")
		}
	}
}

// TestBackendRejectsTamperedFrame 断言被篡改的帧被拒。
func TestBackendRejectsTamperedFrame(t *testing.T) {
	srv, h, _ := newTestServer(t)
	credential, _ := h.Transfers.Grant(pb.TransferDirection_TRANSFER_PUSH, storage.BucketSync, "", "")
	conn := wsDial(t, srv, routePush)
	sessionID, sessionKey := backendHandshake(t, credential, beacondp.FSOpPush, func(pkt []byte) []byte {
		if err := conn.WriteMessage(websocket.BinaryMessage, pkt); err != nil {
			t.Fatalf("发送握手帧失败: %v", err)
		}
		_, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("读取握手应答失败: %v", err)
		}
		return msg
	})

	pkt := backendSeal(t, &beacondp.FSFrame{Type: beacondp.FSFrameOpen}, nil, sessionKey, beacondp.FSAAD(beacondp.FSRequest, sessionID))
	pkt[len(pkt)-1] ^= 0xff
	if err := conn.WriteMessage(websocket.BinaryMessage, pkt); err != nil {
		t.Fatalf("发送帧失败: %v", err)
	}
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, msg, err := conn.ReadMessage(); err == nil {
		if _, _, derr := beacondp.DecodeFrame(msg, sessionKey, beacondp.FSAAD(beacondp.FSResponse, sessionID), crypto.OpenV3Raw); derr == nil {
			t.Fatal("被篡改的帧不应被接受")
		}
	}
}
