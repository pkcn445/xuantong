package beaconapi

import (
	"context"
	"strings"
	"testing"
	"time"

	"xuantong/internal/fileworker/storage"
	"xuantong/pkg/beacondp"
	pb "xuantong/sdk/proto"
)

// TestPushCredentialBoundToBucket 产物推送凭据只能往绑定的分区推一个对象，
// 且传输完成后按绑定的元数据类别登记。
func TestPushCredentialBoundToBucket(t *testing.T) {
	srv, h, drv := newTestServer(t)
	var got UploadInfo
	h.Uploaded = func(info UploadInfo) { got = info }

	credential, _ := h.Transfers.GrantPush(storage.BucketTrojan, "", "artifact.exe", time.Minute)
	key, err := beacondp.Push(context.Background(), beacondp.PushOptions{
		Addr:       strings.TrimPrefix(srv.URL, "http://"),
		Route:      routeHPsh,
		Credential: credential,
		Filename:   "artifact.exe",
		Data:       []byte("MZ payload"),
		Extra:      "admin|amd64|saltsalt",
	})
	if err != nil {
		t.Fatalf("推送失败: %v", err)
	}
	if key == "" {
		t.Fatal("推送应回带对象 key")
	}
	// 产物落在 trojan 分区。
	if _, err := drv.Stat(storage.BucketTrojan, key); err != nil {
		t.Fatalf("产物未落在 trojan 分区: %v", err)
	}
	if _, err := drv.Stat(storage.BucketSync, key); err == nil {
		t.Fatal("产物不应落在回传分区")
	}
	// 元数据按绑定的类别登记。
	if got.Kind != pb.FileMetaKind_FILE_META_TROJAN {
		t.Fatalf("元数据类别不对: %v", got.Kind)
	}
	if got.Extra != "admin|amd64|saltsalt" || got.Filename != "artifact.exe" {
		t.Fatalf("元数据内容不对: %+v", got)
	}
}

// TestPushCredentialIsSingleUse 推送凭据握手即消费，不可重放。
func TestPushCredentialIsSingleUse(t *testing.T) {
	srv, h, _ := newTestServer(t)
	credential, _ := h.Transfers.GrantPush(storage.BucketTrojan, "", "artifact.exe", time.Minute)
	opts := beacondp.PushOptions{
		Addr:       strings.TrimPrefix(srv.URL, "http://"),
		Route:      routeHPsh,
		Credential: credential,
		Filename:   "artifact.exe",
		Data:       []byte("MZ payload"),
	}
	if _, err := beacondp.Push(context.Background(), opts); err != nil {
		t.Fatalf("首次推送失败: %v", err)
	}
	if _, err := beacondp.Push(context.Background(), opts); err == nil {
		t.Fatal("同一把凭据第二次推送必须失败")
	}
}

// TestPushCredentialWithFixedKey 凭据绑定了固定对象 key 时，产物落在该 key 下。
func TestPushCredentialWithFixedKey(t *testing.T) {
	srv, h, drv := newTestServer(t)
	credential, _ := h.Transfers.GrantPush(storage.BucketShellcode, "windows", "windows.hex", time.Minute)
	key, err := beacondp.Push(context.Background(), beacondp.PushOptions{
		Addr:       strings.TrimPrefix(srv.URL, "http://"),
		Route:      routeHPsh,
		Credential: credential,
		Filename:   "windows.hex",
		Data:       []byte("9090c3"),
	})
	if err != nil {
		t.Fatalf("推送失败: %v", err)
	}
	if key != "windows" {
		t.Fatalf("应落在绑定的固定 key 上，实际 %q", key)
	}
	if _, err := drv.Stat(storage.BucketShellcode, "windows"); err != nil {
		t.Fatalf("常驻载荷未落在 shellcode 分区: %v", err)
	}
}

// TestPushRejectsOtherBucket 绑定 trojan 分区的凭据不能推别处。
func TestPushRejectsOtherBucket(t *testing.T) {
	srv, h, _ := newTestServer(t)
	// 直接构造一把「绑定 file 分区」的凭据：签发入口已按白名单拦住，
	// 这里验证数据面侧的兜底（纵深防御）。
	credential, _ := h.Transfers.GrantPush(storage.BucketFile, "", "x.bin", time.Minute)
	_, err := beacondp.Push(context.Background(), beacondp.PushOptions{
		Addr:       strings.TrimPrefix(srv.URL, "http://"),
		Route:      routeHPsh,
		Credential: credential,
		Filename:   "x.bin",
		Data:       []byte("data"),
	})
	if err == nil {
		t.Fatal("不在白名单的分区必须被拒绝")
	}
}

// TestPushLargePayloadSpansChunks 大于单片上限的产物分片推送后内容完整。
func TestPushLargePayloadSpansChunks(t *testing.T) {
	srv, h, drv := newTestServer(t)
	credential, _ := h.Transfers.GrantPush(storage.BucketTrojan, "", "big.bin", time.Minute)
	payload := make([]byte, beacondp.FSHTTPChunkSize+1024)
	for i := range payload {
		payload[i] = byte(i % 251)
	}
	key, err := beacondp.Push(context.Background(), beacondp.PushOptions{
		Addr:       strings.TrimPrefix(srv.URL, "http://"),
		Route:      routeHPsh,
		Credential: credential,
		Filename:   "big.bin",
		Data:       payload,
	})
	if err != nil {
		t.Fatalf("推送失败: %v", err)
	}
	st, err := drv.Stat(storage.BucketTrojan, key)
	if err != nil {
		t.Fatalf("读取产物失败: %v", err)
	}
	if st.Size != int64(len(payload)) {
		t.Fatalf("产物大小不对: %d != %d", st.Size, len(payload))
	}
}
