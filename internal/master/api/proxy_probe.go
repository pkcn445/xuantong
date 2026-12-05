package api

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"

	"xuantong/pkg/model"
	pb "xuantong/sdk/proto"
)

// 代理转发的模式、出口与传输取值。与 sdk/proto/proxyworker.proto 的字符串
// 枚举一一对应；master 在创建/重新下发前做前置校验，非法组合不下发到节点。
const (
	proxyModePort   = "port"   // 固定目标（存量形态）
	proxyModeSocks5 = "socks5" // RFC1928 动态目标

	proxyExitBeacon   = "beacon"   // 由后门拨号（缺省）
	proxyExitWorker   = "worker"   // 由代理节点本机拨号
	proxyExitUpstream = "upstream" // 经上游互联通道的 SOCKS5 出口

	proxyRelayDirect  = "direct"  // 后门直拨代理节点（缺省）
	proxyRelayLateral = "lateral" // 经横向链路中转（仅内网叶子）
)

// 代理节点自述特征（GetStatus meta_json.features）。
//
// 集中定义在 master 侧，不依赖 proxy_worker 同步导出 workersdk 常量：
// 两端各自持有字符串字面量，语义由 proto/spec 固定。
const (
	proxyFeatureSocks5V1   = "socks5_v1"   // 支持 SOCKS5 动态目标
	proxyFeatureUpstreamV1 = "upstream_v1" // 支持互联通道与本机出口
)

// 后门代理能力标识（HostInfoMsg.caps，逗号分隔）。
const (
	proxyHostCapSocks5V1 = "proxy_socks_v1" // 能解析 SOCKS5 动态目标
	proxyHostCapRelayV1  = "proxy_relay_v1" // 能用横向链路 OPEN(connect) 传输代理隧道
)

// proxyBizError 是代理编排的业务失败。
//
// code 是控制面业务码（沿用既有风格：参数/状态问题 400，节点侧失败 500），
// msg 是可直接回给操作员的可读原因——两处都不得包含凭据或控制 ws 地址。
type proxyBizError struct {
	code int
	msg  string
}

func (e *proxyBizError) Error() string { return e.msg }

// proxyFail 构造一条业务失败。
func proxyFail(code int, format string, args ...interface{}) *proxyBizError {
	return &proxyBizError{code: code, msg: fmt.Sprintf(format, args...)}
}

// proxyErrorOf 把任意错误归一成业务失败：已标注业务码的原样返回，
// 其余（传输层等）按 500 处理。
func proxyErrorOf(err error) *proxyBizError {
	if err == nil {
		return nil
	}
	var biz *proxyBizError
	if errors.As(err, &biz) {
		return biz
	}
	return &proxyBizError{code: 500, msg: err.Error()}
}

// normalizeProxyForwardModes 校验并规范化 mode/exit_mode/relay_transport。
//
// 空值取缺省（port / beacon / direct）。约束见 design §2：
//   - mode ∈ {port, socks5}
//   - exit_mode ∈ {beacon, worker, upstream}
//   - relay_transport ∈ {direct, lateral}，lateral 只能与 exit_mode=beacon 组合
//
// SOCKS5 三种出口都允许：upstream 时每个 SOCKS5 CONNECT 经上游互联通道的
// SOCKS5 出口转发（worker 侧逐 CONNECT 建客户端），与固定目标出口共用同一条通道。
func normalizeProxyForwardModes(mode, exitMode, relay string) (string, string, string, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = proxyModePort
	}
	switch mode {
	case proxyModePort, proxyModeSocks5:
	default:
		return "", "", "", proxyFail(400, "转发模式只能是 port 或 socks5")
	}

	exitMode = strings.ToLower(strings.TrimSpace(exitMode))
	if exitMode == "" {
		exitMode = proxyExitBeacon
	}
	switch exitMode {
	case proxyExitBeacon, proxyExitWorker, proxyExitUpstream:
	default:
		return "", "", "", proxyFail(400, "出口模式只能是 beacon、worker 或 upstream")
	}

	relay = strings.ToLower(strings.TrimSpace(relay))
	if relay == "" {
		relay = proxyRelayDirect
	}
	switch relay {
	case proxyRelayDirect, proxyRelayLateral:
	default:
		return "", "", "", proxyFail(400, "传输方式只能是 direct 或 lateral")
	}
	if relay == proxyRelayLateral && exitMode != proxyExitBeacon {
		return "", "", "", proxyFail(400, "经横向链路中转只适用于后门出口")
	}
	return mode, exitMode, relay, nil
}

