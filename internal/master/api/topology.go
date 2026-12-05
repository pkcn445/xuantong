package api

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"

	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

// 拓扑聚合查询（只读视图）。
//
// 数据来源全部是既有数据：各监听器的 ListHosts（必选，含 HostInfoMsg.lateral
// 横向元数据）与 ListLateralLinks（可选），加上 master 侧的横向投递台账。
// 节点侧零改动，协议零改动。

const (
	// topologyMaxNodes 是拓扑聚合的节点上限。超过即置截断标记——返回半张图
	// 会被误读成真实拓扑，宁可让操作员按监听器节点过滤。
	topologyMaxNodes = 500
	// topologyDialTimeout 是单个监听器的拨号时限。
	topologyDialTimeout = 8 * time.Second
	// topologyTargetNodePrefix 是目标伪节点 id 的前缀。伪节点标识「还没接入
	// 的投递目标」，id 必须唯一且不与主机 id 混淆。
	topologyTargetNodePrefix = "target:"
)

// 拓扑节点种类。
const (
	// topologyNodeHost 是受控主机节点。
	topologyNodeHost = "host"
	// topologyNodeTarget 是投递目标伪节点（链路已建、子级未接入）。
	topologyNodeTarget = "target"
)

// topologyNode 是拓扑图上的一个节点。
type topologyNode struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Worker   string `json:"worker"`
	Hostname string `json:"hostname"`
	LocalIP  string `json:"local_ip"`
	RemoteIP string `json:"remote_ip"`
	OsType   string `json:"os_type"`
	Username string `json:"username"`
	Online   bool   `json:"online"`
	Remark   string `json:"remark"`
	Depth    int32  `json:"depth"`
	// Entry 是入口分类：direct（直连回连）/ lateral（经父级链路接入）/
	// target（投递目标伪节点）。前端据此区分形状与图例，不能只靠有没有边。
	Entry string `json:"entry"`
	// EntryAddr 是链路目标地址（SMB 取 UNC 主机、TCP 取 host:port）。内网
	// 主机的 local_ip 可能未知，前端用它作为可辨识地址。
	EntryAddr string `json:"entry_addr,omitempty"`
	// Lateral 是叶子主机的链路元数据（直连主机为空）。
	Lateral *pb.LateralInfo `json:"lateral,omitempty"`
}

// topologyDelivery 是边上挂的投递终态（来自 master 的投递台账）。
type topologyDelivery struct {
	State      string `json:"state"`
	Detail     string `json:"detail"`
	Target     string `json:"target"`
	Technique  string `json:"technique"`
	Operator   string `json:"operator"`
	AutoStart  bool   `json:"auto_start"`
	AcceptedAt int64  `json:"accepted_at"`
	FinishedAt int64  `json:"finished_at"`
}

// topologyEdge 是拓扑图上的一条边（一条横向链路）。
type topologyEdge struct {
	LinkID    string            `json:"link_id"`
	Worker    string            `json:"worker"`
	Source    string            `json:"source"`
	Target    string            `json:"target"`
	Transport string            `json:"transport"`
	Direction string            `json:"direction"`
	Technique string            `json:"technique"`
	State     string            `json:"state"`
	Depth     int32             `json:"depth"`
	LastError string            `json:"last_error"`
	CreatedAt int64             `json:"created_at"`
	UpdatedAt int64             `json:"updated_at"`
	Delivery  *topologyDelivery `json:"delivery,omitempty"`
	// TargetAddr 是投递目标地址（伪节点的主标签）。
	TargetAddr string `json:"target_addr"`
}

// topologyStats 是拓扑统计摘要。
type topologyStats struct {
	Hosts       int `json:"hosts"`
	Online      int `json:"online"`
	Offline     int `json:"offline"`
	Direct      int `json:"direct"`
	Leaves      int `json:"leaves"`
	Orphaned    int `json:"orphaned"`
	MaxDepth    int `json:"max_depth"`
	Links       int `json:"links"`
	ActiveLinks int `json:"active_links"`
	Pending     int `json:"pending"`
	Targets     int `json:"targets"`
	Deliveries  int `json:"deliveries"`
}

// topologyGraph 是拓扑聚合的应答体。
type topologyGraph struct {
	Nodes      []topologyNode `json:"nodes"`
	Edges      []topologyEdge `json:"edges"`
	Stats      topologyStats  `json:"stats"`
	Truncated  bool           `json:"truncated"`
	Skipped    []string       `json:"skipped"`
	Workers    []string       `json:"workers"`
	TotalNodes int            `json:"total_nodes"`
}

// listenerSnapshot 是单个监听器节点采到的拓扑原料。
type listenerSnapshot struct {
	worker string
	hosts  []*pb.HostInfoMsg
	links  []*pb.LateralLinkMsg
	err    error
	// noLinks 为真表示该节点未实现链路方法（UNIMPLEMENTED），不是故障。
	noLinks bool
	// linkErr 是链路明细读取失败的可读原因。主机仍会进图，只是没有技术/
	// 链路状态补充；不写台账离线原因。
	linkErr string
}

