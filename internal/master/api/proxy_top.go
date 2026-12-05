package api

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/registry"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/util"
	"xuantong/sdk/workersdk"
)

// 代理 TOP：把「代理节点 / 已建转发主机 / 横向链路 / 计划中的连接」聚合成一张
// 关系图，并支持把图保存成编排草稿、执行、中止与恢复。全部数据来自现有台账与
// 节点 RPC，不新增持久化协议。执行状态落 master.db 的 proxy_top_plan（一台代理
// 节点一份 plan），执行过程只在本进程内存运行。

// TOP 图元素词表。
const (
	proxyTopNodeWorker  = "worker"
	proxyTopNodeHost    = "host"
	proxyTopEdgeAttach  = "attach"
	proxyTopEdgeLateral = "lateral"
	proxyTopEdgeProbe   = "probe"
)

// 编排规模与执行参数。
const (
	proxyTopMaxNodes   = 200
	proxyTopMaxEdges   = 400
	proxyTopWaitTunnel = 20 * time.Second       // planned host 等待控制隧道（design §6.3）
	proxyTopWaitReady  = 15 * time.Second       // 已建转发等待隧道
	proxyTopPollPeriod = 500 * time.Millisecond // 轮询 ListForwards 的间隔
	proxyTopProbeMs    = 8000                   // 单条边探测超时（毫秒）
)

// 步骤状态词表。
const (
	proxyTopStepPending = "pending"
	proxyTopStepRunning = "running"
	proxyTopStepSuccess = "success"
	proxyTopStepFailed  = "failed"
	proxyTopStepSkipped = "skipped"
)

// ---------- 图 JSON 模型（与前端约定的 design §6.1） ----------

// proxyTopWorker 是左上角的代理节点摘要。
type proxyTopWorker struct {
	Name       string `json:"name"`
	PublicAddr string `json:"public_addr"`
	Online     bool   `json:"online"`
}

// proxyTopNodeMeta 是图节点的展示元数据。
//
// 已建转发主机带 forward_id/listen_port/mode/exit_mode/status/relay；
// 内网叶子额外带 lateral_parent/lateral_depth；草稿节点带 planned=true。
type proxyTopNodeMeta struct {
	PublicAddr    string `json:"public_addr,omitempty"`
	PortMin       int    `json:"port_min,omitempty"`
	PortMax       int    `json:"port_max,omitempty"`
	OS            string `json:"os,omitempty"`
	LocalIP       string `json:"local_ip,omitempty"`
	EgressIP      string `json:"egress_ip,omitempty"`
	Listener      string `json:"listener,omitempty"`
	HostID        string `json:"host_id,omitempty"`
	ForwardID     string `json:"forward_id,omitempty"`
	ListenPort    int    `json:"listen_port,omitempty"`
	Mode          string `json:"mode,omitempty"`
	ExitMode      string `json:"exit_mode,omitempty"`
	Status        string `json:"status,omitempty"`
	Relay         string `json:"relay,omitempty"`
	LateralParent string `json:"lateral_parent,omitempty"`
	LateralDepth  int    `json:"lateral_depth,omitempty"`
	Planned       bool   `json:"planned,omitempty"`
}

// proxyTopNode 是关系图上的一个节点（worker 或受控主机）。
type proxyTopNode struct {
	ID     string           `json:"id"`
	Kind   string           `json:"kind"`
	Worker string           `json:"worker"`
	HostID string           `json:"host_id,omitempty"`
	Name   string           `json:"name"`
	X      float64          `json:"x"`
	Y      float64          `json:"y"`
	Meta   proxyTopNodeMeta `json:"meta"`
}

// proxyTopEdge 是关系图上的一条边：已建代理（attach）/ 横向链路（lateral）/
// 编排计划中的连接（probe）。
type proxyTopEdge struct {
	ID          string `json:"id"`
	From        string `json:"from"`
	To          string `json:"to"`
	Kind        string `json:"kind"`
	Status      string `json:"status"`
	Label       string `json:"label,omitempty"`
	Planned     bool   `json:"planned,omitempty"`
	ProbeTarget string `json:"probe_target,omitempty"`
	// Error 是计划边的最近一次失败原因（执行失败后保持可见、前端标红）。
	Error string `json:"error,omitempty"`
}

// proxyTopUnproxiedHost 是左侧「尚未建代理的在线主机」列表项。
type proxyTopUnproxiedHost struct {
	HostID        string `json:"host_id"`
	Hostname      string `json:"hostname"`
	LocalIP       string `json:"local_ip"`
	RemoteIP      string `json:"remote_ip"`
	OS            string `json:"os"`
	Listener      string `json:"listener"`
	Online        bool   `json:"online"`
	LateralParent string `json:"lateral_parent"`
}

// proxyTopStats 是统计徽标数据。
type proxyTopStats struct {
	Workers   int `json:"workers"`
	Hosts     int `json:"hosts"`
	Proxied   int `json:"proxied"`
	Unproxied int `json:"unproxied"`
	Socks5    int `json:"socks5"`
	Links     int `json:"links"`
}

// proxyTopPlanView 是 TOP 图里携带的编排草稿/任务快照。
type proxyTopPlanView struct {
	ID       string          `json:"id"`
	PlanID   string          `json:"plan_id"`
	Name     string          `json:"name,omitempty"`
	Status   string          `json:"status"`
	Graph    json.RawMessage `json:"graph"`
	Progress json.RawMessage `json:"progress"`
	Error    string          `json:"error"`
}

// proxyTopGraphRsp 是 /c2/proxy/top/graph 的应答体（design §6.1）。
type proxyTopGraphRsp struct {
	Workers        []proxyTopWorker        `json:"workers"`
	Nodes          []proxyTopNode          `json:"nodes"`
	Edges          []proxyTopEdge          `json:"edges"`
	UnproxiedHosts []proxyTopUnproxiedHost `json:"unproxied_hosts"`
	Plan           *proxyTopPlanView       `json:"plan"`
	Stats          proxyTopStats           `json:"stats"`
}

// ---------- 草稿图 JSON 模型（/top/plan/save 的 body.graph） ----------

// proxyTopGraphNode 是草稿图里的节点。
type proxyTopGraphNode struct {
	ID     string             `json:"id"`
	Kind   string             `json:"kind"`
	Worker string             `json:"worker"`
	HostID string             `json:"host_id,omitempty"`
	Name   string             `json:"name"`
	X      float64            `json:"x"`
	Y      float64            `json:"y"`
	Meta   *proxyTopGraphMeta `json:"meta,omitempty"`
}

// proxyTopGraphMeta 是草稿节点的展示元数据（前端从 TOP 图原样回存）。
type proxyTopGraphMeta struct {
	Planned       bool   `json:"planned,omitempty"`
	HostID        string `json:"host_id,omitempty"`
	OS            string `json:"os,omitempty"`
	LocalIP       string `json:"local_ip,omitempty"`
	EgressIP      string `json:"egress_ip,omitempty"`
	Listener      string `json:"listener,omitempty"`
	ForwardID     string `json:"forward_id,omitempty"`
	ListenPort    int    `json:"listen_port,omitempty"`
	Mode          string `json:"mode,omitempty"`
	ExitMode      string `json:"exit_mode,omitempty"`
	Status        string `json:"status,omitempty"`
	Relay         string `json:"relay,omitempty"`
	LateralParent string `json:"lateral_parent,omitempty"`
	LateralDepth  int    `json:"lateral_depth,omitempty"`
	Online        bool   `json:"online,omitempty"`
}

// proxyTopGraphEdge 是草稿图里的边。
type proxyTopGraphEdge struct {
	ID          string `json:"id"`
	From        string `json:"from"`
	To          string `json:"to"`
	Kind        string `json:"kind"`
	Status      string `json:"status,omitempty"`
	Label       string `json:"label,omitempty"`
	Planned     bool   `json:"planned,omitempty"`
	ProbeTarget string `json:"probe_target,omitempty"`
	// Error 是计划边的失败原因（草稿回存与执行后展示都要保留）。
	Error string `json:"error,omitempty"`
}

// proxyTopGraph 是草稿图。
type proxyTopGraph struct {
	Nodes []proxyTopGraphNode `json:"nodes"`
	Edges []proxyTopGraphEdge `json:"edges"`
}

// proxyTopProgress 是执行进度（落 proxy_top_plan.ProgressJSON）。
//
// Steps 是逐步骤流水（节点与边同构）；Nodes/Edges 是前端优先消费的扁平视图。
// Worker/Managed/LinkID 是给 restore 用的内部字段（前端忽略）。
type proxyTopProgress struct {
	Steps      []proxyTopStep `json:"steps"`
	Nodes      []proxyTopStep `json:"nodes"`
	Edges      []proxyTopStep `json:"edges"`
	Current    string         `json:"current,omitempty"`
	StartedAt  int64          `json:"started_at"`
	FinishedAt int64          `json:"finished_at,omitempty"`
}

// proxyTopStep 是一个执行步骤（一个节点或一条边）。
type proxyTopStep struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"` // node / edge
	Ref       string `json:"ref,omitempty"`
	Title     string `json:"title,omitempty"`
	Status    string `json:"status"`
	RTTMs     int64  `json:"rtt_ms"`
	Error     string `json:"error"`
	ForwardID string `json:"forward_id,omitempty"`
	Worker    string `json:"worker,omitempty"`
	// Managed 表示该转发由本轮执行创建（restore 只清理这种）。
	Managed bool   `json:"managed,omitempty"`
	LinkID  string `json:"link_id,omitempty"`
}

