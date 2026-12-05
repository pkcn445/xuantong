package api

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"xuantong/internal/master/registry"
	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
	"xuantong/sdk/util"
	"xuantong/sdk/workersdk"
)

// proxyForwardView 是转发列表对前端的呈现形式。
// 字段与前端 normalize.js 的 proxyForwardView 对应；不含 access key 与 ws 地址。
type proxyForwardView struct {
	Id               string `json:"id"`
	Worker           string `json:"worker"`
	ListenerWorker   string `json:"listener_worker"`
	HostId           string `json:"host_id"`
	HostName         string `json:"host_name"`
	HostIp           string `json:"host_ip"`
	HostOs           string `json:"host_os"`
	Target           string `json:"target"`
	ListenPort       int32  `json:"listen_port"`
	PublicAddr       string `json:"public_addr"`
	Status           string `json:"status"`
	ControlConnected bool   `json:"control_connected"`
	ActiveConns      int32  `json:"active_conns"`
	BytesIn          int64  `json:"bytes_in"`
	BytesOut         int64  `json:"bytes_out"`
	CreatedAt        int64  `json:"created_at"`
	ConnectedAt      int64  `json:"connected_at"`
	DisconnectedAt   int64  `json:"disconnected_at"`
	CreatedBy        string `json:"created_by"`
	Remark           string `json:"remark"`
	LastError        string `json:"last_error"`
	// 代理模式字段（additive）：固定目标 / SOCKS5 动态目标、出口与传输方式。
	// 旧节点上报时为空，前端按 port/beacon/direct 展示。
	Mode             string `json:"mode"`
	ExitMode         string `json:"exit_mode"`
	UpstreamLinkID   string `json:"upstream_link_id"`
	UpstreamLinkName string `json:"upstream_link_name"`
	Socks5           bool   `json:"socks5"`
	RelayTransport   string `json:"relay_transport"`
}

func toProxyForwardView(worker string, m *pb.ForwardMsg) proxyForwardView {
	return proxyForwardView{
		Id: m.GetId(), Worker: worker, ListenerWorker: m.GetListenerWorker(),
		HostId: m.GetHostId(), HostName: m.GetHostName(), HostIp: m.GetHostIp(), HostOs: m.GetHostOs(),
		Target: m.GetTarget(), ListenPort: m.GetListenPort(), PublicAddr: m.GetPublicAddr(),
		Status: m.GetStatus(), ControlConnected: m.GetControlConnected(),
		ActiveConns: m.GetActiveConns(), BytesIn: m.GetBytesIn(), BytesOut: m.GetBytesOut(),
		CreatedAt: m.GetCreatedAt(), ConnectedAt: m.GetConnectedAt(), DisconnectedAt: m.GetDisconnectedAt(),
		CreatedBy: m.GetCreatedBy(), Remark: m.GetRemark(), LastError: m.GetLastError(),
		Mode: normalizeProxyModeText(m.GetMode()), ExitMode: normalizeProxyExitText(m.GetExitMode()),
		UpstreamLinkID: m.GetUpstreamLinkId(), UpstreamLinkName: m.GetUpstreamLinkName(),
		Socks5: m.GetSocks5(), RelayTransport: normalizeProxyRelayText(m.GetRelayTransport()),
	}
}

// normalizeProxyModeText 把节点上报的模式缺省成 port（旧节点字段为空）。
func normalizeProxyModeText(mode string) string {
	if strings.TrimSpace(mode) == "" {
		return proxyModePort
	}
	return mode
}

// normalizeProxyExitText 把节点上报的出口缺省成 beacon（旧节点字段为空）。
func normalizeProxyExitText(exitMode string) string {
	if strings.TrimSpace(exitMode) == "" {
		return proxyExitBeacon
	}
	return exitMode
}

// normalizeProxyRelayText 把节点上报的传输方式缺省成 direct（旧节点字段为空）。
func normalizeProxyRelayText(relay string) string {
	if strings.TrimSpace(relay) == "" {
		return proxyRelayDirect
	}
	return relay
}

