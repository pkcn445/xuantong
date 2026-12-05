package lateral

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"xuantong/pkg/model"
	sdklateral "xuantong/sdk/lateral"
)

func testManager(t *testing.T) (*Manager, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := model.AutoMigrate(db, model.EndpointModels()...); err != nil {
		t.Fatal(err)
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "2")
		_, _ = w.Write([]byte("ok"))
	})
	m := NewManager(Options{
		DB: db, Secret: bytes.Repeat([]byte{0x42}, 32), PublicAddr: "127.0.0.1:27001",
		Route: "/lat/abcdef", Control: handler,
	})
	t.Cleanup(m.Close)
	return m, db
}

func TestManagerCreateAndTask(t *testing.T) {
	m, db := testManager(t)
	parent := model.HostInfo{Id: "edge1", Caps: "lateral_parent_v1", OsType: "linux", RemoteIp: "10.0.0.5"}
	if err := db.Create(&parent).Error; err != nil {
		t.Fatal(err)
	}
	row, err := m.Create(&CreateRequest{
		ParentHostID: "edge1", LinkID: strings.Repeat("a1", 16),
		Transport: "tcp", Direction: "bind", TargetHost: "10.0.0.9", Port: 4444, OS: "linux",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if row.ParentAddr != "10.0.0.9:4444" || row.LeafAddr != ":4444" {
		t.Fatalf("地址不对：%q / %q", row.ParentAddr, row.LeafAddr)
	}
	content, err := m.GetTask(row.LinkId)
	if err != nil {
		t.Fatalf("get task: %v", err)
	}
	if !strings.HasPrefix(content, "xtl1|ws|ws://127.0.0.1:27001/lat/abcdef?link=") {
		t.Fatalf("任务内容不对：%s", content)
	}
	if strings.Contains(content, "|tcp|bind|10.0.0.9:4444|") == false {
		t.Fatalf("任务内容缺传输/方向/地址：%s", content)
	}
}

func TestRelayServesControlHTTP(t *testing.T) {
	m, db := testManager(t)
	parent := model.HostInfo{Id: "edge1", Caps: "lateral_parent_v1", OsType: "linux", RemoteIp: "10.0.0.5"}
	if err := db.Create(&parent).Error; err != nil {
		t.Fatal(err)
	}
	row, err := m.Create(&CreateRequest{
		ParentHostID: "edge1", LinkID: strings.Repeat("b2", 16),
		Transport: "tcp", Direction: "bind", TargetHost: "10.0.0.9", Port: 4444, OS: "linux",
	})
	if err != nil {
		t.Fatal(err)
	}
	key, err := m.linkKey(row.LinkId)
	if err != nil {
		t.Fatal(err)
	}
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	attached := make(chan error, 1)
	go func() { attached <- m.attachRelay(serverConn, row.LinkId, "edge1") }()

	link, err := sdklateral.NewClient(clientConn, sdklateral.Config{
		LinkID: row.LinkId, LinkKey: key, Transport: "tcp", Direction: "bind",
		BeaconID: "leaf1", ConnectTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("client handshake: %v", err)
	}
	if err := <-attached; err != nil {
		t.Fatalf("attach: %v", err)
	}
	stream, err := link.OpenStream(sdklateral.PurposeControl, "")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	req, _ := http.NewRequest("GET", "http://lateral/", nil)
	req.Header.Set("Connection", "close")
	if err := req.Write(stream); err != nil {
		t.Fatalf("write request: %v", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(stream), req)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || string(body) != "ok" {
		t.Fatalf("响应不对：%d %q", resp.StatusCode, body)
	}
	_ = link.Close()
}

func TestApplyHostBindsLink(t *testing.T) {
	m, db := testManager(t)
	parent := model.HostInfo{Id: "edge1", Caps: "lateral_parent_v1", OsType: "linux", RemoteIp: "10.0.0.5"}
	if err := db.Create(&parent).Error; err != nil {
		t.Fatal(err)
	}
	row, err := m.Create(&CreateRequest{
		ParentHostID: "edge1", LinkID: strings.Repeat("c3", 16),
		Transport: "tcp", Direction: "bind", TargetHost: "10.0.0.9", Port: 4444, OS: "linux",
	})
	if err != nil {
		t.Fatal(err)
	}
	info := &model.HostInfo{Id: "leaf1", RemoteIp: "127.0.0.1"}
	if err := m.ApplyHost(info, row.LinkId); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if info.RemoteIp != "10.0.0.5" {
		t.Fatalf("remote ip = %q", info.RemoteIp)
	}
	if !strings.Contains(info.LateralJSON, row.LinkId) || !strings.Contains(info.LateralJSON, `"depth":1`) {
		t.Fatalf("lateral json = %s", info.LateralJSON)
	}
	var got model.LateralLink
	if err := db.Where("link_id=?", row.LinkId).First(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.ChildHostId != "leaf1" || got.State != stateActive {
		t.Fatalf("row = %+v", got)
	}
}

func TestRevokeByHostCascades(t *testing.T) {
	m, db := testManager(t)
	parent := model.HostInfo{Id: "edge1", Caps: "lateral_parent_v1", OsType: "linux"}
	child := model.HostInfo{Id: "leaf1"}
	if err := db.Create(&parent).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&child).Error; err != nil {
		t.Fatal(err)
	}
	row, err := m.Create(&CreateRequest{
		ParentHostID: "edge1", LinkID: strings.Repeat("e5", 16),
		Transport: "tcp", Direction: "bind", TargetHost: "10.0.0.9", Port: 4444, OS: "linux",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.ApplyHost(&model.HostInfo{Id: "leaf1"}, row.LinkId); err != nil {
		t.Fatal(err)
	}
	m.RevokeByHost("edge1")
	var got model.LateralLink
	if err := db.Where("link_id=?", row.LinkId).First(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got.State != stateOrphaned {
		t.Fatalf("父级移除后状态应为 orphaned，实际 %s", got.State)
	}
	var childHost model.HostInfo
	if err := db.Where("id=?", "leaf1").First(&childHost).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(childHost.LateralJSON, `"state":"orphaned"`) {
		t.Fatalf("子 host 的 lateral_json 未标记 orphaned：%s", childHost.LateralJSON)
	}
}

func (m *Manager) linkKeyForTest(linkID string) string {
	k, _ := m.linkKey(linkID)
	return k
}
