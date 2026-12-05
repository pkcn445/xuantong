package beaconapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"xuantong/internal/fileworker/storage"
	"xuantong/pkg/beacondp"
	pb "xuantong/sdk/proto"
)

// TestInjectPayloadPushesToTransferBucket 断言注入载荷可推进中转分区：
//
// 注入链路的产物不再占用 shellcode 分区的常驻 key，而是落到中转分区下
// 本次请求独立的对象 key，后端取走后由文件节点自动删除。
func TestInjectPayloadPushesToTransferBucket(t *testing.T) {
	srv, h, drv := newTestServer(t)
	var got UploadInfo
	h.Uploaded = func(info UploadInfo) { got = info }

	const transferKey = "vb-inject-11111111-2222-3333-4444-555555555555"
	credential, _ := h.Transfers.GrantPush(storage.BucketTemp, transferKey, "shellcode.hex", time.Minute)
	key, err := beacondp.Push(context.Background(), beacondp.PushOptions{
		Addr:       strings.TrimPrefix(srv.URL, "http://"),
		Route:      routeHPsh,
		Credential: credential,
		Filename:   "shellcode.hex",
		Data:       []byte("9090c3"),
	})
	if err != nil {
		t.Fatalf("推送失败: %v", err)
	}
	if key != transferKey {
		t.Fatalf("应落在绑定的独立 key 上，实际 %q", key)
	}
	if _, err := drv.Stat(storage.BucketTemp, transferKey); err != nil {
		t.Fatalf("注入载荷未落在中转分区: %v", err)
	}
	// 中转分区不登记元数据：它是一次性中转，不是产物。
	if got.Kind != pb.FileMetaKind_FILE_META_UNSPECIFIED {
		t.Fatalf("中转分区不应登记元数据: %v", got.Kind)
	}
}

// TestInjectPayloadDoesNotTouchResidentKey 断言注入载荷不覆盖常驻载荷：
// stager 的全量 windows 载荷仍留在 shellcode 分区的常驻 key 上。
func TestInjectPayloadDoesNotTouchResidentKey(t *testing.T) {
	srv, h, drv := newTestServer(t)
	seed(t, drv, storage.BucketShellcode, "windows", []byte("resident-payload"))

	const transferKey = "vb-inject-66666666-7777-8888-9999-000000000000"
	credential, _ := h.Transfers.GrantPush(storage.BucketTemp, transferKey, "shellcode.hex", time.Minute)
	if _, err := beacondp.Push(context.Background(), beacondp.PushOptions{
		Addr:       strings.TrimPrefix(srv.URL, "http://"),
		Route:      routeHPsh,
		Credential: credential,
		Filename:   "shellcode.hex",
		Data:       []byte("9090c3"),
	}); err != nil {
		t.Fatalf("推送失败: %v", err)
	}
	st, err := drv.Stat(storage.BucketShellcode, "windows")
	if err != nil {
		t.Fatalf("常驻载荷被覆盖: %v", err)
	}
	if st.Size != int64(len("resident-payload")) {
		t.Fatalf("常驻载荷内容被改动: %d 字节", st.Size)
	}
}

// TestInjectPayloadRoundTripDeletesObject 断言注入载荷的完整往返：
// 监听器推进中转分区 → 后端凭 PULL 凭据取回 → 对象被自动删除。
func TestInjectPayloadRoundTripDeletesObject(t *testing.T) {
	srv, h, drv := newTestServer(t)
	content := []byte("9090c3deadbeef")

	const transferKey = "vb-inject-aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	pushCredential, _ := h.Transfers.GrantPush(storage.BucketTemp, transferKey, "shellcode.hex", time.Minute)
	if _, err := beacondp.Push(context.Background(), beacondp.PushOptions{
		Addr:       strings.TrimPrefix(srv.URL, "http://"),
		Route:      routeHPsh,
		Credential: pushCredential,
		Filename:   "shellcode.hex",
		Data:       content,
	}); err != nil {
		t.Fatalf("推送失败: %v", err)
	}

	pullCredential, _ := h.Transfers.Grant(pb.TransferDirection_TRANSFER_PULL, storage.BucketTemp, transferKey, "shellcode.hex")
	ack, sessionID, sessionKey := httpHello(t, srv.URL+"/api/v1"+routeHPul, pullCredential, beacondp.FSOpPull)
	if len(sessionKey) != 16 {
		t.Fatalf("握手应答缺少会话密钥: %+v", ack)
	}
	if ack.Total != int64(len(content)) {
		t.Fatalf("握手应答的总大小 = %d，期望 %d", ack.Total, len(content))
	}

	var got []byte
	offset := int64(0)
	for offset < ack.Total {
		reply, data, status := httpExchange(t, srv.URL+"/api/v1"+routeHPul,
			&beacondp.FSFrame{Type: beacondp.FSFrameGet, Offset: offset}, nil, sessionKey, sessionID)
		if status != http.StatusOK {
			t.Fatalf("拉取失败于 offset=%d（HTTP %d）", offset, status)
		}
		if reply.Type == beacondp.FSFrameErr {
			t.Fatalf("拉取失败于 offset=%d: %s", offset, reply.Error)
		}
		got = append(got, data...)
		offset += int64(len(data))
	}
	if string(got) != string(content) {
		t.Fatalf("取回内容不一致: %q", got)
	}
	if _, err := drv.Stat(storage.BucketTemp, transferKey); err == nil {
		t.Fatal("注入载荷应在被取走后删除")
	}
}

// TestDispatchPullFailsWithReadableReason 断言分发物已被失效清理或容量淘汰后，
// 被控端取件拿到可读的失败原因，而不是挂起等待对象出现。
//
// 分发物失效有三条路径：满 30 分钟被清扫、被容量上限淘汰、已被取走。三者
// 的共同后果都是「对象不在了」，取件方必须立刻拿到失败而不是等。
func TestDispatchPullFailsWithReadableReason(t *testing.T) {
	srv, h, _ := newTestServer(t)

	const transferKey = "vb-inject-11111111-2222-3333-4444-555555555555"
	// 凭据仍在有效期内，但对象已被清理。
	pullCredential, _ := h.Transfers.Grant(pb.TransferDirection_TRANSFER_PULL, storage.BucketTemp, transferKey, "shellcode.hex")
	key, ok := beacondp.FSKey(pullCredential)
	if !ok {
		t.Fatalf("凭据格式非法: %q", pullCredential)
	}
	hello, err := beacondp.NewHelloFrame(pullCredential, beacondp.FSOpPull)
	if err != nil {
		t.Fatalf("构造握手帧失败: %v", err)
	}
	pkt, err := sealFS(hello, nil, key, beacondp.FSAAD(beacondp.FSRequest, ""))
	if err != nil {
		t.Fatalf("加密握手帧失败: %v", err)
	}
	raw, status := httpPost(t, srv.URL+"/api/v1"+routeHPul, pkt, "")
	if status != http.StatusBadRequest {
		t.Fatalf("分发物缺失应被立即拒绝（HTTP %d），不应挂起等待", status)
	}
	var resp struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("解析拒绝应答失败: %v", err)
	}
	if resp.Message == "" {
		t.Fatal("分发物缺失时应给出可读的失败原因")
	}
	if !strings.Contains(resp.Message, "不存在") && !strings.Contains(resp.Message, "已删除") {
		t.Fatalf("失败原因不可读: %s", resp.Message)
	}
}
