package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"xuantong/internal/master/registry"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

// topologyFakeListener 是拓扑聚合用的假监听器：可自定义主机列表、链路列表，
// 也可模拟「未实现链路方法」（noLinks）与「节点不可达」（listErr）。
type topologyFakeListener struct {
	pb.UnimplementedListenerWorkerServiceServer
	hosts   []*pb.HostInfoMsg
	links   []*pb.LateralLinkMsg
	noLinks bool
	listErr error
	linkErr error
}

func (f *topologyFakeListener) GetStatus(context.Context, *pb.Empty) (*pb.WorkerStatus, error) {
	return &pb.WorkerStatus{Name: "topo-node", Kind: "listener", Spec: "http/v1"}, nil
}

func (f *topologyFakeListener) ListHosts(context.Context, *pb.Empty) (*pb.HostList, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return &pb.HostList{Hosts: f.hosts}, nil
}

func (f *topologyFakeListener) ListLateralLinks(context.Context, *pb.ListLateralLinksReq) (*pb.LateralLinkList, error) {
	if f.noLinks {
		return nil, status.Error(codes.Unimplemented, "未实现横向链路方法")
	}
	if f.linkErr != nil {
		return nil, f.linkErr
	}
	return &pb.LateralLinkList{Links: f.links}, nil
}

// topologyTestSeq 给每个拓扑测试的节点起唯一名字（隔离：节点名唯一后，
// 其他测试残留的 goroutine 不会误连到本测试的假节点）。
var topologyTestSeq atomic.Int64

