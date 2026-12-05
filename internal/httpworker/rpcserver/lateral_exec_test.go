package rpcserver

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"net/http/httptest"

	"xuantong/internal/httpworker/lateral"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

func lateralExecFixture(t *testing.T, parentOS string) (*Server, *fakeDataPlane, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := model.AutoMigrate(db, model.EndpointModels()...); err != nil {
		t.Fatal(err)
	}
	caps := "lateral_parent_v1,lateral_tcp_v1"
	if parentOS == "windows" {
		caps = "lateral_parent_v1,lateral_smb_v1"
	}
	if err := db.Create(&model.HostInfo{
		Id: "edge-" + parentOS, Caps: caps, OsType: parentOS, RemoteIp: "10.0.0.5",
	}).Error; err != nil {
		t.Fatal(err)
	}
	mgr := lateral.NewManager(lateral.Options{
		DB: db, Secret: bytes.Repeat([]byte{5}, 32), PublicAddr: "127.0.0.1:27001",
		Route: "/lat/exec-test",
	})
	t.Cleanup(mgr.Close)
	s := &Server{DB: db, Lateral: mgr}
	plane := newFakeDataPlane()
	srv := httptest.NewServer(plane)
	t.Cleanup(srv.Close)
	plane.addr = strings.TrimPrefix(srv.URL, "http://")

	leafDir := t.TempDir()
	s.GenerateArtifact = func(_ context.Context, _, _, _, _ string, _ map[string]string) (*generatedArtifact, error) {
		leafPath := leafDir + "/leaf.bin"
		if err := os.WriteFile(leafPath, []byte("LEAF-BYTES"), 0644); err != nil {
			return nil, err
		}
		return &generatedArtifact{Filename: "leaf.bin", SizeBytes: 10, SHA256: "leaf-sha", Path: leafPath, PayloadSalt: "ab"}, nil
	}
	return s, plane, db
}

func lateralExecReq(parent, technique, osName, transport, addr string) *pb.CreateLateralLinkReq {
	return &pb.CreateLateralLinkReq{
		ParentHostId: parent, LinkId: strings.Repeat("e8", 16),
		Transport: transport, Direction: "bind", TargetHost: "10.0.0.9", Port: 4444,
		Os: osName, Arch: "amd64", Technique: technique, Operator: "alice",
		Fileworker: "file-a", FileRpcAddr: "127.0.0.1:7920",
		FileMetaJson: `{"public_addr_beacon":"` + addr + `","routes":["r0","r1","r2","r3","/push","r5","r6"]}`,
		PushGrants: &pb.ArtifactPushGrants{
			BeaconAddr:          addr,
			TrojanCredential:    fakeCredential("trojan"),
			ShellcodeCredential: fakeCredential("shellcode"),
		},
	}
}

// TestCreateLateralExecMatrix 断言投递平台矩阵在请求侧被拒：
// psexec 只配 Windows+smb、ssh 只配 Linux+tcp、未知技术拒绝、非法 cleanup 拒绝。
func TestCreateLateralExecMatrix(t *testing.T) {
	s, plane, _ := lateralExecFixture(t, "linux")
	addr := planeAddr(t, plane)

	cases := []struct {
		name, technique, os, transport string
	}{
		{"psexec 打 Linux 目标", "psexec", "linux", "smb"},
		{"psexec 走 tcp", "psexec", "windows", "tcp"},
		{"ssh 打 Windows 目标", "ssh", "windows", "tcp"},
		{"ssh 走 smb", "ssh", "linux", "smb"},
		{"未知技术", "wmi", "windows", "smb"},
	}
	for _, tc := range cases {
		req := lateralExecReq("edge-linux", tc.technique, tc.os, tc.transport, addr)
		rsp, err := s.CreateLateralLink(context.Background(), req)
		if err != nil || rsp.GetOk() {
			t.Fatalf("%s 应被拒：%v %+v", tc.name, err, rsp)
		}
	}
	// 非法 cleanup。
	req := lateralExecReq("edge-linux", "ssh", "linux", "tcp", addr)
	req.ExecOptions = &pb.LateralExecOptions{Cleanup: "sometimes"}
	if rsp, _ := s.CreateLateralLink(context.Background(), req); rsp.GetOk() {
		t.Fatal("非法 cleanup 应被拒")
	}
	// 矩阵不符在父级侧也要被拒：Windows 父级请求 ssh。
	wreq := lateralExecReq("edge-windows", "ssh", "linux", "tcp", addr)
	if rsp, _ := s.CreateLateralLink(context.Background(), wreq); rsp.GetOk() {
		t.Fatal("Windows 父级请求 ssh 应被拒")
	}
}

// TestCreateLateralExecTempPush 断言自动投递时叶子字节双推：
// trojan 桶与 temp 桶各一份、temp_object_key 非空；manual 时 temp_object_key 为空。
func TestCreateLateralExecTempPush(t *testing.T) {
	s, plane, db := lateralExecFixture(t, "linux")
	addr := planeAddr(t, plane)

	req := lateralExecReq("edge-linux", "ssh", "linux", "tcp", addr)
	req.ExecOptions = &pb.LateralExecOptions{Cleanup: "full", SelfDelete: true}
	rsp, err := s.CreateLateralLink(context.Background(), req)
	if err != nil || !rsp.GetOk() {
		t.Fatalf("ssh 投递创建失败：%v %+v", err, rsp)
	}
	if rsp.GetTempObjectKey() == "" {
		t.Fatal("temp_object_key 为空")
	}
	if rsp.GetObjectKey() == "" {
		t.Fatal("trojan object_key 为空")
	}
	var row model.LateralLink
	if err := db.Where("link_id=?", rsp.GetLinkId()).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Technique != "ssh" || row.ObjectKey == "" {
		t.Fatalf("台账不符：%+v", row)
	}

	// manual：temp_object_key 必须为空（无二次推送）。
	req2 := lateralExecReq("edge-linux", "manual", "linux", "tcp", addr)
	req2.LinkId = strings.Repeat("f7", 16)
	rsp2, err := s.CreateLateralLink(context.Background(), req2)
	if err != nil || !rsp2.GetOk() {
		t.Fatalf("manual 创建失败：%v %+v", err, rsp2)
	}
	if rsp2.GetTempObjectKey() != "" {
		t.Fatal("manual 不应有 temp_object_key")
	}
}

// TestCreateLateralExecMissingTempGrant 断言自动投递缺 temp 凭据时回滚链路。
func TestCreateLateralExecMissingTempGrant(t *testing.T) {
	s, plane, db := lateralExecFixture(t, "linux")
	addr := planeAddr(t, plane)
	req := lateralExecReq("edge-linux", "ssh", "linux", "tcp", addr)
	req.PushGrants.ShellcodeCredential = ""
	rsp, err := s.CreateLateralLink(context.Background(), req)
	if err != nil || rsp.GetOk() {
		t.Fatalf("缺 temp 凭据应失败：%v %+v", err, rsp)
	}
	var n int64
	db.Model(&model.LateralLink{}).Where("link_id=?", req.GetLinkId()).Count(&n)
	if n != 0 {
		t.Fatal("失败后链路应被回滚删除")
	}
}