// syncViews 用 Steps 重建前端消费的 nodes/edges 视图。
//
// 视图条目的 id 取图内节点/边的 id（前端按图 id 关联高亮）；steps 保留
// 带前缀的步骤 id 供排查。
func (p *proxyTopProgress) syncViews() {
	if p.Steps == nil {
		p.Steps = []proxyTopStep{}
	}
	p.Nodes = []proxyTopStep{}
	p.Edges = []proxyTopStep{}
	for _, step := range p.Steps {
		view := step
		if view.Ref != "" {
			view.ID = view.Ref
		}
		if view.Kind == "edge" {
			p.Edges = append(p.Edges, view)
		} else {
			p.Nodes = append(p.Nodes, view)
		}
	}
}

// newProxyTopProgress 为一张图生成全 pending 的初始进度。
func newProxyTopProgress(graph *proxyTopGraph, startedAt int64) *proxyTopProgress {
	progress := &proxyTopProgress{Steps: []proxyTopStep{}, StartedAt: startedAt}
	for _, n := range graph.Nodes {
		progress.Steps = append(progress.Steps, proxyTopStep{
			ID: "n:" + n.ID, Kind: "node", Ref: n.ID, Status: proxyTopStepPending,
			Title: proxyTopNodeTitle(&n),
		})
	}
	for _, e := range graph.Edges {
		progress.Steps = append(progress.Steps, proxyTopStep{
			ID: "e:" + e.ID, Kind: "edge", Ref: e.ID, Status: proxyTopStepPending,
			Title: proxyTopEdgeTitle(&e),
		})
	}
	progress.syncViews()
	return progress
}

// stepFor 按 ref 取进度步骤（找不到返回 nil）。
func (p *proxyTopProgress) stepFor(kind, ref string) *proxyTopStep {
	for i := range p.Steps {
		if p.Steps[i].Kind == kind && p.Steps[i].Ref == ref {
			return &p.Steps[i]
		}
	}
	return nil
}

// markRemainingSkipped 把未执行完的步骤置 skipped（失败/中止后终止剩余步骤）。
func (p *proxyTopProgress) markRemainingSkipped(reason string) {
	for i := range p.Steps {
		switch p.Steps[i].Status {
		case proxyTopStepPending, proxyTopStepRunning:
			p.Steps[i].Status = proxyTopStepSkipped
			if p.Steps[i].Error == "" {
				p.Steps[i].Error = reason
			}
		}
	}
}

// proxyTopNodeTitle 生成节点步骤的可读标题。
func proxyTopNodeTitle(n *proxyTopGraphNode) string {
	name := strings.TrimSpace(n.Name)
	if name == "" {
		name = n.ID
	}
	if n.Kind == proxyTopNodeWorker {
		return "代理节点 " + name
	}
	return "主机 " + name
}

// proxyTopEdgeTitle 生成边步骤的可读标题。
func proxyTopEdgeTitle(e *proxyTopGraphEdge) string {
	switch e.Kind {
	case proxyTopEdgeProbe:
		return "边 " + e.From + " → " + e.To + "（探测）"
	case proxyTopEdgeLateral:
		return "边 " + e.From + " → " + e.To + "（横向链路）"
	default:
		return "边 " + e.From + " → " + e.To
	}
}

// ---------- 图聚合（只读） ----------

// proxyTopProxySnap 是单个代理节点的转发原料。
type proxyTopProxySnap struct {
	worker   string
	meta     workersdk.ProxyMeta
	online   bool
	forwards []*pb.ForwardMsg
}

// proxyTopHostEntry 是聚合后的主机信息（来自监听器 ListHosts）。
type proxyTopHostEntry struct {
	info     *pb.HostInfoMsg
	listener string
}

