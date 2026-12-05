package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/internal/master/registry"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	pbrpc "xuantong/sdk/rpc"
)

// hostPageFake 是主机列表用的假节点。
//
// paged 为真时实现分页方法；为假时只实现 ListHosts（模拟旧节点：
// 分页方法未实现，master 必须降级为整表列举 + 本地分页）。
type hostPageFake struct {
	pb.UnimplementedListenerWorkerServiceServer

	hosts []*pb.HostInfoMsg
	paged bool

	mu       sync.Mutex
	pagedReq *pb.ListHostsReq
	listReq  int
}

func (f *hostPageFake) ListHosts(context.Context, *pb.Empty) (*pb.HostList, error) {
	f.mu.Lock()
	f.listReq++
	f.mu.Unlock()
	return &pb.HostList{Hosts: f.hosts}, nil
}

func (f *hostPageFake) ListHostsPaged(_ context.Context, req *pb.ListHostsReq) (*pb.ListHostsRsp, error) {
	if !f.paged {
		return nil, status.Error(codes.Unimplemented, "unknown method ListHostsPaged")
	}
	f.mu.Lock()
	f.pagedReq = req
	f.mu.Unlock()

	limit := int(req.GetLimit())
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	offset := int(req.GetOffset())
	if offset < 0 {
		offset = 0
	}
	all := f.hosts
	if offset > len(all) {
		offset = len(all)
	}
	end := offset + limit
	if end > len(all) {
		end = len(all)
	}
	return &pb.ListHostsRsp{Hosts: all[offset:end], Total: int64(len(all))}, nil
}

// startHostPageServer 启动假节点并返回监听地址。
func startHostPageServer(t *testing.T, fake *hostPageFake) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败：%v", err)
	}
	srv := pbrpc.NewServer(apiTestKey)
	pb.RegisterListenerWorkerServiceServer(srv, fake)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(func() {
		srv.Stop()
		_ = lis.Close()
	})
	return lis.Addr().String()
}

