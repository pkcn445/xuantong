package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/internal/master/registry"
	pb "xuantong/sdk/proto"
)

// hostTreeFake 是会话树用的假监听器：可模拟主机、链路、链路方法未实现或读取失败。
type hostTreeFake struct {
	pb.UnimplementedListenerWorkerServiceServer

	hosts   []*pb.HostInfoMsg
	links   []*pb.LateralLinkMsg
	noLinks bool
	linkErr error
}

func (f *hostTreeFake) ListHosts(context.Context, *pb.Empty) (*pb.HostList, error) {
	return &pb.HostList{Hosts: f.hosts}, nil
}

func (f *hostTreeFake) ListLateralLinks(context.Context, *pb.ListLateralLinksReq) (*pb.LateralLinkList, error) {
	if f.noLinks {
		return nil, status.Error(codes.Unimplemented, "未实现横向链路方法")
	}
	if f.linkErr != nil {
		return nil, f.linkErr
	}
	return &pb.LateralLinkList{Links: f.links}, nil
}

func (f *hostTreeFake) GetHostInfo(_ context.Context, req *pb.HostIdReq) (*pb.HostInfoMsg, error) {
	for _, host := range f.hosts {
		if host.GetId() == req.GetHostId() {
			return host, nil
		}
	}
	return nil, status.Error(codes.NotFound, "host not found")
}

var hostTreeTestSeq atomic.Int64

// setupHostTreeTest 装一个监听器节点并返回 handler 与节点名。
func setupHostTreeTest(t *testing.T, fake *hostTreeFake) (*Handler, string) {
	t.Helper()
	h := setupAPITest(t)
	addr := startInjectListenerServer(t, fake)
	name := fmt.Sprintf("tree-%d", hostTreeTestSeq.Add(1))
	if err := h.Registry.AddNode(registry.KindListener, name, addr, apiTestKey,
		`{"public_addr":"9.9.9.9:27001"}`, "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加监听器节点失败：%v", err)
	}
	return h, name
}

// hostTreeTestResp 是会话树应答的测试视图。
type hostTreeTestResp struct {
	Code      int            `json:"code"`
	Message   string         `json:"message"`
	Data      []*sessionHost `json:"data"`
	Total     int64          `json:"total"`
	All       int64          `json:"all"`
	Online    int64          `json:"online"`
	Offline   int64          `json:"offline"`
	Direct    int64          `json:"direct"`
	Lateral   int64          `json:"lateral"`
	MaxDepth  int            `json:"max_depth"`
	Page      int            `json:"page"`
	PageSize  int            `json:"page_size"`
	PageHosts int            `json:"page_hosts"`
	Truncated bool           `json:"truncated"`
	Degraded  bool           `json:"degraded"`
}

func callHostTree(t *testing.T, h *Handler, worker, extraQuery string) (string, hostTreeTestResp) {
	t.Helper()
	target := "/api/v1/c2/host/tree?worker=" + url.QueryEscape(worker) + extraQuery
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", target, nil)
	c.Set("role", "admin")
	c.Set("username", "admin")
	h.HostTree(c)

	var resp hostTreeTestResp
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("应答不是合法 JSON：%v（%s）", err, w.Body.String())
	}
	return w.Body.String(), resp
}

func findSessionNode(roots []*sessionHost, id string) *sessionHost {
	for _, root := range roots {
		if root == nil {
			continue
		}
		if root.Id == id {
			return root
		}
		if found := findSessionNode(root.Children, id); found != nil {
			return found
		}
	}
	return nil
}

func lateralParentHost() *pb.HostInfoMsg {
	return &pb.HostInfoMsg{
		Id: "parent-1", Hostname: "edge", OsType: "windows", LocalIp: "10.0.0.5",
		Online: true, AliveTime: 200,
	}
}

func lateralChildHost(id, linkID, parentAddr, direction string) *pb.HostInfoMsg {
	return &pb.HostInfoMsg{
		Id: id, Hostname: "leaf-" + id, OsType: "windows", LocalIp: "未知",
		Online: true, AliveTime: 100,
		Lateral: &pb.LateralInfo{
			LinkId: linkID, ParentHostId: "parent-1", RootHostId: "parent-1",
			Depth: 1, Transport: "smb", Direction: direction,
			ParentAddr: parentAddr, State: "active",
		},
	}
}

