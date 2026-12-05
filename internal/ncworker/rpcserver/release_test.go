package rpcserver

import (
	"context"
	"net"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"google.golang.org/grpc"

	"xuantong/internal/ncworker/hub"
	"xuantong/internal/testutil"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
	"xuantong/sdk/rpcclient"
)

// releaseTestRig 是一条 nc 节点测试环境：真实管理器 + 真实 gRPC 服务 + 一条反弹连接。
type releaseTestRig struct {
	mgr  *hub.Manager
	addr string

	mu   sync.Mutex
	logs []string
}

// newReleaseTestRig 起一条 nc 节点测试环境，返回 rig 与在线主机标识。
func newReleaseTestRig(t *testing.T) (*releaseTestRig, string) {
	t.Helper()
	db := testutil.OpenDB(t, filepath.Join(t.TempDir(), "nc_release_test.db"))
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

	client, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("模拟反弹连接失败：%v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	// 首行必须是接入凭据：节点只登记通过接入认证的连接。
	writeAccessCredentialLine(t, mgr, client, port)
	hostID := waitHostRegistered(t)

	rig := &releaseTestRig{mgr: mgr}
	srv := &Server{
		Name: "nc-a", Version: "1.0.0", Started: time.Now(),
		Manager: mgr, PublicAddr: "127.0.0.1:27005", RoutePath: "/nc/uuid",
	}
	srv.SetLogger(func(path, msg string) {
		rig.mu.Lock()
		rig.logs = append(rig.logs, path+" "+msg)
		rig.mu.Unlock()
	})

	grpcLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听 gRPC 失败：%v", err)
	}
	gsrv := pbrpc.NewServer(testAccessKey)
	pb.RegisterNcWorkerServiceServer(gsrv, srv)
	go func() { _ = gsrv.Serve(grpcLn) }()
	t.Cleanup(func() {
		gsrv.Stop()
		_ = grpcLn.Close()
	})
	rig.addr = grpcLn.Addr().String()
	return rig, hostID
}

// logText 返回已写入的系统日志全文。
func (r *releaseTestRig) logText() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.logs, "\n")
}

// TestReleaseOperatorSessionFreesHost 断言释放后同一主机可立即再次铸发凭证，
// 且系统日志不出现凭证本体。
func TestReleaseOperatorSessionFreesHost(t *testing.T) {
	rig, hostID := newReleaseTestRig(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var token string
	err := rpcclient.Call(ctx, rig.addr, testAccessKey, func(conn *grpc.ClientConn) error {
		c := pb.NewNcWorkerServiceClient(conn)
		rsp, err := c.CreateOperatorSession(ctx, &pb.CreateNcSessionReq{HostId: hostID, Username: "alice"})
		if err != nil {
			return err
		}
		token = rsp.GetOperatorToken()

		ack, err := c.ReleaseOperatorSession(ctx, &pb.ReleaseNcSessionReq{
			HostId: hostID, OperatorToken: token,
		})
		if err != nil {
			return err
		}
		if !ack.GetOk() {
			t.Fatalf("释放应成功：%+v", ack)
		}
		// 释放后同一主机可立即再次铸发。
		again, err := c.CreateOperatorSession(ctx, &pb.CreateNcSessionReq{HostId: hostID, Username: "bob"})
		if err != nil {
			return err
		}
		if !again.GetOk() {
			t.Fatalf("释放后仍无法铸发凭证：%+v", again)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("RPC 调用失败：%v", err)
	}

	if logs := rig.logText(); strings.Contains(logs, token) {
		t.Fatalf("系统日志泄露了操作员凭证：%s", logs)
	}
}

// TestReleaseOperatorSessionRejectsMountedTerminal 断言已挂载的终端不被释放接口
// 断开：占用与连接都保持不变。
func TestReleaseOperatorSessionRejectsMountedTerminal(t *testing.T) {
	rig, hostID := newReleaseTestRig(t)

	// 起一个终端数据面，把凭证真正挂载上去。
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/nc/uuid", rig.mgr.HandleWS)
	ts := httptest.NewServer(router)
	t.Cleanup(ts.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := rpcclient.Call(ctx, rig.addr, testAccessKey, func(conn *grpc.ClientConn) error {
		c := pb.NewNcWorkerServiceClient(conn)
		rsp, err := c.CreateOperatorSession(ctx, &pb.CreateNcSessionReq{HostId: hostID, Username: "alice"})
		if err != nil {
			return err
		}
		ws, _, err := websocket.DefaultDialer.Dial(
			"ws://"+ts.Listener.Addr().String()+"/nc/uuid?type=c&key="+rsp.GetOperatorToken(), nil)
		if err != nil {
			return err
		}
		t.Cleanup(func() { _ = ws.Close() })

		ack, err := c.ReleaseOperatorSession(ctx, &pb.ReleaseNcSessionReq{
			HostId: hostID, OperatorToken: rsp.GetOperatorToken(),
		})
		if err != nil {
			return err
		}
		if ack.GetOk() {
			t.Fatalf("已挂载的终端不应被释放：%+v", ack)
		}
		if ack.GetMessage() == "" {
			t.Fatalf("释放失败应给出可读原因：%+v", ack)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("RPC 调用失败：%v", err)
	}

	// 占用仍在：挂载的操作员没有被踢掉。
	rows, err := rig.mgr.ListHosts(false)
	if err != nil || len(rows) != 1 {
		t.Fatalf("主机列表异常：%+v, %v", rows, err)
	}
	if rows[0].OccupiedBy != "alice" {
		t.Fatalf("已挂载的终端占用被释放接口改变了：%+v", rows[0])
	}
}

// TestReleaseOperatorSessionUnknownToken 断言未知凭证的释放失败且不改变占用。
func TestReleaseOperatorSessionUnknownToken(t *testing.T) {
	rig, hostID := newReleaseTestRig(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := rpcclient.Call(ctx, rig.addr, testAccessKey, func(conn *grpc.ClientConn) error {
		c := pb.NewNcWorkerServiceClient(conn)
		ack, err := c.ReleaseOperatorSession(ctx, &pb.ReleaseNcSessionReq{
			HostId: hostID, OperatorToken: "not-a-real-token",
		})
		if err != nil {
			return err
		}
		if ack.GetOk() {
			t.Fatalf("未知凭证的释放应失败：%+v", ack)
		}
		if ack.GetMessage() == "" {
			t.Fatalf("释放失败应给出可读原因：%+v", ack)
		}
		// 占用未被影响：仍能铸发凭证，且只能有一把。
		rsp, err := c.CreateOperatorSession(ctx, &pb.CreateNcSessionReq{HostId: hostID, Username: "alice"})
		if err != nil {
			return err
		}
		if !rsp.GetOk() {
			t.Fatalf("铸发凭证失败：%+v", rsp)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("RPC 调用失败：%v", err)
	}
}