// proxyForwardTaskContent 拼装 0xB5 任务内容（六段）。
//
//	控制ws地址|16位转发key|target 或 -|转发ID|mode|transport
//
// mode=socks5 时 target 段固定为 "-"（后门在 open 控制帧里拿动态目标）。
// 本函数不落日志、不返回给浏览器。
func proxyForwardTaskContent(controlWsAddr, accessKey, target, forwardID, mode, relay string) string {
	if mode == "" {
		mode = proxyModePort
	}
	if relay == "" {
		relay = proxyRelayDirect
	}
	if mode == proxyModeSocks5 {
		target = "-"
	}
	return strings.Join([]string{controlWsAddr, accessKey, target, forwardID, mode, relay}, "|")
}

// proxyHostIsLateralLeaf 判断主机是否为内网叶子（有横向父级）。
//
// 直连主机的 HostInfoMsg.lateral 为空；内网叶子一定有父级主机 ID。
func proxyHostIsLateralLeaf(info *pb.HostInfoMsg) bool {
	return info != nil && info.GetLateral() != nil &&
		strings.TrimSpace(info.GetLateral().GetParentHostId()) != ""
}

// proxyWorkerHasFeature 判断代理节点自述的 features 是否含某项特征。
func (h *Handler) proxyWorkerHasFeature(workerName, feature string) bool {
	return hasFeature(h.nodeFeatures(workerName), feature)
}

// ensureProxyWorkerMode 校验代理节点自身是否支持本次转发的模式/出口。
//
// 代理节点是新增能力的落地方：旧节点不认识 mode/exit_mode 字段，会静默按
// 存量形态建转发（模式与操作员预期不符），因此这些组合必须 fail-closed。
func (h *Handler) ensureProxyWorkerMode(workerName, mode, exitMode string) error {
	if mode == proxyModeSocks5 && !h.proxyWorkerHasFeature(workerName, proxyFeatureSocks5V1) {
		return errors.New("所选代理节点不支持 SOCKS5 转发，请升级代理节点并在节点管理执行一次探活")
	}
	if exitMode == proxyExitWorker || exitMode == proxyExitUpstream {
		if !h.proxyWorkerHasFeature(workerName, proxyFeatureUpstreamV1) {
			return errors.New("所选代理节点不支持互联通道/本机出口，请升级代理节点并在节点管理执行一次探活")
		}
	}
	return nil
}

// ensureProxyHostCaps 校验后门对本次转发所需数据的承载能力。
//
// mode=socks5 需要后门能解析 open 控制帧里的动态目标；relay=lateral 需要
// 后门能用横向链路 OPEN(connect) 打开控制/数据 WebSocket 的字节流。
// 旧后门缺少这些能力时创建必失败，master 提前拦截并提示重新编译。
func ensureProxyHostCaps(info *pb.HostInfoMsg, mode, relay string) error {
	if mode == proxyModeSocks5 && !hasHostCap(info, proxyHostCapSocks5V1) {
		return errors.New("目标后门不支持 SOCKS5 动态目标，请重新编译并部署载荷后重试")
	}
	if relay == proxyRelayLateral && !hasHostCap(info, proxyHostCapRelayV1) {
		return errors.New("目标后门不支持经横向链路中转代理隧道，请重新编译并部署载荷后重试")
	}
	return nil
}

// proxyUnimplemented 判断节点是否以 UNIMPLEMENTED 回「未实现该可选方法」。
func proxyUnimplemented(err error) bool {
	return err != nil && grpcstatus.Code(err) == codes.Unimplemented
}

// proxyProbePort 调代理节点的可选 ProbePort：port=0 推荐，port>0 检查。
//
// 用 CallProxyOptional 调：旧节点回 UNIMPLEMENTED 时视为「未升级」，
// 不写台账离线原因、不改节点在线状态。
func (h *Handler) proxyProbePort(ctx context.Context, workerName string, port int, purpose string) (*pb.ProbePortRsp, error) {
	var rsp *pb.ProbePortRsp
	err := h.Registry.CallProxyOptional(ctx, workerName, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		rsp, callErr = client.ProbePort(ctx, &pb.ProbePortReq{
			Port: int32(port), Purpose: purpose,
		})
		return callErr
	})
	return rsp, err
}

