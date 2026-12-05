package rpcserver

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"xuantong/internal/httpworker/hostmgr"
	"xuantong/internal/testutil"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/workersdk"
)

// TestGetStatusReturnsMetaJSON 断言 GetStatus 返回添加节点所需的公开端点信息。
func TestGetStatusReturnsMetaJSON(t *testing.T) {
	routes := []string{"/http/a", "/http/b", "/http/c", "/http/d", "/http/e", "/http/f"}
	s := &Server{
		Name:       "node-a",
		Version:    "2.0.0",
		Started:    time.Now(),
		Hosts:      hostmgr.New(),
		PublicAddr: "1.2.3.4:27001",
		Routes:     routes,
	}

	st, err := s.GetStatus(context.Background(), &pb.Empty{})
	if err != nil {
		t.Fatalf("GetStatus 返回错误：%v", err)
	}
	if st.Kind != "listener" || st.Spec != "http/v1" {
		t.Fatalf("身份信息不符：kind=%q spec=%q", st.Kind, st.Spec)
	}
	meta := workersdk.ParseHttpMeta(st.MetaJson)
	if meta.PublicAddr != "1.2.3.4:27001" {
		t.Fatalf("public_addr 不符：%q", meta.PublicAddr)
	}
	if len(meta.Routes) != len(routes) {
		t.Fatalf("routes 条数不符：%d != %d", len(meta.Routes), len(routes))
	}
	if !json.Valid([]byte(st.DetailJson)) {
		t.Fatalf("detail_json 不是合法 JSON：%q", st.DetailJson)
	}
	var detail struct {
		System map[string]any `json:"system"`
	}
	if err := json.Unmarshal([]byte(st.DetailJson), &detail); err != nil || detail.System == nil {
		t.Fatalf("detail_json 缺少 system：%q err=%v", st.DetailJson, err)
	}
	if _, ok := detail.System["cpu_cores"]; !ok {
		t.Fatalf("系统摘要缺少 cpu_cores：%+v", detail.System)
	}
}

// TestGetStatusMetaTracksModConfig 断言修改公开地址后 GetStatus 立即返回新地址。
func TestGetStatusMetaTracksModConfig(t *testing.T) {
	s := &Server{Hosts: hostmgr.New(), PublicAddr: "1.1.1.1:27001"}
	if _, err := s.ModConfig(context.Background(), &pb.ModConfigReq{PublicAddr: "2.2.2.2:27001"}); err != nil {
		t.Fatalf("ModConfig 返回错误：%v", err)
	}
	st, err := s.GetStatus(context.Background(), &pb.Empty{})
	if err != nil {
		t.Fatalf("GetStatus 返回错误：%v", err)
	}
	if got := workersdk.ParseHttpMeta(st.MetaJson).PublicAddr; got != "2.2.2.2:27001" {
		t.Fatalf("meta_json 未跟随 ModConfig：%q", got)
	}
}

// TestModConfigPersistsPublicAddr 断言地址变更先落盘、成功后才更新内存；
// 落盘失败时保留旧地址并以 Ack 失败回传（重启后不回退到旧值）。
func TestModConfigPersistsPublicAddr(t *testing.T) {
	s := &Server{Hosts: hostmgr.New(), PublicAddr: "1.1.1.1:27001"}
	var saved string
	s.Persist = func(addr string) error { saved = addr; return nil }

	ack, err := s.ModConfig(context.Background(), &pb.ModConfigReq{PublicAddr: "2.2.2.2:27001"})
	if err != nil || !ack.Ok {
		t.Fatalf("ModConfig 失败：ack=%+v err=%v", ack, err)
	}
	if saved != "2.2.2.2:27001" {
		t.Fatalf("未写回本地配置：%q", saved)
	}
	if got := s.publicAddr(); got != "2.2.2.2:27001" {
		t.Fatalf("内存地址 = %q，期望 2.2.2.2:27001", got)
	}

	// 落盘失败：保留旧地址，并以 Ack 失败回传
	s.Persist = func(string) error { return errors.New("磁盘只读") }
	ack, err = s.ModConfig(context.Background(), &pb.ModConfigReq{PublicAddr: "3.3.3.3:27001"})
	if err != nil {
		t.Fatalf("ModConfig 不应返回 gRPC 错误：%v", err)
	}
	if ack.Ok {
		t.Fatal("落盘失败时应返回 ok=false")
	}
	if got := s.publicAddr(); got != "2.2.2.2:27001" {
		t.Fatalf("落盘失败后内存地址被改动：%q", got)
	}
}

