package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/registry"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/util"
)

// 代理节点互联通道（upstream link）由 master 编排：
//
//   - 在上游代理节点 B 建一条 mode=socks5 / exit_mode=worker 的转发（B 本机
//     拨号，SOCKS5 监听口就是接力出口）；
//   - 在下游代理节点 A 落一条互联通道，携带 B 的 SOCKS5 公网地址与凭据
//     （username=转发 ID、password=B 铸发的外部客户端凭据）。
//
// 凭据只在 master 进程内存中经手一次：不进日志、不进审计、不回显给浏览器。

// proxyLinkView 是互联通道对前端的呈现形式（不含任何口令）。
type proxyLinkView struct {
	Id            string `json:"id"`
	Name          string `json:"name"`
	PeerAddr      string `json:"peer_addr"`
	PeerForwardID string `json:"peer_forward_id"`
	Status        string `json:"status"`
	LastError     string `json:"last_error"`
	CreatedAt     int64  `json:"created_at"`
	CreatedBy     string `json:"created_by"`
	Remark        string `json:"remark"`
	BytesIn       int64  `json:"bytes_in"`
	BytesOut      int64  `json:"bytes_out"`
	ActiveConns   int32  `json:"active_conns"`
	LastOkAt      int64  `json:"last_ok_at"`
}

// toProxyLinkView 把节点上报的通道元数据转成前端视图。
func toProxyLinkView(m *pb.UpstreamLinkMsg) proxyLinkView {
	return proxyLinkView{
		Id: m.GetId(), Name: m.GetName(), PeerAddr: m.GetPeerAddr(),
		PeerForwardID: m.GetPeerForwardId(), Status: m.GetStatus(),
		LastError: m.GetLastError(), CreatedAt: m.GetCreatedAt(),
		CreatedBy: m.GetCreatedBy(), Remark: m.GetRemark(),
		BytesIn: m.GetBytesIn(), BytesOut: m.GetBytesOut(),
		ActiveConns: m.GetActiveConns(), LastOkAt: m.GetLastOkAt(),
	}
}

// proxyLinkFlat 把链路视图摊平成 map（供 data 顶层平铺字段，与 link 子对象同源）。
func proxyLinkFlat(v proxyLinkView) map[string]interface{} {
	raw, err := json.Marshal(v)
	if err != nil {
		return map[string]interface{}{}
	}
	var out map[string]interface{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return map[string]interface{}{}
	}
	return out
}

// ProxyLinkList 列出所选代理节点的互联通道（只读，不写执行日志）。
func (h *Handler) ProxyLinkList(c *gin.Context) {
	var params struct {
		Worker string `json:"worker"`
	}
	_ = c.ShouldBindJSON(&params)
	w, ok := h.proxyWorker(c, params.Worker)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var rsp *pb.ListUpstreamLinksRsp
	err := h.Registry.CallProxyOptional(ctx, w.Name, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		rsp, callErr = client.ListUpstreamLinks(ctx, &pb.Empty{})
		return callErr
	})
	if err != nil {
		if proxyUnimplemented(err) {
			failJSON(c, 400, "代理节点未升级、不支持互联通道，请升级代理节点并在节点管理执行一次探活")
			return
		}
		failJSON(c, 500, "代理节点不可用："+err.Error())
		return
	}
	out := make([]proxyLinkView, 0, len(rsp.GetLinks()))
	for _, m := range rsp.GetLinks() {
		out = append(out, toProxyLinkView(m))
	}
	c.JSON(200, gin.H{"code": 200, "message": "获取数据成功！", "data": out})
}