// ProxyTopGraph 聚合代理节点、已建转发、横向链路与编排草稿，返回 TOP 图。
//
// 只读查询：不写执行日志审计，不改任何节点台账状态。参数 worker 为空表示
// 聚合全部代理节点（design §6.1）。
func (h *Handler) ProxyTopGraph(c *gin.Context) {
	var params struct {
		Worker string `json:"worker"`
	}
	_ = c.ShouldBindJSON(&params)
	wanted := strings.TrimSpace(params.Worker)

	proxyWorkers, err := model.ListWorkers(registry.KindProxy)
	if err != nil {
		failJSON(c, 500, "读取节点台账失败："+err.Error())
		return
	}
	if wanted != "" {
		filtered := make([]model.Worker, 0, 1)
		for _, w := range proxyWorkers {
			if w.Name == wanted {
				filtered = append(filtered, w)
			}
		}
		if len(filtered) == 0 {
			failJSON(c, 400, "未添加的代理节点："+wanted)
			return
		}
		proxyWorkers = filtered
	}

	// 并发拉取各代理节点的转发列表与各监听器的主机列表：任一节点不可达都只
	// 降级成「该节点 offline / 不出数据」，不影响整张图。
	proxySnaps := make([]proxyTopProxySnap, len(proxyWorkers))
	var wg sync.WaitGroup
	for i := range proxyWorkers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			proxySnaps[idx] = h.collectProxyTopWorker(proxyWorkers[idx])
		}(i)
	}
	listenerWorkers, lerr := model.ListWorkers(registry.KindListener)
	if lerr != nil {
		h.log("/c2/proxy/top/graph", "读取监听器台账失败："+lerr.Error())
	}
	listenerSnaps := make([]listenerSnapshot, len(listenerWorkers))
	for i := range listenerWorkers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			listenerSnaps[idx] = h.collectListenerSnapshot(listenerWorkers[idx].Name)
		}(i)
	}
	wg.Wait()

	hostIndex := map[string]proxyTopHostEntry{}
	for _, snap := range listenerSnaps {
		// 主机列表读取失败只跳过该监听器（不写台账离线原因由 collectListenerSnapshot
		// 的既有口径保证：链路失败静默、主机失败按需记录）。
		if snap.err != nil {
			continue
		}
		for _, info := range snap.hosts {
			if info == nil || strings.TrimSpace(info.GetId()) == "" {
				continue
			}
			if _, ok := hostIndex[info.GetId()]; ok {
				continue
			}
			hostIndex[info.GetId()] = proxyTopHostEntry{info: info, listener: snap.worker}
		}
	}

	rsp := proxyTopGraphRsp{
		Workers:        make([]proxyTopWorker, 0, len(proxySnaps)),
		Nodes:          make([]proxyTopNode, 0, len(proxySnaps)+len(hostIndex)),
		Edges:          make([]proxyTopEdge, 0, len(hostIndex)+len(proxySnaps)),
		UnproxiedHosts: make([]proxyTopUnproxiedHost, 0, len(hostIndex)),
	}
	nodesByID := map[string]int{}
	workerIndex := map[string]int{}
	socks5Forwards := 0
	proxiedHosts := map[string]bool{}

	addNode := func(node proxyTopNode) int {
		if idx, ok := nodesByID[node.ID]; ok {
			return idx
		}
		rsp.Nodes = append(rsp.Nodes, node)
		nodesByID[node.ID] = len(rsp.Nodes) - 1
		return len(rsp.Nodes) - 1
	}

	// 1) 代理节点节点
	for i, snap := range proxySnaps {
		workerIndex[snap.worker] = i
		nodeID := "w:" + snap.worker
		addNode(proxyTopNode{
			ID: nodeID, Kind: proxyTopNodeWorker, Worker: snap.worker, Name: snap.worker,
			X: 120, Y: 90 + float64(i)*150,
			Meta: proxyTopNodeMeta{
				PublicAddr: snap.meta.PublicAddr,
				PortMin:    snap.meta.PortMin, PortMax: snap.meta.PortMax,
			},
		})
		rsp.Workers = append(rsp.Workers, proxyTopWorker{
			Name: snap.worker, PublicAddr: snap.meta.PublicAddr, Online: snap.online,
		})
	}

	// 2) 已建转发 → worker→host attach 边；主机节点
	hostY := map[int]int{}
	for _, snap := range proxySnaps {
		wi := workerIndex[snap.worker]
		for _, fwd := range snap.forwards {
			hostID := strings.TrimSpace(fwd.GetHostId())
			if hostID == "" {
				continue
			}
			if fwd.GetStatus() == model.ProxyForwardClosed {
				continue
			}
			status := proxyForwardStatus(fwd.GetStatus(), fwd.GetControlConnected())
			edgeStatus := proxyForwardEdgeStatus(fwd.GetStatus(), fwd.GetControlConnected())
			mode := normalizeProxyModeText(fwd.GetMode())
			exitMode := normalizeProxyExitText(fwd.GetExitMode())
			relay := normalizeProxyRelayText(fwd.GetRelayTransport())
			if edgeStatus == "active" && mode == proxyModeSocks5 {
				socks5Forwards++
			}
			if edgeStatus == "active" {
				proxiedHosts[hostID] = true
			}

			nodeID := "h:" + hostID
			entry := hostIndex[hostID]
			if _, ok := nodesByID[nodeID]; !ok {
				meta := proxyTopNodeMeta{
					OS:       firstNonEmpty(entry.info.GetOsType(), fwd.GetHostOs()),
					LocalIP:  firstNonEmpty(proxyHostIP(entry.info), fwd.GetHostIp()),
					EgressIP: hostEgressIP(entry.info),
					Listener: firstNonEmpty(fwd.GetListenerWorker(), entry.listener),
					HostID:   hostID, ForwardID: fwd.GetId(),
					ListenPort: int(fwd.GetListenPort()),
					Mode:       mode, ExitMode: exitMode, Status: status, Relay: relay,
				}
				if entry.info != nil && entry.info.GetLateral() != nil {
					meta.LateralParent = entry.info.GetLateral().GetParentHostId()
					meta.LateralDepth = int(entry.info.GetLateral().GetDepth())
				}
				y := 90 + float64(hostY[wi])*120
				hostY[wi]++
				addNode(proxyTopNode{
					ID: nodeID, Kind: proxyTopNodeHost, Worker: snap.worker,
					HostID: hostID, Name: proxyTopHostName(entry.info, fwd, hostID),
					X: 460 + float64(meta.LateralDepth)*260, Y: y, Meta: meta,
				})
			}
			labelTarget := strings.TrimSpace(fwd.GetTarget())
			if mode == proxyModeSocks5 {
				labelTarget = "SOCKS5"
			}
			label := fmt.Sprintf("%d → %s", fwd.GetListenPort(), labelTarget)
			if labelTarget == "" {
				label = fmt.Sprintf("%d", fwd.GetListenPort())
			}
			rsp.Edges = append(rsp.Edges, proxyTopEdge{
				ID:   "e:attach:" + fwd.GetId(),
				From: "w:" + snap.worker, To: nodeID, Kind: proxyTopEdgeAttach,
				Status: edgeStatus,
				Label:  label,
			})
		}
	}

	// 3) 横向链路 → parent→child lateral 边；叶子主机节点
	hostIDs := make([]string, 0, len(hostIndex))
	for hostID := range hostIndex {
		hostIDs = append(hostIDs, hostID)
	}
	sort.Strings(hostIDs)
	childCount := 0
	for _, hostID := range hostIDs {
		entry := hostIndex[hostID]
		lat := entry.info.GetLateral()
		if lat == nil || strings.TrimSpace(lat.GetParentHostId()) == "" {
			continue
		}
		parentID := "h:" + lat.GetParentHostId()
		parentIdx, ok := nodesByID[parentID]
		if !ok {
			parentEntry := hostIndex[lat.GetParentHostId()]
			parentIdx = addNode(proxyTopNode{
				ID: parentID, Kind: proxyTopNodeHost, Worker: entry.listener,
				HostID: lat.GetParentHostId(),
				Name:   proxyTopHostName(parentEntry.info, nil, lat.GetParentHostId()),
				X:      460, Y: 90 + float64(childCount)*120,
				Meta: proxyTopNodeMeta{
					OS: parentEntry.info.GetOsType(), LocalIP: proxyHostIP(parentEntry.info),
					EgressIP: hostEgressIP(parentEntry.info), Listener: entry.listener,
					HostID: lat.GetParentHostId(),
				},
			})
		}
		childID := "h:" + hostID
		if _, ok := nodesByID[childID]; !ok {
			addNode(proxyTopNode{
				ID: childID, Kind: proxyTopNodeHost, Worker: entry.listener, HostID: hostID,
				Name: proxyTopHostName(entry.info, nil, hostID),
				X:    rsp.Nodes[parentIdx].X + 280, Y: rsp.Nodes[parentIdx].Y + float64(childCount%3)*110,
				Meta: proxyTopNodeMeta{
					OS: entry.info.GetOsType(), LocalIP: proxyHostIP(entry.info),
					EgressIP: hostEgressIP(entry.info), Listener: entry.listener,
					HostID: hostID, Status: lat.GetState(), Relay: "lateral",
					LateralParent: lat.GetParentHostId(), LateralDepth: int(lat.GetDepth()),
				},
			})
			childCount++
		}
		linkID := strings.TrimSpace(lat.GetLinkId())
		if linkID == "" {
			linkID = hostID
		}
		rsp.Edges = append(rsp.Edges, proxyTopEdge{
			ID:   "e:lateral:" + linkID,
			From: parentID, To: childID, Kind: proxyTopEdgeLateral,
			Status: lat.GetState(),
		})
	}

	// 4) 左侧未代理主机：在线且没有 active 转发。内网叶子照样列出并标注
	// lateral_parent（拖入后可经父级链路中转）。
	for _, hostID := range hostIDs {
		entry := hostIndex[hostID]
		info := entry.info
		if !info.GetOnline() || proxiedHosts[hostID] {
			continue
		}
		lateralParent := ""
		if info.GetLateral() != nil {
			lateralParent = info.GetLateral().GetParentHostId()
		}
		rsp.UnproxiedHosts = append(rsp.UnproxiedHosts, proxyTopUnproxiedHost{
			HostID: hostID, Hostname: info.GetHostname(),
			LocalIP: info.GetLocalIp(), RemoteIP: info.GetRemoteIp(),
			OS: info.GetOsType(), Listener: entry.listener, Online: true,
			LateralParent: lateralParent,
		})
	}

	// 5) 合并草稿（planned 节点与 probe 边）
	plan, planErr := model.GetProxyTopPlan(wanted)
	if planErr != nil {
		h.log("/c2/proxy/top/graph", "读取编排草稿失败："+planErr.Error())
		plan = nil
	}
	if plan != nil {
		rsp.Plan = proxyTopPlanViewOf(plan)
		var draft proxyTopGraph
		// 计划元素的执行态来自 plan.progress：草稿节点/边本身不带运行结果，
		// 不合并进度的话执行失败后 TOP 上的计划边只会是「pending」，失败红边
		// 与运行中动画都看不到。
		stepByRef := map[string]proxyTopStep{}
		if strings.TrimSpace(plan.ProgressJSON) != "" {
			var prog proxyTopProgress
			if err := json.Unmarshal([]byte(plan.ProgressJSON), &prog); err == nil {
				for _, step := range prog.Steps {
					if step.Ref != "" {
						stepByRef[step.Ref] = step
					}
				}
			}
		}
		// plannedNodeStatus 把执行步骤状态归一成节点展示状态。
		plannedNodeStatus := func(ref string) (string, string) {
			step, ok := stepByRef[ref]
			if !ok {
				return "", ""
			}
			switch step.Status {
			case proxyTopStepSuccess:
				return "active", ""
			case proxyTopStepFailed:
				return "failed", step.Error
			case proxyTopStepRunning:
				return "running", ""
			case proxyTopStepSkipped:
				return "pending", step.Error
			default:
				return "pending", ""
			}
		}
		// plannedEdgeStatus 把执行步骤状态归一成边状态词表（无进度记录时返回空串，
		// 由草稿里保存的状态兜底）。
		plannedEdgeStatus := func(ref string) (string, string) {
			step, ok := stepByRef[ref]
			if !ok {
				return "", ""
			}
			switch step.Status {
			case proxyTopStepSuccess:
				return "success", ""
			case proxyTopStepFailed:
				return "failed", step.Error
			case proxyTopStepRunning:
				return "running", ""
			case proxyTopStepSkipped:
				return "pending", step.Error
			default:
				return proxyTopStepPending, ""
			}
		}
		if strings.TrimSpace(plan.GraphJSON) != "" {
			if err := json.Unmarshal([]byte(plan.GraphJSON), &draft); err == nil {
				// draftRemap 把「已被真实台账节点取代」的 planned 节点映射到
				// 真实节点 id：执行成功后同一台主机会同时存在于草稿与台账，
				// 不重映射会让图里出现两个节点、计划边指到看不见的那个。
				draftRemap := map[string]string{}
				for i := range draft.Nodes {
					n := &draft.Nodes[i]
					if n.ID == "" {
						continue
					}
					if _, ok := nodesByID[n.ID]; ok {
						continue
					}
					if n.Kind == proxyTopNodeHost {
						if hostID := proxyTopHostID(n); hostID != "" {
							realID := "h:" + hostID
							if _, ok := nodesByID[realID]; ok {
								// 真实主机节点已在图里（转发落台账）：跳过 planned
								// 节点，把引用它的计划边重映射到真实节点。
								draftRemap[n.ID] = realID
								continue
							}
						}
					}
					meta := proxyTopNodeMeta{Planned: true}
					if n.Meta != nil {
						meta.HostID = n.Meta.HostID
						meta.OS = n.Meta.OS
						meta.LocalIP = n.Meta.LocalIP
						meta.EgressIP = n.Meta.EgressIP
						meta.Listener = n.Meta.Listener
						meta.LateralParent = n.Meta.LateralParent
						meta.LateralDepth = n.Meta.LateralDepth
					}
					if n.Kind == proxyTopNodeHost {
						meta.Planned = true
						if st, _ := plannedNodeStatus(n.ID); st != "" {
							meta.Status = st
						}
						addNode(proxyTopNode{
							ID: n.ID, Kind: proxyTopNodeHost, Worker: n.Worker,
							HostID: proxyTopHostID(n), Name: firstNonEmpty(n.Name, n.ID),
							X: n.X, Y: n.Y, Meta: meta,
						})
					}
				}
				for i := range draft.Edges {
					e := &draft.Edges[i]
					if e.ID == "" || e.From == e.To {
						continue
					}
					from, to := e.From, e.To
					if mapped, ok := draftRemap[from]; ok {
						from = mapped
					}
					if mapped, ok := draftRemap[to]; ok {
						to = mapped
					}
					if from == to {
						continue
					}
					if _, ok := nodesByID[from]; !ok {
						continue
					}
					if _, ok := nodesByID[to]; !ok {
						continue
					}
					edgeStatus, edgeError := plannedEdgeStatus(e.ID)
					if edgeStatus == "" {
						edgeStatus = firstNonEmpty(e.Status, proxyTopStepPending)
					}
					rsp.Edges = append(rsp.Edges, proxyTopEdge{
						ID: e.ID, From: from, To: to, Kind: firstNonEmpty(e.Kind, proxyTopEdgeProbe),
						Status: edgeStatus,
						Label:  e.Label, Planned: true, ProbeTarget: e.ProbeTarget,
						Error: firstNonEmpty(edgeError, e.Error),
					})
				}
			}
		}
	}

	// 6) 统计
	for _, node := range rsp.Nodes {
		if node.Kind == proxyTopNodeHost {
			rsp.Stats.Hosts++
		}
	}
	rsp.Stats.Workers = len(rsp.Workers)
	rsp.Stats.Proxied = len(proxiedHosts)
	rsp.Stats.Unproxied = len(rsp.UnproxiedHosts)
	rsp.Stats.Socks5 = socks5Forwards
	rsp.Stats.Links = len(rsp.Edges)
	c.JSON(200, gin.H{"code": 200, "message": "获取数据成功！", "data": rsp})
}

