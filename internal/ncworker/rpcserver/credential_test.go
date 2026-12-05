package rpcserver

import (
	"context"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"xuantong/internal/ncworker/hub"
	"xuantong/internal/testutil"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

// newCredentialServer 起一个带反弹端口的 NcWorkerService 服务端。
func newCredentialServer(t *testing.T) (*Server, *hub.Manager, int, string) {
	t.Helper()
	db := testutil.OpenDB(t, filepath.Join(t.TempDir(), "nc_cred_test.db"))
	if err := model.AutoMigrate(db, model.NcModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听反弹端口失败：%v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	mgr := hub.NewManager(4096, time.Minute, []int{port})
	t.Cleanup(func() {
		mgr.Close()
		_ = ln.Close()
	})
	go func() { _ = mgr.AcceptLoop(ln, port) }()

	var logs []string
	srv := &Server{
		Name: "nc-a", Version: "1.0.0", Started: time.Now(),
		Manager: mgr, PublicAddr: "127.0.0.1:27005", RoutePath: "/nc/uuid",
	}
	srv.SetLogger(func(path, msg string) { logs = append(logs, msg) })
	return srv, mgr, port, ln.Addr().String()
}

// TestCreateAccessCredentialReturnsCredential 断言铸发成功并返回凭据与到期时间。
func TestCreateAccessCredentialReturnsCredential(t *testing.T) {
	srv, _, port, _ := newCredentialServer(t)

	rsp, err := srv.CreateAccessCredential(context.Background(),
		&pb.CreateNcCredentialReq{ListenPort: int32(port), Subject: "victim-1"})
	if err != nil {
		t.Fatalf("调用失败：%v", err)
	}
	if !rsp.GetOk() {
		t.Fatalf("铸发应成功：%s", rsp.GetMessage())
	}
	if len(rsp.GetCredential()) != 32 {
		t.Fatalf("凭据长度 = %d，期望 32（16 字节十六进制）", len(rsp.GetCredential()))
	}
	if rsp.GetExpires() <= time.Now().Unix() {
		t.Fatalf("到期时间 = %d，应在未来", rsp.GetExpires())
	}
}

// TestCreateAccessCredentialRejectsUnknownPort 断言未配置的反弹端口被拒。
func TestCreateAccessCredentialRejectsUnknownPort(t *testing.T) {
	srv, _, port, _ := newCredentialServer(t)

	rsp, err := srv.CreateAccessCredential(context.Background(),
		&pb.CreateNcCredentialReq{ListenPort: int32(port + 1)})
	if err != nil {
		t.Fatalf("调用失败：%v", err)
	}
	if rsp.GetOk() {
		t.Fatal("未配置的反弹端口应被拒")
	}
	if rsp.GetCredential() != "" {
		t.Fatal("被拒时不应回显凭据")
	}
}

// TestCreateAccessCredentialRejectsMissingPort 断言缺少端口被拒。
func TestCreateAccessCredentialRejectsMissingPort(t *testing.T) {
	srv, _, _, _ := newCredentialServer(t)

	rsp, err := srv.CreateAccessCredential(context.Background(),
		&pb.CreateNcCredentialReq{})
	if err != nil {
		t.Fatalf("调用失败：%v", err)
	}
	if rsp.GetOk() {
		t.Fatal("缺少反弹端口应被拒")
	}
}

// TestCreateAccessCredentialNotLogged 断言凭据不进节点系统日志。
func TestCreateAccessCredentialNotLogged(t *testing.T) {
	srv, _, port, _ := newCredentialServer(t)

	var logs []string
	srv.SetLogger(func(path, msg string) { logs = append(logs, msg) })

	rsp, err := srv.CreateAccessCredential(context.Background(),
		&pb.CreateNcCredentialReq{ListenPort: int32(port), Subject: "victim-1"})
	if err != nil {
		t.Fatalf("调用失败：%v", err)
	}
	for _, entry := range logs {
		if strings.Contains(entry, rsp.GetCredential()) {
			t.Fatalf("系统日志里出现了凭据：%q", entry)
		}
	}
}

// TestCreateAccessCredentialUsableForIngress 断言铸发的凭据可用于反弹接入。
//
// 这是端到端的关键一环：铸发出来的凭据必须是节点真的认的那一把。
func TestCreateAccessCredentialUsableForIngress(t *testing.T) {
	srv, _, port, addr := newCredentialServer(t)

	rsp, err := srv.CreateAccessCredential(context.Background(),
		&pb.CreateNcCredentialReq{ListenPort: int32(port), Subject: "victim-1"})
	if err != nil {
		t.Fatalf("调用失败：%v", err)
	}
	if !rsp.GetOk() {
		t.Fatalf("铸发应成功：%s", rsp.GetMessage())
	}

	// 用该凭据连反弹端口：应被登记为在线主机。
	client, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("模拟反弹连接失败：%v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	if _, err := client.Write([]byte("XVB1 " + rsp.GetCredential() + "\n")); err != nil {
		t.Fatalf("发送凭据失败：%v", err)
	}
	waitHostRegistered(t)
}