// ProxyLinkCreate 创建一条代理节点互联通道（仅管理员）。
//
// body：worker/peer_worker 指定下游节点（链路属主），upstream_worker（或
// peer_worker 的另一种写法也在上游侧接受）指定上游节点。响应只回链路元数据
// 与上游公网地址，不含 client_key。
func (h *Handler) ProxyLinkCreate(c *gin.Context) {
	if !h.requirePerm(c, PermProxyDanger) {
		return
	}
	var params struct {
		Worker         string `json:"worker"`
		UpstreamWorker string `json:"upstream_worker"`
		// PeerWorker 是对上游节点字段的兼容写法（与前端已实现的一种命名对齐）。
		PeerWorker string `json:"peer_worker"`
		Name       string `json:"name"`
		Remark     string `json:"remark"`
	}
	c.ShouldBindJSON(&params)

	downstreamName := strings.TrimSpace(params.Worker)
	upstreamName := strings.TrimSpace(params.UpstreamWorker)
	if upstreamName == "" {
		upstreamName = strings.TrimSpace(params.PeerWorker)
	}
	switch {
	case downstreamName == "":
		failJSON(c, 400, "请选择下游代理节点！")
		return
	case upstreamName == "":
		failJSON(c, 400, "请选择上游代理节点！")
		return
	case downstreamName == upstreamName:
		failJSON(c, 400, "下游与上游不能是同一个代理节点")
		return
	}
	if _, err := h.Registry.Get(registry.KindProxy, downstreamName); err != nil {
		failJSON(c, 400, "未添加的代理节点："+downstreamName)
		return
	}
	if _, err := h.Registry.Get(registry.KindProxy, upstreamName); err != nil {
		failJSON(c, 400, "未添加的代理节点："+upstreamName)
		return
	}

	operator := h.currentUser(c)
	view, bizErr := h.provisionProxyUpstreamLink(context.Background(), downstreamName, upstreamName,
		strings.TrimSpace(params.Name), strings.TrimSpace(params.Remark), operator)
	if bizErr != nil {
		h.auditProxy(c, model.AuditActionProxyLinkCreate, downstreamName, "", "", upstreamName, 0,
			"创建代理互联通道失败："+bizErr.msg, false, bizErr.msg)
		failJSON(c, bizErr.code, bizErr.msg)
		return
	}
	h.auditProxy(c, model.AuditActionProxyLinkCreate, downstreamName, view.Id, "", view.PeerAddr, 0,
		fmt.Sprintf("创建代理互联通道 %s：%s → %s（上游转发 %s，监听 %s）",
			view.Id, downstreamName, upstreamName, view.PeerForwardID, view.PeerAddr), true, "")

	data := proxyLinkFlat(*view)
	data["link"] = view
	c.JSON(200, gin.H{"code": 200, "message": "互联通道已创建", "data": data})
}

// provisionProxyUpstreamLink 完成互联通道的两段编排，任一步失败即回滚。
//
// 返回的视图不含口令；上游 client_key 只在本函数栈上存在，创建后即丢弃。
func (h *Handler) provisionProxyUpstreamLink(parent context.Context, downstreamName, upstreamName, name, remark, operator string) (*proxyLinkView, *proxyBizError) {
	if name == "" {
		name = downstreamName + " → " + upstreamName
	}
	// 1) 上游节点建 SOCKS5 出口转发（本机拨号，不关联主机）。
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	created, bizErr := h.provisionProxyForward(ctx, proxyForwardSpec{
		Worker: upstreamName, Mode: proxyModeSocks5, ExitMode: proxyExitWorker,
		Target: "-", Remark: "upstream link: " + name, Operator: operator,
	})
	if bizErr != nil {
		return nil, proxyFail(bizErr.code, "在上游节点 %s 创建 SOCKS5 出口失败：%s", upstreamName, bizErr.msg)
	}
	linkID := util.CreateUUID()
	// rollback 尽力回滚两段编排：先删下游可能落库的通道记录（worker 自己通常
	// 已回滚，UNIMPLEMENTED/不存在都忽略），再删上游转发。
	rollback := func(detail string) *proxyBizError {
		rmCtx, rmCancel := context.WithTimeout(parent, 8*time.Second)
		_ = h.Registry.CallProxyOptional(rmCtx, downstreamName, func(client pb.ProxyWorkerServiceClient) error {
			_, callErr := client.RemoveUpstreamLink(rmCtx, &pb.UpstreamLinkIdReq{LinkId: linkID})
			return callErr
		})
		rmCancel()
		if err := h.removeForward(upstreamName, created.ForwardID); err != nil {
			detail += "；已创建的上游转发 " + created.ForwardID + " 回收失败：" + err.Error()
		}
		return proxyFail(500, "%s", detail)
	}
	if strings.TrimSpace(created.PublicAddr) == "" {
		return nil, rollback("上游代理节点未返回 SOCKS5 出口地址")
	}
	if strings.TrimSpace(created.ClientKey) == "" {
		return nil, rollback("上游代理节点未返回 SOCKS5 出口凭据")
	}

	// 2) 下游节点落互联通道（密码只经 RPC 传输一次）。
	linkCtx, linkCancel := context.WithTimeout(parent, 20*time.Second)
	var rsp *pb.UpstreamLinkRsp
	err := h.Registry.CallProxyOptional(linkCtx, downstreamName, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		rsp, callErr = client.CreateUpstreamLink(linkCtx, &pb.CreateUpstreamLinkReq{
			LinkId:        linkID,
			Name:          name,
			PeerAddr:      created.PublicAddr,
			PeerForwardId: created.ForwardID,
			Username:      created.ForwardID,
			Password:      created.ClientKey,
			CreatedBy:     operator,
			Remark:        remark,
		})
		return callErr
	})
	linkCancel()
	if err != nil {
		if proxyUnimplemented(err) {
			return nil, rollback("下游代理节点未升级、不支持互联通道，请升级代理节点并在节点管理执行一次探活")
		}
		return nil, rollback("下游代理节点不可用：" + err.Error())
	}
	if rsp == nil || !rsp.GetOk() {
		msg := "下游代理节点拒绝创建互联通道"
		if rsp != nil && strings.TrimSpace(rsp.GetMessage()) != "" {
			msg = rsp.GetMessage()
		}
		return nil, rollback(msg)
	}

	// 3) 取回通道元数据（节点返回 ok 但不回记录，按 link_id 从列表匹配）。
	view := &proxyLinkView{
		Id: linkID, Name: name, PeerAddr: created.PublicAddr,
		PeerForwardID: created.ForwardID, Status: "active",
		CreatedAt: time.Now().Unix(), CreatedBy: operator, Remark: remark,
	}
	listCtx, listCancel := context.WithTimeout(parent, 8*time.Second)
	var listRsp *pb.ListUpstreamLinksRsp
	listErr := h.Registry.CallProxyOptional(listCtx, downstreamName, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		listRsp, callErr = client.ListUpstreamLinks(listCtx, &pb.Empty{})
		return callErr
	})
	listCancel()
	if listErr == nil {
		for _, m := range listRsp.GetLinks() {
			if m.GetId() == linkID {
				v := toProxyLinkView(m)
				view = &v
				break
			}
		}
	}
	return view, nil
}