// hostListResponse 是主机列表接口的响应形状。
type hostListResponse struct {
	Code     int            `json:"code"`
	Message  string         `json:"message"`
	Data     []hostView     `json:"data"`
	Total    int64          `json:"total"`
	All      int64          `json:"all"`
	Online   int64          `json:"online"`
	Offline  int64          `json:"offline"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
	Raw      map[string]any `json:"-"`
}

// callHostList 调用主机列表接口。
func callHostList(t *testing.T, h *Handler, query string) hostListResponse {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	target := "/api/v1/c2/gethostinfo"
	if query != "" {
		target += "?" + query
	}
	c.Request = httptest.NewRequest("POST", target, nil)
	c.Request.Header.Set("Content-Type", "application/json")
	h.HostList(c)

	var resp hostListResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解析响应失败：%v（原文 %s）", err, w.Body.String())
	}
	return resp
}

// registerHostPageNode 把假节点登记进台账。
func registerHostPageNode(t *testing.T, h *Handler, addr string) {
	t.Helper()
	if err := h.Registry.AddNode(registry.KindListener, "node-a", addr, apiTestKey,
		`{}`, "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加节点失败：%v", err)
	}
}

// pageFakeHosts 造三台主机：两台在线、一台离线。
func pageFakeHosts() []*pb.HostInfoMsg {
	return []*pb.HostInfoMsg{
		{Id: "h1", Hostname: "alpha", LocalIp: "10.0.0.1", Username: "root", Online: true, AliveTime: 300},
		{Id: "h2", Hostname: "beta", LocalIp: "10.0.0.2", Username: "www", Online: true, AliveTime: 200},
		{Id: "h3", Hostname: "gamma", LocalIp: "10.0.0.3", Username: "ubuntu", Online: false, AliveTime: 100},
	}
}

// TestHostListUsesPagedMethod 断言新节点走分页方法，并把分页条件原样下发。
func TestHostListUsesPagedMethod(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	fake := &hostPageFake{hosts: pageFakeHosts(), paged: true}
	registerHostPageNode(t, h, startHostPageServer(t, fake))

	resp := callHostList(t, h, "worker=node-a&page=2&page_size=1&keyword=10.0.0&status=online")
	if resp.Code != 200 {
		t.Fatalf("响应码异常：%d（%s）", resp.Code, resp.Message)
	}
	if fake.pagedReq == nil {
		t.Fatal("未调用节点侧分页方法")
	}
	if fake.pagedReq.GetLimit() != 1 || fake.pagedReq.GetOffset() != 1 {
		t.Fatalf("分页参数不符：limit=%d offset=%d", fake.pagedReq.GetLimit(), fake.pagedReq.GetOffset())
	}
	if fake.pagedReq.GetKeyword() != "10.0.0" || fake.pagedReq.GetStatus() != "online" {
		t.Fatalf("过滤参数不符：keyword=%q status=%q", fake.pagedReq.GetKeyword(), fake.pagedReq.GetStatus())
	}
	if fake.listReq != 0 {
		t.Fatalf("新节点不应退化为整表列举（ListHosts 被调用 %d 次）", fake.listReq)
	}
	if resp.Page != 2 || resp.PageSize != 1 {
		t.Fatalf("响应分页字段不符：page=%d page_size=%d", resp.Page, resp.PageSize)
	}
}

// TestHostListFallsBackForOldNode 断言旧节点（无分页方法）降级为整表列举 + 本地分页。
func TestHostListFallsBackForOldNode(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	fake := &hostPageFake{hosts: pageFakeHosts(), paged: false}
	registerHostPageNode(t, h, startHostPageServer(t, fake))

	resp := callHostList(t, h, "worker=node-a&page=1&page_size=2")
	if resp.Code != 200 {
		t.Fatalf("响应码异常：%d（%s）", resp.Code, resp.Message)
	}
	if fake.listReq == 0 {
		t.Fatal("旧节点应走整表列举降级路径")
	}
	if len(resp.Data) != 2 {
		t.Fatalf("降级后返回 %d 条，期望 2 条", len(resp.Data))
	}
	if resp.Total != 3 || resp.All != 3 {
		t.Fatalf("统计不符：total=%d all=%d，期望 3/3", resp.Total, resp.All)
	}
	if resp.Online != 2 || resp.Offline != 1 {
		t.Fatalf("在线统计不符：online=%d offline=%d，期望 2/1", resp.Online, resp.Offline)
	}
	// 降级不得把节点标记为不可用
	w, err := model.GetWorker(registry.KindListener, "node-a")
	if err != nil {
		t.Fatalf("读取台账失败：%v", err)
	}
	if w.LastError != "" {
		t.Fatalf("能力探测不应污染节点离线原因：%q", w.LastError)
	}
}

// TestHostListFallbackFiltersLocally 断言降级路径在 master 侧本地过滤与切页。
func TestHostListFallbackFiltersLocally(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	fake := &hostPageFake{hosts: pageFakeHosts(), paged: false}
	registerHostPageNode(t, h, startHostPageServer(t, fake))

	// 按在线状态过滤
	resp := callHostList(t, h, "worker=node-a&status=online")
	if resp.Code != 200 || len(resp.Data) != 2 {
		t.Fatalf("在线过滤结果异常：code=%d len=%d", resp.Code, len(resp.Data))
	}
	for _, h := range resp.Data {
		if !h.Online {
			t.Fatalf("在线过滤混入了离线主机：%+v", h)
		}
	}
	if resp.Total != 2 || resp.All != 3 {
		t.Fatalf("统计不符：total=%d all=%d，期望 2/3", resp.Total, resp.All)
	}

	// 按关键字过滤
	resp = callHostList(t, h, "worker=node-a&keyword=beta")
	if resp.Code != 200 || len(resp.Data) != 1 {
		t.Fatalf("关键字过滤结果异常：code=%d len=%d", resp.Code, len(resp.Data))
	}
	if resp.Data[0].Id != "h2" {
		t.Fatalf("关键字过滤命中错误主机：%s", resp.Data[0].Id)
	}
	if resp.All != 1 {
		t.Fatalf("all=%d，期望 1（统计跟关键字走）", resp.All)
	}
}

// TestHostListPageSizeClamped 断言页大小被限制在上限内，页码从 1 起。
func TestHostListPageSizeClamped(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	fake := &hostPageFake{hosts: pageFakeHosts(), paged: true}
	registerHostPageNode(t, h, startHostPageServer(t, fake))

	resp := callHostList(t, h, "worker=node-a&page=0&page_size=9999")
	if resp.Code != 200 {
		t.Fatalf("响应码异常：%d", resp.Code)
	}
	if resp.Page != 1 {
		t.Fatalf("非法页码应回落为 1，实际 %d", resp.Page)
	}
	if resp.PageSize != 200 {
		t.Fatalf("页大小应按上限截断为 200，实际 %d", resp.PageSize)
	}
}

// TestHostListCarriesLateralMeta 断言主机列表透出横向链路元数据：
// 叶子主机带 lateral（link_id/父级/深度/状态），直连主机不带。
func TestHostListCarriesLateralMeta(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := setupAPITest(t)
	fake := &hostPageFake{paged: true, hosts: []*pb.HostInfoMsg{
		{Id: "h1", Hostname: "edge", Online: true},
		{Id: "h2", Hostname: "leaf", Online: true,
			Lateral: &pb.LateralInfo{LinkId: "link-1", ParentHostId: "h1", RootHostId: "h1",
				Depth: 1, Transport: "smb", Direction: "bind", State: "active"}},
	}}
	registerHostPageNode(t, h, startHostPageServer(t, fake))

	resp := callHostList(t, h, "worker=node-a")
	if resp.Code != 200 || len(resp.Data) != 2 {
		t.Fatalf("响应异常：code=%d len=%d", resp.Code, len(resp.Data))
	}
	var leaf, direct *hostView
	for i := range resp.Data {
		switch resp.Data[i].Id {
		case "h1":
			direct = &resp.Data[i]
		case "h2":
			leaf = &resp.Data[i]
		}
	}
	if leaf == nil || leaf.Lateral == nil {
		t.Fatalf("叶子主机未透出横向元数据：%+v", resp.Data)
	}
	if leaf.Lateral.GetLinkId() != "link-1" || leaf.Lateral.GetParentHostId() != "h1" ||
		leaf.Lateral.GetDepth() != 1 || leaf.Lateral.GetState() != "active" {
		t.Fatalf("横向元数据字段不符：%+v", leaf.Lateral)
	}
	if direct == nil {
		t.Fatalf("直连主机缺失：%+v", resp.Data)
	}
	if direct.Lateral != nil {
		t.Fatalf("直连主机不应带横向元数据：%+v", direct.Lateral)
	}
}
