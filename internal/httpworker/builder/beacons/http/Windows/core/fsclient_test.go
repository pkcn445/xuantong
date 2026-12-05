package core

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"trojan_for_windows/tools"
)

// 本文件是**客户端侧**的协议回归：用一个按同一套帧协议实现的假文件节点，
// 把 fsclient.go 的握手、取件与推送整条流程跑一遍。
//
// 它守的是「共享协议之外的那部分」：帧编解码本身由 builder 的 parity 测试
// （服务端 pkg/beacondp 与本树 tools/fsproto.go 逐字节一致）保证，这里保证
// 客户端的状态机与请求顺序是对的。

// fakeNode 是一个最小文件节点：只实现文件面协议里用到的帧。
type fakeNode struct {
	credential string
	objects    map[string][]byte
	// pushed 记录推送方向收到的对象（key → 内容）。
	pushed map[string][]byte
	// total 是拉取方向对象的大小（按对象 key 存）。
	sessionID string
	sessionKey []byte
}

func newFakeNode(credential string) *fakeNode {
	return &fakeNode{
		credential: credential,
		objects:    map[string][]byte{},
		pushed:     map[string][]byte{},
	}
}

func (f *fakeNode) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "读取请求体失败", http.StatusBadRequest)
		return
	}
	sessionID := r.Header.Get(tools.SessionHeader)
	if sessionID == "" {
		f.handleHello(w, body)
		return
	}
	f.handleFrame(w, body)
}

// handleHello 试解握手首帧并签发会话。
func (f *fakeNode) handleHello(w http.ResponseWriter, packet []byte) {
	key, ok := tools.FSKey(f.credential)
	if !ok {
		http.Error(w, "凭据非法", http.StatusBadRequest)
		return
	}
	hello, _, err := tools.DecodeFrame(packet, key, tools.FSAAD(tools.FSRequest, ""), tools.OpenV3Raw)
	if err != nil || hello.Type != tools.FSFrameHello || hello.Magic != tools.FSMagic {
		http.Error(w, "凭据无效", http.StatusBadRequest)
		return
	}
	f.sessionID = "sess-1"
	f.sessionKey = []byte("0123456789abcdef")
	ack := &tools.FSFrame{
		Type:      tools.FSFrameHelloAck,
		Session:   f.sessionID,
		Key:       hex.EncodeToString(f.sessionKey),
		ObjectKey: "obj-1",
		Total:     int64(len(f.objects["obj-1"])),
	}
	raw, err := tools.EncodeFrame(ack, nil, key, tools.FSAAD(tools.FSResponse, ""), tools.SealV3Raw)
	if err != nil {
		http.Error(w, "封装应答失败", http.StatusInternalServerError)
		return
	}
	w.Write(raw)
}

// handleFrame 处理会话内的一个帧。
func (f *fakeNode) handleFrame(w http.ResponseWriter, packet []byte) {
	frame, data, err := tools.DecodeFrame(packet, f.sessionKey, tools.FSAAD(tools.FSRequest, f.sessionID), tools.OpenV3Raw)
	if err != nil {
		http.Error(w, "解密失败", http.StatusBadRequest)
		return
	}
	reply := &tools.FSFrame{}
	switch frame.Type {
	case tools.FSFrameGet:
		content := f.objects["obj-1"]
		if frame.Offset >= int64(len(content)) {
			reply.Type = tools.FSFrameEnd
			reply.Total = int64(len(content))
			break
		}
		end := frame.Offset + int64(tools.FSHTTPChunkSize)
		if end > int64(len(content)) {
			end = int64(len(content))
		}
		reply.Type = tools.FSFrameChunk
		reply.Offset = frame.Offset
		reply.Length = end - frame.Offset
		reply.Total = int64(len(content))
		data = content[frame.Offset:end]
	case tools.FSFrameOpen:
		reply.Type = tools.FSFrameOpenOK
		reply.ObjectKey = "pushed-1"
		reply.Total = frame.Total
		f.pushed["pushed-1"] = nil
	case tools.FSFrameChunk:
		f.pushed["pushed-1"] = append(f.pushed["pushed-1"], data...)
		reply.Type = tools.FSFrameChunkOK
		reply.Offset = frame.Offset
		reply.Received = int64(len(f.pushed["pushed-1"]))
	case tools.FSFrameEnd:
		reply.Type = tools.FSFrameEndOK
		reply.ObjectKey = "pushed-1"
		reply.Total = int64(len(f.pushed["pushed-1"]))
	default:
		http.Error(w, "未知帧类型", http.StatusBadRequest)
		return
	}
	raw, err := tools.EncodeFrame(reply, data, f.sessionKey, tools.FSAAD(tools.FSResponse, f.sessionID), tools.SealV3Raw)
	if err != nil {
		http.Error(w, "封装应答失败", http.StatusInternalServerError)
		return
	}
	w.Write(raw)
}