// proxyWorker 解析请求要操作的代理节点：显式 worker 名优先，否则取最早添加的一条。
// 失败时已写响应并返回 false。
func (h *Handler) proxyWorker(c *gin.Context, name string) (*model.Worker, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		w, err := h.Registry.Default(registry.KindProxy)
		if err != nil {
			failJSON(c, 400, "尚无已添加的代理节点")
			return nil, false
		}
		return w, true
	}
	w, err := h.Registry.Get(registry.KindProxy, name)
	if err != nil {
		failJSON(c, 400, "未添加的代理节点："+name)
		return nil, false
	}
	return w, true
}

// ProxyForwardList 返回所选代理节点的全部转发（只读，不写执行日志）。
func (h *Handler) ProxyForwardList(c *gin.Context) {
	var params struct {
		Worker string `json:"worker"`
	}
	_ = c.ShouldBindJSON(&params)
	w, ok := h.proxyWorker(c, ncWorkerFromRequest(c, params.Worker))
	if !ok {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var rsp *pb.ListForwardsRsp
	err := h.Registry.CallProxy(ctx, w.Name, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		rsp, callErr = client.ListForwards(ctx, &pb.ListForwardsReq{AliveOnly: false})
		return callErr
	})
	if err != nil {
		h.log(c.FullPath(), "读取代理转发列表失败："+err.Error())
		failJSON(c, 500, "代理节点不可用："+err.Error())
		return
	}
	out := make([]proxyForwardView, 0, len(rsp.GetForwards()))
	for _, m := range rsp.GetForwards() {
		out = append(out, toProxyForwardView(w.Name, m))
	}
	c.JSON(200, gin.H{"code": 200, "message": "获取数据成功！", "data": out})
}

// ProxyForwardCreate 创建一条端口转发（仅管理员）。
//
// 支持三种目标模式（port 固定目标 / socks5 动态目标）与三种出口
// （beacon 后门 / worker 代理节点本机 / upstream 上游互联通道）。
// 编排顺序：请求级校验 → 代理节点模式门控 → 端口推荐/校验 → 主机校验与
// 能力门控 → CreateForward → 下发 0xB5（仅 beacon 出口）→ 失败回滚 RemoveForward。
func (h *Handler) ProxyForwardCreate(c *gin.Context) {
	if !h.requirePerm(c, PermProxyDanger) {
		return
	}
	var params struct {
		Worker         string `json:"worker"`
		ListenerWorker string `json:"listener_worker"`
		HostId         string `json:"host_id"`
		ListenPort     int    `json:"listen_port"`
		Target         string `json:"target"`
		Remark         string `json:"remark"`
		Mode           string `json:"mode"`
		ExitMode       string `json:"exit_mode"`
		UpstreamLinkId string `json:"upstream_link_id"`
		RelayTransport string `json:"relay_transport"`
	}
	c.ShouldBindJSON(&params)

	hostID := strings.TrimSpace(params.HostId)
	target := strings.TrimSpace(params.Target)
	remark := strings.TrimSpace(params.Remark)
	upstreamLinkID := strings.TrimSpace(params.UpstreamLinkId)

	mode, exitMode, relay, err := normalizeProxyForwardModes(params.Mode, params.ExitMode, params.RelayTransport)
	if err != nil {
		biz := proxyErrorOf(err)
		failJSON(c, biz.code, biz.msg)
		return
	}
	switch {
	case strings.Contains(target, "|"):
		failJSON(c, 400, "目标地址不能包含 |")
		return
	case mode == proxyModeSocks5:
		// SOCKS5 不消费固定目标，任务内容第三段固定为 "-"。
		target = "-"
	default:
		if err := validateTarget(target); err != nil {
			failJSON(c, 400, err.Error())
			return
		}
	}
	switch {
	case exitMode == proxyExitUpstream && upstreamLinkID == "":
		failJSON(c, 400, "出口选互联通道时必须指定上游互联通道")
		return
	case exitMode == proxyExitBeacon && hostID == "":
		failJSON(c, 400, "请选择主机！")
		return
	case params.ListenPort < 0 || params.ListenPort > 65535:
		failJSON(c, 400, "监听端口必须在 1–65535 之间！")
		return
	}

	w, ok := h.proxyWorker(c, params.Worker)
	if !ok {
		return
	}
	created, bizErr := h.provisionProxyForward(context.Background(), proxyForwardSpec{
		Worker: w.Name, ListenerWorker: params.ListenerWorker, HostID: hostID,
		ListenPort: params.ListenPort, Target: target, Remark: remark,
		Mode: mode, ExitMode: exitMode, UpstreamLinkID: upstreamLinkID, RelayTransport: relay,
		Operator: h.currentUser(c), Role: h.currentRole(c),
	})
	if bizErr != nil {
		h.auditProxy(c, model.AuditActionProxyCreate, w.Name, "", hostID, target, params.ListenPort,
			"创建端口转发失败："+bizErr.msg, false, bizErr.msg)
		failJSON(c, bizErr.code, bizErr.msg)
		return
	}

	detail := fmt.Sprintf("在代理节点 %s 为转发 %s 开放端口 %d（%s/%s/%s）→ %s",
		w.Name, created.ForwardID, created.ListenPort, created.Mode, created.ExitMode, created.RelayTransport, created.Target)
	if created.HostID != "" {
		detail += "（主机 " + created.HostID + "）"
	}
	h.auditProxy(c, model.AuditActionProxyCreate, w.Name, created.ForwardID, created.HostID, created.Target,
		created.ListenPort, detail, true, "")

	data := gin.H{
		"forward_id":       created.ForwardID,
		"listen_port":      created.ListenPort,
		"public_addr":      created.PublicAddr,
		"target":           created.Target,
		"status":           created.Status,
		"listener_worker":  created.ListenerWorker,
		"host_id":          created.HostID,
		"mode":             created.Mode,
		"exit_mode":        created.ExitMode,
		"relay_transport":  created.RelayTransport,
		"socks5":           created.Mode == proxyModeSocks5,
		"upstream_link_id": created.UpstreamLinkID,
		// 外部客户端凭据：只在创建响应里出现这一次。
		// 转发列表、其它接口与执行日志都不返回它。
		"client_key":      created.ClientKey,
		"client_key_hint": clientKeyHint,
		// 换票地址（不含凭据本体）：前端据此拼装可直接执行的换票命令。
		"client_key_auth_url": proxyClientKeyAuthURL(w, created.ForwardID),
	}
	message := "转发已创建，等待后门接入"
	if created.ExitMode != proxyExitBeacon {
		message = "转发已创建（代理节点本机/上游出口，无需后门接入）"
	}
	c.JSON(200, gin.H{"code": 200, "message": message, "data": data})
}