// TestHostTreeGroupsLateralChildren 断言父级与内网子级被还原成一棵树，
// 并带上父级摘要、链路技术与入口地址。
func TestHostTreeGroupsLateralChildren(t *testing.T) {
	fake := &hostTreeFake{
		hosts: []*pb.HostInfoMsg{
			lateralParentHost(),
			lateralChildHost("child-1", "link-1", `\\192.168.124.47\pipe\x1`, "bind"),
			lateralChildHost("child-2", "link-2", `\\192.168.124.47\pipe\x2`, "bind"),
			{Id: "direct-2", Hostname: "standalone", OsType: "linux", LocalIp: "10.0.0.9", Online: true},
		},
		links: []*pb.LateralLinkMsg{
			{LinkId: "link-1", ParentHostId: "parent-1", ChildHostId: "child-1",
				Transport: "smb", Direction: "bind", Technique: "psexec", State: "active",
				ParentAddr: `\\192.168.124.47\pipe\x1`},
			{LinkId: "link-2", ParentHostId: "parent-1", ChildHostId: "child-2",
				Transport: "smb", Direction: "bind", Technique: "manual", State: "active",
				ParentAddr: `\\192.168.124.47\pipe\x2`},
		},
	}
	h, worker := setupHostTreeTest(t, fake)
	_, resp := callHostTree(t, h, worker, "")
	if resp.Code != 200 {
		t.Fatalf("会话树应成功：%+v", resp)
	}
	if len(resp.Data) != 2 {
		t.Fatalf("应有两个入口根：%+v", resp.Data)
	}
	parent := findSessionNode(resp.Data, "parent-1")
	if parent == nil {
		t.Fatalf("父级未出现在根上：%+v", resp.Data)
	}
	if parent.Entry != "direct" || parent.Context {
		t.Fatalf("父级应为直连命中：%+v", parent)
	}
	if len(parent.Children) != 2 {
		t.Fatalf("父级应有两个内网子级：%+v", parent.Children)
	}
	child := findSessionNode(parent.Children, "child-1")
	if child == nil {
		t.Fatalf("子级未挂到父级下：%+v", parent.Children)
	}
	if child.Entry != "lateral" || child.LateralParent == nil || child.LateralParent.Hostname != "edge" {
		t.Fatalf("子级缺少入口/父级摘要：%+v", child)
	}
	if child.LateralLink == nil || child.LateralLink.Technique != "psexec" {
		t.Fatalf("子级缺少链路技术：%+v", child.LateralLink)
	}
	if child.EntryAddr != "192.168.124.47" {
		t.Fatalf("入口地址应解析为 UNC 主机：%q", child.EntryAddr)
	}
	if resp.All != 4 || resp.Online != 4 || resp.Direct != 2 || resp.Lateral != 2 ||
		resp.MaxDepth != 1 || resp.Total != 2 || resp.PageHosts != 4 {
		t.Fatalf("统计不符：%+v", resp)
	}
}

// TestHostTreePaginatesRoots 断言分页单位是入口根：父级与子级不拆开。
func TestHostTreePaginatesRoots(t *testing.T) {
	hosts := []*pb.HostInfoMsg{
		{Id: "root-1", Hostname: "r1", Online: true, AliveTime: 300},
		{Id: "root-2", Hostname: "r2", Online: true, AliveTime: 200},
		{Id: "root-3", Hostname: "r3", Online: true, AliveTime: 100},
	}
	child := lateralChildHost("child-1", "link-1", `\\10.0.0.9\pipe\x`, "bind")
	child.Lateral.ParentHostId = "root-1"
	child.Lateral.RootHostId = "root-1"
	hosts = append(hosts, child)
	fake := &hostTreeFake{hosts: hosts, noLinks: true}
	h, worker := setupHostTreeTest(t, fake)
	_, first := callHostTree(t, h, worker, "&page=1&page_size=2")
	if first.Total != 3 || len(first.Data) != 2 {
		t.Fatalf("第一页应返回两个根、总数三个：%+v", first)
	}
	if first.PageHosts != 3 {
		t.Fatalf("第一页应包含 root-1 的子级：%+v", first)
	}
	if findSessionNode(first.Data, "child-1") == nil {
		t.Fatalf("子级应跟随父级出现在同一页：%+v", first.Data)
	}
	_, second := callHostTree(t, h, worker, "&page=2&page_size=2")
	if len(second.Data) != 1 || second.Data[0].Id != "root-3" {
		t.Fatalf("第二页应只剩 root-3：%+v", second.Data)
	}
}