// collectProxyTopWorker 采一个代理节点的转发列表（失败只标 offline，不中断聚合）。
func (h *Handler) collectProxyTopWorker(w model.Worker) proxyTopProxySnap {
	snap := proxyTopProxySnap{worker: w.Name, meta: workersdk.ParseProxyMeta(w.MetaJSON), online: false}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var rsp *pb.ListForwardsRsp
	err := h.Registry.CallProxyOptional(ctx, w.Name, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		rsp, callErr = client.ListForwards(ctx, &pb.ListForwardsReq{AliveOnly: false})
		return callErr
	})
	if err != nil {
		return snap
	}
	snap.online = true
	if rsp != nil {
		snap.forwards = rsp.GetForwards()
	}
	return snap
}

// proxyTopPlanViewOf 把 DB 里的 plan 转成图应答里的 plan 对象。
func proxyTopPlanViewOf(plan *model.ProxyTopPlan) *proxyTopPlanView {
	if plan == nil {
		return nil
	}
	view := &proxyTopPlanView{
		ID: plan.Id, PlanID: plan.Id, Name: plan.Name,
		Status: plan.Status, Error: plan.Error,
	}
	view.Graph = validJSONOr(plan.GraphJSON, `{"nodes":[],"edges":[]}`)
	view.Progress = validJSONOr(plan.ProgressJSON, `{"steps":[],"nodes":[],"edges":[]}`)
	return view
}

// validJSONOr 返回合法 JSON 原文；空串或非法时返回 fallback。
func validJSONOr(raw, fallback string) json.RawMessage {
	raw = strings.TrimSpace(raw)
	if raw == "" || !json.Valid([]byte(raw)) {
		return json.RawMessage(fallback)
	}
	return json.RawMessage(raw)
}

// proxyTopHostName 取主机节点的展示名。
func proxyTopHostName(info *pb.HostInfoMsg, fwd *pb.ForwardMsg, hostID string) string {
	if info != nil && strings.TrimSpace(info.GetHostname()) != "" {
		return info.GetHostname()
	}
	if fwd != nil && strings.TrimSpace(fwd.GetHostName()) != "" {
		return fwd.GetHostName()
	}
	return hostID
}

// hostEgressIP 取主机的出口地址：优先出口 IP，缺失回落本地 IP。
//
// 代理链路的「出口 IP」在 TOP 上是外部客户端看到的源地址侧；内网叶子没有
// 可路由出口时回落本地 IP，前端会同时展示本地 IP，不会误读。
func hostEgressIP(info *pb.HostInfoMsg) string {
	if info == nil {
		return ""
	}
	if ip := strings.TrimSpace(info.GetRemoteIp()); ip != "" {
		return ip
	}
	return strings.TrimSpace(info.GetLocalIp())
}

// firstNonEmpty 返回第一个非空（去空白后）字符串。
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// proxyTopHostID 从草稿节点解析主机标识：优先显式 host_id，其次从节点 id
// 的 h:/host: 前缀里取；plan: 前缀的节点必须显式带 host_id。
func proxyTopHostID(n *proxyTopGraphNode) string {
	if n == nil {
		return ""
	}
	if v := strings.TrimSpace(n.HostID); v != "" {
		return v
	}
	if n.Meta != nil && strings.TrimSpace(n.Meta.HostID) != "" {
		return n.Meta.HostID
	}
	id := strings.TrimSpace(n.ID)
	for _, prefix := range []string{"h:", "host:"} {
		if strings.HasPrefix(id, prefix) {
			return strings.TrimPrefix(id, prefix)
		}
	}
	if strings.HasPrefix(id, "plan:") {
		return ""
	}
	return id
}

// ---------- 草稿保存 ----------

// ProxyTopPlanSave 保存（覆盖）代理 TOP 编排草稿。
//
// 一台代理节点只保留一份 plan；执行中的 plan 拒绝修改（design §6.2）。
// 权限 proxy:op。
func (h *Handler) ProxyTopPlanSave(c *gin.Context) {
	if !h.requirePerm(c, PermProxyOp) {
		return
	}
	var params struct {
		Worker string          `json:"worker"`
		Name   string          `json:"name"`
		Graph  json.RawMessage `json:"graph"`
	}
	c.ShouldBindJSON(&params)
	workerName := strings.TrimSpace(params.Worker)
	if workerName == "" {
		failJSON(c, 400, "请选择代理节点！")
		return
	}
	if _, err := h.Registry.Get(registry.KindProxy, workerName); err != nil {
		failJSON(c, 400, "未添加的代理节点："+workerName)
		return
	}
	old, err := model.GetProxyTopPlan(workerName)
	if err != nil {
		failJSON(c, 500, "读取编排草稿失败："+err.Error())
		return
	}
	if old != nil && old.Status == model.ProxyTopRunning {
		failJSON(c, 400, "编排任务执行中，不可修改（请先终止任务）")
		return
	}

	graph := proxyTopGraph{Nodes: []proxyTopGraphNode{}, Edges: []proxyTopGraphEdge{}}
	if raw := strings.TrimSpace(string(params.Graph)); raw != "" && raw != "null" {
		if err := json.Unmarshal([]byte(raw), &graph); err != nil {
			failJSON(c, 400, "编排图 JSON 格式错误")
			return
		}
	}
	if bizErr := validateProxyTopGraph(&graph); bizErr != nil {
		failJSON(c, bizErr.code, bizErr.msg)
		return
	}
	normalized, err := json.Marshal(graph)
	if err != nil {
		failJSON(c, 500, "编排图序列化失败")
		return
	}

	now := time.Now().Unix()
	plan := &model.ProxyTopPlan{
		Id: util.CreateUUID(), Worker: workerName, Name: strings.TrimSpace(params.Name),
		GraphJSON: string(normalized), Status: model.ProxyTopDraft,
		CreatedBy: h.currentUser(c), CreatedAt: now, UpdatedAt: now,
	}
	if old != nil {
		plan.Id = old.Id
		plan.CreatedAt = old.CreatedAt
	}
	if err := model.SaveProxyTopPlan(plan); err != nil {
		failJSON(c, 500, "保存编排草稿失败："+err.Error())
		return
	}
	h.auditProxyTop(c, model.AuditActionProxyTopSave, workerName, plan.Id,
		fmt.Sprintf("保存代理 TOP 编排草稿 %s（节点 %d，边 %d）", plan.Id, len(graph.Nodes), len(graph.Edges)), true, "")
	c.JSON(200, gin.H{"code": 200, "message": "编排草稿已保存", "data": gin.H{
		"plan_id": plan.Id, "id": plan.Id, "name": plan.Name, "status": plan.Status,
		"graph": graph,
	}})
}