// callTopology 调一次拓扑聚合查询并解析应答。
func callTopology(t *testing.T, h *Handler, body map[string]any) (string, topologyGraph) {
	t.Helper()
	data, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/v1/c2/topology/graph", strings.NewReader(string(data)))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("role", "admin")
	c.Set("username", "admin")
	h.TopologyGraph(c)
	var resp struct {
		Code    int           `json:"code"`
		Message string        `json:"message"`
		Data    topologyGraph `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("应答不是合法 JSON：%v（%s）", err, w.Body.String())
	}
	return resp.Message, resp.Data
}

// setupTopologyTest 装一个监听器节点并返回 handler。
func setupTopologyTest(t *testing.T, fake *topologyFakeListener) *Handler {
	t.Helper()
	h := setupAPITest(t)
	addr := startInjectListenerServer(t, fake)
	name := fmt.Sprintf("topo-%d", topologyTestSeq.Add(1))
	if err := h.Registry.AddNode(registry.KindListener, name, addr, apiTestKey,
		`{"public_addr":"9.9.9.9:27001"}`, "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加监听器节点失败：%v", err)
	}
	return h
}

// TestTopologyGraphEmpty 断言无节点时返回空图与零统计（不是错误）。
func TestTopologyGraphEmpty(t *testing.T) {
	h := setupAPITest(t)
	msg, graph := callTopology(t, h, map[string]any{})
	if graph.Nodes == nil || len(graph.Nodes) != 0 {
		t.Fatalf("空图应返回空节点数组：%+v", graph.Nodes)
	}
	if graph.Edges == nil || len(graph.Edges) != 0 {
		t.Fatalf("空图应返回空边数组：%+v", graph.Edges)
	}
	if graph.Stats.Hosts != 0 || graph.Stats.Links != 0 {
		t.Fatalf("空图统计应为零：%+v", graph.Stats)
	}
	if !strings.Contains(msg, "尚无监听器节点") {
		t.Fatalf("空图提示不符：%s", msg)
	}
}

// TestTopologyGraphHostsAndLink 断言主机与链路聚合成节点与边。
func TestTopologyGraphHostsAndLink(t *testing.T) {
	fake := &topologyFakeListener{
		hosts: []*pb.HostInfoMsg{
			{Id: "parent-1", Hostname: "edge", OsType: "windows", LocalIp: "10.0.0.1", Online: true},
			{Id: "child-1", Hostname: "leaf", OsType: "windows", LocalIp: "10.0.0.2", Online: true,
				Lateral: &pb.LateralInfo{LinkId: "link-1", ParentHostId: "parent-1", RootHostId: "parent-1",
					Depth: 1, Transport: "smb", Direction: "bind", State: "active"}},
		},
		links: []*pb.LateralLinkMsg{
			{LinkId: "link-1", ParentHostId: "parent-1", ChildHostId: "child-1",
				Transport: "smb", Direction: "bind", Technique: "psexec", State: "active", Depth: 1,
				ParentAddr: `\\10.0.0.2\pipe\xtl1`},
		},
	}
	h := setupTopologyTest(t, fake)
	_, graph := callTopology(t, h, map[string]any{})
	if len(graph.Nodes) != 2 {
		t.Fatalf("应有两个主机节点：%+v", graph.Nodes)
	}
	if len(graph.Edges) != 1 {
		t.Fatalf("应有一条边：%+v", graph.Edges)
	}
	edge := graph.Edges[0]
	if edge.Source != "parent-1" || edge.Target != "child-1" {
		t.Fatalf("边的源/目标不符：%+v", edge)
	}
	if edge.Transport != "smb" || edge.Technique != "psexec" || edge.State != "active" {
		t.Fatalf("边属性不符：%+v", edge)
	}
	if edge.TargetAddr != "10.0.0.2" {
		t.Fatalf("边的目标地址应取 UNC 主机：%q", edge.TargetAddr)
	}
	if graph.Stats.Hosts != 2 || graph.Stats.Online != 2 || graph.Stats.Direct != 1 ||
		graph.Stats.Leaves != 1 || graph.Stats.MaxDepth != 1 ||
		graph.Stats.Links != 1 || graph.Stats.ActiveLinks != 1 {
		t.Fatalf("统计不符：%+v", graph.Stats)
	}
	// 叶子主机的横向元数据要透出（前端据此挂到链路上），入口地址用于标签。
	var leaf *topologyNode
	var parent *topologyNode
	for i := range graph.Nodes {
		switch graph.Nodes[i].ID {
		case "child-1":
			leaf = &graph.Nodes[i]
		case "parent-1":
			parent = &graph.Nodes[i]
		}
	}
	if leaf == nil || leaf.Lateral == nil || leaf.Lateral.GetLinkId() != "link-1" {
		t.Fatalf("叶子主机的 lateral 元数据缺失：%+v", leaf)
	}
	if leaf.Entry != "lateral" || leaf.EntryAddr != "10.0.0.2" {
		t.Fatalf("叶子入口分类/地址不符：%+v", leaf)
	}
	if parent == nil || parent.Entry != "direct" {
		t.Fatalf("父级应标记为直连：%+v", parent)
	}
	if leaf.Depth != 1 {
		t.Fatalf("叶子深度不符：%+v", leaf)
	}
}

// TestTopologyGraphTargetPseudoNode 断言子级未接入时用目标地址伪节点。
func TestTopologyGraphTargetPseudoNode(t *testing.T) {
	fake := &topologyFakeListener{
		hosts: []*pb.HostInfoMsg{
			{Id: "parent-1", Hostname: "edge", OsType: "windows", Online: true},
		},
		links: []*pb.LateralLinkMsg{
			{LinkId: "link-1", ParentHostId: "parent-1", ChildHostId: "",
				Transport: "smb", Direction: "bind", Technique: "psexec", State: "pending",
				ParentAddr: `\\10.0.0.9\pipe\x`, LeafAddr: `\\.\pipe\x`},
		},
	}
	h := setupTopologyTest(t, fake)
	_, graph := callTopology(t, h, map[string]any{})
	if len(graph.Edges) != 1 {
		t.Fatalf("应有一条边：%+v", graph.Edges)
	}
	edge := graph.Edges[0]
	if !strings.HasPrefix(edge.Target, topologyTargetNodePrefix) {
		t.Fatalf("未接入的边应指向伪节点：%+v", edge)
	}
	if edge.TargetAddr != "10.0.0.9" {
		t.Fatalf("边应使用链路目标地址：%q", edge.TargetAddr)
	}
	if graph.Stats.Targets != 1 {
		t.Fatalf("伪节点计数不符：%+v", graph.Stats)
	}
	// 伪节点本身是图上的一个节点，标签取目标主机而不是本机管道名。
	found := false
	for _, n := range graph.Nodes {
		if n.ID == edge.Target {
			found = true
			if n.Kind != topologyNodeTarget {
				t.Fatalf("伪节点种类不符：%+v", n)
			}
			if n.Hostname != "10.0.0.9" || n.Entry != "target" {
				t.Fatalf("伪节点标签/入口分类不符：%+v", n)
			}
		}
	}
	if !found {
		t.Fatalf("伪节点未出现在节点列表：%+v", graph.Nodes)
	}
}

// TestTopologyGraphLinkDetailFailureKeepsHosts 断言链路明细读取失败时主机仍进图，
// 只把降级原因写进跳过说明，不把整个节点丢掉。
func TestTopologyGraphLinkDetailFailureKeepsHosts(t *testing.T) {
	fake := &topologyFakeListener{
		hosts:   []*pb.HostInfoMsg{{Id: "parent-1", Hostname: "edge", Online: true}},
		linkErr: status.Error(codes.Unavailable, "链路明细超时"),
	}
	h := setupTopologyTest(t, fake)
	_, graph := callTopology(t, h, map[string]any{})
	if len(graph.Nodes) != 1 || graph.Nodes[0].ID != "parent-1" {
		t.Fatalf("链路明细失败不应丢掉主机：%+v", graph.Nodes)
	}
	joined := strings.Join(graph.Skipped, ";")
	if !strings.Contains(joined, "链路明细读取失败") {
		t.Fatalf("应注明链路明细降级：%s", joined)
	}
}

// TestTopologyGraphDeliveryLedger 断言边挂上投递台账的终态。
func TestTopologyGraphDeliveryLedger(t *testing.T) {
	fake := &topologyFakeListener{
		hosts: []*pb.HostInfoMsg{{Id: "parent-1", Hostname: "edge", OsType: "windows", Online: true}},
		links: []*pb.LateralLinkMsg{
			{LinkId: "link-deliv-1", ParentHostId: "parent-1", ChildHostId: "child-1",
				Transport: "smb", Direction: "bind", Technique: "psexec", State: "active"},
		},
	}
	h := setupTopologyTest(t, fake)
	// 台账要写进本测试的库（setupAPITest 每次替换全局 model.DB）。
	if err := model.UpsertLateralDelivery(&model.LateralDelivery{
		LinkId: "link-deliv-1", Worker: "topo-x", ParentHostId: "parent-1", Target: "10.0.0.9",
		Technique: "psexec", Operator: "admin", State: model.LateralDeliverySucceeded,
		Detail: "投递成功", AcceptedAt: 100, FinishedAt: 200,
	}); err != nil {
		t.Fatalf("写投递台账失败：%v", err)
	}
	_, graph := callTopology(t, h, map[string]any{})
	if len(graph.Edges) != 1 || graph.Edges[0].Delivery == nil {
		t.Fatalf("边未挂上投递终态：%+v", graph.Edges)
	}
	d := graph.Edges[0].Delivery
	if d.State != model.LateralDeliverySucceeded || d.Detail != "投递成功" {
		t.Fatalf("投递终态不符：%+v", d)
	}
	if graph.Stats.Deliveries != 1 {
		t.Fatalf("投递计数不符：%+v", graph.Stats)
	}
}

// TestTopologyGraphSkipUnreachable 断言节点不可达被跳过并注明，其余节点不受影响。
func TestTopologyGraphSkipUnreachable(t *testing.T) {
	h := setupAPITest(t)
	// 一个正常节点 + 一个不可达节点。
	good := &topologyFakeListener{
		hosts: []*pb.HostInfoMsg{{Id: "host-good", Hostname: "ok", Online: true}},
	}
	goodAddr := startInjectListenerServer(t, good)
	if err := h.Registry.AddNode(registry.KindListener, "topo-good", goodAddr, apiTestKey,
		`{"public_addr":"9.9.9.9:27001"}`, "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加监听器节点失败：%v", err)
	}
	// 指向一个没人监听的地址：拨号必然失败。
	if err := h.Registry.AddNode(registry.KindListener, "topo-dead", "127.0.0.1:1", apiTestKey,
		`{"public_addr":"9.9.9.9:27001"}`, "", "2.0.0", "http/v1", "", ""); err != nil {
		t.Fatalf("添加监听器节点失败：%v", err)
	}
	_, graph := callTopology(t, h, map[string]any{})
	if len(graph.Nodes) != 1 || graph.Nodes[0].ID != "host-good" {
		t.Fatalf("正常节点的数据应保留：%+v", graph.Nodes)
	}
	if len(graph.Skipped) == 0 {
		t.Fatal("不可达节点应被注明")
	}
	joined := strings.Join(graph.Skipped, ";")
	if !strings.Contains(joined, "topo-dead") {
		t.Fatalf("跳过说明应点名节点：%s", joined)
	}
}

// TestTopologyGraphNoLinksMethod 断言未实现链路方法时主机照常进图并注明。
func TestTopologyGraphNoLinksMethod(t *testing.T) {
	fake := &topologyFakeListener{
		hosts:   []*pb.HostInfoMsg{{Id: "host-1", Hostname: "h", Online: true}},
		noLinks: true,
	}
	h := setupTopologyTest(t, fake)
	_, graph := callTopology(t, h, map[string]any{})
	if len(graph.Nodes) != 1 {
		t.Fatalf("未实现链路方法时主机应照常进图：%+v", graph.Nodes)
	}
	if len(graph.Skipped) == 0 || !strings.Contains(strings.Join(graph.Skipped, ";"), "未实现横向链路方法") {
		t.Fatalf("未实现链路方法应注明：%+v", graph.Skipped)
	}
}

// TestTopologyGraphTruncated 断言节点超上限时置截断标记且不返回半张图。
func TestTopologyGraphTruncated(t *testing.T) {
	hosts := make([]*pb.HostInfoMsg, 0, topologyMaxNodes+5)
	for i := 0; i < topologyMaxNodes+5; i++ {
		hosts = append(hosts, &pb.HostInfoMsg{Id: fmt.Sprintf("host-%d", i), Hostname: "h", Online: true})
	}
	fake := &topologyFakeListener{hosts: hosts}
	h := setupTopologyTest(t, fake)
	msg, graph := callTopology(t, h, map[string]any{})
	if !graph.Truncated {
		t.Fatal("超上限应置截断标记")
	}
	if len(graph.Nodes) != 0 || len(graph.Edges) != 0 {
		t.Fatalf("截断时不应返回半张图：节点 %d 边 %d", len(graph.Nodes), len(graph.Edges))
	}
	if graph.TotalNodes <= topologyMaxNodes {
		t.Fatalf("截断计数不符：%d", graph.TotalNodes)
	}
	if !strings.Contains(msg, "过滤") {
		t.Fatalf("截断提示应指引过滤：%s", msg)
	}
}
