package rpcserver

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"xuantong/internal/httpworker/hostmgr"
	"xuantong/internal/testutil"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

// newHostPageServer 装配一个带若干主机的测试节点。
//
// online 为真的主机带活跃会话（在线判定看内存会话，不看库里的 alive_time）。
func newHostPageServer(t *testing.T, hosts []model.HostInfo, online map[string]bool) *Server {
	t.Helper()
	testutil.OpenDB(t, filepath.Join(t.TempDir(), "worker.db"))
	if err := model.AutoMigrate(model.DB, model.EndpointModels()...); err != nil {
		t.Fatalf("迁移测试库失败：%v", err)
	}
	for i := range hosts {
		if err := model.DB.Create(&hosts[i]).Error; err != nil {
			t.Fatalf("写入主机失败：%v", err)
		}
	}
	mgr := hostmgr.New()
	for id, on := range online {
		if !on {
			continue
		}
		key := []byte("0123456789abcdef0123456789abcdef")
		mgr.PutPending(id, key)
		mgr.PromoteSession(id, key, 300, 0)
	}
	return &Server{Hosts: mgr, DB: model.DB}
}

// hostIDs 取回应答里的主机标识序列。
func hostIDs(rsp *pb.ListHostsRsp) []string {
	out := make([]string, 0, len(rsp.GetHosts()))
	for _, h := range rsp.GetHosts() {
		out = append(out, h.GetId())
	}
	return out
}

// TestListHostsPagedSplitsPages 断言分页把主机切成若干页，且每页不超过上限。
func TestListHostsPagedSplitsPages(t *testing.T) {
	var hosts []model.HostInfo
	online := map[string]bool{}
	for i := 0; i < 7; i++ {
		id := fmt.Sprintf("h%02d", i)
		hosts = append(hosts, model.HostInfo{
			Id: id, Hostname: id, LocalIp: fmt.Sprintf("10.0.0.%d", i+1),
			AliveTime: int64(1000 + i), SleepTime: "300",
		})
		online[id] = i%2 == 0
	}
	s := newHostPageServer(t, hosts, online)

	rsp, err := s.ListHostsPaged(context.Background(), &pb.ListHostsReq{Limit: 3})
	if err != nil {
		t.Fatalf("ListHostsPaged 返回错误：%v", err)
	}
	if len(rsp.GetHosts()) != 3 {
		t.Fatalf("首页返回 %d 条，期望 3 条", len(rsp.GetHosts()))
	}
	if rsp.GetTotal() != 7 || rsp.GetAll() != 7 {
		t.Fatalf("统计不符：total=%d all=%d，期望 7/7", rsp.GetTotal(), rsp.GetAll())
	}
	if rsp.GetOnline() != 4 || rsp.GetOffline() != 3 {
		t.Fatalf("在线统计不符：online=%d offline=%d，期望 4/3", rsp.GetOnline(), rsp.GetOffline())
	}
	// 最近心跳倒序
	if got := hostIDs(rsp); got[0] != "h06" || got[2] != "h04" {
		t.Fatalf("排序不符：%v", got)
	}

	rsp, err = s.ListHostsPaged(context.Background(), &pb.ListHostsReq{Limit: 3, Offset: 6})
	if err != nil {
		t.Fatalf("ListHostsPaged 返回错误：%v", err)
	}
	if got := hostIDs(rsp); len(got) != 1 || got[0] != "h00" {
		t.Fatalf("末页内容不符：%v", got)
	}

	// 越界的页码返回空页，但统计照常
	rsp, err = s.ListHostsPaged(context.Background(), &pb.ListHostsReq{Limit: 3, Offset: 99})
	if err != nil {
		t.Fatalf("ListHostsPaged 返回错误：%v", err)
	}
	if len(rsp.GetHosts()) != 0 || rsp.GetTotal() != 7 {
		t.Fatalf("越界页返回 %d 条、total=%d，期望 0 条、total=7", len(rsp.GetHosts()), rsp.GetTotal())
	}
}

// TestListHostsPagedDefaultAndCap 断言缺省页大小为 20、单页上限为 200。
func TestListHostsPagedDefaultAndCap(t *testing.T) {
	var hosts []model.HostInfo
	for i := 0; i < 210; i++ {
		hosts = append(hosts, model.HostInfo{
			Id: fmt.Sprintf("h%03d", i), Hostname: "host",
			AliveTime: int64(1000 + i), SleepTime: "300",
		})
	}
	s := newHostPageServer(t, hosts, nil)

	rsp, err := s.ListHostsPaged(context.Background(), &pb.ListHostsReq{})
	if err != nil {
		t.Fatalf("ListHostsPaged 返回错误：%v", err)
	}
	if len(rsp.GetHosts()) != 20 {
		t.Fatalf("缺省页返回 %d 条，期望 20 条", len(rsp.GetHosts()))
	}

	rsp, err = s.ListHostsPaged(context.Background(), &pb.ListHostsReq{Limit: 1000})
	if err != nil {
		t.Fatalf("ListHostsPaged 返回错误：%v", err)
	}
	if len(rsp.GetHosts()) != 200 {
		t.Fatalf("超限页返回 %d 条，期望按上限截断为 200 条", len(rsp.GetHosts()))
	}
}