// TestHostTreeKeywordKeepsAncestorChain 断言关键字只命中子级时保留父级路径，
// 并裁掉未命中的兄弟分支。
func TestHostTreeKeywordKeepsAncestorChain(t *testing.T) {
	child1 := lateralChildHost("child-1", "link-1", `\\10.0.0.9\pipe\x1`, "bind")
	child1.Hostname = "find-me"
	child2 := lateralChildHost("child-2", "link-2", `\\10.0.0.9\pipe\x2`, "bind")
	fake := &hostTreeFake{
		hosts: []*pb.HostInfoMsg{lateralParentHost(), child1, child2},
		links: []*pb.LateralLinkMsg{
			{LinkId: "link-1", ParentHostId: "parent-1", ChildHostId: "child-1", Transport: "smb", Direction: "bind", Technique: "psexec"},
			{LinkId: "link-2", ParentHostId: "parent-1", ChildHostId: "child-2", Transport: "smb", Direction: "bind", Technique: "psexec"},
		},
	}
	h, worker := setupHostTreeTest(t, fake)
	_, resp := callHostTree(t, h, worker, "&keyword=find-me")
	if len(resp.Data) != 1 || resp.Data[0].Id != "parent-1" {
		t.Fatalf("应保留父级作为路径根：%+v", resp.Data)
	}
	root := resp.Data[0]
	if !root.Context || root.Matched {
		t.Fatalf("父级应标记为路径（context）：%+v", root)
	}
	if len(root.Children) != 1 || root.Children[0].Id != "child-1" {
		t.Fatalf("未命中的兄弟应被裁掉：%+v", root.Children)
	}
	if !root.Children[0].Matched || root.Children[0].Context {
		t.Fatalf("命中的子级应标记 matched：%+v", root.Children[0])
	}
	if resp.All != 1 || resp.Total != 1 {
		t.Fatalf("统计应只算命中主机与根：%+v", resp)
	}
}

// TestHostTreeViaFilter 断言入口类型筛选：内网筛选保留父级路径，直连筛选不带出内网子级。
func TestHostTreeViaFilter(t *testing.T) {
	child1 := lateralChildHost("child-1", "link-1", `\\10.0.0.9\pipe\x1`, "bind")
	fake := &hostTreeFake{
		hosts: []*pb.HostInfoMsg{lateralParentHost(), child1,
			{Id: "direct-2", Hostname: "standalone", Online: true}},
		links: []*pb.LateralLinkMsg{{LinkId: "link-1", ParentHostId: "parent-1", ChildHostId: "child-1",
			Transport: "smb", Direction: "bind", Technique: "psexec"}},
	}
	h, worker := setupHostTreeTest(t, fake)

	_, lateral := callHostTree(t, h, worker, "&via=lateral")
	if lateral.All != 1 || lateral.Direct != 0 || lateral.Lateral != 1 {
		t.Fatalf("内网筛选统计不符：%+v", lateral)
	}
	if len(lateral.Data) != 1 || lateral.Data[0].Id != "parent-1" || !lateral.Data[0].Context {
		t.Fatalf("内网筛选应保留父级路径：%+v", lateral.Data)
	}
	if len(lateral.Data[0].Children) != 1 {
		t.Fatalf("内网筛选应保留命中子级：%+v", lateral.Data[0].Children)
	}

	_, direct := callHostTree(t, h, worker, "&via=direct")
	if direct.All != 2 || direct.Lateral != 0 || direct.Direct != 2 {
		t.Fatalf("直连筛选统计不符：%+v", direct)
	}
	for _, root := range direct.Data {
		if len(root.Children) != 0 {
			t.Fatalf("直连筛选不应带出内网子级：%+v", root.Children)
		}
	}
}