// TopologyGraph 聚合受控主机、横向链路与投递终态，返回拓扑视图数据。
//
// 只读查询：不写执行日志审计，不改任何节点台账状态。
func (h *Handler) TopologyGraph(c *gin.Context) {
	var params struct {
		Worker string `json:"worker"`
	}
	_ = c.ShouldBindJSON(&params)

	workers, err := model.ListWorkers("listener")
	if err != nil {
		failJSON(c, 500, "读取节点台账失败："+err.Error())
		return
	}
	want := strings.TrimSpace(params.Worker)
	if want != "" {
		filtered := workers[:0]
		for _, it := range workers {
			if it.Name == want {
				filtered = append(filtered, it)
			}
		}
		workers = filtered
	}

	graph := topologyGraph{
		Nodes: []topologyNode{}, Edges: []topologyEdge{},
		Skipped: []string{}, Workers: []string{},
	}
	if len(workers) == 0 {
		c.JSON(200, gin.H{"code": 200, "message": "尚无监听器节点", "data": graph})
		return
	}

	// 并发拨号各监听器节点：按需拨号、用完即关，节点之间互不阻塞。
	snaps := make([]listenerSnapshot, len(workers))
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			snaps[idx] = h.collectListenerSnapshot(workers[idx].Name)
		}(i)
	}
	wg.Wait()

	deliveries, derr := model.LateralDeliveryMap()
	if derr != nil {
		h.log("/c2/topology/graph", "读取投递台账失败："+derr.Error())
		deliveries = map[string]model.LateralDelivery{}
	}

	// 先按 link_id 建索引：节点可据此拿到目标地址，不必依赖遍历顺序。
	linksByID := map[string]*pb.LateralLinkMsg{}
	for _, snap := range snaps {
		for _, link := range snap.links {
			if link == nil || strings.TrimSpace(link.GetLinkId()) == "" {
				continue
			}
			if _, ok := linksByID[link.GetLinkId()]; !ok {
				linksByID[link.GetLinkId()] = link
			}
		}
	}

	hostSeen := map[string]bool{}
	targetSeen := map[string]bool{}
	linkSeen := map[string]bool{}
	total := 0

	for _, snap := range snaps {
		if snap.err != nil {
			graph.Skipped = append(graph.Skipped, snap.worker+"："+snap.err.Error())
			continue
		}
		graph.Workers = append(graph.Workers, snap.worker)
		if snap.noLinks {
			// 未实现链路方法：主机照常进图（只是没有链路），在应答里注明。
			graph.Skipped = append(graph.Skipped, snap.worker+"：未实现横向链路方法，无链路数据")
		} else if snap.linkErr != "" {
			// 链路明细读取失败：主机与 lateral 元数据仍然有效，不把整节点丢掉。
			graph.Skipped = append(graph.Skipped, snap.worker+"：链路明细读取失败，已按主机元数据展示："+snap.linkErr)
		}

		for _, info := range snap.hosts {
			if info == nil || strings.TrimSpace(info.GetId()) == "" {
				continue
			}
			if hostSeen[info.GetId()] {
				continue
			}
			hostSeen[info.GetId()] = true
			total++
			node := topologyNode{
				ID: info.GetId(), Kind: topologyNodeHost, Worker: snap.worker,
				Hostname: info.GetHostname(), LocalIP: info.GetLocalIp(),
				RemoteIP: info.GetRemoteIp(), OsType: info.GetOsType(),
				Username: info.GetUsername(), Online: info.GetOnline(),
				Remark: info.GetRemark(), Entry: "direct",
			}
			if lat := info.GetLateral(); lat != nil && strings.TrimSpace(lat.GetLinkId()) != "" {
				node.Lateral = lat
				node.Depth = lat.GetDepth()
				node.Entry = "lateral"
				if link := linksByID[lat.GetLinkId()]; link != nil {
					node.EntryAddr = lateralTargetAddr(link)
				}
				if node.EntryAddr == "" && strings.EqualFold(lat.GetDirection(), "bind") {
					node.EntryAddr = lateralTargetHost(lat.GetParentAddr(), lat.GetTransport())
				}
			}
			graph.Nodes = append(graph.Nodes, node)
			graph.Stats.Hosts++
			if info.GetOnline() {
				graph.Stats.Online++
			} else {
				graph.Stats.Offline++
			}
			if node.Lateral != nil {
				graph.Stats.Leaves++
				if depth := int(node.Lateral.GetDepth()); depth > graph.Stats.MaxDepth {
					graph.Stats.MaxDepth = depth
				}
				if node.Lateral.GetState() == "orphaned" {
					graph.Stats.Orphaned++
				}
			} else {
				graph.Stats.Direct++
			}
		}

		for _, link := range snap.links {
			if link == nil || strings.TrimSpace(link.GetLinkId()) == "" {
				continue
			}
			if linkSeen[link.GetLinkId()] {
				continue
			}
			linkSeen[link.GetLinkId()] = true

			targetAddr := lateralTargetAddr(link)
			if targetAddr == "" {
				// 极端情况：链路地址无法解析（例如 reverse SMB 只给了本机管道），
				// 用叶子侧地址兜底，至少保证伪节点可区分。
				targetAddr = strings.TrimSpace(link.GetLeafAddr())
			}
			edge := topologyEdge{
				LinkID: link.GetLinkId(), Worker: snap.worker,
				Source: link.GetParentHostId(), Transport: link.GetTransport(),
				Direction: link.GetDirection(), Technique: link.GetTechnique(),
				State: link.GetState(), Depth: link.GetDepth(),
				LastError: link.GetLastError(), CreatedAt: link.GetCreatedAt(),
				UpdatedAt: link.GetUpdatedAt(), TargetAddr: targetAddr,
			}
			// 子级未接入：指向目标地址伪节点，保留投递推进状态可见。
			edge.Target = link.GetChildHostId()
			if edge.Target == "" {
				edge.Target = fmt.Sprintf("%s%s:%s", topologyTargetNodePrefix, snap.worker, link.GetLinkId())
				if !targetSeen[edge.Target] {
					targetSeen[edge.Target] = true
					total++
					graph.Nodes = append(graph.Nodes, topologyNode{
						ID: edge.Target, Kind: topologyNodeTarget, Worker: snap.worker,
						Hostname: targetAddr, OsType: link.GetTransport(),
						Remark: link.GetTechnique(), Entry: "target",
						EntryAddr: targetAddr, Depth: link.GetDepth(),
					})
					graph.Stats.Targets++
				}
			}
			if row, ok := deliveries[link.GetLinkId()]; ok {
				edge.Delivery = &topologyDelivery{
					State: row.State, Detail: row.Detail, Target: row.Target,
					Technique: row.Technique, Operator: row.Operator,
					AutoStart: row.AutoStart, AcceptedAt: row.AcceptedAt,
					FinishedAt: row.FinishedAt,
				}
				graph.Stats.Deliveries++
			}
			graph.Edges = append(graph.Edges, edge)
			graph.Stats.Links++
			switch edge.State {
			case "active":
				graph.Stats.ActiveLinks++
			case "pending":
				graph.Stats.Pending++
			}
		}
	}

	graph.TotalNodes = total
	message := "获取数据成功！"
	if total > topologyMaxNodes {
		// 不返回半张图——半图会被误读成真实拓扑。让操作员按监听器节点过滤。
		graph.Truncated = true
		graph.Nodes = []topologyNode{}
		graph.Edges = []topologyEdge{}
		message = fmt.Sprintf("节点总数 %d 超过上限 %d，已省略图形数据，请按监听器节点过滤", total, topologyMaxNodes)
	}
	c.JSON(200, gin.H{"code": 200, "message": message, "data": graph})
}