// newTestClient 起一个假文件节点并返回连上去的客户端。
func newTestClient(t *testing.T, content []byte) (*fsClient, *fakeNode) {
	t.Helper()
	const credential = "30313233343536373839616263646566"
	node := newFakeNode(credential)
	node.objects["obj-1"] = content
	srv := httptest.NewServer(node)
	t.Cleanup(srv.Close)

	client, err := newFSClient(fsTransportHTTP, srv.Listener.Addr().String(), "/c2/hpush")
	if err != nil {
		t.Fatalf("建立客户端失败：%v", err)
	}
	t.Cleanup(client.close)
	if err := client.handshake(credential, tools.FSOpPull); err != nil {
		t.Fatalf("握手失败：%v", err)
	}
	return client, node
}

// TestFSClientPullObject 断言取件流程：按帧内偏移取回全部内容。
func TestFSClientPullObject(t *testing.T) {
	content := bytes.Repeat([]byte("A"), tools.FSHTTPChunkSize+1234)
	client, _ := newTestClient(t, content)

	var got bytes.Buffer
	// pullObject 需要可按偏移写入的目标：用一个分块缓冲模拟。
	dest := &offsetWriter{buf: &got}
	if err := client.pullObject(dest, client.totalSize()); err != nil {
		t.Fatalf("取件失败：%v", err)
	}
	if !bytes.Equal(got.Bytes(), content) {
		t.Fatalf("取回内容与原文件不一致（%d 字节）", got.Len())
	}
}

// TestFSClientPushObject 断言推送流程：分片按块长切分、对象完整落地。
func TestFSClientPushObject(t *testing.T) {
	client, node := newTestClient(t, nil)
	content := bytes.Repeat([]byte("B"), tools.FSHTTPChunkSize+77)
	key, err := client.pushObject(bytes.NewReader(content), int64(len(content)), "回传.bin", "")
	if err != nil {
		t.Fatalf("推送失败：%v", err)
	}
	if key != "pushed-1" {
		t.Fatalf("落盘对象 key = %q，期望 pushed-1", key)
	}
	if !bytes.Equal(node.pushed["pushed-1"], content) {
		t.Fatalf("推送内容与原始内容不一致（%d 字节）", len(node.pushed["pushed-1"]))
	}
}

// TestFSClientRejectsBadCredential 断言无效凭据的握手被拒。
func TestFSClientRejectsBadCredential(t *testing.T) {
	const credential = "30313233343536373839616263646566"
	node := newFakeNode("00000000000000000000000000000000")
	srv := httptest.NewServer(node)
	t.Cleanup(srv.Close)

	client, err := newFSClient(fsTransportHTTP, srv.Listener.Addr().String(), "/c2/hpush")
	if err != nil {
		t.Fatalf("建立客户端失败：%v", err)
	}
	defer client.close()
	if err := client.handshake(credential, tools.FSOpPull); err == nil {
		t.Fatal("无效凭据必须被拒绝")
	}
}

// offsetWriter 是按偏移写入的内存目标（取件落地的最小实现）。
type offsetWriter struct {
	buf *bytes.Buffer
}

func (w *offsetWriter) WriteAt(p []byte, off int64) (int, error) {
	if off != int64(w.buf.Len()) {
		return 0, fmt.Errorf("偏移不连续：期望 %d，收到 %d", w.buf.Len(), off)
	}
	return w.buf.Write(p)
}
