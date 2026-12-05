package rpcserver

import (
	"net"
	"testing"
	"time"

	"xuantong/internal/ncworker/hub"
	"xuantong/pkg/model"
)

// writeAccessCredentialLine 向反弹连接发送接入凭据首行。
//
// 节点只登记通过接入认证的连接：首行必须是 `XVB1 <token>\n`，
// 凭据由节点自己铸发（测试里直接向 hub 申请）。
func writeAccessCredentialLine(t *testing.T, mgr *hub.Manager, client net.Conn, port int) {
	t.Helper()
	token, _, err := mgr.MintAccessCredential(port, "test", 0)
	if err != nil {
		t.Fatalf("铸发接入凭据失败：%v", err)
	}
	if _, err := client.Write([]byte("XVB1 " + token + "\n")); err != nil {
		t.Fatalf("发送接入凭据失败：%v", err)
	}
}

// waitHostRegistered 等待反弹连接被登记为在线主机，返回主机标识。
//
// 连接被登记的前提是接入认证通过——凭据首行必须已经发出。
func waitHostRegistered(t *testing.T) string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		rows, _ := model.ListNcHosts(false)
		if len(rows) == 1 && rows[0].Alive {
			return rows[0].Id
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("反弹连接未登记")
	return ""
}