// validateProxyTopGraph 校验草稿图结构：id 唯一、边两端存在、无自环与同向重复。
func validateProxyTopGraph(graph *proxyTopGraph) *proxyBizError {
	if graph == nil {
		return proxyFail(400, "编排图为空")
	}
	if len(graph.Nodes) > proxyTopMaxNodes {
		return proxyFail(400, "节点数超过上限 %d", proxyTopMaxNodes)
	}
	if len(graph.Edges) > proxyTopMaxEdges {
		return proxyFail(400, "边数超过上限 %d", proxyTopMaxEdges)
	}
	nodeIDs := map[string]bool{}
	for i := range graph.Nodes {
		n := &graph.Nodes[i]
		id := strings.TrimSpace(n.ID)
		if id == "" {
			return proxyFail(400, "第 %d 个节点缺少 id", i+1)
		}
		if nodeIDs[id] {
			return proxyFail(400, "节点 id 重复：%s", id)
		}
		nodeIDs[id] = true
		switch n.Kind {
		case proxyTopNodeWorker, proxyTopNodeHost:
		default:
			return proxyFail(400, "节点 %s 的类型非法（只能是 worker 或 host）", id)
		}
		if n.Kind == proxyTopNodeHost && proxyTopHostID(n) == "" {
			return proxyFail(400, "主机节点 %s 缺少主机标识", id)
		}
		if n.Kind == proxyTopNodeWorker && strings.TrimSpace(n.Worker) == "" {
			n.Worker = strings.TrimPrefix(id, "w:")
		}
	}
	edgeSeen := map[string]bool{}
	directionSeen := map[string]bool{}
	for i := range graph.Edges {
		e := &graph.Edges[i]
		if strings.TrimSpace(e.ID) == "" {
			return proxyFail(400, "第 %d 条边缺少 id", i+1)
		}
		if edgeSeen[e.ID] {
			return proxyFail(400, "边 id 重复：%s", e.ID)
		}
		edgeSeen[e.ID] = true
		if !nodeIDs[e.From] {
			return proxyFail(400, "边 %s 的起点 %s 不在图中", e.ID, e.From)
		}
		if !nodeIDs[e.To] {
			return proxyFail(400, "边 %s 的终点 %s 不在图中", e.ID, e.To)
		}
		if e.From == e.To {
			return proxyFail(400, "边 %s 不能是自环", e.ID)
		}
		switch e.Kind {
		case proxyTopEdgeAttach, proxyTopEdgeLateral, proxyTopEdgeProbe:
		default:
			return proxyFail(400, "边 %s 的类型非法（只能是 attach/lateral/probe）", e.ID)
		}
		key := e.From + "->" + e.To
		if directionSeen[key] {
			return proxyFail(400, "存在同向重复的边：%s → %s", e.From, e.To)
		}
		directionSeen[key] = true
		if target := strings.TrimSpace(e.ProbeTarget); target != "" {
			if err := validateTarget(target); err != nil {
				return proxyFail(400, "边 %s 的探测目标非法：%s", e.ID, err.Error())
			}
		}
	}
	return nil
}

// ---------- 执行状态查询 ----------

// ProxyTopStatus 返回 plan 的执行状态与进度（只读，权限 proxy:view）。
func (h *Handler) ProxyTopStatus(c *gin.Context) {
	var params struct {
		Worker string `json:"worker"`
		PlanID string `json:"plan_id"`
	}
	_ = c.ShouldBindJSON(&params)
	plan, bizErr := h.proxyTopPlanFor(params.Worker, params.PlanID)
	if bizErr != nil {
		failJSON(c, bizErr.code, bizErr.msg)
		return
	}
	progress := validJSONOr(plan.ProgressJSON, `{"steps":[],"nodes":[],"edges":[]}`)
	c.JSON(200, gin.H{"code": 200, "message": "获取数据成功！", "data": gin.H{
		"id": plan.Id, "plan_id": plan.Id, "name": plan.Name, "status": plan.Status,
		"progress": progress, "error": plan.Error,
		"started_at": plan.StartedAt, "finished_at": plan.FinishedAt, "updated_at": plan.UpdatedAt,
	}})
}

// proxyTopPlanFor 解析请求要操作的 plan：校验代理节点存在、plan 已保存、plan_id 匹配。
func (h *Handler) proxyTopPlanFor(workerName, planID string) (*model.ProxyTopPlan, *proxyBizError) {
	workerName = strings.TrimSpace(workerName)
	if workerName == "" {
		return nil, proxyFail(400, "请选择代理节点！")
	}
	if _, err := h.Registry.Get(registry.KindProxy, workerName); err != nil {
		return nil, proxyFail(400, "未添加的代理节点：%s", workerName)
	}
	plan, err := model.GetProxyTopPlan(workerName)
	if err != nil {
		return nil, proxyFail(500, "读取编排任务失败：%s", err.Error())
	}
	if plan == nil {
		return nil, proxyFail(400, "尚未保存编排草稿")
	}
	if want := strings.TrimSpace(planID); want != "" && want != plan.Id {
		return nil, proxyFail(400, "编排任务不存在或已被更新")
	}
	return plan, nil
}

// ---------- 执行 ----------

// proxyTopRun 是一次在跑的编排任务（仅进程内存；master 重启即丢）。
type proxyTopRun struct {
	planID string
	worker string
	cancel context.CancelFunc
	done   chan struct{}
}

// proxyTopRuns 保存在跑的编排任务，按 plan id 索引。save/restore 用它识别
// 「running 但没有活动 goroutine」的残留状态（master 重启等）。
var proxyTopRuns = struct {
	sync.Mutex
	m map[string]*proxyTopRun
}{m: map[string]*proxyTopRun{}}

// proxyTopRunGet 取一个在跑的任务。
func proxyTopRunGet(planID string) *proxyTopRun {
	proxyTopRuns.Lock()
	defer proxyTopRuns.Unlock()
	return proxyTopRuns.m[planID]
}

// proxyTopRunBegin 原子登记一个在跑的任务；同 plan 已有活动任务时返回 false。
//
// 并发两条 /top/run 请求都能看到 DB 里的 draft 状态，必须靠进程内原子登记
// 防止同一 plan 起两个执行 goroutine（互相覆盖进度与状态）。
func proxyTopRunBegin(run *proxyTopRun) bool {
	proxyTopRuns.Lock()
	defer proxyTopRuns.Unlock()
	if _, ok := proxyTopRuns.m[run.planID]; ok {
		return false
	}
	proxyTopRuns.m[run.planID] = run
	return true
}

// proxyTopRunDelete 移除一个在跑的任务。
func proxyTopRunDelete(planID string) {
	proxyTopRuns.Lock()
	defer proxyTopRuns.Unlock()
	delete(proxyTopRuns.m, planID)
}

// ProxyTopRun 执行编排草稿（仅管理员）。
//
// 校验草稿与主机在线后生成执行前快照，把状态置 running 并在后台 goroutine
// 按拓扑序串行执行；接口立即返回 {plan_id,id,status:"running"}。
func (h *Handler) ProxyTopRun(c *gin.Context) {
	if !h.requirePerm(c, PermProxyDanger) {
		return
	}
	var params struct {
		Worker string `json:"worker"`
		PlanID string `json:"plan_id"`
	}
	c.ShouldBindJSON(&params)
	plan, bizErr := h.proxyTopPlanFor(params.Worker, params.PlanID)
	if bizErr != nil {
		failJSON(c, bizErr.code, bizErr.msg)
		return
	}
	if plan.Status == model.ProxyTopRunning {
		failJSON(c, 400, "编排任务执行中，不可修改（请先终止任务）")
		return
	}
	graph, bizErr := parseProxyTopPlanGraph(plan.GraphJSON)
	if bizErr != nil {
		failJSON(c, bizErr.code, bizErr.msg)
		return
	}
	if len(graph.Nodes) == 0 {
		failJSON(c, 400, "编排为空：请先把未代理主机拖入画布并保存草稿")
		return
	}
	if bizErr := validateProxyTopGraph(graph); bizErr != nil {
		failJSON(c, bizErr.code, bizErr.msg)
		return
	}

	// 预检：worker 在线、planned 主机在线且能力满足（不通过就不启动任务）。
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	if bizErr := h.proxyTopPrecheck(ctx, plan.Worker, graph); bizErr != nil {
		cancel()
		failJSON(c, bizErr.code, bizErr.msg)
		return
	}
	cancel()

	now := time.Now().Unix()
	progress := newProxyTopProgress(graph, now)
	progressJSON, _ := json.Marshal(progress)
	graphJSON, _ := json.Marshal(graph)
	// 执行前快照 = 当前草稿图；恢复时回滚到它。
	plan.GraphJSON = string(graphJSON)
	plan.SnapshotJSON = string(graphJSON)
	plan.ProgressJSON = string(progressJSON)
	plan.Status = model.ProxyTopRunning
	plan.Error = ""
	plan.StartedAt = now
	plan.FinishedAt = 0
	plan.UpdatedAt = now

	runCtx, runCancel := context.WithCancel(context.Background())
	run := &proxyTopRun{planID: plan.Id, worker: plan.Worker, cancel: runCancel, done: make(chan struct{})}
	if !proxyTopRunBegin(run) {
		runCancel()
		failJSON(c, 400, "编排任务执行中，不可修改（请先终止任务）")
		return
	}
	if err := model.SaveProxyTopPlan(plan); err != nil {
		proxyTopRunDelete(plan.Id)
		runCancel()
		failJSON(c, 500, "保存执行状态失败："+err.Error())
		return
	}
	operator := h.currentUser(c)
	go h.runProxyTopPlan(runCtx, run, plan, graph, progress, operator)

	h.auditProxyTop(c, model.AuditActionProxyTopRun, plan.Worker, plan.Id,
		fmt.Sprintf("执行代理 TOP 编排 %s（节点 %d，边 %d）", plan.Id, len(graph.Nodes), len(graph.Edges)), true, "")
	c.JSON(200, gin.H{"code": 200, "message": "编排任务已开始执行", "data": gin.H{
		"plan_id": plan.Id, "id": plan.Id, "status": plan.Status,
	}})
}

// parseProxyTopPlanGraph 把 plan 里保存的图 JSON 解析成结构体。
func parseProxyTopPlanGraph(raw string) (*proxyTopGraph, *proxyBizError) {
	graph := &proxyTopGraph{Nodes: []proxyTopGraphNode{}, Edges: []proxyTopGraphEdge{}}
	if strings.TrimSpace(raw) == "" {
		return graph, nil
	}
	if err := json.Unmarshal([]byte(raw), graph); err != nil {
		return nil, proxyFail(400, "编排图 JSON 损坏，请重新保存草稿")
	}
	return graph, nil
}

