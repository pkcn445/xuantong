package rpcserver

import (
	"bytes"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"xuantong/internal/httpworker/lateral"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

func TestLateralRPCLifecycle(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := model.AutoMigrate(db, model.EndpointModels()...); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.HostInfo{
		Id: "edge1", Caps: "lateral_parent_v1", OsType: "linux", RemoteIp: "10.0.0.5",
	}).Error; err != nil {
		t.Fatal(err)
	}
	mgr := lateral.NewManager(lateral.Options{
		DB: db, Secret: bytes.Repeat([]byte{7}, 32), PublicAddr: "127.0.0.1:27001",
		Route: "/lat/test",
	})
	t.Cleanup(mgr.Close)
	s := &Server{DB: db, Lateral: mgr}

	row, err := mgr.Create(&lateral.CreateRequest{
		ParentHostID: "edge1", LinkID: strings.Repeat("d4", 16),
		Transport: "tcp", Direction: "bind", TargetHost: "10.0.0.9", Port: 4444, OS: "linux",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	created := &pb.CreateLateralLinkRsp{Ok: true, LinkId: row.LinkId}
	list, err := s.ListLateralLinks(t.Context(), &pb.ListLateralLinksReq{})
	if err != nil || len(list.GetLinks()) != 1 {
		t.Fatalf("list: %v %+v", err, list)
	}
	if list.GetLinks()[0].GetState() != "pending" {
		t.Fatalf("state = %s", list.GetLinks()[0].GetState())
	}
	task, err := s.GetLateralTask(t.Context(), &pb.LateralLinkReq{LinkId: created.GetLinkId()})
	if err != nil || !task.GetOk() {
		t.Fatalf("task: %v %+v", err, task)
	}
	if !strings.HasPrefix(task.GetContent(), "xtl1|ws|") {
		t.Fatalf("content = %s", task.GetContent())
	}
	ack, err := s.RevokeLateralLink(t.Context(), &pb.LateralLinkReq{LinkId: created.GetLinkId()})
	if err != nil || !ack.GetOk() {
		t.Fatalf("revoke: %v %+v", err, ack)
	}
	list, _ = s.ListLateralLinks(t.Context(), &pb.ListLateralLinksReq{})
	if len(list.GetLinks()) != 1 || list.GetLinks()[0].GetState() != "closed" {
		t.Fatalf("closed list = %+v", list)
	}
}
