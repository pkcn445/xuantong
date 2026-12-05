package forward

import (
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/pkg/crypto"
	"xuantong/pkg/model"
)

// createTestForward 建一条转发，返回管理器与转发记录。
func createTestForward(t *testing.T, mgr *Manager) *model.ProxyForward {
	t.Helper()
	port := freePort(t)
	res, err := mgr.Create(CreateRequest{
		ForwardID: "fwd-1", HostID: "host-1", HostName: "victim",
		Target: "10.0.0.9:8080", ListenPort: port, CreatedBy: "admin",
	})
	if err != nil {
		t.Fatalf("创建转发失败：%v", err)
	}
	return &res.Row
}

// TestCreateMintsClientKey 断言创建转发时铸发客户端凭据且与后端 key 不同。
func TestCreateMintsClientKey(t *testing.T) {
	mgr, _ := newTestManager(t)
	res, err := mgr.Create(CreateRequest{
		ForwardID: "fwd-1", HostID: "host-1", HostName: "victim",
		Target: "10.0.0.9:8080", ListenPort: freePort(t), CreatedBy: "admin",
	})
	if err != nil {
		t.Fatalf("创建转发失败：%v", err)
	}
	if res.ClientKey == "" {
		t.Fatal("创建转发应铸发客户端凭据")
	}
	// 客户端凭据与后端侧 access key 必须完全不同：两者面向的受众不同，
	// 混用会让「后端 key 泄露」与「客户端 key 泄露」互相牵连。
	if res.ClientKey == res.AccessKey {
		t.Fatal("客户端凭据不应与后端 access key 相同")
	}
	// 落库的是密文，不是明文。
	if res.Row.ClientKeyCipher == res.ClientKey {
		t.Fatal("客户端凭据不应明文落库")
	}
	if res.Row.ClientKeyCipher == "" {
		t.Fatal("客户端凭据应加密落库")
	}
	// 密文可用节点本地密钥解开。
	if got := crypto.AESDecrypt(res.Row.ClientKeyCipher, testLocalKey); got != res.ClientKey {
		t.Fatalf("解密客户端凭据 = %q，期望 %q", got, res.ClientKey)
	}
}

// TestClientKeyNotInView 断言列表视图不含客户端凭据。
func TestClientKeyNotInView(t *testing.T) {
	mgr, _ := newTestManager(t)
	createTestForward(t, mgr)
	views, err := mgr.List(false)
	if err != nil {
		t.Fatalf("列转发失败：%v", err)
	}
	for _, v := range views {
		// 视图结构里根本没有客户端凭据字段：序列化后也不该出现凭据串。
		if strings.Contains(v.Remark, "XVB") {
			t.Fatal("视图不应含客户端凭据")
		}
	}
}

// TestClientKeyFor 断言可取回客户端凭据明文。
func TestClientKeyFor(t *testing.T) {
	mgr, _ := newTestManager(t)
	row := createTestForward(t, mgr)
	key := mgr.ClientKeyFor(row.Id)
	if key == "" {
		t.Fatal("应能取回客户端凭据")
	}
}

// TestClientKeyForUnknownForward 断言未知转发返回空串。
func TestClientKeyForUnknownForward(t *testing.T) {
	mgr, _ := newTestManager(t)
	if mgr.ClientKeyFor("no-such") != "" {
		t.Fatal("未知转发不应返回凭据")
	}
}

// TestIssueAndConsumeGrant 断言换票与消费的完整流程。
func TestIssueAndConsumeGrant(t *testing.T) {
	mgr, _ := newTestManager(t)
	row := createTestForward(t, mgr)
	store := mgr.clientKeys

	ticket, ok := store.issueTicket(row.Id, "key", "1.2.3.4")
	if !ok || ticket == "" {
		t.Fatal("换票应成功")
	}
	// 同源地址可消费一次。
	if !store.consumeGrant("1.2.3.4", row.Id) {
		t.Fatal("同源地址应能消费票据")
	}
	// 单次使用：第二次被拒。
	if store.consumeGrant("1.2.3.4", row.Id) {
		t.Fatal("票据单次使用，第二次应被拒")
	}
}