// TestHostTreeStatusFilterKeepsPath 断言状态筛选只保留命中的分支，路径行不算命中。
func TestHostTreeStatusFilterKeepsPath(t *testing.T) {
	offline := lateralChildHost("child-off", "link-1", `\\10.0.0.9\pipe\x1`, "bind")
	offline.Online = false
	online := lateralChildHost("child-on", "link-2", `\\10.0.0.9\pipe\x2`, "bind")
	fake := &hostTreeFake{
		hosts: []*pb.HostInfoMsg{lateralParentHost(), offline, online},
		links: []*pb.LateralLinkMsg{
			{LinkId: "link-1", ParentHostId: "parent-1", ChildHostId: "child-off", Transport: "smb", Direction: "bind", Technique: "psexec"},
			{LinkId: "link-2", ParentHostId: "parent-1", ChildHostId: "child-on", Transport: "smb", Direction: "bind", Technique: "psexec"},
		},
	}
	h, worker := setupHostTreeTest(t, fake)
	_, resp := callHostTree(t, h, worker, "&status=offline")
	if resp.All != 1 || resp.Offline != 1 || resp.Online != 0 {
		t.Fatalf("状态筛选统计不符：%+v", resp)
	}
	if len(resp.Data) != 1 || len(resp.Data[0].Children) != 1 || resp.Data[0].Children[0].Id != "child-off" {
		t.Fatalf("应只留离线子级与其路径：%+v", resp.Data)
	}
}

// TestHostTreeOldNodeDegrades 断言旧节点未实现链路方法时仍能建树并标记降级。
func TestHostTreeOldNodeDegrades(t *testing.T) {
	fake := &hostTreeFake{
		hosts:   []*pb.HostInfoMsg{lateralParentHost(), lateralChildHost("child-1", "link-1", `\\10.0.0.9\pipe\x`, "bind")},
		noLinks: true,
	}
	h, worker := setupHostTreeTest(t, fake)
	body, resp := callHostTree(t, h, worker, "")
	if !resp.Degraded {
		t.Fatalf("旧节点应标记降级：%+v", resp)
	}
	child := findSessionNode(resp.Data, "child-1")
	if child == nil || child.EntryAddr != "10.0.0.9" {
		t.Fatalf("旧节点也应能从 lateral 元数据推导入口地址：%+v", child)
	}
	if child.LateralLink != nil {
		t.Fatalf("旧节点不应伪造链路明细：%+v", child.LateralLink)
	}
	if strings.Contains(body, "link_key") || strings.Contains(body, "relay_key") {
		t.Fatalf("应答不应含密钥字段：%s", body)
	}
}

// TestHostTreeMissingParentBecomesRoot 断言父级不在数据集中时子级提升为根。
func TestHostTreeMissingParentBecomesRoot(t *testing.T) {
	orphan := lateralChildHost("child-1", "link-1", `\\10.0.0.9\pipe\x`, "bind")
	orphan.Lateral.ParentHostId = "removed-parent"
	orphan.Lateral.State = "orphaned"
	fake := &hostTreeFake{hosts: []*pb.HostInfoMsg{orphan}}
	h, worker := setupHostTreeTest(t, fake)
	_, resp := callHostTree(t, h, worker, "")
	if len(resp.Data) != 1 || resp.Data[0].Id != "child-1" {
		t.Fatalf("父级缺失时子级应成为根：%+v", resp.Data)
	}
	if resp.Data[0].Entry != "lateral" || resp.Data[0].LateralParent != nil {
		t.Fatalf("根应保留 lateral 元数据但没有父级摘要：%+v", resp.Data[0])
	}
}

// TestHostTreeTruncated 断言超过上限时返回截断标记与空森林。
func TestHostTreeTruncated(t *testing.T) {
	hosts := make([]*pb.HostInfoMsg, 0, hostTreeMaxHosts+1)
	for i := 0; i < hostTreeMaxHosts+1; i++ {
		hosts = append(hosts, &pb.HostInfoMsg{Id: fmt.Sprintf("h-%d", i), Hostname: "h", Online: true})
	}
	fake := &hostTreeFake{hosts: hosts}
	h, worker := setupHostTreeTest(t, fake)
	msg, resp := callHostTree(t, h, worker, "")
	if !resp.Truncated || len(resp.Data) != 0 {
		t.Fatalf("超上限应截断：%+v", resp)
	}
	if !strings.Contains(msg, "平铺视图") {
		t.Fatalf("截断提示应指引平铺视图：%s", msg)
	}
}