// proxyForwardSpec 是创建一条代理转发的编排参数（已完成请求级校验与规范化）。
type proxyForwardSpec struct {
	Worker         string
	ListenerWorker string
	HostID         string
	ListenPort     int
	Target         string
	Remark         string
	Mode           string
	ExitMode       string
	UpstreamLinkID string
	// RelayTransport 传空时由 master 按「是否内网叶子」决定是否置 lateral。
	RelayTransport string
	Operator       string
	Role           string
}

// proxyForwardCreated 是创建转发成功后的结果。
//
// ClientKey 是代理节点一次性返回的外部客户端凭据，只在本次请求内流转，
// 不进日志、不进审计、不落库。
type proxyForwardCreated struct {
	ForwardID      string
	ListenPort     int
	PublicAddr     string
	Status         string
	Target         string
	Mode           string
	ExitMode       string
	RelayTransport string
	UpstreamLinkID string
	ListenerWorker string
	HostID         string
	ClientKey      string
}

// provisionProxyForward 完成创建一条转发的全部编排，创建失败时负责回滚。
//
// 返回业务失败（*proxyBizError）时：要么尚未创建任何资源，要么已创建的资源
// 已被回收（回滚结论写在 msg 里）。TOP 编排复用本函数创建 planned host 的转发。
func (h *Handler) provisionProxyForward(parent context.Context, spec proxyForwardSpec) (*proxyForwardCreated, *proxyBizError) {
	workerName := strings.TrimSpace(spec.Worker)
	if _, err := h.Registry.Get(registry.KindProxy, workerName); err != nil {
		return nil, proxyFail(400, "未添加的代理节点：%s", workerName)
	}
	mode := normalizeProxyModeText(spec.Mode)
	exitMode := normalizeProxyExitText(spec.ExitMode)
	relay := normalizeProxyRelayText(spec.RelayTransport)
	hostID := strings.TrimSpace(spec.HostID)
	listenerWorker := strings.TrimSpace(spec.ListenerWorker)
	target := spec.Target
	if mode == proxyModeSocks5 {
		target = "-"
	}

	// 先做节点侧能力门控：旧代理节点不认识模式字段，静默按存量形态建转发会
	// 让操作员以为建成了 SOCKS5/上游出口，必须在建任何东西之前拦截。
	if err := h.ensureProxyWorkerMode(workerName, mode, exitMode); err != nil {
		return nil, proxyFail(400, "%s", err.Error())
	}
	upstreamLinkID := strings.TrimSpace(spec.UpstreamLinkID)
	if exitMode == proxyExitUpstream {
		if upstreamLinkID == "" {
			return nil, proxyFail(400, "出口选互联通道时必须指定上游互联通道")
		}
		if err := h.ensureProxyUpstreamLink(parent, workerName, upstreamLinkID); err != nil {
			return nil, proxyErrorOf(err)
		}
	} else {
		upstreamLinkID = ""
	}

	portCtx, portCancel := context.WithTimeout(parent, 10*time.Second)
	listenPort, err := h.resolveProxyListenPort(portCtx, workerName, spec.ListenPort, mode)
	portCancel()
	if err != nil {
		return nil, proxyErrorOf(err)
	}

	var info *pb.HostInfoMsg
	if exitMode == proxyExitBeacon {
		if hostID == "" {
			return nil, proxyFail(400, "请选择主机！")
		}
		hostCtx, hostCancel := context.WithTimeout(parent, 12*time.Second)
		info, err = h.hostInfo(hostCtx, hostID)
		hostCancel()
		if err != nil || info == nil {
			msg := "主机不可用"
			if err != nil {
				msg += "：" + err.Error()
			}
			return nil, proxyFail(500, "%s", msg)
		}
		if !info.GetOnline() {
			return nil, proxyFail(400, "主机不在线，无法创建端口转发")
		}
		// 代理面是破坏性切换：主机与代理节点都须支持 per-stream 密钥。
		if err := h.ensureProxyStreamKey(hostID, workerName); err != nil {
			return nil, proxyFail(400, "%s", err.Error())
		}
		ownerCtx, ownerCancel := context.WithTimeout(parent, 12*time.Second)
		owner, locateErr := h.Registry.Locate(ownerCtx, hostID)
		ownerCancel()
		if locateErr != nil || owner == "" {
			msg := "无法解析主机所属监听器节点"
			if locateErr != nil {
				msg += "：" + locateErr.Error()
			}
			return nil, proxyFail(400, "%s", msg)
		}
		if listenerWorker != "" && listenerWorker != owner {
			return nil, proxyFail(400, "主机实际归属监听器节点 %s，与所选节点 %s 不一致", owner, listenerWorker)
		}
		listenerWorker = owner
		// 内网叶子由 master 置位 lateral：叶子通常拨不出代理节点的公网地址，
		// 必须借父级链路中转。直连主机保持 direct；显式要求 lateral 但主机不是
		// 叶子时按参数错误拒绝（不静默改成 direct）。
		switch {
		case proxyHostIsLateralLeaf(info):
			relay = proxyRelayLateral
		case relay == proxyRelayLateral:
			return nil, proxyFail(400, "只有内网叶子主机才能经横向链路中转代理隧道")
		default:
			relay = proxyRelayDirect
		}
		if err := ensureProxyHostCaps(info, mode, relay); err != nil {
			return nil, proxyFail(400, "%s", err.Error())
		}
	} else {
		// worker/upstream 出口完全由代理节点本机拨号，不关联主机与监听器。
		listenerWorker = ""
		hostID = ""
		info = nil
	}

	forwardID := util.CreateUUID()
	hostName, hostIP, hostOS := "", "", ""
	if info != nil {
		hostName = info.GetHostname()
		if hostName == "" {
			hostName = hostID
		}
		hostIP = proxyHostIP(info)
		hostOS = info.GetOsType()
	}
	createCtx, createCancel := context.WithTimeout(parent, 10*time.Second)
	var rsp *pb.CreateForwardRsp
	err = h.Registry.CallProxy(createCtx, workerName, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		rsp, callErr = client.CreateForward(createCtx, &pb.CreateForwardReq{
			ForwardId:      forwardID,
			ListenerWorker: listenerWorker,
			HostId:         hostID,
			HostName:       hostName,
			HostIp:         hostIP,
			HostOs:         hostOS,
			Username:       spec.Operator,
			Role:           spec.Role,
			ListenPort:     int32(listenPort),
			Target:         target,
			Remark:         spec.Remark,
			Mode:           mode,
			ExitMode:       exitMode,
			UpstreamLinkId: upstreamLinkID,
			RelayTransport: relay,
		})
		return callErr
	})
	createCancel()
	if err != nil {
		return nil, proxyFail(500, "代理节点不可用：%s", err.Error())
	}
	if rsp == nil || !rsp.GetOk() {
		msg := "代理节点拒绝创建转发"
		if rsp != nil && strings.TrimSpace(rsp.GetMessage()) != "" {
			msg = rsp.GetMessage()
		}
		return nil, proxyFail(400, "%s", msg)
	}

	created := &proxyForwardCreated{
		ForwardID: forwardID, ListenPort: listenPort, PublicAddr: rsp.GetPublicAddr(),
		Status: rsp.GetStatus(), Target: target, Mode: mode, ExitMode: exitMode,
		RelayTransport: relay, UpstreamLinkID: upstreamLinkID,
		ListenerWorker: listenerWorker, HostID: hostID,
		ClientKey: rsp.GetClientKey(),
	}
	if rsp.GetListenPort() > 0 {
		created.ListenPort = int(rsp.GetListenPort())
	}
	if exitMode != proxyExitBeacon {
		// 本机/上游出口不依赖后门，没有 0xB5 可下发。
		return created, nil
	}
	if rsp.GetControlWsAddr() == "" || rsp.GetAccessKey() == "" {
		msg := "代理节点返回的转发信息不完整"
		if rollbackErr := h.removeForward(workerName, forwardID); rollbackErr != nil {
			msg += "；已创建转发 " + forwardID + " 回收失败：" + rollbackErr.Error()
		}
		return nil, proxyFail(500, "%s", msg)
	}

	content := proxyForwardTaskContent(rsp.GetControlWsAddr(), rsp.GetAccessKey(), target, forwardID, mode, relay)
	if ok, msg := h.sendTask(hostID, "0xB5", content, spec.Operator); !ok {
		detail := "创建端口转发失败：任务未下发（" + msg + "）"
		if rollbackErr := h.removeForward(workerName, forwardID); rollbackErr != nil {
			detail += "；已创建转发 " + forwardID + " 回收失败：" + rollbackErr.Error()
		}
		return nil, proxyFail(400, "%s", detail)
	}
	return created, nil
}

