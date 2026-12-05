package api

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"

	pb "xuantong/sdk/proto"
)

// 会话树聚合（只读）。
//
// 数据来源全部是监听器节点的既有方法：必选 ListHosts（HostInfoMsg.lateral 自带
// 父级/深度/状态）与可选 ListLateralLinks（投递技术、目标地址、链路时间）。
// 不新增 RPC、不要求节点升级：旧节点没有链路方法时只用 lateral 元数据建树。

const (
	// hostTreeMaxHosts 是会话树允许的主机上限。超过时返回截断标记，由前端
	// 回退到按主机分页的平铺视图——树的分页单位是入口根，无法安全地只取一部分。
	hostTreeMaxHosts = 1000
)

// sessionHost 是会话树上的一个节点：完整主机视图 + 树结构 + 过滤标记。
type sessionHost struct {
	hostView
	// Matched 表示该节点自身命中过滤词；Context 表示它只是为了表明父子路径
	// 而保留（自身不命中）。
	Matched bool `json:"matched"`
	Context bool `json:"context"`
	// Children 是内网子级（按在线与最后心跳排序）。
	Children []*sessionHost `json:"children,omitempty"`

	info         *pb.HostInfoMsg `json:"-"`
	subtreeMatch bool            `json:"-"`
}

// hostTreePage 是会话树的一页与统计。
type hostTreePage struct {
	Roots   []*sessionHost
	Total   int64 // 命中根入口数：分页器总数
	All     int64 // 命中主机数
	Online  int64
	Offline int64
	Direct  int64
	Lateral int64
	// MaxDepth 是命中内网主机里的最大链路深度（直连为 0）。
	MaxDepth  int
	Page      int
	PageSize  int
	PageHosts int
	// Truncated 为真表示主机数超过上限，Roots 为空。
	Truncated bool
	// Degraded 为真表示链路明细不可用（旧节点未实现或读取失败），
	// 技术/目标地址退化为 lateral 元数据。
	Degraded bool
}

// HostTree 返回所选监听器节点的会话森林（入口根 + 内网子级）。
//
// 权限 host:view；只读查询，不写执行日志审计、不改节点台账在线状态。
func (h *Handler) HostTree(c *gin.Context) {
	q := parseHostQuery(c)
	worker := h.listenerWorkerName(c)
	page, err := h.collectHostTree(worker, q)
	if err != nil {
		h.log(c.FullPath(), "获取会话树失败！"+err.Error())
		failJSON(c, 500, "获取会话树失败："+err.Error())
		return
	}
	roots := page.Roots
	if roots == nil {
		roots = []*sessionHost{}
	}
	message := "获取数据成功！"
	if page.Truncated {
		message = fmt.Sprintf("主机总数超过会话树上限 %d，请使用平铺视图", hostTreeMaxHosts)
	} else if page.Degraded {
		message = "获取数据成功（链路明细暂不可用，已按主机上报的链路元数据展示）"
	}
	c.JSON(200, gin.H{
		"code": 200, "message": message, "data": roots,
		"total": page.Total, "all": page.All,
		"online": page.Online, "offline": page.Offline,
		"direct": page.Direct, "lateral": page.Lateral, "max_depth": page.MaxDepth,
		"page": page.Page, "page_size": page.PageSize, "page_hosts": page.PageHosts,
		"truncated": page.Truncated, "degraded": page.Degraded,
	})
}

