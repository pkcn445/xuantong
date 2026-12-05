package beaconsdk

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeFileNode 是帧级一致的最小文件节点：按规范应答握手、取数与推送。
// 它记录观察到的帧序列，供测试断言客户端的线上行为。
type fakeFileNode struct {
	mu         sync.Mutex
	credential string
	object     []byte // 拉取方向的对象内容
	sessions   map[string][]byte
	frames     []string // 观察到的帧类型序列（hello 之前记 "post:<has-session>"）
	lastReq    *http.Request
	body       []byte
	srv        *httptest.Server
}

func newFakeFileNode(t *testing.T, credential string, object []byte) *fakeFileNode {
	f := &fakeFileNode{credential: credential, object: object, sessions: map[string][]byte{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.lastReq = r
		f.body = body
		f.mu.Unlock()
		reply, err := f.handle(body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintf(w, `{"code":"400","message":"%s"}`, err.Error())
			return
		}
		w.Write(reply)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// handle 按帧规范处理一个包并返回应答包。
//
// 试解顺序与真实节点一致：先按 X-VB-Session 头定位会话密钥（传输阶段），
// 解不开再按一次性凭据试解（握手阶段）。
func (f *fakeFileNode) handle(pkt []byte) ([]byte, error) {
	credKey, ok := FSKey(f.credential)
	if !ok {
		return nil, fmt.Errorf("凭据格式非法")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	sessionID := f.lastHeaderSession()
	var frame *FSFrame
	var data []byte
	var err error
	if sessKey, ok := f.sessions[sessionID]; ok && sessionID != "" {
		frame, data, err = DecodeFrame(pkt, sessKey, FSAAD(FSRequest, sessionID), OpenV3Raw)
	} else {
		frame, data, err = DecodeFrame(pkt, credKey, FSAAD(FSRequest, ""), OpenV3Raw)
	}
	if err != nil || frame == nil {
		return nil, fmt.Errorf("试解失败")
	}
	switch frame.Type {
	case FSFrameHello:
		if frame.Magic != FSMagic || frame.Fingerprint != FSFingerprint(f.credential) {
			return nil, fmt.Errorf("握手帧头非法")
		}
		f.frames = append(f.frames, "hello")
		sessionKey := []byte("0123456789abcdef") // 一次性会话密钥（16 字节）
		newSession := "sess-" + fmt.Sprint(len(f.frames))
		f.sessions[newSession] = sessionKey
		ack := &FSFrame{Type: FSFrameHelloAck, Session: newSession, Key: hex.EncodeToString(sessionKey)}
		if frame.Op == FSOpPull {
			ack.Total = int64(len(f.object))
		}
		return EncodeFrame(ack, nil, credKey, FSAAD(FSResponse, ""), SealV3Raw)
	case FSFrameGet, FSFrameOpen, FSFrameChunk, FSFrameEnd:
		sessKey, ok := f.sessions[sessionID]
		if !ok {
			return nil, fmt.Errorf("未知会话")
		}
		rspAAD := FSAAD(FSResponse, sessionID)
		f.frames = append(f.frames, frame.Type)
		switch frame.Type {
		case FSFrameGet:
			off := frame.Offset
			if off >= int64(len(f.object)) {
				return EncodeFrame(&FSFrame{Type: FSFrameEnd}, nil, sessKey, rspAAD, SealV3Raw)
			}
			end := off + FSHTTPChunkSize
			if end > int64(len(f.object)) {
				end = int64(len(f.object))
			}
			chunk := &FSFrame{Type: FSFrameChunk, Offset: off, Length: end - off, Total: int64(len(f.object))}
			return EncodeFrame(chunk, f.object[off:end], sessKey, rspAAD, SealV3Raw)
		case FSFrameOpen:
			return EncodeFrame(&FSFrame{Type: FSFrameOpenOK, ObjectKey: "obj-1"}, nil, sessKey, rspAAD, SealV3Raw)
		case FSFrameChunk:
			f.object = append(f.object, data...) // 推送方向：按到达顺序拼接
			ack := &FSFrame{Type: FSFrameChunkOK, Offset: frame.Offset, Received: int64(len(f.object))}
			return EncodeFrame(ack, nil, sessKey, rspAAD, SealV3Raw)
		case FSFrameEnd:
			ack := &FSFrame{Type: FSFrameEndOK, ObjectKey: "obj-1", Total: int64(len(f.object))}
			return EncodeFrame(ack, nil, sessKey, rspAAD, SealV3Raw)
		}
	}
	return nil, fmt.Errorf("意外帧")
}

func (f *fakeFileNode) lastHeaderSession() string {
	if f.lastReq == nil {
		return ""
	}
	return f.lastReq.Header.Get(SessionHeader)
}

func (f *fakeFileNode) framesObserved() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.frames...)
}

func (f *fakeFileNode) addr() string {
	return strings.TrimPrefix(f.srv.URL, "http://")
}

func TestFSClientPullRoundTrip(t *testing.T) {
	credential := "aabbccddeeff00112233445566778899"
	object := make([]byte, FSHTTPChunkSize*2+123) // 跨三个分片
	for i := range object {
		object[i] = byte(i % 251)
	}
	node := newFakeFileNode(t, credential, object)

	client := NewFSClient(node.addr(), "/r/uuid")
	if err := client.Handshake(credential, FSOpPull); err != nil {
		t.Fatal(err)
	}
	if client.TotalSize() != int64(len(object)) {
		t.Fatalf("总长度不符：%d", client.TotalSize())
	}
	var buf bytes.Buffer
	if err := client.PullObject(writeAtAdapter{&buf}, client.TotalSize()); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buf.Bytes(), object) {
		t.Fatalf("拉取内容不一致：%d 字节", buf.Len())
	}
	frames := node.framesObserved()
	if len(frames) != 4 || frames[0] != "hello" || frames[1] != FSFrameGet ||
		frames[2] != FSFrameGet || frames[3] != FSFrameGet {
		t.Fatalf("帧序列不符（应 hello + 3 次 get）：%v", frames)
	}
	// 凭据不出现在任何明文位置。
	if strings.Contains(node.srv.URL, credential) {
		t.Fatal("凭据出现在 URL")
	}
	client.Close()
}

func TestFSClientPushRoundTrip(t *testing.T) {
	credential := "00112233445566778899aabbccddeeff"
	node := newFakeFileNode(t, credential, nil)
	payload := make([]byte, FSHTTPChunkSize+64)
	for i := range payload {
		payload[i] = byte(i % 7)
	}

	client := NewFSClient(node.addr(), "/r/push")
	if err := client.Handshake(credential, FSOpPush); err != nil {
		t.Fatal(err)
	}
	key, err := client.PushObject(bytes.NewReader(payload), int64(len(payload)), "report.zip", "")
	if err != nil {
		t.Fatal(err)
	}
	if key != "obj-1" {
		t.Fatalf("对象 key 不符：%q", key)
	}
	frames := node.framesObserved()
	// payload 跨两个分片（FSHTTPChunkSize + 64 字节）。
	if len(frames) != 5 || frames[0] != "hello" || frames[1] != FSFrameOpen ||
		frames[2] != FSFrameChunk || frames[3] != FSFrameChunk || frames[4] != FSFrameEnd {
		t.Fatalf("帧序列不符（应 hello + open + chunk×2 + end）：%v", frames)
	}
	node.mu.Lock()
	got := append([]byte{}, node.object...)
	node.mu.Unlock()
	if !bytes.Equal(got, payload) {
		t.Fatalf("推送内容不一致：%d 字节", len(got))
	}
}

func TestFSClientPullVerifiedHex(t *testing.T) {
	credential := "aabb00112233445566778899ccddeeff"
	binary := []byte("this is shellcode payload")
	hexText := []byte(hex.EncodeToString(binary))
	sum := sha256.Sum256(hexText)
	node := newFakeFileNode(t, credential, hexText)

	client := NewFSClient(node.addr(), "/r/fetch")
	if err := client.Handshake(credential, FSOpPull); err != nil {
		t.Fatal(err)
	}
	got, err := client.PullVerifiedHex(hex.EncodeToString(sum[:]), 1024*1024)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, binary) {
		t.Fatalf("解码结果不符：%q", got)
	}
	// 错误摘要必须被拒绝。
	client2 := NewFSClient(node.addr(), "/r/fetch")
	if err := client2.Handshake(credential, FSOpPull); err != nil {
		t.Fatal(err)
	}
	if _, err := client2.PullVerifiedHex("deadbeef", 1024*1024); err == nil || !strings.Contains(err.Error(), "摘要不匹配") {
		t.Fatalf("摘要不匹配应报错：%v", err)
	}
	// 超上限必须被拒绝。
	client3 := NewFSClient(node.addr(), "/r/fetch")
	if err := client3.Handshake(credential, FSOpPull); err != nil {
		t.Fatal(err)
	}
	if _, err := client3.PullVerifiedHex(hex.EncodeToString(sum[:]), 4); err == nil {
		t.Fatal("超上限应报错")
	}
}

func TestFSClientHandshakeRejected(t *testing.T) {
	node := newFakeFileNode(t, "00112233445566778899aabbccddeeff", []byte("x"))
	client := NewFSClient(node.addr(), "/r/uuid")
	err := client.Handshake("ffffffffffffffffffffffffffffffff", FSOpPull)
	if err == nil || !strings.Contains(err.Error(), "试解失败") {
		t.Fatalf("错误凭据应得到可读拒绝原因：%v", err)
	}
}

// writeAtAdapter 把 WriterAt 适配成顺序写（测试用；真实落地文件直接实现 io.WriterAt）。
type writeAtAdapter struct{ b *bytes.Buffer }

func (w writeAtAdapter) WriteAt(p []byte, off int64) (int, error) {
	return w.b.Write(p)
}
