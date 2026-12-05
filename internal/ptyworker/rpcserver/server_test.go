package rpcserver

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"xuantong/internal/ptyworker/pty"
	pb "xuantong/sdk/proto"
)

// TestGetStatusReportsPtyIdentity 断言状态自述为终端节点并带公开端点信息。
func TestGetStatusReportsPtyIdentity(t *testing.T) {
	s := &Server{
		Name: "pty-a", Version: "1.0.0", Started: time.Now(),
		Sessions:   pty.NewManager(0),
		PublicAddr: "10.0.0.6:27004",
		RoutePath:  "/pty/abc",
	}
	st, err := s.GetStatus(context.Background(), &pb.Empty{})
	if err != nil {
		t.Fatalf("GetStatus 返回错误：%v", err)
	}
	if st.Kind != "pty" || st.Spec != "pty/v1" {
		t.Fatalf("身份信息不符：kind=%q spec=%q", st.Kind, st.Spec)
	}
	var meta struct {
		PublicAddr string `json:"public_addr"`
		RoutePath  string `json:"route_path"`
	}
	if err := json.Unmarshal([]byte(st.MetaJson), &meta); err != nil {
		t.Fatalf("meta_json 解析失败：%v", err)
	}
	if meta.PublicAddr != "10.0.0.6:27004" || meta.RoutePath != "/pty/abc" {
		t.Fatalf("公开端点信息不符：%+v", meta)
	}
	var detail struct {
		System map[string]any `json:"system"`
	}
	if err := json.Unmarshal([]byte(st.DetailJson), &detail); err != nil || detail.System == nil {
		t.Fatalf("detail_json 缺少 system：%q err=%v", st.DetailJson, err)
	}
}

// TestCreateSessionIssuesDistinctCredentials 断言会话铸发双侧独立凭证且不含节点接入密钥。
func TestCreateSessionIssuesDistinctCredentials(t *testing.T) {
	s := &Server{
		Name: "pty-a", Version: "1.0.0", Started: time.Now(),
		Sessions:   pty.NewManager(0),
		PublicAddr: "10.0.0.6:27004",
		RoutePath:  "/pty/abc",
	}
	rsp, err := s.CreateSession(context.Background(), &pb.CreateSessionReq{
		HostId: "host-1", Username: "admin", Role: "admin",
	})
	if err != nil {
		t.Fatalf("CreateSession 返回错误：%v", err)
	}
	if !rsp.Ok || rsp.SessionId == "" {
		t.Fatalf("会话未建立：%+v", rsp)
	}
	if rsp.BeaconKey == "" || rsp.OperatorToken == "" {
		t.Fatalf("缺少双侧凭证：%+v", rsp)
	}
	if rsp.BeaconKey == rsp.OperatorToken {
		t.Fatalf("双侧凭证不应相同")
	}
	if len(rsp.BeaconKey) != 32 {
		t.Fatalf("后门侧会话密钥应为 32 个十六进制字符，实际 %d 位", len(rsp.BeaconKey))
	}
	if rsp.WsAddr != "ws://10.0.0.6:27004/pty/abc" {
		t.Fatalf("终端地址不符：%q", rsp.WsAddr)
	}
	// 节点接入密钥不得出现在应答里
	if rsp.BeaconKey == "0123456789abcdef" || rsp.OperatorToken == "0123456789abcdef" {
		t.Fatalf("应答中不应出现节点接入密钥")
	}
}

// TestCreateSessionHonoursTTL 断言请求里的 ttl_seconds 覆盖默认配对窗口。
func TestCreateSessionHonoursTTL(t *testing.T) {
	m := pty.NewManager(0)
	s := &Server{
		Name: "pty-a", Version: "1.0.0", Started: time.Now(),
		Sessions: m, PublicAddr: "10.0.0.6:27004", RoutePath: "/pty/abc",
	}
	before := time.Now().Unix()
	rsp, err := s.CreateSession(context.Background(), &pb.CreateSessionReq{
		HostId: "host-1", Username: "admin", TtlSeconds: 120,
	})
	if err != nil || !rsp.Ok {
		t.Fatalf("CreateSession 失败：%v rsp=%+v", err, rsp)
	}
	if rsp.Expires < before+119 || rsp.Expires > before+121 {
		t.Fatalf("expires 未按 ttl_seconds 计算：before=%d expires=%d", before, rsp.Expires)
	}
	session, ok := m.Get(rsp.SessionId)
	if !ok {
		t.Fatalf("会话应存在")
	}
	if got := session.TTL; got != 120*time.Second {
		t.Fatalf("会话 TTL 不符：%v", got)
	}
}

// TestCreateSessionZeroTTLFallsBackToDefault 断言 ttl_seconds=0 取节点默认值。
func TestCreateSessionZeroTTLFallsBackToDefault(t *testing.T) {
	m := pty.NewManager(37 * time.Minute)
	s := &Server{
		Name: "pty-a", Version: "1.0.0", Started: time.Now(),
		Sessions: m, PublicAddr: "10.0.0.6:27004", RoutePath: "/pty/abc",
	}
	rsp, err := s.CreateSession(context.Background(), &pb.CreateSessionReq{HostId: "host-1"})
	if err != nil || !rsp.Ok {
		t.Fatalf("CreateSession 失败：%v rsp=%+v", err, rsp)
	}
	session, ok := m.Get(rsp.SessionId)
	if !ok || session.TTL != 37*time.Minute {
		t.Fatalf("ttl_seconds=0 应取节点默认值，实际 %v", session.TTL)
	}
}

// TestWsAddrKeepsExplicitScheme 断言已带 scheme 的对外地址不会被二次拼 ws://。
func TestWsAddrKeepsExplicitScheme(t *testing.T) {
	s := &Server{PublicAddr: "wss://pty.example.com", RoutePath: "/pty/abc"}
	if got := s.wsAddr(); got != "wss://pty.example.com/pty/abc" {
		t.Fatalf("wss 地址拼接错误：%q", got)
	}
}

// TestCloseSessionRemovesSession 断言关闭会话后凭证失效。
func TestCloseSessionRemovesSession(t *testing.T) {
	m := pty.NewManager(0)
	s := &Server{
		Name: "pty-a", Version: "1.0.0", Started: time.Now(),
		Sessions: m, PublicAddr: "10.0.0.6:27004", RoutePath: "/pty/abc",
	}
	rsp, err := s.CreateSession(context.Background(), &pb.CreateSessionReq{HostId: "host-1"})
	if err != nil {
		t.Fatalf("CreateSession 返回错误：%v", err)
	}
	if _, ok := m.Get(rsp.SessionId); !ok {
		t.Fatalf("会话应存在")
	}
	ack, err := s.CloseSession(context.Background(), &pb.SessionIdReq{SessionId: rsp.SessionId})
	if err != nil || !ack.Ok {
		t.Fatalf("CloseSession 失败：%v ack=%v", err, ack)
	}
	if _, ok := m.Get(rsp.SessionId); ok {
		t.Fatalf("会话应已回收")
	}
}