// resolveProxyListenPort 解析本次转发要绑定的监听端口。
//
//   - requested=0：让代理节点推荐一个空闲端口（节点未升级则报可读错误）；
//   - requested>0：校验区间；节点支持探测时再做一次可用性检查（不支持则跳过，
//     由创建时的真实绑定结果兜底）。
//
// 返回的 error 一定是 dataplane 层业务失败（带 400 业务码）。
func (h *Handler) resolveProxyListenPort(ctx context.Context, workerName string, requested int, mode string) (int, error) {
	meta, _ := h.Registry.ProxyMetaOf(workerName)
	purpose := "forward"
	if mode == proxyModeSocks5 {
		purpose = "socks5"
	}

	// 节点侧上报的区间是权威；台账 meta 只在前者缺失时兜底。
	if requested > 0 {
		if requested > 65535 {
			return 0, proxyFail(400, "监听端口必须在 1–65535 之间！")
		}
		if meta.PortMin > 0 && (requested < meta.PortMin || requested > meta.PortMax) {
			return 0, proxyFail(400, "监听端口必须在节点区间 %d–%d 内", meta.PortMin, meta.PortMax)
		}
		rsp, err := h.proxyProbePort(ctx, workerName, requested, purpose)
		switch {
		case err == nil:
			if rsp != nil && rsp.GetOk() && !rsp.GetAvailable() {
				reason := strings.TrimSpace(rsp.GetReason())
				if reason == "" {
					reason = "端口不可用"
				}
				return 0, proxyFail(400, "监听端口 %d 不可用：%s", requested, reason)
			}
		case proxyUnimplemented(err):
			// 旧节点：不做探测，创建时以真实绑定结果为准。
		default:
			return 0, proxyFail(500, "代理节点不可用：%s", err.Error())
		}
		return requested, nil
	}

	rsp, err := h.proxyProbePort(ctx, workerName, 0, purpose)
	if err != nil {
		if proxyUnimplemented(err) {
			return 0, proxyFail(400, "代理节点未升级、不支持自动推荐端口，请手动指定监听端口")
		}
		return 0, proxyFail(500, "代理节点不可用：%s", err.Error())
	}
	if rsp == nil || !rsp.GetOk() || rsp.GetPort() <= 0 {
		msg := "代理节点未能推荐可用端口，请手动指定监听端口"
		if rsp != nil && strings.TrimSpace(rsp.GetMessage()) != "" {
			msg = rsp.GetMessage()
		}
		return 0, proxyFail(400, "%s", msg)
	}
	return int(rsp.GetPort()), nil
}

// proxyProbeForwardTarget 经一条已建立的转发探测目标可达性（TOP 编排的边探测）。
//
// 代理节点按 forward_id 找到转发的 SOCKS5 出口，向 target 发一次 CONNECT
// 并记录 RTT。旧节点回 UNIMPLEMENTED，调用方按「未升级」降级。
func (h *Handler) proxyProbeForwardTarget(ctx context.Context, workerName, forwardID, target string, timeoutMs int32) (*pb.ProbeForwardRsp, error) {
	var rsp *pb.ProbeForwardRsp
	err := h.Registry.CallProxyOptional(ctx, workerName, func(client pb.ProxyWorkerServiceClient) error {
		var callErr error
		rsp, callErr = client.ProbeForwardTarget(ctx, &pb.ProbeForwardReq{
			ForwardId: forwardID, Target: target, TimeoutMs: timeoutMs,
		})
		return callErr
	})
	return rsp, err
}