// clientKeyHint 是外部客户端的使用说明（不含凭据本体）。
//
// 外部客户端要先凭 client_key 换一张绑定来源 IP 的短期票据，才能使用
// 转发端口。说明文字让操作员不必另查文档。
const clientKeyHint = "外部客户端需先 GET <节点地址><隧道路由>/auth?forward_id=<转发ID> " +
	"并带请求头 X-VB-Fwd-Key: <client_key> 换票，再从同一来源地址连接转发端口。"

// proxyClientKeyAuthURL 组装外部客户端的换票地址（不含凭据本体）。
//
// 换票端点是代理节点数据面的 <route_path>/auth，地址由节点自述的 public_addr
// 与 route_path 组成；public_addr 可能自带 ws:// / wss:// scheme（节点用同一对
// 字段组装控制 WS 地址），这里归一成 http(s)。任一字段缺失时返回空串，调用方
// 据此降级提示。
func proxyClientKeyAuthURL(w *model.Worker, forwardID string) string {
	if w == nil || strings.TrimSpace(forwardID) == "" {
		return ""
	}
	meta := workersdk.ParseProxyMeta(w.MetaJSON)
	addr := strings.TrimSpace(meta.PublicAddr)
	route := strings.TrimSpace(meta.RoutePath)
	if addr == "" || route == "" {
		return ""
	}
	scheme := "http://"
	for _, prefix := range []string{"ws://", "wss://", "http://", "https://"} {
		if !strings.HasPrefix(addr, prefix) {
			continue
		}
		addr = strings.TrimPrefix(addr, prefix)
		if prefix == "wss://" || prefix == "https://" {
			scheme = "https://"
		}
		break
	}
	addr = strings.TrimSuffix(addr, "/")
	if !strings.HasPrefix(route, "/") {
		route = "/" + route
	}
	return scheme + addr + route + "/auth?forward_id=" + url.QueryEscape(forwardID)
}