// proxyTopPrecheck 在启动执行前校验：proxy worker 在线、planned 主机在线且能力满足。
func (h *Handler) proxyTopPrecheck(ctx context.Context, planWorker string, graph *proxyTopGraph) *proxyBizError {
	for i := range graph.Nodes {
		n := &graph.Nodes[i]
		if n.Kind == proxyTopNodeWorker {
			workerName := proxyTopNodeWorkerName(n, planWorker)
			if _, err := h.Registry.Get(registry.KindProxy, workerName); err != nil {
				return proxyFail(400, "未添加的代理节点：%s", workerName)
			}
			if err := h.proxyTopPingWorker(ctx, workerName); err != nil {
				return proxyFail(400, "代理节点 %s 不在线：%s", workerName, err.Error())
			}
			continue
		}
		// 已建转发的主机只需等待隧道，执行阶段再判断；planned 主机必须在线。
		if n.Meta != nil && strings.TrimSpace(n.Meta.ForwardID) != "" {
			continue
		}
		hostID := proxyTopHostID(n)
		if hostID == "" {
			return proxyFail(400, "主机节点 %s 缺少主机标识", n.ID)
		}
		info, err := h.hostInfo(ctx, hostID)
		if err != nil || info == nil {
			return proxyFail(400, "主机 %s 不可用：%s", hostID, errorText(err))
		}
		if !info.GetOnline() {
			return proxyFail(400, "主机 %s 不在线，无法执行编排", hostID)
		}
		workerName := proxyTopNodeWorkerName(n, planWorker)
		if _, err := h.Registry.Get(registry.KindProxy, workerName); err != nil {
			return proxyFail(400, "主机 %s 所属代理节点 %s 未添加", hostID, workerName)
		}
		if err := h.ensureProxyWorkerMode(workerName, proxyModeSocks5, proxyExitBeacon); err != nil {
			return proxyFail(400, "代理节点 %s：%s", workerName, err.Error())
		}
		relay := proxyRelayDirect
		if proxyHostIsLateralLeaf(info) {
			relay = proxyRelayLateral
		}
		if err := ensureProxyHostCaps(info, proxyModeSocks5, relay); err != nil {
			return proxyFail(400, "主机 %s：%s", hostID, err.Error())
		}
	}
	return nil
}

// proxyTopNodeWorkerName 解析节点归属的代理节点：节点 worker 字段优先，缺省用 plan 的节点。
func proxyTopNodeWorkerName(n *proxyTopGraphNode, planWorker string) string {
	if n != nil && strings.TrimSpace(n.Worker) != "" {
		return strings.TrimSpace(n.Worker)
	}
	if n != nil && n.Kind == proxyTopNodeWorker {
		return strings.TrimPrefix(strings.TrimSpace(n.ID), "w:")
	}
	return strings.TrimSpace(planWorker)
}

// proxyTopPingWorker 以 ListForwards 探活代理节点（成功即在线）。
func (h *Handler) proxyTopPingWorker(ctx context.Context, workerName string) error {
	pingCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	return h.Registry.CallProxyOptional(pingCtx, workerName, func(client pb.ProxyWorkerServiceClient) error {
		_, err := client.ListForwards(pingCtx, &pb.ListForwardsReq{AliveOnly: true})
		return err
	})
}

// errorText 把 nil/non-nil error 转成可读文本。
func errorText(err error) string {
	if err == nil {
		return "未知错误"
	}
	return err.Error()
}

// runProxyTopPlan 是执行引擎：按 节点 → 边 的固定顺序串行执行，任一步失败
// 立即终止（剩余步骤 skipped），失败/中止时已建资源保留在 progress 里供 restore。
func (h *Handler) runProxyTopPlan(ctx context.Context, run *proxyTopRun, plan *model.ProxyTopPlan,
	graph *proxyTopGraph, progress *proxyTopProgress, operator string) {
	defer func() {
		proxyTopRunDelete(plan.Id)
		close(run.done)
	}()
	startedAt := progress.StartedAt

	// 进度落库助手：每完成一步都刷新，前端 1.5s 轮询即可看到逐步骤状态。
	persist := func(status, errMsg string, finished bool) {
		progress.syncViews()
		finishedAt := int64(0)
		if finished {
			finishedAt = time.Now().Unix()
			progress.FinishedAt = finishedAt
		}
		raw, _ := json.Marshal(progress)
		_ = model.UpdateProxyTopPlanRun(plan.Id, status, errMsg, string(raw), time.Now().Unix(), startedAt, finishedAt)
	}

	// 失败/中止的统一收尾。
	failOrAbort := func(errMsg string, aborted bool) {
		progress.markRemainingSkipped(firstNonEmpty(errMsg, "编排已终止"))
		if aborted {
			// 中止：尽力删除本轮创建的转发并恢复执行前图（与 restore 语义相同）。
			failures := h.proxyTopCleanupResources(progress)
			msg := "编排已终止"
			if len(failures) > 0 {
				msg += "；清理失败：" + strings.Join(failures, "；")
			}
			h.proxyTopRestoreGraph(plan, progress, msg, model.ProxyTopAborted)
			persist(model.ProxyTopAborted, msg, true)
			return
		}
		persist(model.ProxyTopFailed, errMsg, true)
	}

	// 1) 节点：worker 在线校验 / 主机建代理转发或等待隧道。
	for i := range graph.Nodes {
		n := &graph.Nodes[i]
		if ctx.Err() != nil {
			failOrAbort("编排已终止", true)
			return
		}
		step := progress.stepFor("node", n.ID)
		if step == nil {
			continue
		}
		step.Status = proxyTopStepRunning
		progress.Current = step.ID
		persist(model.ProxyTopRunning, "", false)

		var stepErr error
		persistStep := func() { persist(model.ProxyTopRunning, "", false) }
		switch n.Kind {
		case proxyTopNodeWorker:
			stepErr = h.proxyTopPingWorker(ctx, proxyTopNodeWorkerName(n, plan.Worker))
		case proxyTopNodeHost:
			stepErr = h.executeProxyTopHostNode(ctx, plan.Worker, n, step, operator, persistStep)
		default:
			stepErr = fmt.Errorf("未知节点类型 %s", n.Kind)
		}
		if ctx.Err() != nil {
			step.Status = proxyTopStepSkipped
			failOrAbort("编排已终止", true)
			return
		}
		if stepErr != nil {
			step.Status = proxyTopStepFailed
			step.Error = stepErr.Error()
			failOrAbort(stepErr.Error(), false)
			return
		}
		step.Status = proxyTopStepSuccess
		step.Error = ""
		persist(model.ProxyTopRunning, "", false)
	}

	// 2) 边：attach/lateral 只是真实链路的展示，不重复执行；probe 边按源节点
	// 的 SOCKS5 出口探测目标。
	for i := range graph.Edges {
		e := &graph.Edges[i]
		if ctx.Err() != nil {
			failOrAbort("编排已终止", true)
			return
		}
		step := progress.stepFor("edge", e.ID)
		if step == nil {
			continue
		}
		step.Status = proxyTopStepRunning
		progress.Current = step.ID
		persist(model.ProxyTopRunning, "", false)

		var stepErr error
		switch e.Kind {
		case proxyTopEdgeProbe:
			stepErr = h.executeProxyTopProbeEdge(ctx, plan.Worker, graph, progress, e, step)
		default:
			// attach/lateral 边对应已存在的链路，执行阶段无需动作。
			step.Status = proxyTopStepSuccess
		}
		if stepErr != nil {
			// 中止导致 ctx 取消时，错误文本只是「编排已终止」的副产物：
			// 必须按中止收尾（清理资源 + 状态 aborted），不能记成一次失败。
			if ctx.Err() != nil {
				step.Status = proxyTopStepSkipped
				failOrAbort("编排已终止", true)
				return
			}
			step.Status = proxyTopStepFailed
			step.Error = stepErr.Error()
			failOrAbort(stepErr.Error(), false)
			return
		}
		step.Status = proxyTopStepSuccess
		step.Error = ""
		persist(model.ProxyTopRunning, "", false)
	}

	if ctx.Err() != nil {
		failOrAbort("编排已终止", true)
		return
	}
	progress.Current = ""
	persist(model.ProxyTopSuccess, "", true)
}