// TestListHostsReturnsCurrentProcess 断言 ListHosts 透出后门上报的 PID，
// 且不覆盖 process（0xA2 进程列表缓存）字段。
func TestListHostsReturnsCurrentProcess(t *testing.T) {
	testutil.OpenDB(t, filepath.Join(t.TempDir(), "worker.db"))
	if err := model.AutoMigrate(model.DB, model.EndpointModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	if err := model.DB.Create(&model.HostInfo{
		Id: "h1", Hostname: "smoke", CurrentProcess: "4820",
		AliveTime: time.Now().Unix(), SleepTime: "300",
	}).Error; err != nil {
		t.Fatalf("写入主机失败：%v", err)
	}
	s := &Server{Hosts: hostmgr.New(), DB: model.DB}
	list, err := s.ListHosts(context.Background(), &pb.Empty{})
	if err != nil {
		t.Fatalf("ListHosts 返回错误：%v", err)
	}
	if len(list.Hosts) != 1 {
		t.Fatalf("主机数 = %d，期望 1", len(list.Hosts))
	}
	if list.Hosts[0].CurrentProcess != "4820" {
		t.Fatalf("current_process = %q，期望 4820", list.Hosts[0].CurrentProcess)
	}
}

// TestToProtoCaps 断言主机能力字段经 GetHostInfo/ListHosts 透出。
func TestToProtoCaps(t *testing.T) {
	s := &Server{Hosts: hostmgr.New()}
	msg := s.toProto(model.HostInfo{Id: "host-1", Caps: "proc_inject_v1"})
	if msg.Caps != "proc_inject_v1" {
		t.Fatalf("caps = %q", msg.Caps)
	}
}

// TestGetHostInfoReturnsProcessSnapshotFields 断言 process_json/process_at 透出。
func TestGetHostInfoReturnsProcessSnapshotFields(t *testing.T) {
	testutil.OpenDB(t, filepath.Join(t.TempDir(), "worker.db"))
	if err := model.AutoMigrate(model.DB, model.EndpointModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	if err := model.DB.Create(&model.HostInfo{
		Id: "h1", Hostname: "smoke", AliveTime: time.Now().Unix(), SleepTime: "300",
	}).Error; err != nil {
		t.Fatalf("写入主机失败：%v", err)
	}
	raw := `{"version":2,"entries":[{"pid":4,"name":"System"}]}`
	if err := model.DB.Model(&model.HostInfo{}).Where("id=?", "h1").Updates(map[string]interface{}{
		"process":      "4,System ",
		"process_json": raw,
		"process_at":   int64(1760000000123),
	}).Error; err != nil {
		t.Fatalf("写入进程缓存失败：%v", err)
	}
	s := &Server{Hosts: hostmgr.New(), DB: model.DB}
	msg, err := s.GetHostInfo(context.Background(), &pb.HostIdReq{HostId: "h1"})
	if err != nil {
		t.Fatalf("GetHostInfo 返回错误：%v", err)
	}
	if msg.Process != "4,System " || msg.ProcessJson != raw || msg.ProcessAt != 1760000000123 {
		t.Fatalf("进程快照字段 = process:%q json:%q at:%d", msg.Process, msg.ProcessJson, msg.ProcessAt)
	}
}

// TestListHostsOfflineAfterSessionPruned 断言会话被淘汰后主机列表里该主机显示为离线。
func TestListHostsOfflineAfterSessionPruned(t *testing.T) {
	testutil.OpenDB(t, filepath.Join(t.TempDir(), "worker.db"))
	if err := model.AutoMigrate(model.DB, model.EndpointModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	if err := model.DB.Create(&model.HostInfo{
		Id: "h1", Hostname: "smoke", AliveTime: time.Now().Unix(), SleepTime: "10",
	}).Error; err != nil {
		t.Fatalf("写入主机失败：%v", err)
	}
	hosts := hostmgr.New()
	key := []byte("0123456789abcdef0123456789abcdef")
	hosts.PutPending("h1", key)
	hosts.PromoteSession("h1", key, 10, 0)

	s := &Server{Hosts: hosts, DB: model.DB}
	list, err := s.ListHosts(context.Background(), &pb.Empty{})
	if err != nil {
		t.Fatalf("ListHosts 返回错误：%v", err)
	}
	if len(list.Hosts) != 1 || !list.Hosts[0].Online {
		t.Fatalf("刚上线的主机应在线: %+v", list.Hosts)
	}

	// 让会话过期：存活期到期后会话被淘汰
	if !hosts.ExpireSession("h1") {
		t.Fatal("无法让会话到期")
	}
	list, err = s.ListHosts(context.Background(), &pb.Empty{})
	if err != nil {
		t.Fatalf("ListHosts 返回错误：%v", err)
	}
	if len(list.Hosts) != 1 {
		t.Fatalf("主机数 = %d，期望 1", len(list.Hosts))
	}
	if list.Hosts[0].Online {
		t.Fatal("会话被淘汰后主机应显示为离线")
	}
}