// TestListHostsPagedKeywordFilter 断言关键字过滤命中，且统计跟着关键字走。
func TestListHostsPagedKeywordFilter(t *testing.T) {
	hosts := []model.HostInfo{
		{Id: "h1", Hostname: "alpha", LocalIp: "10.0.0.1", Username: "root", Remark: "生产库"},
		{Id: "h2", Hostname: "beta", LocalIp: "10.0.0.2", Username: "www", Remark: "测试机"},
		{Id: "h3", Hostname: "gamma", RemoteIp: "203.0.113.9", Username: "ubuntu"},
	}
	s := newHostPageServer(t, hosts, nil)

	rsp, err := s.ListHostsPaged(context.Background(), &pb.ListHostsReq{Keyword: "10.0.0"})
	if err != nil {
		t.Fatalf("ListHostsPaged 返回错误：%v", err)
	}
	if got := hostIDs(rsp); len(got) != 2 {
		t.Fatalf("按 IP 过滤返回 %v，期望两台", got)
	}
	if rsp.GetTotal() != 2 || rsp.GetAll() != 2 {
		t.Fatalf("统计不符：total=%d all=%d，期望 2/2", rsp.GetTotal(), rsp.GetAll())
	}

	rsp, err = s.ListHostsPaged(context.Background(), &pb.ListHostsReq{Keyword: "生产"})
	if err != nil {
		t.Fatalf("ListHostsPaged 返回错误：%v", err)
	}
	if got := hostIDs(rsp); len(got) != 1 || got[0] != "h1" {
		t.Fatalf("按备注过滤返回 %v，期望 h1", got)
	}

	// 关键字命中时，统计条只算命中集合
	rsp, err = s.ListHostsPaged(context.Background(), &pb.ListHostsReq{Keyword: "beta"})
	if err != nil {
		t.Fatalf("ListHostsPaged 返回错误：%v", err)
	}
	if rsp.GetAll() != 1 || rsp.GetTotal() != 1 {
		t.Fatalf("统计不符：all=%d total=%d，期望 1/1", rsp.GetAll(), rsp.GetTotal())
	}
}

// TestListHostsPagedKeywordWildcardLiteral 断言关键字里的 % 与 _ 按字面匹配。
func TestListHostsPagedKeywordWildcardLiteral(t *testing.T) {
	hosts := []model.HostInfo{
		{Id: "h1", Hostname: "plain"},
		{Id: "h2", Hostname: "has%percent"},
	}
	s := newHostPageServer(t, hosts, nil)

	rsp, err := s.ListHostsPaged(context.Background(), &pb.ListHostsReq{Keyword: "%"})
	if err != nil {
		t.Fatalf("ListHostsPaged 返回错误：%v", err)
	}
	if got := hostIDs(rsp); len(got) != 1 || got[0] != "h2" {
		t.Fatalf("通配符未按字面匹配：%v", got)
	}
}

// TestListHostsPagedStatusFilter 断言状态过滤按内存会话判定在线。
//
// 库里 alive_time 是新的，但没有活跃会话的主机必须算离线——这正是
// 惰性恢复会话的口径。
func TestListHostsPagedStatusFilter(t *testing.T) {
	hosts := []model.HostInfo{
		{Id: "h1", Hostname: "live", AliveTime: time.Now().Unix(), SleepTime: "300"},
		{Id: "h2", Hostname: "stale", AliveTime: time.Now().Unix(), SleepTime: "300"},
	}
	s := newHostPageServer(t, hosts, map[string]bool{"h1": true})

	rsp, err := s.ListHostsPaged(context.Background(), &pb.ListHostsReq{Status: "online"})
	if err != nil {
		t.Fatalf("ListHostsPaged 返回错误：%v", err)
	}
	if got := hostIDs(rsp); len(got) != 1 || got[0] != "h1" {
		t.Fatalf("在线过滤返回 %v，期望 h1", got)
	}
	if rsp.GetOnline() != 1 || rsp.GetOffline() != 1 {
		t.Fatalf("在线统计不符：online=%d offline=%d，期望 1/1", rsp.GetOnline(), rsp.GetOffline())
	}
	if rsp.GetAll() != 2 {
		t.Fatalf("all=%d，期望 2（状态过滤不改变关键字口径的总量）", rsp.GetAll())
	}

	rsp, err = s.ListHostsPaged(context.Background(), &pb.ListHostsReq{Status: "offline"})
	if err != nil {
		t.Fatalf("ListHostsPaged 返回错误：%v", err)
	}
	if got := hostIDs(rsp); len(got) != 1 || got[0] != "h2" {
		t.Fatalf("离线过滤返回 %v，期望 h2", got)
	}
}

// TestListHostsPagedTotalFollowsStatus 断言 total 是关键字与状态共同命中的条数。
func TestListHostsPagedTotalFollowsStatus(t *testing.T) {
	hosts := []model.HostInfo{
		{Id: "h1", AliveTime: time.Now().Unix(), SleepTime: "300"},
		{Id: "h2", AliveTime: time.Now().Unix(), SleepTime: "300"},
	}
	s := newHostPageServer(t, hosts, map[string]bool{"h1": true})

	rsp, err := s.ListHostsPaged(context.Background(), &pb.ListHostsReq{Status: "online"})
	if err != nil {
		t.Fatalf("ListHostsPaged 返回错误：%v", err)
	}
	if rsp.GetTotal() != 1 {
		t.Fatalf("total=%d，期望 1（命中条数含状态过滤）", rsp.GetTotal())
	}
	if rsp.GetAll() != 2 {
		t.Fatalf("all=%d，期望 2（台主机数只跟关键字）", rsp.GetAll())
	}
}