// ProxyLinkRemove 删除一条互联通道：先删下游通道，再清理上游转发（仅管理员）。
//
// 上游节点名不在链路记录里（peer_addr 只是地址），master 按 peer_forward_id
// 在各代理节点的转发列表里反查。清理失败时把 forward_id 写进错误信息，便于人工处理。
func (h *Handler) ProxyLinkRemove(c *gin.Context) {
	if !h.requirePerm(c, PermProxyDanger) {
		return
	}
	var params struct {
		Worker string `json:"worker"`
		LinkId string `json:"link_id"`
	}
	c.ShouldBindJSON(&params)
	linkID := strings.TrimSpace(params.LinkId)
	if linkID == "" {
		failJSON(c, 400, "缺少链路标识！")
		return
	}
	w, ok := h.proxyWorker(c, params.Worker)
	if !ok {
		return
	}

	// 先取通道元数据（peer_forward_id 用于反查上游节点），再删下游通道。
	listCtx, listCancel := context.WithTimeout(context.Background(), 8*time.Second)
	var listRsp *pb.ListUpstreamLinksRsp
	listErr := h.Registry.CallProxyOptional(listCtx, w.Name, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		listRsp, callErr = client.ListUpstreamLinks(listCtx, &pb.Empty{})
		return callErr
	})
	listCancel()
	if listErr != nil {
		if proxyUnimplemented(listErr) {
			h.auditProxy(c, model.AuditActionProxyLinkRemove, w.Name, linkID, "", "", 0,
				"删除代理互联通道失败：代理节点未升级、不支持互联通道", false, "代理节点未升级、不支持互联通道")
			failJSON(c, 400, "代理节点未升级、不支持互联通道，请升级代理节点并在节点管理执行一次探活")
			return
		}
		// 读不到通道元数据就不知道上游转发是谁，先不删下游通道，避免留下无人
		// 认领的上游监听口；让操作员重试。
		msg := "读取互联通道失败，未执行删除：" + listErr.Error()
		h.auditProxy(c, model.AuditActionProxyLinkRemove, w.Name, linkID, "", "", 0, msg, false, msg)
		failJSON(c, 500, msg)
		return
	}
	var peerForwardID string
	for _, m := range listRsp.GetLinks() {
		if m.GetId() == linkID {
			peerForwardID = m.GetPeerForwardId()
			break
		}
	}

	rmCtx, rmCancel := context.WithTimeout(context.Background(), 10*time.Second)
	var ack *pb.Ack
	err := h.Registry.CallProxyOptional(rmCtx, w.Name, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		ack, callErr = client.RemoveUpstreamLink(rmCtx, &pb.UpstreamLinkIdReq{LinkId: linkID})
		return callErr
	})
	rmCancel()
	if err != nil {
		h.auditProxy(c, model.AuditActionProxyLinkRemove, w.Name, linkID, "", "", 0,
			"删除代理互联通道失败："+err.Error(), false, err.Error())
		failJSON(c, 500, "代理节点不可用："+err.Error())
		return
	}
	if ack == nil || !ack.GetOk() {
		msg := ncAckMessage(ack, "删除互联通道失败")
		h.auditProxy(c, model.AuditActionProxyLinkRemove, w.Name, linkID, "", "", 0, msg, false, msg)
		failJSON(c, 400, msg)
		return
	}

	// 下游通道已删除，再清理上游转发。
	if peerForwardID != "" {
		upstreamName, findErr := h.findProxyNodeByForward(w.Name, peerForwardID)
		switch {
		case findErr != nil:
			msg := "互联通道已删除，但未能定位上游转发 " + peerForwardID + " 所在节点：" + findErr.Error() + "（请人工清理）"
			h.auditProxy(c, model.AuditActionProxyLinkRemove, w.Name, linkID, "", peerForwardID, 0, msg, false, msg)
			failJSON(c, 500, msg)
			return
		case upstreamName == "":
			// 上游转发已不存在：无需清理。
		default:
			if err := h.removeForward(upstreamName, peerForwardID); err != nil {
				msg := "互联通道已删除，但上游转发 " + peerForwardID + "（节点 " + upstreamName + "）清理失败：" + err.Error() + "（请人工清理）"
				h.auditProxy(c, model.AuditActionProxyLinkRemove, w.Name, linkID, "", peerForwardID, 0, msg, false, msg)
				failJSON(c, 500, msg)
				return
			}
		}
	}

	h.auditProxy(c, model.AuditActionProxyLinkRemove, w.Name, linkID, "", peerForwardID, 0,
		fmt.Sprintf("删除代理互联通道 %s（节点 %s，上游转发 %s）", linkID, w.Name, peerForwardID), true, "")
	c.JSON(200, gin.H{"code": 200, "message": "互联通道已删除", "data": gin.H{}})
}