// TestGrantBoundToForward 断言票据不可跨转发使用。
func TestGrantBoundToForward(t *testing.T) {
	mgr, _ := newTestManager(t)
	row := createTestForward(t, mgr)
	store := mgr.clientKeys

	if _, ok := store.issueTicket(row.Id, "key", "1.2.3.4"); !ok {
		t.Fatal("换票应成功")
	}
	// 别的转发不能消费这张票。
	if store.consumeGrant("1.2.3.4", "other-forward") {
		t.Fatal("票据不应跨转发使用")
	}
}

// TestGrantBoundToSourceIP 断言票据绑定来源 IP。
func TestGrantBoundToSourceIP(t *testing.T) {
	mgr, _ := newTestManager(t)
	row := createTestForward(t, mgr)
	store := mgr.clientKeys

	if _, ok := store.issueTicket(row.Id, "key", "1.2.3.4"); !ok {
		t.Fatal("换票应成功")
	}
	// 换 IP 后不能消费。
	if store.consumeGrant("5.6.7.8", row.Id) {
		t.Fatal("票据不应被其它来源 IP 使用")
	}
}

// TestGrantExpires 断言过期票据被拒。
func TestGrantExpires(t *testing.T) {
	mgr, _ := newTestManager(t)
	row := createTestForward(t, mgr)
	store := mgr.clientKeys

	if _, ok := store.issueTicket(row.Id, "key", "1.2.3.4"); !ok {
		t.Fatal("换票应成功")
	}
	// 把到期时间往回拨，模拟票据自然过期。
	store.mu.Lock()
	for _, g := range store.grants {
		g.expires = time.Now().Add(-time.Second)
	}
	store.mu.Unlock()
	if store.consumeGrant("1.2.3.4", row.Id) {
		t.Fatal("过期票据应被拒")
	}
}

// TestGrantTableLimit 断言票据表容量超限时淘汰最早条目。
func TestGrantTableLimit(t *testing.T) {
	mgr, _ := newTestManager(t)
	row := createTestForward(t, mgr)
	store := mgr.clientKeys

	for i := 0; i < maxClientTickets+1; i++ {
		store.issueTicket(row.Id, "key", "10.0.0."+itoa(i))
	}
	store.mu.Lock()
	size := len(store.grants)
	store.mu.Unlock()
	if size > maxClientTickets {
		t.Fatalf("票据表大小 = %d，应不超过上限 %d", size, maxClientTickets)
	}
}

// TestHandleClientAuth 断言换票端点：凭据正确放行、错误拒绝。
func TestHandleClientAuth(t *testing.T) {
	mgr, _ := newTestManager(t)
	res, err := mgr.Create(CreateRequest{
		ForwardID: "fwd-1", HostID: "host-1", HostName: "victim",
		Target: "10.0.0.9:8080", ListenPort: freePort(t), CreatedBy: "admin",
	})
	if err != nil {
		t.Fatalf("创建转发失败：%v", err)
	}

	gin.SetMode(gin.TestMode)
	// 正确凭据。
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/auth?forward_id=fwd-1", nil)
	c.Request.Header.Set(ClientKeyHeader, res.ClientKey)
	mgr.HandleClientAuth(c)
	if w.Code != 200 {
		t.Fatalf("正确凭据应放行，状态 = %d（%s）", w.Code, w.Body.String())
	}

	// 错误凭据。
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Request = httptest.NewRequest("GET", "/auth?forward_id=fwd-1", nil)
	c2.Request.Header.Set(ClientKeyHeader, "wrong-key")
	mgr.HandleClientAuth(c2)
	if w2.Code != 401 {
		t.Fatalf("错误凭据应被拒，状态 = %d", w2.Code)
	}

	// 未知转发：与错误凭据返回同样的 401（不区分二者）。
	w3 := httptest.NewRecorder()
	c3, _ := gin.CreateTestContext(w3)
	c3.Request = httptest.NewRequest("GET", "/auth?forward_id=no-such", nil)
	c3.Request.Header.Set(ClientKeyHeader, res.ClientKey)
	mgr.HandleClientAuth(c3)
	if w3.Code != 401 {
		t.Fatalf("未知转发应被拒，状态 = %d", w3.Code)
	}
}