// collectHostTree 采一个监听器节点的主机并还原会话森林。
func (h *Handler) collectHostTree(worker string, q hostQuery) (hostTreePage, error) {
	page := hostTreePage{Page: q.Page, PageSize: q.PageSize}
	if worker == "" {
		return page, errNoWorker
	}
	ctx, cancel := context.WithTimeout(context.Background(), h.rpcTimeout())
	defer cancel()

	var list *pb.HostList
	if err := h.Registry.CallListener(ctx, worker, func(client pb.ListenerWorkerServiceClient) error {
		var callErr error
		list, callErr = client.ListHosts(ctx, &pb.Empty{})
		return callErr
	}); err != nil {
		return page, err
	}
	hosts := list.GetHosts()
	if len(hosts) > hostTreeMaxHosts {
		page.Truncated = true
		page.All = int64(len(hosts))
		return page, nil
	}

	// 只有存在内网主机时才需要链路明细；旧节点回 UNIMPLEMENTED 或读取失败
	// 都只降级展示，不写台账离线原因（CallListenerQuiet）。
	linksByID := map[string]*pb.LateralLinkMsg{}
	if hostHasLateral(hosts) {
		var links *pb.LateralLinkList
		if err := h.Registry.CallListenerQuiet(ctx, worker, func(client pb.ListenerWorkerServiceClient) error {
			var callErr error
			links, callErr = client.ListLateralLinks(ctx, &pb.ListLateralLinksReq{})
			return callErr
		}); err != nil {
			page.Degraded = true
		} else {
			for _, link := range links.GetLinks() {
				if link != nil && link.GetLinkId() != "" {
					linksByID[link.GetLinkId()] = link
				}
			}
		}
	}

	// 第一遍：建节点（去重，保持节点返回顺序）。
	nodes := make(map[string]*sessionHost, len(hosts))
	order := make([]*sessionHost, 0, len(hosts))
	for _, info := range hosts {
		if info == nil || strings.TrimSpace(info.GetId()) == "" {
			continue
		}
		if _, ok := nodes[info.GetId()]; ok {
			continue
		}
		node := &sessionHost{hostView: toHostView(info, worker), info: info, Matched: true}
		if lat := info.GetLateral(); lat != nil && lat.GetLinkId() != "" {
			if link := linksByID[lat.GetLinkId()]; link != nil {
				node.LateralLink = toHostLateralLink(link)
				node.EntryAddr = lateralTargetAddr(link)
			}
			if node.EntryAddr == "" && strings.EqualFold(lat.GetDirection(), "bind") {
				node.EntryAddr = lateralTargetHost(lat.GetParentAddr(), lat.GetTransport())
			}
		}
		nodes[info.GetId()] = node
		order = append(order, node)
	}

	// 第二遍：填父级/根摘要并挂子级；父级缺失或成环的节点提升为根。
	roots := make([]*sessionHost, 0, len(order))
	for _, node := range order {
		lat := node.info.GetLateral()
		if lat == nil || strings.TrimSpace(lat.GetLinkId()) == "" {
			roots = append(roots, node)
			continue
		}
		parent := nodes[lat.GetParentHostId()]
		if parent != nil {
			node.LateralParent = hostBriefOf(parent.info)
			if parent != node && !sessionParentCycle(node, nodes) {
				parent.Children = append(parent.Children, node)
			} else {
				roots = append(roots, node)
			}
		} else {
			roots = append(roots, node)
		}
		if root := nodes[lat.GetRootHostId()]; root != nil {
			node.LateralRoot = hostBriefOf(root.info)
		}
	}

	for _, node := range order {
		sortSessionChildren(node)
	}
	sortSessionRoots(roots)

	// 命中判定：关键字 + 状态 + 入口类型。父级/根不作为关键字范围。
	keyword := strings.TrimSpace(q.Keyword)
	expandMatchedSubtree := keyword != ""
	for _, node := range order {
		node.Matched = matchHostKeyword(node.info, keyword) &&
			matchHostStatus(node.info, q.Status) &&
			matchHostVia(node.info, q.Via)
		if !node.Matched {
			continue
		}
		page.All++
		if node.Online {
			page.Online++
		} else {
			page.Offline++
		}
		if node.Entry == "lateral" {
			page.Lateral++
			if lat := node.info.GetLateral(); lat != nil && int(lat.GetDepth()) > page.MaxDepth {
				page.MaxDepth = int(lat.GetDepth())
			}
		} else {
			page.Direct++
		}
	}

	// 保留规则：命中节点 + 命中节点的祖先链（context）+ 命中节点的后代
	// （只在关键字搜索时展开完整子树，避免「仅直连」把内网子级也带出来）。
	for _, root := range roots {
		markSubtreeMatch(root)
	}
	keptRoots := make([]*sessionHost, 0, len(roots))
	for _, root := range roots {
		if root.subtreeMatch {
			keptRoots = append(keptRoots, root)
		}
	}
	for _, root := range keptRoots {
		pruneSessionNode(root, false, expandMatchedSubtree)
	}

	// 根入口分页：一页里的父级与后代不拆开。
	page.Total = int64(len(keptRoots))
	offset := (q.Page - 1) * q.PageSize
	if offset < 0 {
		offset = 0
	}
	if offset >= len(keptRoots) {
		page.Roots = []*sessionHost{}
		return page, nil
	}
	end := offset + q.PageSize
	if end > len(keptRoots) {
		end = len(keptRoots)
	}
	page.Roots = keptRoots[offset:end]
	for _, root := range page.Roots {
		page.PageHosts += sessionNodeCount(root)
	}
	return page, nil
}