// collectListenerSnapshot 采一个监听器节点的主机与链路。
//
// 链路方法是可选能力：旧节点回 UNIMPLEMENTED 是正常降级（不写台账离线原因），
// 其余错误记为该节点不可达。
func (h *Handler) collectListenerSnapshot(worker string) listenerSnapshot {
	snap := listenerSnapshot{worker: worker}
	ctx, cancel := context.WithTimeout(context.Background(), topologyDialTimeout)
	defer cancel()

	var hosts *pb.HostList
	err := h.Registry.CallListener(ctx, worker, func(client pb.ListenerWorkerServiceClient) error {
		var callErr error
		hosts, callErr = client.ListHosts(ctx, &pb.Empty{})
		return callErr
	})
	if err != nil {
		snap.err = fmt.Errorf("读取主机失败：%w", err)
		return snap
	}
	if hosts != nil {
		snap.hosts = hosts.GetHosts()
	}

	var links *pb.LateralLinkList
	err = h.Registry.CallListenerQuiet(ctx, worker, func(client pb.ListenerWorkerServiceClient) error {
		var callErr error
		links, callErr = client.ListLateralLinks(ctx, &pb.ListLateralLinksReq{})
		return callErr
	})
	switch {
	case err == nil:
		if links != nil {
			snap.links = links.GetLinks()
		}
	case grpcstatus.Code(err) == codes.Unimplemented:
		snap.noLinks = true
	default:
		// 链路明细只是补充信息：主机已经在手，MUST NOT 因它读不到就丢掉
		// 整个节点的数据，也不写台账离线原因（CallListenerQuiet）。
		snap.linkErr = err.Error()
	}
	return snap
}