// ensureProxyUpstreamLink 校验 exit_mode=upstream 引用的互联通道存在且可用。
//
// 转发与互联通道同属一个代理节点（链路属主 = 转发出口所在节点）；通道在
// error 状态下创建必然失败，master 提前拦截。旧节点已在模式门控处被拦，
// 这里按可选调用处理仍兼容不测。
func (h *Handler) ensureProxyUpstreamLink(ctx context.Context, workerName, linkID string) error {
	probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var rsp *pb.ListUpstreamLinksRsp
	err := h.Registry.CallProxyOptional(probeCtx, workerName, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		rsp, callErr = client.ListUpstreamLinks(probeCtx, &pb.Empty{})
		return callErr
	})
	if err != nil {
		if proxyUnimplemented(err) {
			return proxyFail(400, "代理节点未升级、不支持互联通道，请升级代理节点并在节点管理执行一次探活")
		}
		return proxyFail(500, "代理节点不可用：%s", err.Error())
	}
	for _, m := range rsp.GetLinks() {
		if m.GetId() != linkID {
			continue
		}
		if m.GetStatus() == "error" {
			return proxyFail(400, "上游互联通道当前不可用：%s",
				firstNonEmpty(m.GetLastError(), "通道状态异常"))
		}
		return nil
	}
	return proxyFail(400, "上游互联通道不存在或已删除：%s", linkID)
}

// findProxyNodeByForward 在各代理节点的转发列表里反查 forward_id 所在的节点。
//
// 返回 ("", nil) 表示所有可达节点都没有这条转发（可能已被删除）；返回错误表示
// 有节点不可达、无法确认，调用方据此提示人工清理。exclude 是刚被操作过的
// 下游节点（它的列表里不会有上游转发，跳过省一次 RPC）。
func (h *Handler) findProxyNodeByForward(exclude, forwardID string) (string, error) {
	var unreachable []string
	for _, w := range h.Registry.List(registry.KindProxy) {
		if w.Name == exclude {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		var rsp *pb.ListForwardsRsp
		err := h.Registry.CallProxyOptional(ctx, w.Name, func(client pb.ProxyWorkerServiceClient) error {
			var callErr error
			rsp, callErr = client.ListForwards(ctx, &pb.ListForwardsReq{AliveOnly: false})
			return callErr
		})
		cancel()
		if err != nil {
			unreachable = append(unreachable, w.Name)
			continue
		}
		for _, m := range rsp.GetForwards() {
			if m.GetId() == forwardID {
				return w.Name, nil
			}
		}
	}
	if len(unreachable) > 0 {
		return "", fmt.Errorf("节点不可达：%s", strings.Join(unreachable, "、"))
	}
	return "", nil
}