// hostHasLateral 判断主机集合里是否有内网主机（决定要不要取链路明细）。
func hostHasLateral(hosts []*pb.HostInfoMsg) bool {
	for _, info := range hosts {
		if hostIsLateral(info) {
			return true
		}
	}
	return false
}

// sessionParentCycle 判断从 node 沿父指针向上走是否会回到 node。
//
// 节点侧本应保证链路无环，但 master 是纯展示方：坏数据不能让建树/布局
// 死循环，成环节点按根处理。
func sessionParentCycle(node *sessionHost, byID map[string]*sessionHost) bool {
	seen := map[string]bool{node.Id: true}
	cur := node
	for i := 0; i <= len(byID); i++ {
		lat := cur.info.GetLateral()
		if lat == nil || strings.TrimSpace(lat.GetLinkId()) == "" {
			return false
		}
		parentID := lat.GetParentHostId()
		if parentID == "" {
			return false
		}
		if seen[parentID] {
			return true
		}
		seen[parentID] = true
		cur = byID[parentID]
		if cur == nil {
			return false
		}
	}
	return true
}

// sortSessionRoots 排序根入口：直连优先、在线优先、最后心跳新的优先。
func sortSessionRoots(roots []*sessionHost) {
	sort.SliceStable(roots, func(i, j int) bool {
		a, b := roots[i], roots[j]
		if a.Entry != b.Entry {
			return a.Entry == "direct"
		}
		if a.Online != b.Online {
			return a.Online
		}
		if a.AliveTime != b.AliveTime {
			return a.AliveTime > b.AliveTime
		}
		return a.Hostname < b.Hostname
	})
}

// sortSessionChildren 递归排序子级：在线优先、最后心跳新的优先、主机名稳定。
func sortSessionChildren(node *sessionHost) {
	if node == nil || len(node.Children) == 0 {
		return
	}
	sort.SliceStable(node.Children, func(i, j int) bool {
		a, b := node.Children[i], node.Children[j]
		if a.Online != b.Online {
			return a.Online
		}
		if a.AliveTime != b.AliveTime {
			return a.AliveTime > b.AliveTime
		}
		return a.Hostname < b.Hostname
	})
	for _, child := range node.Children {
		sortSessionChildren(child)
	}
}

// markSubtreeMatch 自底向上标记「自身或子树是否有命中」。
func markSubtreeMatch(node *sessionHost) bool {
	match := node.Matched
	for _, child := range node.Children {
		if markSubtreeMatch(child) {
			match = true
		}
	}
	node.subtreeMatch = match
	return match
}

// pruneSessionNode 自顶向下裁掉未命中的兄弟分支。
//
// keepAll 为真表示某个祖先自身命中且当前处于「展开完整子树」语义（关键字
// 搜索），此时后代即使不命中也要保留为 context，以呈现完整树形。
func pruneSessionNode(node *sessionHost, ancestorKeepAll, expandMatched bool) {
	node.Context = !node.Matched
	keepAll := ancestorKeepAll || (expandMatched && node.Matched)
	kept := make([]*sessionHost, 0, len(node.Children))
	for _, child := range node.Children {
		if keepAll || child.subtreeMatch {
			pruneSessionNode(child, keepAll, expandMatched)
			kept = append(kept, child)
		}
	}
	node.Children = kept
}

// sessionNodeCount 返回一棵会话子树（含根）的节点数。
func sessionNodeCount(node *sessionHost) int {
	if node == nil {
		return 0
	}
	total := 1
	for _, child := range node.Children {
		total += sessionNodeCount(child)
	}
	return total
}
