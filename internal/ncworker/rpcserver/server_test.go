package rpcserver

import (
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc"

	"xuantong/internal/ncworker/hub"
	"xuantong/internal/testutil"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
	"xuantong/sdk/rpcclient"
	"xuantong/sdk/workersdk"
)

const testAccessKey = "0123456789abcdef"

func TestNcWorkerServiceEndToEnd(t *testing.T) {
	db := testutil.OpenDB(t, filepath.Join(t.TempDir(), "nc_rpc_test.db"))
	if err := model.AutoMigrate(db, model.NcModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}

	// 裸 TCP 监听与一条模拟反弹连接。
	shellLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听反弹端口失败：%v", err)
	}
	shellPort := shellLn.Addr().(*net.TCPAddr).Port
	mgr := hub.NewManager(4096, time.Minute, []int{shellPort})
	t.Cleanup(func() {
		mgr.Close()
		_ = shellLn.Close()
	})
	go func() { _ = mgr.AcceptLoop(shellLn, shellPort) }()

	client, err := net.Dial("tcp", shellLn.Addr().String())
	if err != nil {
		t.Fatalf("模拟反弹连接失败：%v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	// 首行必须是接入凭据：节点只登记通过接入认证的连接。
	writeAccessCredentialLine(t, mgr, client, shellPort)
	if _, err := client.Write([]byte("banner> ")); err != nil {
		t.Fatalf("写入反弹端失败：%v", err)
	}
	hostID := waitHostRegistered(t)

	// 真实 NcWorkerService（明文 gRPC，测试用）。
	grpcLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听 gRPC 失败：%v", err)
	}
	srv := pbrpc.NewServer(testAccessKey)
	pb.RegisterNcWorkerServiceServer(srv, &Server{
		Name: "nc-a", Version: "1.0.0", Started: time.Now(),
		Manager: mgr, PublicAddr: "127.0.0.1:27005", RoutePath: "/nc/uuid",
	})
	go func() { _ = srv.Serve(grpcLn) }()
	t.Cleanup(func() {
		srv.Stop()
		_ = grpcLn.Close()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = rpcclient.Call(ctx, grpcLn.Addr().String(), testAccessKey, func(conn *grpc.ClientConn) error {
		c := pb.NewNcWorkerServiceClient(conn)

		st, err := c.GetStatus(ctx, &pb.Empty{})
		if err != nil {
			return err
		}
		if st.Kind != "nc" || st.Spec != "nc/v1" || st.HostCount != 1 {
			t.Fatalf("GetStatus = %+v", st)
		}
		meta := workersdk.ParseNcMeta(st.MetaJson)
		if meta.PublicAddr != "127.0.0.1:27005" || meta.RoutePath != "/nc/uuid" ||
			len(meta.ShellPorts) != 1 || meta.ShellPorts[0] != shellPort {
			t.Fatalf("meta_json = %+v", meta)
		}

		list, err := c.ListHosts(ctx, &pb.ListNcHostsReq{AliveOnly: false})
		if err != nil {
			return err
		}
		if len(list.Hosts) != 1 || list.Hosts[0].Id != hostID || !list.Hosts[0].Alive {
			t.Fatalf("ListHosts = %+v", list.Hosts)
		}
		if list.Hosts[0].RemotePort == 0 || list.Hosts[0].ListenPort != int32(shellPort) {
			t.Fatalf("主机地址字段不完整：%+v", list.Hosts[0])
		}

		rsp, err := c.CreateOperatorSession(ctx, &pb.CreateNcSessionReq{
			HostId: hostID, Username: "alice", Role: "admin",
		})
		if err != nil {
			return err
		}
		if !rsp.Ok || rsp.OperatorToken == "" || rsp.WsAddr != "ws://127.0.0.1:27005/nc/uuid" {
			t.Fatalf("CreateOperatorSession = %+v", rsp)
		}
		// 第二个操作员在铸发阶段即被拒。
		if second, _ := c.CreateOperatorSession(ctx, &pb.CreateNcSessionReq{HostId: hostID, Username: "bob"}); second.GetOk() {
			t.Fatalf("第二操作员未被拒绝：%+v", second)
		}

		if ack, err := c.SetHostRemark(ctx, &pb.NcHostRemarkReq{HostId: hostID, Remark: "测试"}); err != nil || !ack.GetOk() {
			t.Fatalf("SetHostRemark = %+v, %v", ack, err)
		}
		if ack, err := c.CloseHost(ctx, &pb.NcHostIdReq{HostId: hostID}); err != nil || !ack.GetOk() {
			t.Fatalf("CloseHost = %+v, %v", ack, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("RPC 调用失败：%v", err)
	}

	// 下线后在线列表为空、历史仍在。
	list, err := mgr.ListHosts(false)
	if err != nil || len(list) != 1 || list[0].Alive || list[0].Remark != "测试" {
		t.Fatalf("下线后主机状态 = %+v, %v", list, err)
	}
	if live, total := mgr.Counts(); live != 0 || total != 1 {
		t.Fatalf("Counts = %d/%d", live, total)
	}
}
