package forward

import (
	"net"
	"strings"
	"testing"
	"time"

	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
)

// TestCreateIdempotentRejectsBindError 断言 bind_error 的转发幂等创建返回失败。
//
// 幂等分支此前只排除了 closed：bind_error 的转发监听器根本没起来（端口被占等），
// 幂等重试却返回「成功」并回显 16 位转发 key——master 与控制台都以为转发可用，
// 而后门拿 0xB5 去连控制 WS 时会被以 503 拒掉，控制台显示一切正常。
func TestCreateIdempotentRejectsBindError(t *testing.T) {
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

	// 幂等重试必须失败，且原因指向 bind_error。
	_, err = mgr.Create(CreateRequest{
		ForwardID: "f1", ListenerWorker: "http1", HostID: "h1",
		ListenPort: port, Target: "127.0.0.1:1",
	})
	if err == nil {
		t.Fatal("bind_error 的转发幂等创建应失败，而不是回报成功")
	}
	if !strings.Contains(err.Error(), "bind_error") {
		t.Fatalf("失败原因应指向 bind_error：%q", err.Error())
	}
}
