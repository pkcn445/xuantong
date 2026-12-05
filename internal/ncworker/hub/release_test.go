package hub

import (
	"errors"
	"net"
	"path/filepath"
	"testing"
	"time"

	"xuantong/internal/testutil"
	"xuantong/pkg/model"
)

// newTestHub 起一个会话管理器与一条模拟反弹连接，返回管理器与主机标识。
//
// 反弹连接必须携带有效的接入凭据（首行 `XVB1 <token>\n`）——节点只登记
// 通过接入认证的连接。
func newTestHub(t *testing.T) (*Manager, string) {
	t.Helper()
	db := testutil.OpenDB(t, filepath.Join(t.TempDir(), "nc_hub_test.db"))
	if err := model.AutoMigrate(db, model.NcModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听反弹端口失败：%v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	m := NewManager(4096, time.Minute, []int{port})
	t.Cleanup(func() {
		m.Close()
		_ = ln.Close()
	})
	go func() { _ = m.AcceptLoop(ln, port) }()

	client, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("模拟反弹连接失败：%v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	// 铸发接入凭据并作为首行发出。
	token, _, err := m.MintAccessCredential(port, "test", 0)
	if err != nil {
		t.Fatalf("铸发接入凭据失败：%v", err)
	}
	if _, err := client.Write([]byte(accessCredentialPrefix + token + "\n")); err != nil {
		t.Fatalf("发送接入凭据失败：%v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		rows, _ := model.ListNcHosts(false)
		if len(rows) == 1 && rows[0].Alive {
			return m, rows[0].Id
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("反弹连接未登记")
	return nil, ""
}

// TestReleaseOperatorSessionFreesPendingLease 断言释放后占用立即解除，
// 另一操作员可马上申请同一主机。
func TestReleaseOperatorSessionFreesPendingLease(t *testing.T) {
	m, hostID := newTestHub(t)

	first := m.CreateOperatorSession(hostID, "alice", 0)
	if !first.Ok {
		t.Fatalf("铸发凭证失败：%+v", first)
	}
	if second := m.CreateOperatorSession(hostID, "bob", 0); second.Ok {
		t.Fatal("占用期间第二个操作员应被拒绝")
	}

	if err := m.ReleaseOperatorSession(hostID, first.Token); err != nil {
		t.Fatalf("释放待接入预占失败：%v", err)
	}
	if second := m.CreateOperatorSession(hostID, "bob", 0); !second.Ok {
		t.Fatalf("释放后仍无法申请：%+v", second)
	}
}

// TestReleaseOperatorSessionRejectsUnknownToken 断言未知凭证的释放失败，
// 且不改变任何占用状态。
func TestReleaseOperatorSessionRejectsUnknownToken(t *testing.T) {
	m, hostID := newTestHub(t)

	res := m.CreateOperatorSession(hostID, "alice", 0)
	if !res.Ok {
		t.Fatalf("铸发凭证失败：%+v", res)
	}
	if err := m.ReleaseOperatorSession(hostID, "not-a-real-token"); !errors.Is(err, ErrLeaseNotFound) {
		t.Fatalf("未知凭证应被拒绝，实际：%v", err)
	}
	if second := m.CreateOperatorSession(hostID, "bob", 0); second.Ok {
		t.Fatal("失败的释放不应改变占用状态")
	}
}

// TestReleaseOperatorSessionRejectsHostMismatch 断言凭证与主机不匹配时拒绝释放——
// 否则一次调用就能踢掉别的操作员的预占。
func TestReleaseOperatorSessionRejectsHostMismatch(t *testing.T) {
	m, hostID := newTestHub(t)

	res := m.CreateOperatorSession(hostID, "alice", 0)
	if !res.Ok {
		t.Fatalf("铸发凭证失败：%+v", res)
	}
	if err := m.ReleaseOperatorSession("other-host", res.Token); !errors.Is(err, ErrLeaseMismatch) {
		t.Fatalf("主机不匹配应被拒绝，实际：%v", err)
	}
	if second := m.CreateOperatorSession(hostID, "bob", 0); second.Ok {
		t.Fatal("失败的释放不应改变占用状态")
	}
}

// TestReleaseOperatorSessionIsIdempotent 断言重复释放第二次给出可读失败，
// 占用保持已释放状态。
func TestReleaseOperatorSessionIsIdempotent(t *testing.T) {
	m, hostID := newTestHub(t)

	res := m.CreateOperatorSession(hostID, "alice", 0)
	if !res.Ok {
		t.Fatalf("铸发凭证失败：%+v", res)
	}
	if err := m.ReleaseOperatorSession(hostID, res.Token); err != nil {
		t.Fatalf("首次释放失败：%v", err)
	}
	if err := m.ReleaseOperatorSession(hostID, res.Token); !errors.Is(err, ErrLeaseNotFound) {
		t.Fatalf("重复释放应给出可读失败，实际：%v", err)
	}
	if second := m.CreateOperatorSession(hostID, "bob", 0); !second.Ok {
		t.Fatalf("重复释放后占用应保持已释放：%+v", second)
	}
}