// executeProxyTopHostNode 执行一个主机节点：planned 主机建 SOCKS5 代理转发并
// 等待控制隧道接入；已建转发的主机只等待（必要时重新下发一次）隧道。
//
// persist 是进度回写回调：转发一创建就回写，让轮询方在等待隧道期间也能看到
// 本轮已创建的资源（中止/恢复据此清理）。
func (h *Handler) executeProxyTopHostNode(ctx context.Context, planWorker string, n *proxyTopGraphNode,
	step *proxyTopStep, operator string, persist func()) error {
	hostID := proxyTopHostID(n)
	if hostID == "" {
		return fmt.Errorf("主机节点 %s 缺少主机标识", n.ID)
	}
	workerName := proxyTopNodeWorkerName(n, planWorker)

	// 已建代理：等待隧道；超过一半等待窗口仍未接入则重新下发一次 0xB5。
	if n.Meta != nil && strings.TrimSpace(n.Meta.ForwardID) != "" {
		forwardID := strings.TrimSpace(n.Meta.ForwardID)
		if err := h.waitProxyForwardConnected(ctx, workerName, forwardID, proxyTopWaitReady/2); err != nil {
			if ctx.Err() != nil {
				return err
			}
			if redispatchErr := h.proxyTopRedispatchForward(workerName, forwardID, operator); redispatchErr != nil {
				return fmt.Errorf("控制隧道未接入，重新下发失败：%s", redispatchErr.Error())
			}
			if err := h.waitProxyForwardConnected(ctx, workerName, forwardID, proxyTopWaitReady); err != nil {
				return err
			}
		}
		step.ForwardID = forwardID
		return nil
	}

	hostCtx, hostCancel := context.WithTimeout(ctx, 12*time.Second)
	info, err := h.hostInfo(hostCtx, hostID)
	hostCancel()
	if err != nil || info == nil {
		return fmt.Errorf("主机 %s 不可用：%s", hostID, errorText(err))
	}
	if !info.GetOnline() {
		return fmt.Errorf("主机 %s 不在线", hostID)
	}

	// 幂等保护：该主机可能已有上一轮执行留下的生效转发（草稿尚未刷新）。
	// 直接复用并等待隧道，避免对同一台主机重复建 SOCKS5 出口。
	if existing, listErr := h.findActiveProxyForwardForHost(ctx, workerName, hostID); listErr == nil && existing != nil {
		forwardID := existing.GetId()
		step.ForwardID = forwardID
		step.Worker = workerName
		if err := h.waitProxyForwardConnected(ctx, workerName, forwardID, proxyTopWaitReady); err != nil {
			return fmt.Errorf("复用已有转发 %s 失败：%s", forwardID, err.Error())
		}
		return nil
	}
	relay := proxyRelayDirect
	if proxyHostIsLateralLeaf(info) {
		relay = proxyRelayLateral
	}
	created, bizErr := h.provisionProxyForward(ctx, proxyForwardSpec{
		Worker: workerName, HostID: hostID, Target: "-",
		Mode: proxyModeSocks5, ExitMode: proxyExitBeacon, RelayTransport: relay,
		Operator: operator,
	})
	if bizErr != nil {
		return fmt.Errorf("%s", bizErr.msg)
	}
	// 先记录资源再等隧道：等待超时/中止时 restore 仍能删掉它。
	step.ForwardID = created.ForwardID
	step.Worker = workerName
	step.Managed = true
	persist()
	if err := h.waitProxyForwardConnected(ctx, workerName, created.ForwardID, proxyTopWaitTunnel); err != nil {
		return fmt.Errorf("转发 %s 已创建，但%s", created.ForwardID, err.Error())
	}
	return nil
}

// executeProxyTopProbeEdge 执行一条 probe 边：经源主机已建转发的 SOCKS5 出口探测目标。
func (h *Handler) executeProxyTopProbeEdge(ctx context.Context, planWorker string, graph *proxyTopGraph,
	progress *proxyTopProgress, e *proxyTopGraphEdge, step *proxyTopStep) error {
	src, dst := proxyTopNodeByID(graph, e.From), proxyTopNodeByID(graph, e.To)
	if src == nil || dst == nil {
		return fmt.Errorf("边的端点不在图中")
	}
	// worker 参与的边没有可用的固定转发出口，执行阶段以节点在线为连通性依据。
	if src.Kind == proxyTopNodeWorker || dst.Kind == proxyTopNodeWorker {
		step.RTTMs = 0
		return nil
	}
	workerName := proxyTopNodeWorkerName(src, planWorker)
	forwardID := ""
	if src.Meta != nil {
		forwardID = strings.TrimSpace(src.Meta.ForwardID)
	}
	if forwardID == "" {
		// planned 节点：用本轮执行该节点步骤里记录的转发。
		if origin := progress.stepFor("node", src.ID); origin != nil {
			forwardID = strings.TrimSpace(origin.ForwardID)
		}
	}
	if forwardID == "" {
		return fmt.Errorf("源主机 %s 没有可用的代理转发，无法探测", e.From)
	}

	target := strings.TrimSpace(e.ProbeTarget)
	if target == "" {
		target = h.proxyTopDefaultProbeTarget(ctx, dst)
	}
	if target == "" {
		return fmt.Errorf("缺少探测目标地址（边 %s）", e.ID)
	}
	probeCtx, cancel := context.WithTimeout(ctx, time.Duration(proxyTopProbeMs+5000)*time.Millisecond)
	rsp, err := h.proxyProbeForwardTarget(probeCtx, workerName, forwardID, target, proxyTopProbeMs)
	cancel()
	if err != nil {
		if proxyUnimplemented(err) {
			return fmt.Errorf("代理节点未升级、不支持转发目标探测")
		}
		if ctx.Err() != nil {
			return fmt.Errorf("编排已终止")
		}
		return fmt.Errorf("探测 %s 失败：%s", target, err.Error())
	}
	if rsp == nil || !rsp.GetOk() {
		msg := "目标不可达"
		if rsp != nil && strings.TrimSpace(rsp.GetMessage()) != "" {
			msg = rsp.GetMessage()
		}
		return fmt.Errorf("探测 %s 失败：%s", target, msg)
	}
	step.RTTMs = rsp.GetRttMs()
	return nil
}

// proxyTopNodeByID 按 id 取草稿图节点。
func proxyTopNodeByID(graph *proxyTopGraph, id string) *proxyTopGraphNode {
	for i := range graph.Nodes {
		if graph.Nodes[i].ID == id {
			return &graph.Nodes[i]
		}
	}
	return nil
}

// proxyTopDefaultProbeTarget 计算探测边的缺省目标：目标主机本地 IP + 平台默认端口。
func (h *Handler) proxyTopDefaultProbeTarget(ctx context.Context, dst *proxyTopGraphNode) string {
	hostID := proxyTopHostID(dst)
	localIP, osType := "", ""
	if dst.Meta != nil {
		localIP = strings.TrimSpace(dst.Meta.LocalIP)
		osType = dst.Meta.OS
	}
	if localIP == "" && hostID != "" {
		infoCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		info, err := h.hostInfo(infoCtx, hostID)
		cancel()
		if err == nil && info != nil {
			localIP = proxyHostIP(info)
			osType = info.GetOsType()
		}
	}
	if localIP == "" {
		return ""
	}
	return fmt.Sprintf("%s:%d", localIP, proxyDefaultProbePort(osType))
}

// findActiveProxyForwardForHost 取一台主机在代理节点上已有的、未关闭的转发。
//
// 用于编排执行的幂等保护：同一台主机可能已在上一轮执行中建好转发，草稿还没
// 刷新时再次执行不应重复创建。
func (h *Handler) findActiveProxyForwardForHost(ctx context.Context, workerName, hostID string) (*pb.ForwardMsg, error) {
	listCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var rsp *pb.ListForwardsRsp
	err := h.Registry.CallProxyOptional(listCtx, workerName, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		rsp, callErr = client.ListForwards(listCtx, &pb.ListForwardsReq{AliveOnly: false})
		return callErr
	})
	if err != nil {
		return nil, err
	}
	for _, m := range rsp.GetForwards() {
		if m.GetHostId() != hostID || m.GetStatus() == model.ProxyForwardClosed {
			continue
		}
		return m, nil
	}
	return nil, nil
}

// waitProxyForwardConnected 轮询 ListForwards 等待转发的控制隧道接入。
func (h *Handler) waitProxyForwardConnected(ctx context.Context, workerName, forwardID string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		if ctx.Err() != nil {
			return fmt.Errorf("编排已终止")
		}
		row, err := h.findProxyForward(ctx, workerName, forwardID)
		if err == nil && row != nil {
			if row.GetControlConnected() {
				return nil
			}
			if row.GetStatus() == model.ProxyForwardBindError {
				return fmt.Errorf("转发端口绑定失败：%s", firstNonEmpty(row.GetLastError(), "bind_error"))
			}
			if row.GetStatus() == model.ProxyForwardClosed {
				return fmt.Errorf("转发已被关闭")
			}
		} else if err != nil {
			lastErr = err
		}
		if time.Now().After(deadline) {
			if lastErr != nil {
				return fmt.Errorf("等待控制隧道接入超时（%s）：%s", timeout, lastErr.Error())
			}
			return fmt.Errorf("等待控制隧道接入超时（%s）", timeout)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("编排已终止")
		case <-time.After(proxyTopPollPeriod):
		}
	}
}

// findProxyForward 从代理节点的转发列表里取一条转发。
func (h *Handler) findProxyForward(ctx context.Context, workerName, forwardID string) (*pb.ForwardMsg, error) {
	listCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var rsp *pb.ListForwardsRsp
	err := h.Registry.CallProxyOptional(listCtx, workerName, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		rsp, callErr = client.ListForwards(listCtx, &pb.ListForwardsReq{AliveOnly: false})
		return callErr
	})
	if err != nil {
		return nil, err
	}
	for _, m := range rsp.GetForwards() {
		if m.GetId() == forwardID {
			return m, nil
		}
	}
	return nil, nil
}