// TestHostListFlatEnrichesLateral 断言平铺视图也会补父级/技术摘要，
// 且 via 过滤走全量列举后仍返回正确统计。
func TestHostListFlatEnrichesLateral(t *testing.T) {
	child := lateralChildHost("child-1", "link-1", `\\10.0.0.9\pipe\x`, "bind")
	fake := &hostTreeFake{
		hosts: []*pb.HostInfoMsg{lateralParentHost(), child,
			{Id: "direct-2", Hostname: "standalone", Online: true}},
		links: []*pb.LateralLinkMsg{{LinkId: "link-1", ParentHostId: "parent-1", ChildHostId: "child-1",
			Transport: "smb", Direction: "bind", Technique: "psexec", State: "active",
			ParentAddr: `\\10.0.0.9\pipe\x`}},
	}
	h, worker := setupHostTreeTest(t, fake)

	call := func(query string) (int, []hostView) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/api/v1/c2/gethostinfo?worker="+url.QueryEscape(worker)+query, nil)
		c.Set("role", "admin")
		c.Set("username", "admin")
		h.HostList(c)
		var resp struct {
			Code int        `json:"code"`
			Data []hostView `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("平铺应答不合法：%v（%s）", err, w.Body.String())
		}
		return resp.Code, resp.Data
	}

	code, rows := call("")
	if code != 200 || len(rows) != 3 {
		t.Fatalf("平铺列表应返回全部主机：code=%d rows=%d", code, len(rows))
	}
	var leaf *hostView
	for i := range rows {
		if rows[i].Id == "child-1" {
			leaf = &rows[i]
		}
	}
	if leaf == nil || leaf.LateralParent == nil || leaf.LateralParent.Hostname != "edge" {
		t.Fatalf("平铺列表缺少父级摘要：%+v", leaf)
	}
	if leaf.LateralLink == nil || leaf.LateralLink.Technique != "psexec" {
		t.Fatalf("平铺列表缺少链路技术：%+v", leaf.LateralLink)
	}
	if leaf.EntryAddr != "10.0.0.9" {
		t.Fatalf("平铺列表入口地址不符：%q", leaf.EntryAddr)
	}

	// via=lateral 走全量列举 + master 侧过滤。
	_, filtered := call("&via=lateral")
	if len(filtered) != 1 || filtered[0].Id != "child-1" {
		t.Fatalf("via=lateral 应只返回内网主机：%+v", filtered)
	}
}

// TestHostByIDEnrichesLateral 断言单台内网主机详情能带出父级与链路摘要。
func TestHostByIDEnrichesLateral(t *testing.T) {
	child := lateralChildHost("child-1", "link-1", `\\10.0.0.9\pipe\x`, "bind")
	fake := &hostTreeFake{
		hosts: []*pb.HostInfoMsg{lateralParentHost(), child},
		links: []*pb.LateralLinkMsg{{LinkId: "link-1", ParentHostId: "parent-1", ChildHostId: "child-1",
			Transport: "smb", Direction: "bind", Technique: "psexec", State: "active",
			ParentAddr: `\\10.0.0.9\pipe\x`}},
	}
	h, worker := setupHostTreeTest(t, fake)
	body, _ := json.Marshal(map[string]any{"id": "child-1"})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/gethostinfobyid?worker="+url.QueryEscape(worker), strings.NewReader(string(body)))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("role", "admin")
	c.Set("username", "admin")
	h.HostByID(c)

	var resp struct {
		Code int        `json:"code"`
		Data []hostView `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || len(resp.Data) != 1 {
		t.Fatalf("详情应答不合法：%v（%s）", err, w.Body.String())
	}
	view := resp.Data[0]
	if view.LateralParent == nil || view.LateralParent.Hostname != "edge" {
		t.Fatalf("详情缺少父级摘要：%+v", view)
	}
	if view.LateralLink == nil || view.LateralLink.Technique != "psexec" {
		t.Fatalf("详情缺少链路摘要：%+v", view.LateralLink)
	}
	if view.Entry != "lateral" || view.EntryAddr != "10.0.0.9" {
		t.Fatalf("详情入口字段不符：%+v", view)
	}
}