// TestHandleClientAuthLegacyForward 断言存量转发（无客户端凭据）被拒。
//
// 存量转发升级后必须按未授权处理，**不回落到无鉴权**——否则升级反而
// 让开放中继继续存在。
func TestHandleClientAuthLegacyForward(t *testing.T) {
	mgr, _ := newTestManager(t)
	row := createTestForward(t, mgr)
	// 抹掉客户端凭据，模拟升级前创建的转发。
	mgr.mu.Lock()
	f := mgr.forwards[row.Id]
	f.row.ClientKeyCipher = ""
	mgr.mu.Unlock()

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/auth?forward_id=fwd-1", nil)
	c.Request.Header.Set(ClientKeyHeader, "any-key")
	mgr.HandleClientAuth(c)
	if w.Code != 401 {
		t.Fatalf("存量转发应被拒，状态 = %d", w.Code)
	}
}

// TestExternalConnectionRejectedWithoutGrant 断言无票据的外部连接被拒，
// 且**不触发任何后端拨号**。
//
// 这是本次修复的核心收益：校验若发生在发 open 之后，未经认证的连接洪水
// 就能让受害主机持续对内网目标拨号。
func TestExternalConnectionRejectedWithoutGrant(t *testing.T) {
	mgr, _ := newTestManager(t)
	row := createTestForward(t, mgr)

	// 接上转发端口但不换票：应被立即关闭。
	conn, err := net.Dial("tcp", mgr.AccessAddr(row.ListenPort))
	if err != nil {
		t.Fatalf("连接转发端口失败：%v", err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 1)
	if _, err := conn.Read(buf); err == nil {
		t.Fatal("无票据的连接应被关闭")
	}
	// 没有任何 pending 被登记：说明 open 控制帧没发出去。
	f := mgr.lookup(row.Id)
	f.mu.Lock()
	pending := len(f.pending)
	f.mu.Unlock()
	if pending != 0 {
		t.Fatalf("未授权连接不应登记 pending，实际 %d 条", pending)
	}
}

// TestExternalConnectionAllowedWithGrant 断言换票后的连接被放行。
func TestExternalConnectionAllowedWithGrant(t *testing.T) {
	mgr, wsBase := newTestManager(t)
	echoAddr, stopEcho := startEcho(t)
	defer stopEcho()
	res, port := createForward(t, mgr, echoAddr)
	// 控制隧道必须在线：控制连接缺失时节点本就关闭新接入的外部连接。
	fb := dialFakeBackdoor(t, wsBase, res.AccessKey, echoAddr)
	defer fb.Close()

	// 等控制隧道就绪：控制连接缺失时节点本就关闭新接入的外部连接。
	waitControlReady(t, mgr, res.Row.Id)

	// 换票（模拟 HTTP 端点被调用）。
	if _, ok := mgr.clientKeys.issueTicket(res.Row.Id, res.ClientKey, "127.0.0.1"); !ok {
		t.Fatal("换票应成功")
	}
	// 连接转发端口：应被放行——端到端收到回显即证明数据通道打通。
	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatalf("连接转发端口失败：%v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte("granted")); err != nil {
		t.Fatalf("写入转发端口失败：%v", err)
	}
	buf := make([]byte, len("granted"))
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatalf("换票后的连接应被放行并收到回显：%v", err)
	}
	if string(buf) != "granted" {
		t.Fatalf("回显 = %q，期望 granted", string(buf))
	}
}

// itoa 把小整数转成字符串（避免为测试引入 strconv 的额外依赖）。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf []byte
	for n > 0 {
		buf = append([]byte{byte('0' + n%10)}, buf...)
		n /= 10
	}
	return string(buf)
}

// waitControlReady 等一条转发的控制隧道就绪。
func waitControlReady(t *testing.T, mgr *Manager, forwardID string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		f := mgr.lookup(forwardID)
		if f != nil {
			f.mu.Lock()
			ready := f.control != nil
			f.mu.Unlock()
			if ready {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("控制隧道未就绪")
}