// ProxyForwardClose 关闭转发（关监听器、控制隧道与全部 stream）。
func (h *Handler) ProxyForwardClose(c *gin.Context) {
	var params struct {
		Worker    string `json:"worker"`
		ForwardId string `json:"forward_id"`
	}
	c.ShouldBindJSON(&params)
	if params.ForwardId == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	w, ok := h.proxyWorker(c, params.Worker)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var ack *pb.Ack
	err := h.Registry.CallProxy(ctx, w.Name, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		ack, callErr = client.CloseForward(ctx, &pb.ForwardIdReq{ForwardId: params.ForwardId})
		return callErr
	})
	if err != nil {
		h.auditProxy(c, model.AuditActionProxyClose, w.Name, params.ForwardId, "", "", 0,
			"关闭端口转发失败："+err.Error(), false, err.Error())
		failJSON(c, 500, "代理节点不可用："+err.Error())
		return
	}
	if ack == nil || !ack.GetOk() {
		msg := ncAckMessage(ack, "关闭转发失败")
		h.auditProxy(c, model.AuditActionProxyClose, w.Name, params.ForwardId, "", "", 0, msg, false, msg)
		failJSON(c, 400, msg)
		return
	}
	h.auditProxy(c, model.AuditActionProxyClose, w.Name, params.ForwardId, "", "", 0,
		"关闭代理转发 "+params.ForwardId+"（节点 "+w.Name+"）", true, "")
	c.JSON(200, gin.H{"code": 200, "message": "转发已关闭"})
}