// proxyTopRedispatchForward 重新下发一条已建转发的 0xB5（等待隧道失败时兜底）。
func (h *Handler) proxyTopRedispatchForward(workerName, forwardID, operator string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	row, err := h.findProxyForward(ctx, workerName, forwardID)
	if err != nil {
		return err
	}
	if row == nil {
		return fmt.Errorf("转发 %s 不存在", forwardID)
	}
	var rsp *pb.ForwardTaskRsp
	err = h.Registry.CallProxyOptional(ctx, workerName, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		rsp, callErr = client.GetForwardTask(ctx, &pb.ForwardIdReq{ForwardId: forwardID})
		return callErr
	})
	if err != nil {
		return err
	}
	if rsp == nil || !rsp.GetOk() || strings.TrimSpace(rsp.GetContent()) == "" {
		msg := "代理节点未返回可下发内容"
		if rsp != nil && strings.TrimSpace(rsp.GetMessage()) != "" {
			msg = rsp.GetMessage()
		}
		return fmt.Errorf("%s", msg)
	}
	content := rsp.GetContent()
	if strings.TrimSpace(row.GetMode()) != "" {
		parts := strings.Split(content, "|")
		if len(parts) < 2 {
			return fmt.Errorf("代理节点返回的任务内容格式异常")
		}
		content = proxyForwardTaskContent(parts[0], parts[1], row.GetTarget(), row.GetId(),
			normalizeProxyModeText(row.GetMode()), normalizeProxyRelayText(row.GetRelayTransport()))
	}
	if ok, msg := h.sendTask(row.GetHostId(), "0xB5", content, operator); !ok {
		return fmt.Errorf("%s", msg)
	}
	return nil
}

// ---------- 中止与恢复 ----------

// ProxyTopAbort 终止执行中的编排任务（仅管理员）。
//
// 有活动 goroutine 时取消失并立即把状态落 aborted（轮询不必等 goroutine）；
// master 重启留下的「running 但没有活动 goroutine」按孤立任务就地清理。
func (h *Handler) ProxyTopAbort(c *gin.Context) {
	if !h.requirePerm(c, PermProxyDanger) {
		return
	}
	var params struct {
		Worker string `json:"worker"`
		PlanID string `json:"plan_id"`
	}
	c.ShouldBindJSON(&params)
	plan, bizErr := h.proxyTopPlanFor(params.Worker, params.PlanID)
	if bizErr != nil {
		failJSON(c, bizErr.code, bizErr.msg)
		return
	}
	if plan.Status != model.ProxyTopRunning {
		c.JSON(200, gin.H{"code": 200, "message": "当前没有执行中的编排任务", "data": gin.H{
			"plan_id": plan.Id, "id": plan.Id, "status": plan.Status,
		}})
		return
	}

	if run := proxyTopRunGet(plan.Id); run != nil {
		run.cancel()
		// 立即落 aborted：goroutine 负责清理资源与恢复图，轮询先看到终态。
		progress := parseProxyTopProgress(plan.ProgressJSON)
		progress.markRemainingSkipped("编排已终止")
		progress.syncViews()
		raw, _ := json.Marshal(progress)
		_ = model.UpdateProxyTopPlanRun(plan.Id, model.ProxyTopAborted, "编排已终止",
			string(raw), time.Now().Unix(), plan.StartedAt, time.Now().Unix())
		h.auditProxyTop(c, model.AuditActionProxyTopAbort, plan.Worker, plan.Id, "终止代理 TOP 编排 "+plan.Id, true, "")
		c.JSON(200, gin.H{"code": 200, "message": "编排任务已终止", "data": gin.H{
			"plan_id": plan.Id, "id": plan.Id, "status": model.ProxyTopAborted,
		}})
		return
	}

	// 没有活动 goroutine（master 重启残留）：就地清理资源并恢复执行前图。
	progress := parseProxyTopProgress(plan.ProgressJSON)
	failures := h.proxyTopCleanupResources(progress)
	msg := "编排已终止"
	if len(failures) > 0 {
		msg += "；清理失败：" + strings.Join(failures, "；")
	}
	h.proxyTopRestoreGraph(plan, progress, msg, model.ProxyTopAborted)
	persistProxyTopProgress(plan.Id, model.ProxyTopAborted, msg, progress, plan.StartedAt)
	auditOK := len(failures) == 0
	h.auditProxyTop(c, model.AuditActionProxyTopAbort, plan.Worker, plan.Id, msg, auditOK, msg)
	if !auditOK {
		failJSON(c, 500, msg)
		return
	}
	c.JSON(200, gin.H{"code": 200, "message": "编排任务已终止", "data": gin.H{
		"plan_id": plan.Id, "id": plan.Id, "status": model.ProxyTopAborted,
	}})
}

// ProxyTopRestore 删除本次执行创建的转发、把图恢复为执行前快照并回到 draft。
//
// 成功/失败后都可调用；执行中的任务必须先终止。清理失败时保留进度里的资源
// 记录并回业务失败，操作员可重试恢复（design §6.2）。
func (h *Handler) ProxyTopRestore(c *gin.Context) {
	if !h.requirePerm(c, PermProxyDanger) {
		return
	}
	var params struct {
		Worker string `json:"worker"`
		PlanID string `json:"plan_id"`
	}
	c.ShouldBindJSON(&params)
	plan, bizErr := h.proxyTopPlanFor(params.Worker, params.PlanID)
	if bizErr != nil {
		failJSON(c, bizErr.code, bizErr.msg)
		return
	}
	if plan.Status == model.ProxyTopRunning {
		if proxyTopRunGet(plan.Id) != nil {
			failJSON(c, 400, "编排任务执行中，不可修改（请先终止任务）")
			return
		}
		// 孤立 running：按中止处理（清理 + 恢复 + 回 draft）。
	}

	progress := parseProxyTopProgress(plan.ProgressJSON)
	failures := h.proxyTopCleanupResources(progress)
	msg := "已恢复执行前编排"
	if len(failures) > 0 {
		msg = "部分资源清理失败：" + strings.Join(failures, "；") + "（可重试恢复）"
	}
	h.proxyTopRestoreGraph(plan, progress, "", model.ProxyTopDraft)
	if len(failures) > 0 {
		persistProxyTopProgress(plan.Id, model.ProxyTopDraft, "", progress, plan.StartedAt)
		h.auditProxyTop(c, model.AuditActionProxyTopRestore, plan.Worker, plan.Id, msg, false, msg)
		failJSON(c, 500, msg)
		return
	}
	progress.Steps = []proxyTopStep{}
	h.proxyTopRestoreGraph(plan, progress, "", model.ProxyTopDraft)
	h.auditProxyTop(c, model.AuditActionProxyTopRestore, plan.Worker, plan.Id, msg, true, "")
	c.JSON(200, gin.H{"code": 200, "message": "已恢复执行前编排", "data": gin.H{
		"plan_id": plan.Id, "id": plan.Id, "status": model.ProxyTopDraft,
	}})
}

// proxyTopRestoreGraph 把 plan 的图恢复为执行前快照并写状态（不负责资源清理）。
func (h *Handler) proxyTopRestoreGraph(plan *model.ProxyTopPlan, progress *proxyTopProgress, errMsg, status string) {
	now := time.Now().Unix()
	if strings.TrimSpace(plan.SnapshotJSON) != "" {
		plan.GraphJSON = plan.SnapshotJSON
	}
	progress.syncViews()
	raw, _ := json.Marshal(progress)
	plan.ProgressJSON = string(raw)
	plan.Status = status
	plan.Error = errMsg
	plan.UpdatedAt = now
	plan.FinishedAt = now
	if status == model.ProxyTopDraft {
		plan.StartedAt = 0
		plan.FinishedAt = 0
	}
	_ = model.SaveProxyTopPlan(plan)
}

// persistProxyTopProgress 把进度与状态落库（restore/abort 的收尾用）。
func persistProxyTopProgress(planID, status, errMsg string, progress *proxyTopProgress, startedAt int64) {
	progress.syncViews()
	raw, _ := json.Marshal(progress)
	_ = model.UpdateProxyTopPlanRun(planID, status, errMsg, string(raw), time.Now().Unix(), startedAt, time.Now().Unix())
}

// parseProxyTopProgress 解析 plan 里的进度 JSON（损坏时返回空进度）。
func parseProxyTopProgress(raw string) *proxyTopProgress {
	progress := &proxyTopProgress{Steps: []proxyTopStep{}}
	if strings.TrimSpace(raw) == "" {
		return progress
	}
	if err := json.Unmarshal([]byte(raw), progress); err != nil {
		return &proxyTopProgress{Steps: []proxyTopStep{}}
	}
	if progress.Steps == nil {
		progress.Steps = []proxyTopStep{}
	}
	return progress
}

// proxyTopCleanupResources 删除进度里记录的本轮创建的转发（尽力而为）。
//
// 返回失败描述列表；成功的资源会把 ForwardID 清空，便于重试时只重试剩下的。
func (h *Handler) proxyTopCleanupResources(progress *proxyTopProgress) []string {
	var failures []string
	for i := range progress.Steps {
		step := &progress.Steps[i]
		if !step.Managed || strings.TrimSpace(step.ForwardID) == "" || strings.TrimSpace(step.Worker) == "" {
			continue
		}
		if err := h.removeForward(step.Worker, step.ForwardID); err != nil {
			failures = append(failures, fmt.Sprintf("转发 %s（节点 %s）：%s", step.ForwardID, step.Worker, err.Error()))
			continue
		}
		step.ForwardID = ""
		step.Managed = false
	}
	return failures
}

// auditProxyTop 记录代理 TOP 审计（执行日志 + 系统日志）。
//
// content/message 不得包含凭据与控制 ws 地址；targetType 统一为 proxy_top。
func (h *Handler) auditProxyTop(c *gin.Context, action, workerName, planID, content string, ok bool, message string) {
	if !ok && message == "" {
		message = content
	}
	targetName := workerName
	if targetName != "" && planID != "" {
		targetName = workerName + " " + planID
	}
	h.audit(c, action, "proxy_top", planID, targetName, content, ok, message)
	h.log(c.FullPath(), content)
}