// ProxyPortRecommend 推荐一个可绑定的监听端口（只读，不写执行日志）。
//
// 权限 proxy:view。应答同时带可用性字段，前端不区分 recommend/check 两条链路
// 的响应形状。
func (h *Handler) ProxyPortRecommend(c *gin.Context) {
	var params struct {
		Worker  string `json:"worker"`
		Mode    string `json:"mode"`
		Purpose string `json:"purpose"`
	}
	_ = c.ShouldBindJSON(&params)
	w, ok := h.proxyWorker(c, params.Worker)
	if !ok {
		return
	}

	// purpose 只是节点侧预留提示；mode 非 socks5 时缺省 forward。
	purpose := strings.TrimSpace(params.Purpose)
	if purpose == "" {
		if strings.EqualFold(strings.TrimSpace(params.Mode), proxyModeSocks5) {
			purpose = "socks5"
		} else {
			purpose = "forward"
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	rsp, err := h.proxyProbePort(ctx, w.Name, 0, purpose)
	if err != nil {
		if proxyUnimplemented(err) {
			failJSON(c, 400, "代理节点未升级、不支持端口推荐，请升级代理节点并在节点管理执行一次探活")
			return
		}
		failJSON(c, 500, "代理节点不可用："+err.Error())
		return
	}
	meta, _ := h.Registry.ProxyMetaOf(w.Name)
	portMin, portMax := proxyPortRange(rsp, meta.PortMin, meta.PortMax)
	if rsp == nil || !rsp.GetOk() || rsp.GetPort() <= 0 {
		msg := "代理节点未能推荐可用端口"
		if rsp != nil && strings.TrimSpace(rsp.GetMessage()) != "" {
			msg = rsp.GetMessage()
		}
		failJSON(c, 400, msg)
		return
	}
	data := gin.H{
		"port":      rsp.GetPort(),
		"available": true,
		"reason":    "",
		"port_min":  portMin,
		"port_max":  portMax,
	}
	if taken := rsp.GetTakenPorts(); len(taken) > 0 {
		data["taken_ports"] = taken
	}
	c.JSON(200, gin.H{"code": 200, "message": "获取数据成功！", "data": data})
}

// ProxyPortCheck 检查指定监听端口是否可用（只读，不写执行日志）。
//
// 越界、节点保留端口、已被转发占用与试绑失败都回 available=false + reason，
// 不长期占用端口。权限 proxy:view。
func (h *Handler) ProxyPortCheck(c *gin.Context) {
	var params struct {
		Worker string `json:"worker"`
		Port   int    `json:"port"`
	}
	_ = c.ShouldBindJSON(&params)
	if params.Port < 1 || params.Port > 65535 {
		failJSON(c, 400, "监听端口必须在 1–65535 之间！")
		return
	}
	w, ok := h.proxyWorker(c, params.Worker)
	if !ok {
		return
	}
	meta, _ := h.Registry.ProxyMetaOf(w.Name)
	if meta.PortMin > 0 && (params.Port < meta.PortMin || params.Port > meta.PortMax) {
		// 台账区间是节点自述的权威区间，不发起必然失败的探测。
		c.JSON(200, gin.H{"code": 200, "message": "获取数据成功！", "data": gin.H{
			"port": params.Port, "available": false,
			"reason":   fmt.Sprintf("端口不在节点区间 %d–%d 内", meta.PortMin, meta.PortMax),
			"port_min": meta.PortMin, "port_max": meta.PortMax,
		}})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	rsp, err := h.proxyProbePort(ctx, w.Name, params.Port, "forward")
	if err != nil {
		if proxyUnimplemented(err) {
			failJSON(c, 400, "代理节点未升级、不支持端口检查，请升级代理节点并在节点管理执行一次探活")
			return
		}
		failJSON(c, 500, "代理节点不可用："+err.Error())
		return
	}
	if rsp == nil || !rsp.GetOk() {
		msg := "代理节点拒绝端口检查"
		if rsp != nil && strings.TrimSpace(rsp.GetMessage()) != "" {
			msg = rsp.GetMessage()
		}
		failJSON(c, 400, msg)
		return
	}
	portMin, portMax := proxyPortRange(rsp, meta.PortMin, meta.PortMax)
	c.JSON(200, gin.H{"code": 200, "message": "获取数据成功！", "data": gin.H{
		"port": params.Port, "available": rsp.GetAvailable(),
		"reason": rsp.GetReason(), "port_min": portMin, "port_max": portMax,
	}})
}

// proxyPortRange 取节点应答里的端口区间，缺失时回落台账 meta。
func proxyPortRange(rsp *pb.ProbePortRsp, fallbackMin, fallbackMax int) (int, int) {
	min, max := fallbackMin, fallbackMax
	if rsp != nil {
		if rsp.GetPortMin() > 0 {
			min = int(rsp.GetPortMin())
		}
		if rsp.GetPortMax() > 0 {
			max = int(rsp.GetPortMax())
		}
	}
	return min, max
}

// ProxyForwardProbe 经一条已建立的转发探测目标可达性（只读探测，不写执行日志）。
//
// 供 TOP 编排与 MCP 的 proxy.forward.probe 工具复用：代理节点按 forward_id
// 找到该转发的 SOCKS5 出口，向 target 发一次 CONNECT。权限 proxy:view。
func (h *Handler) ProxyForwardProbe(c *gin.Context) {
	var params struct {
		Worker    string `json:"worker"`
		ForwardId string `json:"forward_id"`
		Target    string `json:"target"`
		TimeoutMs int    `json:"timeout_ms"`
	}
	_ = c.ShouldBindJSON(&params)
	forwardID := strings.TrimSpace(params.ForwardId)
	target := strings.TrimSpace(params.Target)
	if forwardID == "" {
		failJSON(c, 400, "缺少转发标识！")
		return
	}
	if err := validateTarget(target); err != nil {
		failJSON(c, 400, err.Error())
		return
	}
	w, ok := h.proxyWorker(c, params.Worker)
	if !ok {
		return
	}
	timeoutMs := int32(params.TimeoutMs)
	if timeoutMs <= 0 || timeoutMs > 30000 {
		timeoutMs = 8000
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMs+5000)*time.Millisecond)
	defer cancel()
	rsp, err := h.proxyProbeForwardTarget(ctx, w.Name, forwardID, target, timeoutMs)
	if err != nil {
		if proxyUnimplemented(err) {
			failJSON(c, 400, "代理节点未升级、不支持转发目标探测，请升级代理节点并在节点管理执行一次探活")
			return
		}
		failJSON(c, 500, "代理节点不可用："+err.Error())
		return
	}
	if rsp == nil || !rsp.GetOk() {
		msg := "目标不可达"
		if rsp != nil && strings.TrimSpace(rsp.GetMessage()) != "" {
			msg = rsp.GetMessage()
		}
		failJSON(c, 400, msg)
		return
	}
	c.JSON(200, gin.H{"code": 200, "message": "探测成功", "data": gin.H{
		"forward_id": forwardID, "target": target, "rtt_ms": rsp.GetRttMs(),
	}})
}

// proxyDefaultProbePort 按目标主机平台取 TOP 计划边的缺省探测端口。
//
// 与 design §6.1 一致：windows 445、linux 22、其它 445（SMB 是最常见的
// 横向入口；端口被防火墙拦住时会以失败边暴露出来）。
func proxyDefaultProbePort(osType string) int {
	if strings.EqualFold(strings.TrimSpace(osType), "linux") {
		return 22
	}
	return 445
}

// proxyHostIP 取主机的可展示地址：优先本地 IP，缺失回落出口 IP。
func proxyHostIP(info *pb.HostInfoMsg) string {
	if info == nil {
		return ""
	}
	if ip := strings.TrimSpace(info.GetLocalIp()); ip != "" {
		return ip
	}
	return strings.TrimSpace(info.GetRemoteIp())
}

// proxyForwardStatus 把代理节点上报的转发状态与隧道在线状态归一成前端词表。
//
// active + 控制隧道在线 = forwarding（可承载外部连接）；
// active + 隧道未连 = waiting（等待后门接入）；其余原样透出（bind_error/closed）。
func proxyForwardStatus(status string, controlConnected bool) string {
	switch status {
	case model.ProxyForwardActive, proxyStatusForwarding:
		if controlConnected || status == proxyStatusForwarding {
			return "forwarding"
		}
		return "waiting"
	case proxyStatusWaiting:
		return "waiting"
	case model.ProxyForwardBindError:
		return "bind_error"
	case model.ProxyForwardClosed:
		return "closed"
	}
	if status == "" {
		return "waiting"
	}
	return status
}

// 代理节点 ListForwards 上报的运行状态词（与节点侧 forward.View.Status 一致）。
const (
	proxyStatusWaiting    = "waiting"
	proxyStatusForwarding = "forwarding"
)

// proxyForwardEdgeStatus 把转发状态归一成 TOP 边的状态词表。
//
// 输入是代理节点 ListForwards 返回的行状态：节点侧对「控制隧道在线」的转发
// 上报 forwarding（worker/upstream 出口没有后门，也直接是 forwarding），
// 存量 master 视图里也可能出现模型层的 active。两者都按「隧道在线」处理，
// 否则 TOP 上已生效的链路会一直显示为 pending（灰线）。
func proxyForwardEdgeStatus(status string, controlConnected bool) string {
	if status == model.ProxyForwardBindError {
		return "failed"
	}
	if status == model.ProxyForwardClosed {
		return "closed"
	}
	if controlConnected {
		switch status {
		case model.ProxyForwardActive, proxyStatusForwarding, proxyStatusWaiting:
			return "active"
		}
	}
	return "pending"
}