// ProxyForwardRemove 删除转发记录（仅管理员；worker 侧允许 active 并关停）。
func (h *Handler) ProxyForwardRemove(c *gin.Context) {
	if !h.requirePerm(c, PermProxyDanger) {
		return
	}
	var params struct {
		Worker    string `json:"worker"`
		ForwardId string `json:"forward_id"`
	}
	c.ShouldBindJSON(&params)
	if params.ForwardId == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	w, ok := h.proxyWorker(c, params.Worker)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var ack *pb.Ack
	err := h.Registry.CallProxy(ctx, w.Name, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		ack, callErr = client.RemoveForward(ctx, &pb.ForwardIdReq{ForwardId: params.ForwardId})
		return callErr
	})
	if err != nil {
		h.auditProxy(c, model.AuditActionProxyRemove, w.Name, params.ForwardId, "", "", 0,
			"删除端口转发失败："+err.Error(), false, err.Error())
		failJSON(c, 500, "代理节点不可用："+err.Error())
		return
	}
	if ack == nil || !ack.GetOk() {
		msg := ncAckMessage(ack, "删除转发失败")
		h.auditProxy(c, model.AuditActionProxyRemove, w.Name, params.ForwardId, "", "", 0, msg, false, msg)
		failJSON(c, 400, msg)
		return
	}
	h.auditProxy(c, model.AuditActionProxyRemove, w.Name, params.ForwardId, "", "", 0,
		"删除代理转发 "+params.ForwardId+"（节点 "+w.Name+"）", true, "")
	c.JSON(200, gin.H{"code": 200, "message": "转发记录已删除"})
}

// ProxyForwardRemark 修改转发备注（空字符串表示清空）。
func (h *Handler) ProxyForwardRemark(c *gin.Context) {
	var params struct {
		Worker    string `json:"worker"`
		ForwardId string `json:"forward_id"`
		Remark    string `json:"remark"`
	}
	c.ShouldBindJSON(&params)
	if params.ForwardId == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	w, ok := h.proxyWorker(c, params.Worker)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var ack *pb.Ack
	err := h.Registry.CallProxy(ctx, w.Name, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		ack, callErr = client.SetForwardRemark(ctx, &pb.SetForwardRemarkReq{
			ForwardId: params.ForwardId, Remark: params.Remark,
		})
		return callErr
	})
	if err != nil {
		h.auditProxy(c, model.AuditActionProxyRemark, w.Name, params.ForwardId, "", "", 0,
			"修改端口转发备注失败："+err.Error(), false, err.Error())
		failJSON(c, 500, "代理节点不可用："+err.Error())
		return
	}
	if ack == nil || !ack.GetOk() {
		msg := ncAckMessage(ack, "保存备注失败")
		h.auditProxy(c, model.AuditActionProxyRemark, w.Name, params.ForwardId, "", "", 0, msg, false, msg)
		failJSON(c, 400, msg)
		return
	}
	h.auditProxy(c, model.AuditActionProxyRemark, w.Name, params.ForwardId, "", "", 0,
		"修改代理转发备注 "+params.ForwardId+"（节点 "+w.Name+"）", true, "")
	c.JSON(200, gin.H{"code": 200, "message": "备注已保存"})
}

// ProxyForwardRedispatch 重新下发 0xB5（后门进程重启后的恢复手段，仅管理员）。
//
// 从节点的 ListForwards 取回 mode/exit_mode/relay_transport 后按六段格式拼装；
// 旧 worker 的转发没有模式字段、GetForwardTask 也只会返回四段内容——此时原样
// 下发，由节点决定内容格式。exit_mode≠beacon 的转发没有 0xB5，直接回可读提示。
// 内容只在本函数内存中存在，不写日志/审计/浏览器响应。
func (h *Handler) ProxyForwardRedispatch(c *gin.Context) {
	if !h.requirePerm(c, PermProxyDanger) {
		return
	}
	var params struct {
		Worker    string `json:"worker"`
		ForwardId string `json:"forward_id"`
	}
	c.ShouldBindJSON(&params)
	if params.ForwardId == "" {
		failJSON(c, 400, "参数错误！")
		return
	}
	w, ok := h.proxyWorker(c, params.Worker)
	if !ok {
		return
	}

	// 先列表确认转发存在并取得主机 ID 与模式字段（不信任浏览器传入的 host_id）。
	listCtx, listCancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer listCancel()
	var listRsp *pb.ListForwardsRsp
	err := h.Registry.CallProxy(listCtx, w.Name, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		listRsp, callErr = client.ListForwards(listCtx, &pb.ListForwardsReq{AliveOnly: false})
		return callErr
	})
	if err != nil {
		h.auditProxy(c, model.AuditActionProxyRedispatch, w.Name, params.ForwardId, "", "", 0,
			"重新下发端口转发失败："+err.Error(), false, err.Error())
		failJSON(c, 500, "代理节点不可用："+err.Error())
		return
	}
	var row *pb.ForwardMsg
	for _, m := range listRsp.GetForwards() {
		if m.GetId() == params.ForwardId {
			row = m
			break
		}
	}
	if row == nil {
		msg := "转发不存在"
		h.auditProxy(c, model.AuditActionProxyRedispatch, w.Name, params.ForwardId, "", "", 0, msg, false, msg)
		failJSON(c, 400, msg)
		return
	}
	rowPort := int(row.GetListenPort())

	// 本机/上游出口的转发不依赖后门，没有 0xB5。
	if normalizeProxyExitText(row.GetExitMode()) != proxyExitBeacon {
		h.auditProxy(c, model.AuditActionProxyRedispatch, w.Name, params.ForwardId, row.GetHostId(), row.GetTarget(), rowPort,
			"跳过重新下发：转发 "+params.ForwardId+" 由代理节点本机/上游出口承载", true, "")
		c.JSON(200, gin.H{"code": 200, "message": "该转发不依赖后门，无需重新下发"})
		return
	}

	// 代理面是破坏性切换：主机与代理节点都须支持 per-stream 密钥（fail-closed）。
	if err := h.ensureProxyStreamKey(row.GetHostId(), w.Name); err != nil {
		h.auditProxy(c, model.AuditActionProxyRedispatch, w.Name, params.ForwardId, row.GetHostId(), row.GetTarget(), rowPort,
			"重新下发端口转发失败："+err.Error(), false, err.Error())
		failJSON(c, 400, err.Error())
		return
	}

	taskCtx, taskCancel := context.WithTimeout(context.Background(), 10*time.Second)
	var rsp *pb.ForwardTaskRsp
	err = h.Registry.CallProxy(taskCtx, w.Name, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		rsp, callErr = client.GetForwardTask(taskCtx, &pb.ForwardIdReq{ForwardId: params.ForwardId})
		return callErr
	})
	taskCancel()
	if err != nil {
		h.auditProxy(c, model.AuditActionProxyRedispatch, w.Name, params.ForwardId, row.GetHostId(), row.GetTarget(), rowPort,
			"重新下发端口转发失败："+err.Error(), false, err.Error())
		failJSON(c, 500, "代理节点不可用："+err.Error())
		return
	}
	if rsp == nil || !rsp.GetOk() || rsp.GetContent() == "" {
		msg := ncAckMessage(nil, "代理节点未返回可下发内容")
		if rsp != nil && rsp.GetMessage() != "" {
			msg = rsp.GetMessage()
		}
		h.auditProxy(c, model.AuditActionProxyRedispatch, w.Name, params.ForwardId, row.GetHostId(), row.GetTarget(), rowPort, msg, false, msg)
		failJSON(c, 400, msg)
		return
	}

	content := rsp.GetContent()
	if strings.TrimSpace(row.GetMode()) != "" {
		// 新 worker：ListForwards 带回模式字段，master 统一按六段重新拼装，
		// 控制 ws 地址与转发 key 仍取节点返回内容的前两段（凭据不出本进程）。
		parts := strings.Split(content, "|")
		if len(parts) < 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
			msg := "代理节点返回的任务内容格式异常"
			h.auditProxy(c, model.AuditActionProxyRedispatch, w.Name, params.ForwardId, row.GetHostId(), row.GetTarget(), rowPort, msg, false, msg)
			failJSON(c, 500, msg)
			return
		}
		content = proxyForwardTaskContent(parts[0], parts[1], row.GetTarget(), row.GetId(),
			normalizeProxyModeText(row.GetMode()), normalizeProxyRelayText(row.GetRelayTransport()))
	}

	if ok, msg := h.sendTask(row.GetHostId(), "0xB5", content, h.currentUser(c)); !ok {
		h.auditProxy(c, model.AuditActionProxyRedispatch, w.Name, params.ForwardId, row.GetHostId(), row.GetTarget(), rowPort,
			"重新下发端口转发失败：任务未下发（"+msg+"）", false, msg)
		failJSON(c, 400, msg)
		return
	}
	h.auditProxy(c, model.AuditActionProxyRedispatch, w.Name, params.ForwardId, row.GetHostId(), row.GetTarget(), rowPort,
		fmt.Sprintf("重新下发代理转发 %s 到主机 %s（节点 %s）", params.ForwardId, row.GetHostId(), w.Name), true, "")
	c.JSON(200, gin.H{"code": 200, "message": "已重新下发，等待后门接入"})
}

// removeForward 调用代理节点删除一条转发（创建失败回滚用）。
func (h *Handler) removeForward(nodeName, forwardID string) error {
	if nodeName == "" || forwardID == "" {
		return fmt.Errorf("缺少节点或转发标识")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var ack *pb.Ack
	err := h.Registry.CallProxy(ctx, nodeName, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		ack, callErr = client.RemoveForward(ctx, &pb.ForwardIdReq{ForwardId: forwardID})
		return callErr
	})
	if err != nil {
		return err
	}
	if ack == nil || !ack.GetOk() {
		return fmt.Errorf("%s", ncAckMessage(ack, "代理节点拒绝删除"))
	}
	return nil
}

// auditProxy 记录代理转发审计：执行日志 + 系统日志。
// content/message 不得包含 access key 或控制 WS 地址。
func (h *Handler) auditProxy(c *gin.Context, action, nodeName, forwardID, hostID, target string, port int, content string, ok bool, message string) {
	if !ok && message == "" {
		message = content
	}
	label := forwardID
	parts := make([]string, 0, 4)
	if nodeName != "" {
		parts = append(parts, nodeName)
	}
	if hostID != "" {
		parts = append(parts, hostID)
	}
	if port > 0 {
		parts = append(parts, strconv.Itoa(port))
	}
	if target != "" {
		parts = append(parts, target)
	}
	if len(parts) > 0 {
		label = strings.Join(parts, "/") + " " + forwardID
	}
	h.audit(c, action, "proxy_forward", forwardID, label, content, ok, message)
	h.log(c.FullPath(), content)
}

// validateTarget 校验固定目标为 host:port，且不含任务分隔符。
func validateTarget(target string) error {
	if target == "" {
		return fmt.Errorf("目标地址不能为空！")
	}
	if strings.Contains(target, "|") {
		return fmt.Errorf("目标地址不能包含 |")
	}
	host, portStr, err := net.SplitHostPort(target)
	if err != nil || strings.TrimSpace(host) == "" {
		return fmt.Errorf("目标地址必须是 host:port")
	}
	p, err := strconv.Atoi(portStr)
	if err != nil || p < 1 || p > 65535 {
		return fmt.Errorf("目标端口必须在 1–65535 之间")
	}
	return nil
}
